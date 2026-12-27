package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"metasucherengine/internal/models"
)

// This file is the two tools the server exposes. A tool is described once, in
// toolDefinitions (the JSON schema a client shows the model), and implemented
// once, in the function next to it. Keeping the description and the decoder in the
// same file is why an argument cannot exist in one and not the other.

// snippetLimit is the MCP-side cap on a result snippet. Search engines return
// paragraph-length snippets; an agent pays for every character, and the first 500
// are the ones that decide relevance. RustXNG caps at 500 for the same reason.
const snippetLimit = 500

// toolDefinitions is tools/list. The schemas are written out rather than generated
// because they are the contract with a model, and a wrong "type" here is a
// silently dropped argument, not a compile error.
func (s *Server) toolDefinitions() []map[string]any {
	return []map[string]any{
		{
			"name": "search",
			"description": "Search the web through a metasearch engine: several engines answer in parallel and " +
				"the merged, de-duplicated results are ranked. Returns title, URL, snippet, the engines that " +
				"found each page and the ranking score. Use read_page to read one of the returned URLs.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "What to search for. Bangs work: !images, !news, !wikipedia, :de for German results.",
					},
					"max_results": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"maximum":     s.opts.MaxResults,
						"description": fmt.Sprintf("How many results to return, 1-%d (default 5).", s.opts.MaxResults),
					},
					"language": map[string]any{
						"type":        "string",
						"description": "Result language, e.g. en, de, pt-BR, or auto.",
					},
					"categories": map[string]any{
						"type":        "string",
						"description": "Comma-separated categories: general, images, videos, news, it, science, files, music, map, social media, repos.",
					},
					"engines": map[string]any{
						"type":        "string",
						"description": "Comma-separated engine names to restrict the search to.",
					},
					"include_domains": map[string]any{
						"type":        "string",
						"description": "Only return results on these domains (comma-separated, subdomains included).",
					},
					"exclude_domains": map[string]any{
						"type":        "string",
						"description": "Drop results on these domains (comma-separated).",
					},
					"time_range": map[string]any{
						"type":        "string",
						"enum":        []string{"day", "week", "month", "year"},
						"description": "Only results published in this window, on engines that support it.",
					},
					"explain": map[string]any{
						"type":        "boolean",
						"description": "Include the ranking arithmetic (score_breakdown) for each result.",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			"name": "read_page",
			"description": "Read the text of a URL that a previous search in this session returned. Returns the " +
				"page title and readable text (scripts, navigation and styling removed). Give a query to get only " +
				"the passages that mention it.",
			"inputSchema": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"url": map[string]any{
						"type":        "string",
						"description": "A URL from a search result in this session.",
					},
					"max_chars": map[string]any{
						"type":        "integer",
						"minimum":     200,
						"maximum":     s.opts.ReadPageMaxChars,
						"description": fmt.Sprintf("Characters of text to return, 200-%d (default 4000).", s.opts.ReadPageMaxChars),
					},
					"query": map[string]any{
						"type":        "string",
						"description": "Optional: return only the passages that mention these words.",
					},
				},
				"required": []string{"url"},
			},
		},
	}
}

// searchArgs is the decoded form of the search tool's arguments.
type searchArgs struct {
	Query          string `json:"query"`
	MaxResults     int    `json:"max_results"`
	Language       string `json:"language"`
	Categories     string `json:"categories"`
	Engines        string `json:"engines"`
	IncludeDomains string `json:"include_domains"`
	ExcludeDomains string `json:"exclude_domains"`
	TimeRange      string `json:"time_range"`
	Explain        bool   `json:"explain"`
}

// searchResult is one entry of the search tool's structured content.
type searchResult struct {
	Title     string                 `json:"title"`
	URL       string                 `json:"url"`
	Snippet   string                 `json:"snippet,omitempty"`
	Engines   []string               `json:"engines,omitempty"`
	Score     float64                `json:"score"`
	Breakdown *models.ScoreBreakdown `json:"score_breakdown,omitempty"`
	Published string                 `json:"published,omitempty"`
}

