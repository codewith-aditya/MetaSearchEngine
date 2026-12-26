package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// google is the Google WEB engine. Google serves an obfuscated document whose
// class names change often, so the parser tries the current card layout first
// and falls back to the classic `a > h3` structure.
type google struct{ *engine.Base }

func init() {
	engine.Register("google", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &google{Base: engine.NewBase(cfg, engine.Info{
			Name:       "google",
			Key:        "google",
			Shortcut:   "go",
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Language:   true,
			SafeSearch: true,
			Weight:     1.0,
		})}, nil
	})
}

var (
	googleTimeRange = map[string]string{"day": "d", "week": "w", "month": "m", "year": "y"}
	googleSafe      = map[int]string{0: "off", 1: "medium", 2: "high"}
)

// googleLang turns a locale into the hl parameter value.
func googleLang(language string) string {
	if language == "" || language == "auto" || language == "all" {
		return "en"
	}
	return strings.SplitN(language, "-", 2)[0]
}

// googleRegion returns the two letter country for the cr/gl parameters.
func googleRegion(locale string) string {
	parts := strings.SplitN(locale, "-", 2)
	if len(parts) == 2 && len(parts[1]) == 2 {
		return strings.ToUpper(parts[1])
	}
	return ""
}

func (g *google) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	locale := queryLocale(q)
	// lr is Google's language restrict ("lang_de"); hl is the bare code.
	lr := traitLanguage("google", locale)
	if lr == "" {
		lr = "lang_en"
	}
	lang := strings.TrimPrefix(lr, "lang_")

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("sca_esv", "1")
	args.Set("hl", lang)
	args.Set("ie", "utf8")
	args.Set("oe", "utf8")
	args.Set("num", "20")
	if q.Language != "" && q.Language != "auto" && q.Language != "all" {
		args.Set("lr", lr)
	}
	if region := traitRegion("google", locale); region != "" {
		args.Set("cr", "country"+region)
		args.Set("gl", region)
	}
	if page > 1 {
		args.Set("start", fmt.Sprint((page-1)*10))
	}
	if tr := engine.TimeRangeParam(q.TimeRange, googleTimeRange); tr != "" {
		args.Set("tbs", "qdr:"+tr)
	}
	if q.SafeSearch > 0 {
		args.Set("safe", engine.SafeSearchParam(q.SafeSearch, googleSafe))
	}
	// adtest returns direct https links instead of javascript redirects.
	args.Set("adtest", "on")
	args.Set("adtest-useragent", "SAMSUNG-GT-S5230")

	req := netx.NewRequest(http.MethodGet, "https://www.google.com/search?"+args.Encode())
	req.SetHeader("Accept", "*/*")
	req.SetHeader("Accept-Language", lang+",en;q=0.8")
	req.AddCookie("CONSENT", "YES+")
	return req, nil
}

func (g *google) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := resp.Text()
	if strings.Contains(body, "sorry.google.com") || strings.Contains(body, "/sorry/") ||
		strings.Contains(body, "detected unusual traffic") {
		return nil, fmt.Errorf("google: CAPTCHA")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("google: too many requests")
	}

	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("google: parse error, empty document")
	}

	out := &engine.Results{}

	// Current card layout. Google now serves these cards with href="#" and the
	// real destination only as a visible breadcrumb ("host › path › leaf"), so
	// the URL is rebuilt from that breadcrumb. Results we cannot resolve are
	// dropped rather than emitted as a dead "#" link.
	for _, card := range engine.Find(doc, `//div[contains(@class, "zMzFAb") and .//a[contains(@class, "fuLhoc")]]`) {
		href := engine.FindAttr(card, `.//a[contains(@class, "fuLhoc")]/@href`)
		title := engine.FindText(card, `.//span[contains(@class, "CVA68e")]`)
		if title == "" {
			continue
		}
		breadcrumb := engine.FindText(card, `.//a[contains(@class, "fuLhoc")]/span[contains(@class, "dXDvrc")]`)
		url := googleCardURL(href, breadcrumb)
		if url == "" {
			continue
		}
		snippet := engine.FindText(card, `.//span[contains(@class, "FrIlee")]/span[contains(@class, "fYyStc") and not(contains(@class, "YVIcad"))]`)
		out.Add(g.Info().Name, models.Result{
			URL:     url,
			Title:   strings.TrimRight(title, " #·|—"),
			Content: snippet,
		})
	}

	// Classic layout: an anchor wrapping the heading.
	if len(out.Results) == 0 {
		for _, anchor := range engine.Find(doc, `//a[.//h3]`) {
			href := engine.Attr(anchor, "href")
			title := engine.FindText(anchor, `.//h3`)
			if href == "" || title == "" || strings.HasPrefix(href, "/search?") {
				continue
			}
			content := ""
			container := anchor.Parent
			if container != nil && container.Parent != nil {
				container = container.Parent
				content = strings.TrimSpace(strings.TrimPrefix(engine.Text(container), title))
			}
			out.Add(g.Info().Name, models.Result{
				URL:     engine.UnwrapGoogleURL(href),
				Title:   title,
				Content: engine.CleanSpace(content),
			})
		}
	}

	for _, s := range engine.Find(doc, `//table[contains(@class, "HExoMb")]//a[contains(@class, "ZWRArf")]`) {
		out.Suggestions = append(out.Suggestions, engine.Text(s))
	}

	return out, nil
}

// googleCardURL resolves a result card's target. Google either gives a plain
// href (older layouts, or /url?q= redirects) or "#" plus a breadcrumb such as
// "www.example.org › docs › intro".
func googleCardURL(href, breadcrumb string) string {
	href = strings.TrimSpace(href)
	if href != "" && href != "#" {
		resolved := engine.UnwrapGoogleURL(engine.AbsURL("https://www.google.com", href))
		if strings.HasPrefix(resolved, "http") && !strings.Contains(resolved, "/search?") {
			return resolved
		}
	}
	return googleBreadcrumbURL(breadcrumb)
}

// googleBreadcrumbURL turns "host › seg › seg" into https://host/seg/seg.
func googleBreadcrumbURL(breadcrumb string) string {
	breadcrumb = strings.TrimSpace(engine.Unescape(breadcrumb))
	if breadcrumb == "" {
		return ""
	}
	parts := strings.FieldsFunc(breadcrumb, func(r rune) bool {
		return r == '›' || r == '»'
	})
	if len(parts) == 0 {
		return ""
	}
	host := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(parts[0], "https://"), "http://"))
	if !strings.Contains(host, ".") || strings.ContainsAny(host, " /") || strings.Contains(host, "…") {
		return ""
	}
	segs := make([]string, 0, len(parts)-1)
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		part = strings.Trim(part, "/")
		if part == "" || strings.Contains(part, "…") {
			break
		}
		// Human readable segments use spaces where the path uses hyphens.
		segs = append(segs, strings.ReplaceAll(part, " ", "-"))
	}
	u := "https://" + host
	if len(segs) > 0 {
		u += "/" + strings.Join(segs, "/")
	}
	return u
}
