package impl

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// newDuckDuckGoImages builds the engine through the registry, so the test also
// proves the settings key resolves.
func newDuckDuckGoImages(t *testing.T, extra map[string]any) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "duckduckgo images",
		Engine:     "duckduckgo_images",
		Shortcut:   "ddi",
		Categories: []string{"images"},
		Extra:      extra,
	})
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	return eng
}

func TestDuckDuckGoImagesRequest(t *testing.T) {
	eng := newDuckDuckGoImages(t, nil)
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 2})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil, nil")
	}
	if !strings.HasPrefix(req.URL, "https://duckduckgo.com/i.js?") {
		t.Errorf("unexpected endpoint: %s", req.URL)
	}
	for _, want := range []string{"l=wt-wt", "o=json", "q=golang", "f=,,,", "p=2"} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("URL %q is missing %q", req.URL, want)
		}
	}
	// Without a configured token the call is still built; Response reports it.
	if strings.Contains(req.URL, "vqd=") {
		t.Errorf("URL %q must not carry a vqd when none is configured", req.URL)
	}
	if got := req.Header.Get("User-Agent"); got != ddgImagesUA {
		t.Errorf("User-Agent = %q, want the Safari identity", got)
	}
}

func TestDuckDuckGoImagesRequestWithToken(t *testing.T) {
	eng := newDuckDuckGoImages(t, map[string]any{"vqd": "4-12345"})
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !strings.Contains(req.URL, "vqd=4-12345") {
		t.Errorf("configured token missing from %q", req.URL)
	}
}

func TestDuckDuckGoImagesResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/duckduckgo_images.json")
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	eng := newDuckDuckGoImages(t, map[string]any{"vqd": "4-317022736708724585662183242360739250842"})
	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://duckduckgo.com/i.js?l=wt-wt&o=json&q=golang&f=,,,&p=1",
	}, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want >= 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title: %+v", i, r)
		}
		if r.URL == "" {
			t.Errorf("result %d has no URL", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d URL %q does not start with http", i, r.URL)
		}
		if !strings.HasPrefix(r.ImgSrc, "http") {
			t.Errorf("result %d ImgSrc %q does not start with http", i, r.ImgSrc)
		}
		if r.Engine != "duckduckgo images" {
			t.Errorf("result %d engine = %q", i, r.Engine)
		}
	}
	if len(res.Suggestions) == 0 {
		t.Error("expected the query_expansions to surface as suggestions")
	}

	// The fixture's first hit, to pin the field mapping.
	first := res.Results[0]
	if first.URL != "https://rabiloo.com/blog/what-is-golang-essential-information-about-the-go-programming-language" {
		t.Errorf("first URL = %q", first.URL)
	}
	if first.Title != "What is Golang? Essential Information About the Go Programming Language" {
		t.Errorf("first title = %q", first.Title)
	}
	if first.Content != "1616 x 1212" {
		t.Errorf("first content = %q, want the resolution", first.Content)
	}
}

// The engine cannot mint a token, so the challenge answer must become a clear
// error rather than an empty result set or a panic.
func TestDuckDuckGoImagesChallenge(t *testing.T) {
	challenge := []byte(`{"challenge":{"cc":"sre","ct":"AgEAB59K","response_type":"botnet_challenge"},"response_type":"botnet_challenge"}`)
	for name, extra := range map[string]map[string]any{"unconfigured": nil, "stale-token": {"vqd": "4-stale"}} {
		eng := newDuckDuckGoImages(t, extra)
		res, err := eng.Response(context.Background(), &netx.Response{StatusCode: 202, Body: challenge}, &models.SearchQuery{Query: "golang"})
		if err == nil {
			t.Fatalf("%s: expected an error for the bot challenge, got %+v", name, res)
		}
		if !strings.Contains(err.Error(), "vqd token missing or rejected") {
			t.Errorf("%s: error %q does not name the missing token", name, err)
		}
		if res != nil {
			t.Errorf("%s: expected no results alongside the error", name)
		}
	}
}

// An empty or non-JSON body must not panic.
func TestDuckDuckGoImagesBadBody(t *testing.T) {
	eng := newDuckDuckGoImages(t, nil)
	for name, body := range map[string][]byte{"empty": nil, "html": []byte("<html>enablejs</html>")} {
		if _, err := eng.Response(context.Background(), &netx.Response{StatusCode: 200, Body: body}, &models.SearchQuery{Query: "golang"}); err == nil {
			t.Errorf("%s: expected an error", name)
		}
	}
}

// TestDuckDuckGoImagesLive drives the real endpoint through netx. It stays
// offline unless METASUCHERENGINE_LIVE_TESTS=1, and it needs a token for the test query
// because the engine cannot mint one itself — see the file comment in
// duckduckgo_images.go:
//
//	curl -s -A '<ddgImagesUA>' 'https://duckduckgo.com/?q=golang&iax=images&ia=images' |
//	  grep -o 'vqd=[A-Za-z0-9-]\{5,80\}'
//	METASUCHERENGINE_LIVE_TESTS=1 METASUCHERENGINE_DDG_VQD=<token> go test ./internal/engine/impl/ -run Live
func TestDuckDuckGoImagesLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 and METASUCHERENGINE_DDG_VQD to exercise the live endpoint")
	}
	token := strings.TrimSpace(os.Getenv("METASUCHERENGINE_DDG_VQD"))
	if token == "" {
		t.Skip("set METASUCHERENGINE_DDG_VQD to a current vqd token for the test query")
	}
	query := strings.TrimSpace(os.Getenv("METASUCHERENGINE_DDG_QUERY"))
	if query == "" {
		query = "golang"
	}

	eng := newDuckDuckGoImages(t, map[string]any{"vqd": token})
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	req, err := eng.Request(ctx, &models.SearchQuery{Query: query, PageNo: 1})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	t.Logf("GET %s", req.URL)
	resp, err := netx.NewClient(config.Outgoing{}).Do(ctx, req)
	if err != nil {
		t.Fatalf("live call: %v", err)
	}
	res, err := eng.Response(ctx, resp, &models.SearchQuery{Query: query, PageNo: 1})
	if err != nil {
		t.Fatalf("live parse (status %d): %v", resp.StatusCode, err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("live endpoint returned %d results, want >= 3", len(res.Results))
	}
	t.Logf("live: %d results, first %q -> %q", len(res.Results), res.Results[0].Title, res.Results[0].URL)
}
