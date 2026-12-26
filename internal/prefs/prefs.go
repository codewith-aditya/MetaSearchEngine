// Package prefs stores a visitor's UI and search preferences in a signed
// cookie, so an unauthenticated instance can still remember safesearch, theme,
// language and the default category between visits.
//
// The cookie is a versioned JSON payload plus an HMAC: the server holds no
// session state and a forged cookie is rejected rather than trusted.
package prefs

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"net/http"
	"net/url"

	"metasucherengine/internal/models"
)

// CookieName is the name of the preferences cookie.
const CookieName = "metasucherengine_prefs"

// Version guards against reading cookies written by an older layout.
const Version = 1

// MaxAge is how long a preferences cookie lives, in seconds.
const MaxAge = 365 * 24 * 60 * 60

// maxCookieSize bounds what we are willing to parse, so a hostile cookie
// cannot make us allocate without limit.
const maxCookieSize = 4096

// UnsetSafeSearch marks "the visitor did not choose", which lets the
// configuration default apply.
const UnsetSafeSearch = -1

// Theme is the colour scheme choice.
type Theme string

// Supported themes.
const (
	ThemeAuto  Theme = "auto"
	ThemeLight Theme = "light"
	ThemeDark  Theme = "dark"
)

// Errors returned when a cookie cannot be trusted.
var (
	ErrEmpty     = errors.New("prefs: cookie is empty")
	ErrMalformed = errors.New("prefs: cookie is malformed")
	ErrSignature = errors.New("prefs: cookie signature does not match")
	ErrVersion   = errors.New("prefs: cookie version is not supported")
	ErrTooLarge  = errors.New("prefs: cookie is too large")
)

// Preferences is what a visitor chose. The zero value is a valid, explicit
// "everything off" set; Default() marks the fields the visitor did not touch.
type Preferences struct {
	Theme Theme `json:"theme,omitempty"`
	// Language is a language code ("de", "en-US") or "" for the default.
	Language string `json:"language,omitempty"`
	// SafeSearch is 0 off, 1 moderate, 2 strict, UnsetSafeSearch for default.
	SafeSearch int `json:"safesearch"`
	// Method is the preferred search form method ("GET" or "POST").
	Method string `json:"method,omitempty"`
	// DefaultCategory is the tab a bare "/" should land on.
	DefaultCategory string `json:"category,omitempty"`
	// ResultsPerPage is reserved for a future page-size control.
	ResultsPerPage int `json:"per_page,omitempty"`
}

// wire is the on-the-wire envelope.
type wire struct {
	V int         `json:"v"`
	P Preferences `json:"p"`
}

// Default returns the "nothing chosen yet" set. Note the difference with the
// zero value: zero means "safe search off", chosen explicitly.
func Default() Preferences {
	return Preferences{SafeSearch: UnsetSafeSearch, Theme: ThemeAuto}
}

var languageRe = regexp.MustCompile(`^[a-z]{2,3}(-[A-Za-z]{2,4})?$`)

// Normalized returns a copy with every field brought into range. It never
// fails: an out-of-range value is replaced by its default instead of making
// the whole cookie useless.
func (p Preferences) Normalized() Preferences {
	switch p.Theme {
	case ThemeLight, ThemeDark, ThemeAuto:
	default:
		p.Theme = ThemeAuto
	}

	if p.SafeSearch < UnsetSafeSearch {
		p.SafeSearch = UnsetSafeSearch
	}
	if p.SafeSearch > 2 {
		p.SafeSearch = 2
	}

	switch strings.ToUpper(strings.TrimSpace(p.Method)) {
	case "POST":
		p.Method = "POST"
	case "GET":
		p.Method = "GET"
	default:
		p.Method = ""
	}

	if p.Language != "" && !languageRe.MatchString(p.Language) {
		p.Language = ""
	}
	if p.DefaultCategory != "" {
		p.DefaultCategory = models.NormalizeCategory(p.DefaultCategory)
	}
	if p.ResultsPerPage < 0 || p.ResultsPerPage > 100 {
		p.ResultsPerPage = 0
	}
	return p
}