// searchAnswer is the structured content of a search call.
type searchAnswer struct {
	Query           string         `json:"query"`
	Results         []searchResult `json:"results"`
	NumberOfResults int            `json:"number_of_results"`
	ResultsReturned int            `json:"results_returned"`
	Engines         []string       `json:"engines_answered,omitempty"`
	ElapsedMS       int64          `json:"elapsed_ms"`
}

func (s *Server) searchTool(ctx context.Context, raw json.RawMessage) TextResult {
	var args searchArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return errorResult("invalid arguments: %v", err)
		}
	}
	query := strings.TrimSpace(args.Query)
	if query == "" {
		return errorResult("query is required")
	}
	limit := args.MaxResults
	if limit <= 0 {
		limit = 5
	}
	if limit > s.opts.MaxResults {
		limit = s.opts.MaxResults
	}

	q := &models.SearchQuery{
		Raw:            query,
		Query:          query,
		Language:       strings.TrimSpace(args.Language),
		Categories:     splitCSV(args.Categories),
		Engines:        splitCSV(args.Engines),
		IncludeDomains: splitCSV(args.IncludeDomains),
		ExcludeDomains: splitCSV(args.ExcludeDomains),
		TimeRange:      strings.TrimSpace(args.TimeRange),
		PageNo:         1,
		Explain:        args.Explain,
	}
	if len(q.Categories) == 0 {
		q.Categories = []string{models.CategoryGeneral}
	}
	if q.Language == "" {
		q.Language = "auto"
	}

	started := s.opts.Now()
	resp := s.searcher.Search(ctx, q)
	elapsed := s.opts.Now().Sub(started)
	if resp == nil {
		return errorResult("the search engine returned no response")
	}

	results := make([]searchResult, 0, limit)
	urls := make([]string, 0, limit)
	engines := make(map[string]struct{}, 8)
	for _, res := range resp.Results {
		if len(results) >= limit {
			break
		}
		item := searchResult{
			Title:   res.Title,
			URL:     res.URL,
			Snippet: truncateRunes(res.Content, snippetLimit),
			Engines: res.Engines,
			Score:   res.Score,
		}
		if args.Explain {
			item.Breakdown = res.Breakdown
		}
		if res.PublishedDate != nil {
			item.Published = res.PublishedDate.Format("2006-01-02")
		}
		for _, name := range res.Engines {
			engines[name] = struct{}{}
		}
		results = append(results, item)
		urls = append(urls, res.URL)
	}
	// Remember every URL the search returned, not only the ones inside the limit:
	// an agent may call read_page for a result it saw in a previous page.
	for _, res := range resp.Results {
		urls = append(urls, res.URL)
	}
	s.remember(urls)

	names := make([]string, 0, len(engines))
	for name := range engines {
		names = append(names, name)
	}
	answer := searchAnswer{
		Query:           resp.Query,
		Results:         results,
		NumberOfResults: resp.NumberOfResults,
		ResultsReturned: len(results),
		Engines:         names,
		ElapsedMS:       elapsed.Milliseconds(),
	}
	if answer.Query == "" {
		answer.Query = query
	}
	return textResult(renderSearch(answer), answer)
}

// readPageArgs is the decoded form of the read_page tool's arguments.
type readPageArgs struct {
	URL      string `json:"url"`
	MaxChars int    `json:"max_chars"`
	Query    string `json:"query"`
}

// readPageAnswer is the structured content of a read_page call.
type readPageAnswer struct {
	URL       string   `json:"url"`
	Title     string   `json:"title,omitempty"`
	Text      string   `json:"text"`
	Passages  []string `json:"passages,omitempty"`
	Truncated bool     `json:"truncated,omitempty"`
	Chars     int      `json:"chars"`
	ElapsedMS int64    `json:"elapsed_ms"`
}

