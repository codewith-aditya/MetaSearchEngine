package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// stackoverflow searches Stack Overflow through the Stack Exchange API.
//
// The API ignores Accept-Encoding and always answers gzip-compressed; net/http
// negotiates gzip itself and decompresses transparently, so the body handed to
// the parser is plain JSON (do not set the header by hand — that yields
// compressed bytes). No key is required, but the anonymous quota is small
// (300 requests/day per IP); exhaustion comes back as a JSON error, which the
// parser turns into an engine error instead of an empty result list.
type stackoverflow struct{ *engine.Base }

func init() {
	engine.Register("stackoverflow", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &stackoverflow{Base: engine.NewBase(cfg, engine.Info{
			Name:       "stackoverflow",
			Key:        "stackoverflow",
			Shortcut:   "so",
			Categories: engine.JoinCategories("it"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// stackExchangeAPI is the search endpoint shared by stackoverflow and
// stackexchange; the site parameter decides which site of the network answers.
const stackExchangeAPI = "https://api.stackexchange.com/2.3/search/advanced"

// stackExchangeQuestion is one item of a search/advanced answer. The default
// filter returns the metadata fields but neither excerpt nor body; both are
// decoded here so a deployment that adds &filter=withbody still gets snippets.
type stackExchangeQuestion struct {
	Title        string   `json:"title"`
	Link         string   `json:"link"`
	Excerpt      string   `json:"excerpt"`
	BodyMarkdown string   `json:"body_markdown"`
	Body         string   `json:"body"`
	Score        int      `json:"score"`
	AnswerCount  int      `json:"answer_count"`
	IsAnswered   bool     `json:"is_answered"`
	CreationDate int64    `json:"creation_date"`
	Tags         []string `json:"tags"`
}

// stackExchangeAnswer is the envelope around the items.
type stackExchangeAnswer struct {
	Items []stackExchangeQuestion `json:"items"`
	// error_id / error_name / error_message describe a refused call.
	ErrorID      int    `json:"error_id"`
	ErrorName    string `json:"error_name"`
	ErrorMessage string `json:"error_message"`
}

func (s *stackoverflow) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	return stackExchangeRequest("stackoverflow", q, s.Info().MaxPage)
}

func (s *stackoverflow) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	return stackExchangeResults(s.Info().Name, resp.Body)
}

// stackExchangeRequest builds the search call for one site of the network.
// It returns (nil, nil) past the last page the endpoint serves.
func stackExchangeRequest(site string, q *models.SearchQuery, maxPage int) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if maxPage > 0 && page > maxPage {
		return nil, nil
	}
	if site = strings.TrimSpace(site); site == "" {
		site = "stackoverflow"
	}

	args := url.Values{}
	args.Set("order", "desc")
	args.Set("sort", "relevance")
	args.Set("q", q.Query)
	args.Set("site", site)
	args.Set("pagesize", "10")
	args.Set("page", strconv.Itoa(page))

	req := netx.NewRequest(http.MethodGet, stackExchangeAPI+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

// stackExchangeResults parses a search/advanced answer. Both engines share it:
// the payload does not depend on the site, only the returned links do.
func stackExchangeResults(name string, body []byte) (*engine.Results, error) {
	var api stackExchangeAnswer
	if err := json.Unmarshal(body, &api); err != nil {
		return nil, fmt.Errorf("%s: parse error: %w", name, err)
	}
	if api.ErrorID != 0 || api.ErrorMessage != "" || api.ErrorName != "" {
		reason := engine.FirstNonEmpty(api.ErrorMessage, api.ErrorName)
		if reason == "" {
			reason = "unexpected API error"
		}
		return nil, fmt.Errorf("%s: %s", name, reason)
	}

	out := &engine.Results{}
	for _, item := range api.Items {
		link := engine.UnwrapSearchURL(engine.CleanSpace(item.Link))
		title := engine.CleanSpace(engine.Unescape(item.Title))
		// The API escapes titles as HTML and mixes relative links in; a hit
		// without a usable target is dropped rather than shown unclickable.
		if title == "" || !strings.HasPrefix(link, "http") {
			continue
		}
		res := models.Result{
			URL:     link,
			Title:   title,
			Content: stackExchangeContent(item),
		}
		if item.CreationDate > 0 {
			created := time.Unix(item.CreationDate, 0).UTC()
			res.PublishedDate = &created
		}
		out.Add(name, res)
	}
	return out, nil
}

// stackExchangeContent prefers the question text and falls back to a summary of
// the numbers the default filter does return, so a hit is never shown as a bare
// title.
func stackExchangeContent(item stackExchangeQuestion) string {
	if text := stackExchangeText(item); text != "" {
		return stackExchangeClip(text, 300)
	}

	facts := make([]string, 0, 4)
	if item.Score != 0 {
		facts = append(facts, "score "+strconv.Itoa(item.Score))
	}
	if item.AnswerCount > 0 {
		word := " answers"
		if item.AnswerCount == 1 {
			word = " answer"
		}
		facts = append(facts, strconv.Itoa(item.AnswerCount)+word)
	}
	switch {
	case item.IsAnswered:
		facts = append(facts, "answered")
	case item.AnswerCount == 0:
		facts = append(facts, "unanswered")
	}
	if len(item.Tags) > 0 {
		facts = append(facts, "tags: "+strings.Join(item.Tags, ", "))
	}
	return strings.Join(facts, " · ")
}

// stackExchangeText returns the question body as plain text, whichever of the
// three shapes the filter asked for is present.
func stackExchangeText(item stackExchangeQuestion) string {
	switch {
	case item.BodyMarkdown != "":
		return engine.CleanSpace(item.BodyMarkdown)
	case item.Body != "":
		return stackExchangeHTMLText(item.Body)
	case item.Excerpt != "":
		return stackExchangeHTMLText(item.Excerpt)
	}
	return ""
}

// stackExchangeHTMLText flattens an HTML fragment (bodies and excerpts are
// HTML, not text) into readable text.
func stackExchangeHTMLText(fragment string) string {
	if doc := engine.ParseHTML([]byte(fragment)); doc != nil {
		if text := engine.Text(doc); text != "" {
			return text
		}
	}
	return engine.CleanSpace(engine.Unescape(fragment))
}

// stackExchangeClip truncates text on a rune boundary and marks the cut.
func stackExchangeClip(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	cut := limit
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return strings.TrimSpace(text[:cut]) + "…"
}
