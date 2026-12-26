package prefs

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

const testSecret = "test-secret-key"

func TestEncodeDecodeRoundTrip(t *testing.T) {
	want := Preferences{
		Theme:           ThemeDark,
		Language:        "de-DE",
		SafeSearch:      2,
		Method:          "POST",
		DefaultCategory: "social media",
		ResultsPerPage:  20,
	}

	value, err := want.Encode(testSecret)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if strings.Count(value, ".") != 1 {
		t.Fatalf("cookie must be payload.signature, got %q", value)
	}

	got, err := Decode(value, testSecret)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got != want {
		t.Fatalf("round trip mismatch:\n got %+v\nwant %+v", got, want)
	}
}

func TestDecodeRejectsForgery(t *testing.T) {
	value, err := Preferences{Theme: ThemeDark}.Encode(testSecret)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	tests := []struct {
		name   string
		value  string
		secret string
		want   error
	}{
		{"empty", "", testSecret, ErrEmpty},
		{"no signature", strings.Split(value, ".")[0], testSecret, ErrMalformed},
		{"wrong secret", value, "other-secret", ErrSignature},
		{"tampered payload", "AAAA." + strings.Split(value, ".")[1], testSecret, ErrSignature},
		{"garbage", "not-a-cookie", testSecret, ErrMalformed},
		{"too large", strings.Repeat("a", maxCookieSize+1), testSecret, ErrTooLarge},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Decode(tc.value, tc.secret)
			if !errors.Is(err, tc.want) {
				t.Fatalf("Decode(%q) error = %v, want %v", tc.value, err, tc.want)
			}
		})
	}
}

func TestDecodeRejectsUnknownVersion(t *testing.T) {
	// A payload signed with the right secret but an unsupported version must
	// be refused instead of read as v1.
	payload := base64URL(`{"v":99,"p":{"theme":"dark"}}`)
	value := payload + "." + sign(payload, testSecret)
	if _, err := Decode(value, testSecret); !errors.Is(err, ErrVersion) {
		t.Fatalf("error = %v, want ErrVersion", err)
	}
}