// IsZero reports whether nothing was chosen.
func (p Preferences) IsZero() bool {
	n := p.Normalized()
	return n.Theme == ThemeAuto && n.Language == "" && n.SafeSearch == UnsetSafeSearch &&
		n.Method == "" && n.DefaultCategory == "" && n.ResultsPerPage == 0
}

// sign returns the truncated HMAC of payload, base64url encoded.
func sign(payload, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil)[:16])
}

// Encode serialises and signs the preferences.
func (p Preferences) Encode(secret string) (string, error) {
	body, err := json.Marshal(wire{V: Version, P: p.Normalized()})
	if err != nil {
		return "", fmt.Errorf("prefs: encode: %w", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(body)
	return payload + "." + sign(payload, secret), nil
}

// Decode verifies the signature and parses the preferences.
func Decode(value, secret string) (Preferences, error) {
	if strings.TrimSpace(value) == "" {
		return Default(), ErrEmpty
	}
	if len(value) > maxCookieSize {
		return Default(), ErrTooLarge
	}
	parts := strings.Split(value, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return Default(), ErrMalformed
	}
	if !hmac.Equal([]byte(sign(parts[0], secret)), []byte(parts[1])) {
		return Default(), ErrSignature
	}
	body, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return Default(), ErrMalformed
	}
	var w wire
	if err := json.Unmarshal(body, &w); err != nil {
		return Default(), ErrMalformed
	}
	if w.V != Version {
		return Default(), ErrVersion
	}
	return w.P.Normalized(), nil
}

// FromRequest reads the preferences cookie, returning Default() when it is
// absent or cannot be trusted.
func FromRequest(r *http.Request, secret string) Preferences {
	cookie, err := r.Cookie(CookieName)
	if err != nil {
		return Default()
	}
	p, err := Decode(cookie.Value, secret)
	if err != nil {
		return Default()
	}
	return p
}

// Cookie renders the preferences as a Set-Cookie ready value.
func (p Preferences) Cookie(secret string, secure bool) (*http.Cookie, error) {
	value, err := p.Encode(secret)
	if err != nil {
		return nil, err
	}
	return &http.Cookie{
		Name:     CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   MaxAge,
		Expires:  time.Now().Add(MaxAge * time.Second),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}, nil
}

// ClearCookie expires the preferences cookie.
func ClearCookie(secure bool) *http.Cookie {
	return &http.Cookie{
		Name:     CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(0, 0),
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	}
}

// FromValues parses a submitted preferences form. Unlike a cookie, a form
// value the user typed is validated strictly: an invalid choice is reported so
// the page can explain it instead of silently dropping it.
func FromValues(values url.Values) (Preferences, error) {
	p := Default()

	switch theme := Theme(strings.ToLower(strings.TrimSpace(values.Get("theme")))); theme {
	case "":
		// keep the default
	case ThemeAuto, ThemeLight, ThemeDark:
		p.Theme = theme
	default:
		return p, fmt.Errorf("unknown theme %q", theme)
	}

	if raw := strings.TrimSpace(values.Get("safesearch")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 2 {
			return p, fmt.Errorf("safesearch must be 0, 1 or 2")
		}
		p.SafeSearch = n
	}

	if lang := strings.TrimSpace(values.Get("language")); lang != "" && !strings.EqualFold(lang, "all") {
		if !languageRe.MatchString(lang) {
			return p, fmt.Errorf("invalid language %q", lang)
		}
		parts := strings.SplitN(lang, "-", 2)
		if len(parts) == 2 {
			p.Language = parts[0] + "-" + strings.ToUpper(parts[1])
		} else {
			p.Language = lang
		}
	}

	switch strings.ToUpper(strings.TrimSpace(values.Get("method"))) {
	case "":
	case "GET":
		p.Method = "GET"
	case "POST":
		p.Method = "POST"
	default:
		return p, errors.New("method must be GET or POST")
	}

	if cat := strings.TrimSpace(values.Get("category")); cat != "" {
		p.DefaultCategory = models.NormalizeCategory(cat)
	}

	if raw := strings.TrimSpace(values.Get("per_page")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 100 {
			return p, errors.New("per_page must be between 0 and 100")
		}
		p.ResultsPerPage = n
	}

	return p.Normalized(), nil
}
