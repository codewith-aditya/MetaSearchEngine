package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// nineToFiveFixture loads the saved live answer: the real response of
// ?s=iphone (page 1) on 9to5mac.com.
func nineToFiveFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "9to5mac.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newNineToFiveTestEngine builds the engine through the registry.
func newNineToFiveTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "9to5mac",
		Engine:     "9to5mac",
		Shortcut:   "9to5",
		Categories: []string{"news", "it"},
	})
	if err != nil {
		t.Fatalf("engine.New(9to5mac): %v", err)
	}
	return eng
}

func TestNineToFiveInfo(t *testing.T) {
	info := newNineToFiveTestEngine(t).Info()
	if info.Key != "9to5mac" {
		t.Errorf("key = %q, want 9to5mac", info.Key)
	}
	if info.Shortcut != "9to5" {
		t.Errorf("shortcut = %q, want 9to5", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	want := map[string]bool{"news": true, "it": true}
	for _, c := range info.Categories {
		delete(want, c)
	}
	if len(want) != 0 {
		t.Errorf("categories %v missing %v", info.Categories, want)
	}
}

func TestNineToFiveRequest(t *testing.T) {
	eng := newNineToFiveTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "iphone", PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if !strings.HasPrefix(req.URL, nineToFiveSearchURL+"/?") {
		t.Errorf("url = %q, want the bare search path for page 1", req.URL)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("s"); got != "iphone" {
		t.Errorf("s = %q, want iphone", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "iphone", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, nineToFiveSearchURL+"/page/2/?") {
		t.Errorf("url = %q, want the /page/2/ prefix", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "iphone", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestNineToFiveResponse(t *testing.T) {
	eng := newNineToFiveTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        nineToFiveSearchURL + "/?s=iphone",
		Body:       nineToFiveFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "iphone"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	// The fixture holds 35 cards; the 11 9to5toys deal teasers of the sidebar
	// are not stories and are dropped.
	if len(out.Results) != 24 {
		t.Errorf("results = %d, want the 24 story cards of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty snippet", i)
		}
		if got := utf8.RuneCountInString(res.Content); got > nineToFiveSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, nineToFiveSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Dummy units reveal new iPhone 18, iPhone 18e, and iPhone Air 2 details" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://9to5mac.com/2026/12/18/iphone-18-iphone-air-2-dummy-leaks/" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "three new iPhones") {
		t.Errorf("first content = %q, want the standfirst", first.Content)
	}
	if first.Metadata["author"] != "Chance Miller" {
		t.Errorf("first author = %q", first.Metadata["author"])
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from the Dec 18 2026 label")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-18" {
		t.Errorf("first published date = %q, want 2026-12-18", got)
	}
}
