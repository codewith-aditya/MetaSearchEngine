package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestHuggingfaceInfo(t *testing.T) {
	info := batchBEngine(t, "huggingface").Info()
	if info.Key != "huggingface" || info.Shortcut != "hf" {
		t.Fatalf("key/shortcut = %q/%q, want huggingface/hf", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryIT {
		t.Fatalf("categories = %v, want [it]", info.Categories)
	}
	// The endpoint takes a limit but no page number.
	if info.Paging || info.MaxPage != 1 {
		t.Fatalf("paging/max_page = %v/%d, want false/1", info.Paging, info.MaxPage)
	}
}

func TestHuggingfaceRequest(t *testing.T) {
	eng := batchBEngine(t, "huggingface")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, huggingfaceModelsURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, huggingfaceModelsURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{"search": "json parser", "limit": "20"} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if _, ok := u.Query()["page"]; ok {
		t.Errorf("url %q carries a page parameter, want none", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

// TestHuggingfaceResponse parses testdata/huggingface.json, a live capture of
// https://huggingface.co/api/models?search=json&limit=20 taken on 2026-12-26
// (HTTP 200, 7760 bytes, 20 models, no envelope).
func TestHuggingfaceResponse(t *testing.T) {
	eng := batchBEngine(t, "huggingface")
	out := batchBResults(t, eng, "huggingface.json", huggingfaceModelsURL+"?search=json&limit=20", "json")

	if len(out.Results) != 20 {
		t.Errorf("results = %d, want the 20 models of the capture", len(out.Results))
	}

	first := out.Results[0]
	const id = "hiieu/Meta-Llama-3-8B-Instruct-function-calling-json-mode"
	if first.Title != id {
		t.Errorf("first title = %q, want %q", first.Title, id)
	}
	if first.URL != "https://huggingface.co/"+id {
		t.Errorf("first url = %q", first.URL)
	}
	for _, want := range []string{"text-generation", "transformers", "112 downloads", "73 likes"} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	// createdAt carries milliseconds ("2024-04-20T14:40:19.000Z"), which is why
	// the parser falls back to RFC3339Nano.
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from createdAt")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2024-04-20" {
		t.Errorf("first published date = %q, want 2024-04-20", got)
	}
	for key, want := range map[string]string{
		"pipeline":  "text-generation",
		"library":   "transformers",
		"downloads": "112",
		"likes":     "73",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
	// The "base_model:" and "region:" bookkeeping tags are filtered out.
	if tags := first.Metadata["tags"]; strings.Contains(tags, ":") {
		t.Errorf("first tags = %q, want no bookkeeping entries", tags)
	}

	// Every model of the capture is public and links to its own card.
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, "https://huggingface.co/") {
			t.Errorf("result %d: url = %q", i, res.URL)
		}
	}
}

// TestHuggingfaceResponseFilters covers the shapes the capture does not
// contain: a private model, a nameless entry, a model without any metadata and
// a malformed body.
func TestHuggingfaceResponseFilters(t *testing.T) {
	eng := batchBEngine(t, "huggingface")
	body := []byte(`[
	  {"id": "org/private", "private": true},
	  {"id": "", "likes": 3},
	  {"id": "org/bare"},
	  {"id": "org/dated", "createdAt": "not-a-date", "downloads": 0}
	]`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: huggingfaceModelsURL, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (private and nameless models are dropped)", len(out.Results))
	}
	if got := out.Results[0].Content; got != "model on Hugging Face" {
		t.Errorf("bare model content = %q, want the fallback snippet", got)
	}
	if out.Results[0].Metadata != nil {
		t.Errorf("bare model metadata = %v, want none", out.Results[0].Metadata)
	}
	// An unparsable date is dropped rather than guessed.
	if out.Results[1].PublishedDate != nil {
		t.Errorf("dated model published date = %v, want none", out.Results[1].PublishedDate)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`{"id": "x"}`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted an object instead of an array, want an error")
	}
}
