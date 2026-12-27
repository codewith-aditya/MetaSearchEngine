package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// encyclosearch searches EncycloSearch, the front end of the Encyclosphere: a
// federated index of encyclopedia articles (Wikipedia, HandWiki, PCMag, …) that
// every publisher serves from its own site. The answer is JSON and needs no key:
//
//	GET https://encyclosearch.org/encyclosphere/search?page=1&q=golang&resultsPerPage=15
//	{"ResultsCount": 79, "PageCount": 6, "PublisherCount": 12,
//	 "Results": [{"SourceURL": "https://…", "Description": "…", "Title": "…",
//	              "Publisher": "wikipedia", "ReaderSupported": true}]}
//
// Measured with curl on 2026-12-27:
//
//   - the JSON lives on the bare host under /encyclosphere/search; the human
//     front end at https://www.encyclosearch.org/search?q=… answers 404 and
//     https://www.encyclosearch.org/ serves the nginx default page, so the
//     parameter set above is the only working entry point;
//   - "page" is 1-based and "resultsPerPage" is honoured (15 rows, PageCount 6
//     for 79 matches), which is why paging keeps working past page 1;
//   - a Chrome user agent and "metasucherengine/0.1 (metasearch)" are answered
//     identically: no challenge, no cookie, no JavaScript.
//
// Every row carries SourceURL (absolute), Title and Description, and the
// publisher name is folded into the snippet instead of being dropped, so a reader
// can tell a Wikipedia article from a HandWiki mirror.
type encyclosearch struct{ *engine.Base }

const (
	// encyclosearchSearchURL is the JSON endpoint; "base_url" in settings
	// overrides the host.
	encyclosearchSearchURL = "https://encyclosearch.org/encyclosphere/search"
	// encyclosearchPerPage is the page size the endpoint honours.
	encyclosearchPerPage = 15
	// encyclosearchSnippetRunes is the display budget for a snippet, ellipsis
	// included.
	encyclosearchSnippetRunes = 300
)

func init() {
	engine.Register("encyclosearch", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newEncyclosearchEngine(cfg), nil
	})
}

// newEncyclosearchEngine builds the engine with its default metadata. The test
// calls it directly so it asserts the same Info the registry serves.
func newEncyclosearchEngine(cfg config.EngineConfig) *encyclosearch {
	return &encyclosearch{Base: engine.NewBase(cfg, engine.Info{
		Name:       "encyclosearch",
		Key:        "encyclosearch",
		Shortcut:   "ecs",
		Categories: engine.JoinCategories(models.CategoryGeneral),
		Paging:     true,
		MaxPage:    10,
		Weight:     1.0,
	})}
}

// encyclosearchAnswer is the envelope. Counts are decoded so the tests can pin
// them; the result list is what the parser shows.
type encyclosearchAnswer struct {
	ResultsCount int                    `json:"ResultsCount"`
	PageCount    int                    `json:"PageCount"`
	Results      []encyclosearchArticle `json:"Results"`
}

// encyclosearchArticle is one hit. Publisher and ReaderSupported are decoded for
// the snippet prefix; anything else the API adds later is ignored.
type encyclosearchArticle struct {
	SourceURL       string `json:"SourceURL"`
	Description     string `json:"Description"`
	Title           string `json:"Title"`
	Publisher       string `json:"Publisher"`
	ReaderSupported bool   `json:"ReaderSupported"`
}

func (e *encyclosearch) baseURL() string {
	return strings.TrimSuffix(e.Config().ExtraStr("base_url", encyclosearchSearchURL), "/")
}

func (e *encyclosearch) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := e.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("page", strconv.Itoa(page))
	args.Set("resultsPerPage", strconv.Itoa(encyclosearchPerPage))

	req := netx.NewRequest(http.MethodGet, e.baseURL()+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (e *encyclosearch) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer encyclosearchAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("encyclosearch: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, article := range answer.Results {
		link := engine.CleanSpace(article.SourceURL)
		title := engine.CleanSpace(article.Title)
		if link == "" || title == "" || !strings.HasPrefix(link, "http") {
			// A hit with no target or no title reads as a blank row, so it is
			// dropped rather than shown.
			continue
		}

		// The publisher is the one signal this index has that a general web
		// result lacks: "wikipedia" and "handwiki" answer the same query with
		// the same article text. It is prefixed instead of being thrown away.
		content := engine.CleanSpace(article.Description)
		if publisher := engine.CleanSpace(article.Publisher); publisher != "" {
			content = engine.CleanSpace(publisher + ": " + content)
		}

		out.Add(e.Info().Name, models.Result{
			URL:     link,
			Title:   title,
			Content: encyclosearchClip(content, encyclosearchSnippetRunes),
		})
	}

	return out, nil
}

// encyclosearchClip trims a snippet to max runes, ellipsis included, so a long
// encyclopedia paragraph never dominates the result page.
func encyclosearchClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