func TestNormalizedClampsAndRepairs(t *testing.T) {
	tests := []struct {
		name string
		in   Preferences
		want Preferences
	}{
		{"unknown theme", Preferences{Theme: "neon"}, Preferences{Theme: ThemeAuto, SafeSearch: 0}},
		{"safesearch high", Preferences{SafeSearch: 9}, Preferences{SafeSearch: 2, Theme: ThemeAuto}},
		{"safesearch low", Preferences{SafeSearch: -7}, Preferences{SafeSearch: UnsetSafeSearch, Theme: ThemeAuto}},
		{"lowercase method", Preferences{Method: "post"}, Preferences{Method: "POST", Theme: ThemeAuto}},
		{"bogus method", Preferences{Method: "PUT"}, Preferences{Method: "", Theme: ThemeAuto}},
		{"bad language", Preferences{Language: "not a language!"}, Preferences{Language: "", Theme: ThemeAuto}},
		{"category slug", Preferences{DefaultCategory: "Social_Media"}, Preferences{DefaultCategory: "social media", Theme: ThemeAuto}},
		{"page size", Preferences{ResultsPerPage: 5000}, Preferences{ResultsPerPage: 0, Theme: ThemeAuto}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.in.Normalized(); got != tc.want {
				t.Fatalf("Normalized() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestDefaultIsUnset(t *testing.T) {
	def := Default()
	if def.SafeSearch != UnsetSafeSearch {
		t.Fatalf("Default().SafeSearch = %d, want %d", def.SafeSearch, UnsetSafeSearch)
	}
	if !def.IsZero() {
		t.Fatalf("Default() must report IsZero, got %+v", def)
	}
	// The zero value is a valid explicit choice ("safe search off"), which is
	// different from Default() ("not chosen"). Only the latter means unset.
	if (Preferences{SafeSearch: 0, Theme: ThemeAuto}).IsZero() {
		t.Fatal("explicit safesearch=off must not read as unset")
	}
}

func TestCookieAttributes(t *testing.T) {
	cookie, err := Preferences{Theme: ThemeDark}.Cookie(testSecret, true)
	if err != nil {
		t.Fatalf("cookie: %v", err)
	}
	if cookie.Name != CookieName || cookie.Path != "/" {
		t.Fatalf("unexpected cookie identity: %+v", cookie)
	}
	if !cookie.HttpOnly || !cookie.Secure {
		t.Fatalf("cookie must be HttpOnly and Secure: %+v", cookie)
	}
	if cookie.SameSite != http.SameSiteLaxMode {
		t.Fatalf("SameSite = %v, want Lax", cookie.SameSite)
	}
	if cookie.MaxAge != MaxAge {
		t.Fatalf("MaxAge = %d, want %d", cookie.MaxAge, MaxAge)
	}
	if cookie.Expires.Before(time.Now().Add(300 * 24 * time.Hour)) {
		t.Fatalf("Expires too soon: %v", cookie.Expires)
	}

	cleared := ClearCookie(false)
	if cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("clear cookie must expire the value: %+v", cleared)
	}
}

func TestFromRequest(t *testing.T) {
	value, err := Preferences{Theme: ThemeLight, SafeSearch: 1}.Encode(testSecret)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}

	r := httptest.NewRequest(http.MethodGet, "/search?q=test", nil)
	r.AddCookie(&http.Cookie{Name: CookieName, Value: value})

	got := FromRequest(r, testSecret)
	if got.Theme != ThemeLight || got.SafeSearch != 1 {
		t.Fatalf("FromRequest = %+v", got)
	}

	// A missing cookie yields the default, never an error.
	if p := FromRequest(httptest.NewRequest(http.MethodGet, "/", nil), testSecret); !p.IsZero() {
		t.Fatalf("missing cookie must yield Default(), got %+v", p)
	}

	// A cookie signed with another secret is ignored, not trusted.
	r2 := httptest.NewRequest(http.MethodGet, "/", nil)
	r2.AddCookie(&http.Cookie{Name: CookieName, Value: value})
	if p := FromRequest(r2, "rotated-secret"); !p.IsZero() {
		t.Fatalf("forged cookie must be ignored, got %+v", p)
	}
}

func TestFromValues(t *testing.T) {
	tests := []struct {
		name    string
		form    url.Values
		want    Preferences
		wantErr bool
	}{
		{
			name: "full form",
			form: url.Values{
				"theme": {"dark"}, "safesearch": {"2"},
				"language": {"de-DE"}, "method": {"post"}, "category": {"images"},
			},
			want: Preferences{Theme: ThemeDark, SafeSearch: 2, Language: "de-DE", Method: "POST", DefaultCategory: "images"},
		},
		{
			name: "language normalisation",
			form: url.Values{"language": {"zh-cn"}},
			want: Preferences{Theme: ThemeAuto, SafeSearch: UnsetSafeSearch, Language: "zh-CN"},
		},
		{
			name: "reset everything",
			form: url.Values{},
			want: Default(),
		},
		{
			name: "all language means default",
			form: url.Values{"language": {"all"}},
			want: Default(),
		},
		{name: "bad theme", form: url.Values{"theme": {"neon"}}, wantErr: true},
		{name: "bad safesearch", form: url.Values{"safesearch": {"7"}}, wantErr: true},
		{name: "bad method", form: url.Values{"method": {"PATCH"}}, wantErr: true},
		{name: "bad page size", form: url.Values{"per_page": {"1000"}}, wantErr: true},
		{name: "bad language", form: url.Values{"language": {"??"}}, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FromValues(tc.form)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected an error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("FromValues() = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestEncodeIsStable(t *testing.T) {
	p := Preferences{Theme: ThemeDark, SafeSearch: 1, Language: "en"}
	first, err := p.Encode(testSecret)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	second, err := p.Encode(testSecret)
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	if first != second {
		t.Fatalf("encoding must be deterministic: %q != %q", first, second)
	}
}

// base64URL is a tiny helper for the version test.
func base64URL(s string) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"
	var b strings.Builder
	data := []byte(s)
	for i := 0; i < len(data); i += 3 {
		var chunk [3]byte
		n := copy(chunk[:], data[i:])
		v := uint32(chunk[0])<<16 | uint32(chunk[1])<<8 | uint32(chunk[2])
		enc := []byte{
			alphabet[v>>18&0x3f],
			alphabet[v>>12&0x3f],
			alphabet[v>>6&0x3f],
			alphabet[v&0x3f],
		}
		b.Write(enc[:4-(3-n)%3])
	}
	return b.String()
}
