package impl

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// startpage is the Startpage WEB engine.
//
// The result page is a React SSR document: the hits are not in the markup but
// in the JSON payload the server hands to the hydrator,
//
//	React.createElement(UIStartpage.AppSerpWeb, {"render": {..., "presenter":
//	  {"regions": {"mainline": [{"display_type": "web-google", "results": [...]}]}}}})
//
// so the parser slurps that object literal and walks it. Every hit carries
// title (with <b> highlights), clickUrl (the target) and description.
//
// Startpage guards the site with an Anubis SHA-256 proof-of-work wall
// (".within.website/x/cmd/anubis", difficulty 4) that sets an spchal-auth
// cookie; a plain POST without that cookie is answered with the challenge page
// instead of results. An engine gets exactly one request and must not do I/O of
// its own, so the wall is reported as a CAPTCHA rather than hidden.
type startpage struct{ *engine.Base }

func init() {
	engine.Register("startpage", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &startpage{Base: engine.NewBase(cfg, engine.Info{
			Name:       "startpage",
			Key:        "startpage",
			Shortcut:   "sp",
			Categories: engine.JoinCategories("general"),
			Paging:     false,
			TimeRange:  false,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

// startpageSafe maps the generic level to Startpage's qadf values.
var startpageSafe = map[int]string{0: "none", 1: "moderate", 2: "heavy"}

func (s *startpage) baseURL() string {
	return strings.TrimSuffix(s.Config().ExtraStr("base_url", "https://www.startpage.com"), "/")
}

// startpagePreferences renders the "preferences" cookie Startpage expects on a
// POST. It is a "N1N" joined list of nameEEEvalue pairs; the same set the
// search form writes, so the request looks like a browser's and not like a
// bare form post.
func startpagePreferences(filter string) string {
	pairs := [][2]string{
		{"date_time", "world"},
		{"disable_family_filter", filter},
		{"disable_open_in_new_window", "0"},
		{"enable_post_method", "1"},
		{"enable_proxy_safety_suggest", "1"},
		{"enable_stay_control", "1"},
		{"instant_answers", "1"},
		{"lang_homepage", "s/device/en/"},
		{"language", "english"},
		{"language_ui", "english"},
		{"num_of_results", "10"},
		{"search_results_region", "all"},
		{"suggestions", "1"},
		{"wt_unit", "celsius"},
	}
	parts := make([]string, 0, len(pairs))
	for _, p := range pairs {
		parts = append(parts, p[0]+"EEE"+p[1])
	}
	return strings.Join(parts, "N1N")
}

func (s *startpage) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	base := s.baseURL()
	filter := engine.SafeSearchParam(q.SafeSearch, startpageSafe)

	form := url.Values{}
	form.Set("query", q.Query)
	form.Set("cat", "web")
	form.Set("t", "device")
	form.Set("abd", "1")
	form.Set("abe", "1")
	form.Set("qsr", "all")
	form.Set("qadf", filter)
	// Startpage wants the language *name* here. Our query carries codes only
	// and the engine does not advertise Language, so english is the hard
	// default (the same value SearXNG sends for an english locale).
	form.Set("language", "english")
	form.Set("lui", "english")
	form.Set("segment", "startpage.udog")

	req := netx.NewRequest(http.MethodPost, base+"/sp/search")
	req.Form = form
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	req.SetHeader("Origin", base)
	req.SetHeader("Referer", base+"/")
	req.AddCookie("preferences", startpagePreferences(filter))
	return req, nil
}

// startpagePayload is the slice of the hydration payload the engine reads.
type startpagePayload struct {
	Render struct {
		Presenter struct {
			Regions struct {
				Mainline []struct {
					DisplayType string `json:"display_type"`
					Results     []struct {
						Title        string `json:"title"`
						ClickURL     string `json:"clickUrl"`
						Description  string `json:"description"`
						Date         int64  `json:"date"`
						ThumbnailURL string `json:"thumbnailUrl"`
					} `json:"results"`
				} `json:"mainline"`
			} `json:"regions"`
		} `json:"presenter"`
	} `json:"render"`
}

const startpageMarker = "React.createElement(UIStartpage.AppSerp"

var (
	// Highlight tags (<b>) must vanish without leaving a gap: Startpage writes
	// "A Tour of <b>Go</b>, <b>Concurrency</b>". Only line breaking tags turn
	// into a space.
	startpageBreakRe = regexp.MustCompile(`(?i)<(?:br|/p|/div|/li)\s*/?>`)
	startpageTagRe   = regexp.MustCompile(`<[^>]*>`)
)

// startpageText flattens a JSON string that carries markup and entities
// ("A Tour of <b>Go</b>" / "Go&#39;s") into plain text.
func startpageText(s string) string {
	if s == "" {
		return ""
	}
	s = startpageBreakRe.ReplaceAllString(s, " ")
	s = startpageTagRe.ReplaceAllString(s, "")
	return engine.CleanSpace(engine.Unescape(s))
}

// startpageReactJSON returns the balanced object literal that follows the
// hydration marker. Counting braces is enough because the payload is JSON with
// regular string escaping; a naive search for the closing "}})" stops at the
// first nested region instead.
func startpageReactJSON(body []byte) ([]byte, error) {
	idx := bytes.Index(body, []byte(startpageMarker))
	if idx < 0 {
		return nil, fmt.Errorf("startpage: no AppSerp payload in response")
	}
	start := bytes.IndexByte(body[idx:], '{')
	if start < 0 {
		return nil, fmt.Errorf("startpage: malformed AppSerp payload")
	}
	start += idx

	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(body); i++ {
		c := body[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return body[start : i+1], nil
			}
		}
	}
	return nil, fmt.Errorf("startpage: unterminated AppSerp payload")
}

// startpagePublishedDate pulls the leading "13 Jun 2023 ... " / "5 days ago ..."
// stamp Startpage prefixes to some snippets, mirroring SearXNG's parsing.
func startpagePublishedDate(content string) (string, *time.Time) {
	sep := strings.Index(content, "... ")
	if sep < 0 || sep > 24 {
		return content, nil
	}
	stamp := strings.TrimSpace(content[:sep])
	rest := strings.TrimSpace(content[sep+4:])
	if d := engine.ParseDate(stamp); d != nil {
		return rest, d
	}
	var days int
	if n, err := fmt.Sscanf(stamp, "%d days ago", &days); n == 1 && err == nil {
		d := time.Now().AddDate(0, 0, -days).UTC()
		return rest, &d
	}
	return content, nil
}

func (s *startpage) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := resp.Text()
	if strings.Contains(body, `id="anubis_challenge"`) || strings.Contains(resp.URL, "/sp/captcha") {
		return nil, fmt.Errorf("startpage: CAPTCHA (Anubis proof-of-work challenge)")
	}

	raw, err := startpageReactJSON(resp.Body)
	if err != nil {
		return nil, err
	}
	var payload startpagePayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("startpage: parse error: %w", err)
	}

	base := s.baseURL()
	out := &engine.Results{}
	for _, region := range payload.Render.Presenter.Regions.Mainline {
		// Ads come as "ads-google-top"/"ads-affilizz-bottom", web hits as
		// "web-google".
		if !strings.HasPrefix(region.DisplayType, "web") {
			continue
		}
		for _, item := range region.Results {
			href := strings.TrimSpace(engine.Unescape(item.ClickURL))
			title := startpageText(item.Title)
			if href == "" || title == "" {
				continue
			}
			href = engine.AbsURL(base, engine.UnwrapSearchURL(href))
			if !strings.HasPrefix(href, "http") {
				continue
			}

			content, published := startpagePublishedDate(startpageText(item.Description))
			res := models.Result{
				URL:           href,
				Title:         title,
				Content:       content,
				PublishedDate: published,
			}
			if item.ThumbnailURL != "" {
				thumb := engine.AbsURL(base, item.ThumbnailURL)
				res.ThumbnailSrc = thumb
				res.ImgSrc = thumb
			}
			out.Add(s.Info().Name, res)
		}
	}

	return out, nil
}
