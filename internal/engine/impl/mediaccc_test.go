package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func TestMediacccInfo(t *testing.T) {
	info := batchBEngine(t, "mediaccc").Info()
	if info.Key != "mediaccc" || info.Shortcut != "ccc" {
		t.Fatalf("key/shortcut = %q/%q, want mediaccc/ccc", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("categories = %v, want [videos]", info.Categories)
	}
	if !info.Paging || info.MaxPage != 10 {
		t.Fatalf("paging/max_page = %v/%d, want true/10", info.Paging, info.MaxPage)
	}
	if info.Timeout != mediacccTimeout {
		t.Errorf("timeout = %v, want %v", info.Timeout, mediacccTimeout)
	}
}

func TestMediacccRequest(t *testing.T) {
	eng := batchBEngine(t, "mediaccc")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, mediacccSearchURL+"?") {
		t.Fatalf("url = %q, want prefix %q", req.URL, mediacccSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{"q": "json parser", "page": "2"} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json parser", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

// TestMediacccResponse parses testdata/mediaccc.json, a live capture of
// https://api.media.ccc.de/public/events/search?q=json&page=1 taken on
// 2026-12-26 (HTTP 200, 159768 bytes, 25 events).
func TestMediacccResponse(t *testing.T) {
	eng := batchBEngine(t, "mediaccc")
	out := batchBResults(t, eng, "mediaccc.json", mediacccSearchURL+"?q=json&page=1", "json")

	if len(out.Results) != 25 {
		t.Errorf("results = %d, want the 25 events of the capture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "JSON RPC" {
		t.Errorf("first title = %q, want JSON RPC", first.Title)
	}
	if first.URL != "https://media.ccc.de/v/23C3-1568-en-json_rpc" {
		t.Errorf("first url = %q, want the frontend_link", first.URL)
	}
	for _, want := range []string{
		"JSON RPC is a recently fashionable buzzword",
		"(mesch) Steffen Meschkat",
		"23C3: Who can you trust?",
		"1:02:40", // the API reports 3760 seconds
	} {
		if !strings.Contains(first.Content, want) {
			t.Errorf("first content = %q, want %q", first.Content, want)
		}
	}
	// The abstract of the capture is ~340 characters: it must be clipped.
	if !strings.Contains(first.Content, "…") {
		t.Errorf("first content = %q, want a clipped abstract", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from date")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2006-12-28" {
		t.Errorf("first published date = %q, want 2006-12-28", got)
	}
	for key, want := range map[string]string{
		"subtitle":   "Cross Site Scripting and Client Side Web Services",
		"conference": "23C3: Who can you trust?",
		"speakers":   "(mesch) Steffen Meschkat",
		"length":     "1:02:40",
		"tags":       "23c3, Science",
		"views":      "50",
	} {
		if got := first.Metadata[key]; got != want {
			t.Errorf("first metadata %s = %q, want %q", key, got, want)
		}
	}
	if !strings.Contains(first.ThumbnailSrc, "23C3-1568-en-json_rpc.jpg") {
		t.Errorf("first thumbnail = %q", first.ThumbnailSrc)
	}
	if !strings.Contains(first.ImgSrc, "_preview.jpg") {
		t.Errorf("first image = %q, want the poster", first.ImgSrc)
	}

	// A German abstract survives as is (the API already answers UTF-8).
	if len(out.Results) > 1 {
		second := out.Results[1]
		if !strings.Contains(second.Content, "Wir geben einen Ausblick") {
			t.Errorf("second content = %q, want the German abstract", second.Content)
		}
	}
}

// TestMediacccResponseFallbacks covers the shapes the capture does not contain:
// no abstract (subtitle instead), no frontend_link (slug instead), more than two
// speakers, a vanished length and a malformed body.
func TestMediacccResponseFallbacks(t *testing.T) {
	eng := batchBEngine(t, "mediaccc")
	body := []byte(`{"events": [
	  {"title": "No abstract", "subtitle": "Only a subtitle", "slug": "no-abstract", "persons": ["A", "B", "C"]},
	  {"title": "", "slug": "nameless"},
	  {"title": "No link at all", "description": "  text  with\n\nnewlines  "}
	]}`)

	out, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, URL: mediacccSearchURL, Body: body}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 2 {
		t.Fatalf("results = %d, want 2 (the titleless event is dropped)", len(out.Results))
	}
	first := out.Results[0]
	if first.URL != "https://media.ccc.de/v/no-abstract" {
		t.Errorf("url = %q, want the slug fallback", first.URL)
	}
	if !strings.Contains(first.Content, "Only a subtitle") {
		t.Errorf("content = %q, want the subtitle fallback", first.Content)
	}
	if !strings.Contains(first.Content, "A, B et al.") {
		t.Errorf("content = %q, want the speakers capped at two", first.Content)
	}
	if got := first.Metadata["speakers"]; got != "A, B, C" {
		t.Errorf("metadata speakers = %q, want all three", got)
	}
	if got := out.Results[1].Content; got != "text with newlines" {
		t.Errorf("content = %q, want the collapsed abstract", got)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: []byte(`<html>`)}, &models.SearchQuery{Query: "x"}); err == nil {
		t.Fatal("Response accepted a non JSON body, want an error")
	}
}

func TestMediacccLength(t *testing.T) {
	cases := map[int]string{
		3760: "1:02:40",
		1503: "25:03",
		59:   "0:59",
		3600: "1:00:00",
	}
	for seconds, want := range cases {
		if got := mediacccLength(seconds); got != want {
			t.Errorf("mediacccLength(%d) = %q, want %q", seconds, got, want)
		}
	}
}

func TestMediacccClip(t *testing.T) {
	if got := mediacccClip("short text", 240); got != "short text" {
		t.Errorf("short text = %q, want it unchanged", got)
	}
	got := mediacccClip("alpha beta gamma delta", 12)
	if got != "alpha beta…" {
		t.Errorf("clipped = %q, want %q", got, "alpha beta…")
	}
	if got := mediacccClip("   spaced   out  ", 240); got != "spaced out" {
		t.Errorf("spaces = %q, want %q", got, "spaced out")
	}
}
