package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// mojeek is the Mojeek WEB engine. Results are server rendered HTML:
//
//	<ul class="results-standard">
//	  <li>
//	    <a class="ob" href="https://target/"></a>   (overlay anchor, carries the URL)
//	    <h2><a href="https://target/">Title</a></h2>
//	    <p class="s">Snippet</p>
//	  </li>
//	</ul>
//
// The selectors below are the ones SearXNG's mojeek.py uses against the same
// markup (results_xpath/url_xpath/title_xpath/content_xpath) and the class
// names are still the ones in Mojeek's live stylesheet (".results .ob h2",
// ".results .i, .results .s", ".results-standard>article").
//
// Since late 2025 Mojeek puts an ALTCHA proof-of-work wall in front of
// /search for clients it does not trust: GET /captcha/challenge returns a
// PBKDF2 challenge whose keyPrefix is a full 16 byte key, and /captcha/verify
// rejects every solution that does not reproduce that key (verified: a valid
// signature with a non matching key answers invalid_solution=true). No
// non-browser client can solve that, so the parser reports the wall as a
// CAPTCHA instead of pretending the engine returned no results.
type mojeek struct{ *engine.Base }

func init() {
	engine.Register("mojeek", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &mojeek{Base: engine.NewBase(cfg, engine.Info{
			Name:       "mojeek",
			Key:        "mojeek",
			Shortcut:   "mj",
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

// mojeekLanguage is the value domain of Mojeek's "lb" cookie: the two letter
// language codes from the live /preferences form.
func mojeekLanguage(language string) string {
	lang := googleLang(language)
	if lang == "" || lang == "auto" || lang == "all" {
		return "en"
	}
	return lang
}

func (m *mojeek) baseURL() string {
	return strings.TrimSuffix(m.Config().ExtraStr("base_url", "https://www.mojeek.com"), "/")
}

// sinceDate renders Mojeek's "since" parameter (YYYYMMDD) from the generic
// time range, the same way SearXNG derives it with dateutil.relativedelta.
func sinceDate(timeRange string, now time.Time) string {
	switch timeRange {
	case models.TimeRangeDay:
		return now.AddDate(0, 0, -1).Format("20060102")
	case models.TimeRangeWeek:
		return now.AddDate(0, 0, -7).Format("20060102")
	case models.TimeRangeMonth:
		return now.AddDate(0, -1, 0).Format("20060102")
	case models.TimeRangeYear:
		return now.AddDate(-1, 0, 0).Format("20060102")
	}
	return ""
}

func (m *mojeek) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// Mojeek only knows safe=0 (off) and safe=1 (moderate/strict).
	safeLevel := q.SafeSearch
	if safeLevel < 0 {
		safeLevel = 0
	}
	args.Set("safe", strconv.Itoa(min(safeLevel, 1)))
	// s=0 on the first page is what triggers Mojeek's rate limit, so the
	// parameter is only sent from page 2 on.
	if m.Info().Paging && page > 1 {
		args.Set("s", strconv.Itoa(10*(page-1)))
	}
	if tr := sinceDate(q.TimeRange, time.Now()); tr != "" {
		args.Set("since", tr)
	}

	req := netx.NewRequest(http.MethodGet, m.baseURL()+"/search?"+args.Encode())
	req.SetHeader("Accept-Language", "en-US,en;q=0.9")
	if m.Info().Language {
		req.AddCookie("lb", mojeekLanguage(q.Language))
	}
	if region := googleRegion(q.Locale); region != "" {
		req.AddCookie("arc", strings.ToLower(region))
	}
	return req, nil
}

func (m *mojeek) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := resp.Text()
	// The ALTCHA wall is a 200 response, so netx cannot classify it.
	if strings.Contains(body, `class="captcha-wrap"`) ||
		strings.Contains(body, "/js/page_specific/challenge.js") ||
		strings.Contains(body, "/captcha/challenge") {
		return nil, fmt.Errorf("mojeek: CAPTCHA (ALTCHA proof-of-work wall)")
	}

	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("mojeek: parse error, empty document")
	}
	base := m.baseURL()
	out := &engine.Results{}

	for _, item := range engine.Find(doc, `//ul[@class="results-standard"]/li`) {
		// SearXNG reads the URL from the overlay anchor (li/a[@class="ob"]) and
		// the title from the h2 next to it; a layout without the overlay anchor
		// still has h2/a, so both are consulted.
		overlay := engine.FindOne(item, `./a[@class="ob"]`)
		link := engine.FindOne(item, `.//h2/a`)
		if overlay == nil && link == nil {
			continue
		}

		title := engine.Text(link)
		if title == "" {
			title = engine.Attr(overlay, "title")
		}

		href := engine.Attr(overlay, "href")
		if href == "" {
			href = engine.Attr(link, "href")
		}
		href = engine.AbsURL(base, href)
		if href == "" || title == "" || !strings.HasPrefix(href, "http") {
			continue
		}

		content := engine.FindText(item, `.//p[@class="s"]`)
		if content == "" {
			content = engine.FindText(item, `.//p[@class="i"]`)
		}
		if content == "" {
			content = engine.FindText(item, `.//p`)
		}

		out.Add(m.Info().Name, models.Result{
			URL:     href,
			Title:   title,
			Content: content,
		})
	}

	for _, s := range engine.Find(doc, `//div[@class="top-info"]/p[@class="top-info spell"]/em/a`) {
		if text := engine.Text(s); text != "" {
			out.Suggestions = append(out.Suggestions, text)
		}
	}

	return out, nil
}
