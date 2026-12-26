package impl

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// vimeo searches Vimeo through the public search API its own web front end
// calls.
//
// Why not the search page: https://vimeo.com/search no longer server-renders
// results. Captured live, the answer is a Next.js shell whose __NEXT_DATA__
// blob carries no clips at all (the grid is fetched by the browser after
// hydration), and a request that is not disguised as a desktop browser gets a
// 403 CAPTCHA page instead. There is nothing in that HTML to parse, so the
// engine uses the API.
//
// The API rejects anonymous callers without an application token, but Vimeo
// mints a short-lived, account-less JWT for logged-out visitors at
// https://vimeo.com/_next/jwt (scope "public", user null). That mints a token
// without a key or an account, so the engine obtains one, caches it until the
// exp claim nears, and sends it as "Authorization: jwt <token>".
//
// The token step costs one request, so the first query after start-up is spent
// warming it and returns no results; every later query uses the cached token.
// A settings entry can pin a token with the extra key "jwt" and skip the
// warm-up entirely.
type vimeo struct {
	*engine.Base

	mu     sync.Mutex
	token  string
	expiry time.Time
}

const (
	// vimeoEndpoint is the clip search API.
	vimeoEndpoint = "https://api.vimeo.com/search"
	// vimeoTokenURL mints the anonymous JWT the API accepts.
	vimeoTokenURL = "https://vimeo.com/_next/jwt"
	// vimeoPageSize is the number of hits requested per page.
	vimeoPageSize = 20
	// vimeoAccept asks for the API's default JSON representation.
	vimeoAccept = "application/vnd.vimeo.*+json;version=3.3"
	// vimeoTokenMargin refreshes the cached token this long before it expires.
	vimeoTokenMargin = time.Minute
	// vimeoThumbnailWidth is the card thumbnail size to aim for.
	vimeoThumbnailWidth = 295
	// vimeoPosterWidth is the poster size to aim for.
	vimeoPosterWidth = 1280
)

func init() {
	engine.Register("vimeo", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newVimeoEngine(cfg), nil
	})
}

// newVimeoEngine builds the engine with its default metadata; the test calls
// it directly so it asserts against the same Info the registry sees.
func newVimeoEngine(cfg config.EngineConfig) *vimeo {
	return &vimeo{Base: engine.NewBase(cfg, engine.Info{
		Name:       "vimeo",
		Key:        "vimeo",
		Shortcut:   "vm",
		Categories: engine.JoinCategories(models.CategoryVideos),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// vimeoAPI is the subset of the search response the engine reads.
type vimeoAPI struct {
	Total int `json:"total"`
	Page  int `json:"page"`
	Data  []struct {
		Type string    `json:"type"`
		Clip vimeoClip `json:"clip"`
	} `json:"data"`
	// The API reports failures as a 4xx body, but a stale token can also come
	// back as 200 with an error member, so it is read rather than ignored.
	ErrorMessage     string `json:"error"`
	DeveloperMessage string `json:"developer_message"`
}

// vimeoClip is one video record.
type vimeoClip struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Link        string `json:"link"`
	Duration    int    `json:"duration"`
	ReleaseTime string `json:"release_time"`
	CreatedTime string `json:"created_time"`
	User        struct {
		Name string `json:"name"`
		Link string `json:"link"`
	} `json:"user"`
	Pictures struct {
		Sizes []struct {
			Width  int    `json:"width"`
			Height int    `json:"height"`
			Link   string `json:"link"`
		} `json:"sizes"`
	} `json:"pictures"`
}

// vimeoToken is the answer of the token endpoint.
type vimeoToken struct {
	Token string `json:"token"`
}

func (v *vimeo) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	token := v.credentials()
	if token == "" {
		// No token yet: the next response stores one and the following query
		// searches. See the type comment.
		req := netx.NewRequest(http.MethodGet, vimeoTokenURL)
		req.SetHeader("Accept", "application/json")
		req.SetHeader("X-Requested-With", "XMLHttpRequest")
		req.SetHeader("Referer", "https://vimeo.com/")
		return req, nil
	}

	page := 1
	if v.Info().Paging && q.PageNo > 1 {
		page = q.PageNo
	}

	args := url.Values{}
	args.Set("filter_type", "clip")
	args.Set("query", q.Query)
	args.Set("page", fmt.Sprint(page))
	args.Set("per_page", fmt.Sprint(vimeoPageSize))

	req := netx.NewRequest(http.MethodGet, vimeoEndpoint+"?"+args.Encode())
	req.SetHeader("Authorization", "jwt "+token)
	req.SetHeader("Accept", vimeoAccept)
	req.SetHeader("Content-Type", "application/json")
	return req, nil
}

func (v *vimeo) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	if v.isTokenAnswer(resp.URL) {
		if err := v.storeToken(resp.Body); err != nil {
			return nil, err
		}
		// The token request carried no query, so this run contributes nothing.
		return &engine.Results{}, nil
	}

	var api vimeoAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("vimeo: parse error: %w", err)
	}
	if api.ErrorMessage != "" {
		return nil, fmt.Errorf("vimeo: %s %s", api.ErrorMessage, api.DeveloperMessage)
	}
	out := &engine.Results{}

	for _, item := range api.Data {
		clip := item.Clip
		title := engine.CleanSpace(clip.Name)
		link := vimeoURL(clip.Link)
		if link == "" {
			// Older records answer without link; the uri is "/videos/<id>".
			link = vimeoURL("https://vimeo.com" + clip.URI)
		}
		if title == "" || link == "" {
			continue
		}

		thumbnail := vimeoPicture(clip, vimeoThumbnailWidth)
		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       vimeoContent(clip.User.Name, clip.Duration, clip.Description),
			ThumbnailSrc:  thumbnail,
			ImgSrc:        engine.FirstNonEmpty(vimeoPicture(clip, vimeoPosterWidth), thumbnail),
			PublishedDate: vimeoDate(clip.ReleaseTime, clip.CreatedTime),
			Metadata:      vimeoMetadata(clip.User.Name, clip.Duration),
		}
		out.Add(v.Info().Name, res)
	}

	return out, nil
}

