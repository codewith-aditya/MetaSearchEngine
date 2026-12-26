package impl

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

func TestLuaRocksInfo(t *testing.T) {
	info := newRegistryEngine(t, "luarocks", "lrc").Info()
	if info.Key != "luarocks" {
		t.Errorf("key = %q, want %q", info.Key, "luarocks")
	}
	if info.Shortcut != "lrc" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "lrc")
	}
	// The search page ignores a page parameter, so paging must stay off.
	if info.Paging {
		t.Error("paging = true, want false")
	}
	want := map[string]bool{"it": true, "repos": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestLuaRocksRequest(t *testing.T) {
	eng := newRegistryEngine(t, "luarocks", "lrc")

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "json"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, luarocksSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, luarocksSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "json" {
		t.Errorf("q = %q, want json", got)
	}
	if accept := req.Header.Get("Accept"); !strings.Contains(accept, "text/html") {
		t.Errorf("Accept = %q, want an HTML accept header", accept)
	}

	// Single page: page 2 is never requested.
	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "json", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req != nil {
		t.Errorf("Request page 2 = %q, want nil", req.URL)
	}
}

func TestLuaRocksResponse(t *testing.T) {
	eng := newRegistryEngine(t, "luarocks", "lrc")
	out := registryResults(t, eng, "luarocks.html", luarocksSearchURL+"?q=json")

	// The fixture is a full result page: 50 module rows, no author rows.
	if len(out.Results) != 50 {
		t.Errorf("results = %d, want the 50 module rows of the fixture", len(out.Results))
	}

	first := out.Results[0]
	if first.Title != "hecate-json" {
		t.Errorf("first title = %q, want hecate-json", first.Title)
	}
	// The href is relative; the result URL must be absolute.
	if first.URL != "https://luarocks.org/modules/hecate/hecate-json" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "Fast, correct JSON codec (RFC 8259)") {
		t.Errorf("first content = %q, want the summary", first.Content)
	}
	if !strings.Contains(first.Content, "by hecate") {
		t.Errorf("first content = %q, want the author", first.Content)
	}
	if !strings.Contains(first.Content, "53 downloads") {
		t.Errorf("first content = %q, want the download count", first.Content)
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from span.updated/@title")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-16" {
		t.Errorf("first published date = %q, want 2026-12-16", got)
	}

	// The counter is abbreviated on screen ("254k") and exact in the title
	// attribute; the exact number is what the snippet reports.
	var json4lua *models.Result
	for i := range out.Results {
		if out.Results[i].Title == "JSON4Lua" {
			json4lua = &out.Results[i]
			break
		}
	}
	if json4lua == nil {
		t.Fatal("JSON4Lua missing from the results")
	}
	if !strings.Contains(json4lua.Content, "254,479 downloads") {
		t.Errorf("JSON4Lua content = %q, want the exact counter", json4lua.Content)
	}
	if json4lua.Metadata["downloads"] != "254479" {
		t.Errorf("JSON4Lua metadata downloads = %q, want 254479", json4lua.Metadata["downloads"])
	}
	// This rock was never updated, so the date comes from span.created.
	if json4lua.PublishedDate == nil {
		t.Fatal("JSON4Lua: PublishedDate not parsed from span.created/@title")
	}
	if got := json4lua.PublishedDate.UTC().Format("2006-01-02"); got != "2014-03-02" {
		t.Errorf("JSON4Lua published date = %q, want 2014-03-02", got)
	}

	// Author-panel rows (li.user_row) are not packages and must not appear.
	for i, res := range out.Results {
		if !strings.HasPrefix(res.URL, luarocksBase+"/modules/") {
			t.Errorf("result %d: url %q is not a rock page", i, res.URL)
		}
	}
}
