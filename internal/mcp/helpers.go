package mcp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"metasucherengine/internal/extract"
	"metasucherengine/internal/safefetch"
)

// The glue between the protocol and the two packages that do the real work:
// safefetch fetches a page without becoming an SSRF proxy, extract turns HTML
// into text. Both are separate packages so they can be tested without a server,
// and so this file stays a description of the wiring.

// splitList accepts the spellings models and humans write for a list.
func splitList(raw string) []string {
	fields := strings.FieldsFunc(raw, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
	out := make([]string, 0, len(fields))
	for _, field := range fields {
		if field = strings.TrimSpace(field); field != "" {
			out = append(out, field)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// passages narrows a page to the paragraphs that mention the query. It exists as a
// function rather than an inline call so the tool reads the same way in tests as
// in production.
func passages(text, query string, limit int) []string {
	terms := splitList(query)
	if len(terms) == 0 {
		return nil
	}
	return extract.Passages(text, terms, limit)
}

// httpFetcher is the production PageFetcher.
type httpFetcher struct {
	options safefetch.Options
}

// NewPageFetcher returns a fetcher with the given timeout, blocking private
// destinations and capping the body the way safefetch documents.
func NewPageFetcher(timeout time.Duration) PageFetcher {
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	return httpFetcher{options: safefetch.Options{
		Timeout:  timeout,
		MaxBytes: 2 << 20,
	}}
}

func (f httpFetcher) Fetch(ctx context.Context, url string, maxChars int) (Page, error) {
	result, err := safefetch.Get(ctx, url, f.options)
	if err != nil {
		return Page{}, err
	}
	if result.Status >= 400 {
		return Page{}, fmt.Errorf("page returned HTTP %d", result.Status)
	}
	if maxChars <= 0 {
		maxChars = 4000
	}

	contentType := strings.ToLower(result.ContentType)
	if contentType != "" && !strings.Contains(contentType, "html") && !strings.Contains(contentType, "text/plain") {
		return Page{}, fmt.Errorf("unsupported content type %q", result.ContentType)
	}
	if strings.Contains(contentType, "text/plain") {
		text := string(result.Body)
		if len([]rune(text)) > maxChars {
			text = truncateRunes(text, maxChars)
		}
		return Page{URL: result.URL, Text: text, Truncated: result.Truncated}, nil
	}

	page, err := extract.HTML(result.Body, extract.Options{MaxChars: maxChars})
	if err != nil {
		return Page{}, err
	}
	return Page{
		URL:       result.URL,
		Title:     page.Title,
		Text:      page.Text,
		Truncated: page.Truncated || result.Truncated,
	}, nil
}