// credentials returns the token to send: the configured one when a settings
// entry pins it, otherwise the cached anonymous token while it is valid.
func (v *vimeo) credentials() string {
	if tok := v.configuredToken(); tok != "" {
		return tok
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.token == "" {
		return ""
	}
	if !v.expiry.IsZero() && time.Now().After(v.expiry) {
		return ""
	}
	return v.token
}

// configuredToken reads the optional "jwt" settings key.
func (v *vimeo) configuredToken() string {
	raw, ok := v.Config().Extra["jwt"]
	if !ok {
		return ""
	}
	switch value := raw.(type) {
	case string:
		return strings.TrimSpace(value)
	}
	return ""
}

// isTokenAnswer reports whether this response came from the token endpoint.
func (v *vimeo) isTokenAnswer(rawURL string) bool {
	return strings.HasPrefix(strings.TrimSpace(rawURL), vimeoTokenURL)
}

// storeToken parses the token answer and caches the token until shortly before
// the exp claim runs out.
func (v *vimeo) storeToken(body []byte) error {
	var answer vimeoToken
	if err := json.Unmarshal(body, &answer); err != nil {
		return fmt.Errorf("vimeo: token parse error: %w", err)
	}
	token := strings.TrimSpace(answer.Token)
	if token == "" {
		return fmt.Errorf("vimeo: no anonymous token in answer")
	}
	v.mu.Lock()
	v.token = token
	v.expiry = vimeoTokenExpiry(token)
	v.mu.Unlock()
	return nil
}

// vimeoTokenExpiry reads the exp claim of the anonymous JWT. Vimeo's tokens
// last well beyond a single query; a token whose claims cannot be read is
// treated as non-expiring and simply replaced when the API rejects it.
func vimeoTokenExpiry(token string) time.Time {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}
	}
	payload, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return time.Time{}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}
	}
	return time.Unix(claims.Exp, 0).Add(-vimeoTokenMargin)
}

// vimeoURL normalises an absolute URL and drops anything unusable.
func vimeoURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	return engine.UnwrapSearchURL(raw)
}

// vimeoPicture picks the picture size at or just above want pixels, falling
// back to the largest size offered.
func vimeoPicture(clip vimeoClip, want int) string {
	chosen, chosenWidth := "", -1
	fallback, fallbackWidth := "", -1
	for _, size := range clip.Pictures.Sizes {
		link := strings.TrimSpace(size.Link)
		if !strings.HasPrefix(link, "http") {
			continue
		}
		if size.Width >= want && (chosenWidth < 0 || size.Width < chosenWidth) {
			chosen, chosenWidth = link, size.Width
		}
		if size.Width > fallbackWidth {
			fallback, fallbackWidth = link, size.Width
		}
	}
	if chosen != "" {
		return chosen
	}
	return fallback
}

// vimeoDate prefers the release time and falls back to the upload time.
func vimeoDate(release, created string) *time.Time {
	if date := engine.ParseDate(release); date != nil {
		return date
	}
	return engine.ParseDate(created)
}

// vimeoContent renders "uploader · 4:28 · description".
func vimeoContent(uploader string, duration int, description string) string {
	parts := make([]string, 0, 3)
	if v := engine.CleanSpace(uploader); v != "" {
		parts = append(parts, v)
	}
	if v := vimeoLength(duration); v != "" {
		parts = append(parts, v)
	}
	if v := vimeoSnippet(engine.CleanSpace(description)); v != "" {
		parts = append(parts, v)
	}
	return strings.Join(parts, " · ")
}

// vimeoSnippet bounds a description so a hashtag-stuffed blurb cannot fill the
// result list. The text is already whitespace-normalised here, so a space is
// the only break character; a cut is moved back to one when one is close.
func vimeoSnippet(text string) string {
	const limit = 300
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := runes[:limit]
	for i := len(cut) - 1; i > limit-40 && i > 0; i-- {
		if cut[i] == ' ' {
			cut = cut[:i]
			break
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}

// vimeoMetadata keeps the structured fields the UI can show later.
func vimeoMetadata(uploader string, duration int) map[string]string {
	meta := map[string]string{}
	if v := engine.CleanSpace(uploader); v != "" {
		meta["channel"] = v
	}
	if v := vimeoLength(duration); v != "" {
		meta["length"] = v
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// vimeoLength renders a duration as "m:ss" or "h:mm:ss".
func vimeoLength(seconds int) string {
	if seconds <= 0 {
		return ""
	}
	if seconds >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", seconds/3600, (seconds%3600)/60, seconds%60)
	}
	return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
}
