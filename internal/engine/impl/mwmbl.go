package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// mwmbl searches Mwmbl, a small non-profit index that publishes an open search
// API and needs no key. The answer is a JSON array; every hit carries its title
// and its extract pre-split into highlighted and plain fragments:
//
//	[{"url": "https://target/",
//	  "title":   [{"value": "Go ", "is_bold": false}, {"value": "Concurrency", "is_bold": true}],
//	  "extract": [{"value": "…", "is_bold": false}, …],
//	  "source":  "mwmbl"}]
//
// The fragments are byte-adjacent (the spaces live inside the values), so they
// are concatenated, not joined — a " " separator doubles every space.
//
// What the endpoint actually accepts was measured with curl on 2026-12-27,
// because the documented shape does not work:
//
//   - https://api.mwmbl.org/search?q=… answers 301 to /search/?q=…, and
//     /search/?s=0&q=… answers 200 with 128 hits about "0" — the same 128 hits,
//     byte for byte, for "golang concurrency", "bitcoin", "rust ownership" and
//     "golang". The deployed API ignores "q" and takes the search terms from
//     "s": /search/?s=bitcoin returns 83 hits about Bitcoin, /search/?s=golang+
//     concurrency returns 16 about Go concurrency, /search/?s=seznam returns 35
//     about Seznam.cz. /search/?q=… alone is 422 ("missing s"), which is what
//     first hinted that "s" is the required parameter.
//   - "s" is therefore the query here. If the operator ever restores the
//     documented s=offset&q=terms split, the 422 will be loud in /stats rather
//     than silent, which is the failure mode worth having.
//   - the API answers the same way for a Chrome user agent and for
//     "metasucherengine/0.1 (metasearch)": no bot wall, no challenge.
//
// There is no page parameter: one answer carries every hit the index has for
// the query (16–128 measured), so paging is off and page 2 opts out.
type mwmbl struct{ *engine.Base }

const (
	// mwmblSearchURL is the search endpoint (trailing slash required: the
	// slash-less form only redirects).
	mwmblSearchURL = "https://api.mwmbl.org/search/"
)

func init() {
	engine.Register("mwmbl", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newMwmblEngine(cfg), nil
	})
}

// newMwmblEngine builds the engine with its default metadata. The test calls it
// directly so it asserts the same Info the registry serves.
func newMwmblEngine(cfg config.EngineConfig) *mwmbl {
	return &mwmbl{Base: engine.NewBase(cfg, engine.Info{
		Name:       "mwmbl",
		Key:        "mwmbl",
		Shortcut:   "mwm",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// mwmblFragment is one run of text in a title or an extract. is_bold marks the
// part that matched the query; it is decoded so the shape stays documented but
// the result text is plain.
type mwmblFragment struct {
	Value  string `json:"value"`
	IsBold bool   `json:"is_bold"`
}

// mwmblHit is one search result. "source" is "mwmbl" or "wikipedia" and is not
// used for display, but a hit without it would be a change in the answer worth
// noticing in a test.
type mwmblHit struct {
	URL     string          `json:"url"`
	Title   []mwmblFragment `json:"title"`
	Extract []mwmblFragment `json:"extract"`
	Source  string          `json:"source"`
}

func (m *mwmbl) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if page > m.Info().MaxPage {
		// The API returns its whole hit list in one answer; asking again would
		// only repeat it.
		return nil, nil
	}

	args := url.Values{}
	args.Set("s", q.Query)

	req := netx.NewRequest(http.MethodGet, mwmblSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *mwmbl) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var hits []mwmblHit
	if err := json.Unmarshal(resp.Body, &hits); err != nil {
		return nil, fmt.Errorf("mwmbl: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range hits {
		link := engine.CleanSpace(hit.URL)
		title := mwmblText(hit.Title)
		if link == "" || title == "" || !strings.HasPrefix(link, "http") {
			// The index holds a few untitled pages; with no title they read as
			// blank rows, so they are dropped rather than shown.
			continue
		}

		out.Add(m.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: mwmblText(hit.Extract),
		})
	}

	return out, nil
}

// mwmblText concatenates the highlighted and plain fragments of one field. The
// whitespace between words is part of the values, so joining would double it.
func mwmblText(fragments []mwmblFragment) string {
	var b strings.Builder
	for _, fragment := range fragments {
		b.WriteString(fragment.Value)
	}
	return engine.CleanSpace(b.String())
}
