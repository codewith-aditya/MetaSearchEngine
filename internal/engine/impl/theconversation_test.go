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

// conversationFixture loads the saved live answer: the real response of
// ?q=climate&page=1 on the US search of The Conversation.
func conversationFixture(t *testing.T) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", "theconversation.html"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if len(body) == 0 {
		t.Fatal("fixture is empty")
	}
	return body
}

// newConversationTestEngine builds the engine through the registry.
func newConversationTestEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "theconversation",
		Engine:     "theconversation",
		Shortcut:   "conv",
		Categories: []string{"news"},
	})
	if err != nil {
		t.Fatalf("engine.New(theconversation): %v", err)
	}
	return eng
}

func TestTheConversationInfo(t *testing.T) {
	info := newConversationTestEngine(t).Info()
	if info.Key != "theconversation" {
		t.Errorf("key = %q, want theconversation", info.Key)
	}
	if info.Shortcut != "conv" {
		t.Errorf("shortcut = %q, want conv", info.Shortcut)
	}
	if !info.Paging {
		t.Error("paging = false, want true")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "news" {
		t.Errorf("categories = %v, want [news]", info.Categories)
	}
}

func TestTheConversationRequest(t *testing.T) {
	eng := newConversationTestEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 2")
	}
	if !strings.HasPrefix(req.URL, theConversationSearchURL+"?") {
		t.Errorf("url = %q, want prefix %q", req.URL, theConversationSearchURL+"?")
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if got := u.Query().Get("q"); got != "climate" {
		t.Errorf("q = %q, want climate", got)
	}
	if got := u.Query().Get("page"); got != "2" {
		t.Errorf("page = %q, want 2", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "climate", PageNo: eng.Info().MaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestTheConversationResponse(t *testing.T) {
	eng := newConversationTestEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        theConversationSearchURL + "?q=climate&page=1",
		Body:       conversationFixture(t),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "climate"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results = %d, want >= 3", len(out.Results))
	}
	if len(out.Results) != 10 {
		t.Errorf("results = %d, want the 10 cards of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q is not absolute", i, res.URL)
		}
		if strings.HasSuffix(res.URL, "/search") {
			t.Errorf("result %d: url %q is the search page, not an article", i, res.URL)
		}
		if got := utf8.RuneCountInString(res.Content); got > theConversationSnippetRunes {
			t.Errorf("result %d: content is %d runes, want <= %d", i, got, theConversationSnippetRunes)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if !strings.HasPrefix(first.Title, "What drove 2026") {
		t.Errorf("first title = %q", first.Title)
	}
	if first.URL != "https://theconversation.com/what-drove-2026s-extraordinary-heat-and-storms-el-nino-is-only-part-of-the-answer-299417" {
		t.Errorf("first url = %q", first.URL)
	}
	// The standfirst comes from the paragraph next to the headline, not from
	// the byline above it.
	if !strings.Contains(first.Content, "We heard a lot about El Niño") {
		t.Errorf("first content = %q, want the standfirst", first.Content)
	}
	if strings.Contains(first.Content, "University of Dayton") {
		t.Errorf("first content = %q, leaked the byline", first.Content)
	}
	if first.Metadata["author"] == "" {
		t.Error("first result: author not kept in metadata")
	}
	if first.PublishedDate == nil {
		t.Fatal("first result: PublishedDate not parsed from time@datetime")
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2026-12-18" {
		t.Errorf("first published date = %q, want 2026-12-18", got)
	}
}
