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

// bbcFixture loads the saved live answer: the real response of the BBC search
// for ?q=gaza&d=news_gnl&page=1, with the page's inline CSS and JavaScript
// removed and nothing else touched.
func bbcFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "bbc.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newBbcTestEngine builds the engine through the registry.
func newBbcTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "bbc",
		Engine:     "bbc",
		Shortcut:   "bbc",
		Categories: []string{"news"},
	})
	if err != nil {
		t.Fatalf("engine.New(bbc): %v", err)
	}
	return eng
}

func TestBbcInfo(t *testing.T) {
	info := newBbcTestEngine(t).Info()
	if info.Key != "bbc" {
		t.Errorf("key = %q, want bbc", info.Key)
	}
	if info.Shortcut != "bbc" {
		t.Errorf("shortcut = %q, want bbc", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "news" {
		t.Errorf("categories = %v, want [news]", info.Categories)
	}
}

func TestBbcRequest(t *testing.T) {
	eng := newBbcTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "gaza", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	if !strings.HasPrefix(req.URL, bbcSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, bbcSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	for key, want := range map[string]string{
		"q":    "gaza",
		"d":    "news_gnl",
		"page": "2",
	} {
		if got := u.Query().Get(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "gaza", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: ""})
	if err != nil {
		t.Fatalf("Request blank query: %v", err)
	}
	if req != nil {
		t.Errorf("Request blank query = %q, want nil", req.URL)
	}
}

func TestBbcResponse(t *testing.T) {
	eng := newBbcTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        bbcSearchURL + "?q=gaza&d=news_gnl&page=1",
		Body:       bbcFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "gaza"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if got := utf8.RuneCountInString(res.Content); got > bbcSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, bbcSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
		if !bbcIsNews(res.URL) {
			t.Errorf("result %d: %q is not a news page", i, res.URL)
		}
	}

	// The fixture holds ten cards of mixed services; only the five news pages
	// survive, in the order the site served them.
	if len(out.Results) != 5 {
		t.Errorf("results = %d, want the 5 news cards of the fixture", len(out.Results))
	}
	first := out.Results[0]
	if first.Title != "Pope Leo prays for children in Ukraine, Gaza and Sudan in Christmas blessing" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://www.bbc.co.uk/news/articles/crp331wp7gnlo" {
		t.Errorf("first url = %q", first.URL)
	}
	if !strings.Contains(first.Content, "darkness of ongoing conflicts") {
		t.Errorf("first content = %q, want the standfirst", first.Content)
	}
	// The label has no year, so it stays a label instead of becoming a date.
	if first.Metadata["published"] != "1 day ago" {
		t.Errorf("first published label = %q, want %q", first.Metadata["published"], "1 day ago")
	}
	if first.PublishedDate != nil {
		t.Errorf("first PublishedDate = %v, want nil for a year-less label", first.PublishedDate)
	}
	for i, res := range out.Results {
		if strings.Contains(res.URL, "/news/topics/") {
			t.Errorf("result %d: topic hub %q survived the filter", i, res.URL)
		}
		if strings.Contains(res.URL, "/iplayer/") {
			t.Errorf("result %d: iPlayer page %q survived the filter", i, res.URL)
		}
	}
}

// TestBbcTitleCleanup covers the media cards seen live: their accessible
// headline repeats the phrase and appends the player marker, which reads as
// stutter in a result list.
func TestBbcTitleCleanup(t *testing.T) {
	cases := map[string]string{
		// Video card: the label is duplicated inside the headline span.
		"Why is flooding in Gaza so bad? Watch NowWhy is flooding in Gaza so bad?": "Why is flooding in Gaza so bad?",
		// Same shape, with the full stop only on the first copy.
		"Hamas military chief killed in overnight Gaza strike, says IDF. Hamas military chief killed in overnight Gaza strike, says IDF": "Hamas military chief killed in overnight Gaza strike, says IDF.",
		// A plain article card is left alone.
		"Interest rates held at 4% in knife-edge vote but February rise possible": "Interest rates held at 4% in knife-edge vote but February rise possible",
		// Different halves must never be collapsed.
		"Point. Counterpoint": "Point. Counterpoint",
	}
	for input, want := range cases {
		card := engine.ParseHTML([]byte(`<div data-testid="default-promo"><a class="x-PromoLink" href="https://www.bbc.co.uk/news/articles/c1"><span role="text"><p class="x-PromoHeadline">` + input + `</p></span></a></div>`))
		if card == nil {
			t.Fatalf("parse card for %q", input)
		}
		node := engine.FindOne(card, bbcCardXPath)
		if node == nil {
			t.Fatalf("card not selected for %q", input)
		}
		if got := bbcTitle(node); got != want {
			t.Errorf("bbcTitle(%q) = %q, want %q", input, got, want)
		}
	}
}