func (s *Server) readPageTool(ctx context.Context, raw json.RawMessage) TextResult {
	var args readPageArgs
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &args); err != nil {
			return errorResult("invalid arguments: %v", err)
		}
	}
	url := strings.TrimSpace(args.URL)
	if url == "" {
		return errorResult("url is required")
	}
	if !s.allowedURL(url) {
		// The refusal is deliberate: read_page exists to read a result, and an open
		// fetcher would be a different tool with a different threat model.
		return errorResult("%v: %s", ErrURLNotFromSearch, url)
	}
	if s.opts.Fetch == nil {
		return errorResult("page fetching is not configured on this server")
	}

	maxChars := args.MaxChars
	if maxChars <= 0 {
		maxChars = 4000
	}
	if maxChars > s.opts.ReadPageMaxChars {
		maxChars = s.opts.ReadPageMaxChars
	}

	started := s.opts.Now()
	page, err := s.opts.Fetch.Fetch(ctx, url, maxChars)
	elapsed := s.opts.Now().Sub(started)
	if err != nil {
		return errorResult("fetching %s failed: %v", url, err)
	}

	answer := readPageAnswer{
		URL:       page.URL,
		Title:     page.Title,
		Text:      page.Text,
		Truncated: page.Truncated,
		Chars:     utf8.RuneCountInString(page.Text),
		ElapsedMS: elapsed.Milliseconds(),
	}
	if answer.URL == "" {
		answer.URL = url
	}
	if strings.TrimSpace(args.Query) != "" {
		answer.Passages = passages(page.Text, args.Query, 3)
	}
	return textResult(renderPage(answer), answer)
}

// renderSearch is the text block: a compact list a model can read without parsing
// JSON. The structured content carries the same data for clients that can.
func renderSearch(answer searchAnswer) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Search: %s\n%d results from %d engines (%d found before ranking)\n",
		answer.Query, answer.ResultsReturned, len(answer.Engines), answer.NumberOfResults)
	for i, res := range answer.Results {
		fmt.Fprintf(&b, "\n%d. %s\n   %s\n", i+1, res.Title, res.URL)
		if res.Snippet != "" {
			fmt.Fprintf(&b, "   %s\n", res.Snippet)
		}
		if len(res.Engines) > 0 {
			fmt.Fprintf(&b, "   engines: %s | score: %.3f\n", strings.Join(res.Engines, ", "), res.Score)
		}
	}
	return b.String()
}

// renderPage is the text block for read_page: title, then the text, then the
// passages when a query narrowed it.
func renderPage(answer readPageAnswer) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Page: %s\n", answer.URL)
	if answer.Title != "" {
		fmt.Fprintf(&b, "Title: %s\n", answer.Title)
	}
	fmt.Fprintf(&b, "Characters: %d", answer.Chars)
	if answer.Truncated {
		b.WriteString(" (truncated)")
	}
	b.WriteString("\n")
	if len(answer.Passages) > 0 {
		b.WriteString("\nPassages:\n")
		for _, passage := range answer.Passages {
			fmt.Fprintf(&b, "\n%s\n", passage)
		}
		return b.String()
	}
	if answer.Text != "" {
		fmt.Fprintf(&b, "\n%s\n", answer.Text)
	}
	return b.String()
}

// splitCSV accepts what a model actually writes: "a,b", "a, b" and "a b" all mean
// two values, and an empty string means none.
func splitCSV(raw string) []string {
	return splitList(raw)
}

// pagesExcerptLimit is where a page's own text gets cut when no max_chars was
// given: enough for a model to quote, small enough to stay cheap.
func truncateRunes(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	cut := runes[:limit]
	// Prefer a word boundary: a snippet cut mid-word reads like corruption.
	for i := len(cut) - 1; i > limit/2; i-- {
		if cut[i] == ' ' || cut[i] == '\n' || cut[i] == '\t' {
			return strings.TrimSpace(string(cut[:i])) + "…"
		}
	}
	return strings.TrimSpace(string(cut)) + "…"
}
