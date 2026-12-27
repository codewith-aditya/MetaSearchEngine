package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// knabenFixture loads the saved API answer from testdata. The file is a real
// capture: POST https://api.knaben.org/v1 with
// {"query":"ubuntu","from":0,"size":25,"hide_unsafe":true} taken 2026-12-27.
func knabenFixture(t *testing.T, name string) []byte {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	if len(body) == 0 {
		t.Fatalf("fixture %s is empty", name)
	}
	return body
}

// testKnabenEngine builds the engine through the registry, so the test also
// covers registration and the settings mapping.
func testKnabenEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "knaben",
		Engine:     "knaben",
		Shortcut:   "kbn",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(knaben): %v", err)
	}
	return eng
}

func TestKnabenInfo(t *testing.T) {
	info := testKnabenEngine(t).Info()
	if info.Key != "knaben" {
		t.Errorf("key = %q, want %q", info.Key, "knaben")
	}
	if info.Shortcut != "kbn" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "kbn")
	}
	if !info.Paging {
		t.Error("paging = false, want true: the API takes a from offset")
	}
	if info.MaxPage != knabenMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, knabenMaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestKnabenRequest(t *testing.T) {
	eng := testKnabenEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "POST" {
		t.Errorf("method = %q, want POST", req.Method)
	}
	if req.URL != "https://api.knaben.org/v1" {
		t.Errorf("url = %q, want the API endpoint", req.URL)
	}
	if got := req.Header.Get("Content-Type"); got != "application/json" {
		t.Errorf("content-type = %q, want application/json", got)
	}

	var body knabenRequest
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("request body is not JSON: %v (%s)", err, req.Body)
	}
	if body.Query != "ubuntu" {
		t.Errorf("query = %q, want ubuntu", body.Query)
	}
	if body.From != 0 || body.Size != knabenPerPage {
		t.Errorf("window = from %d size %d, want 0/%d", body.From, body.Size, knabenPerPage)
	}
	// Adult trackers are in the index; a files search must not pull them in.
	if !body.HideUnsafe {
		t.Error("hide_unsafe = false, want true")
	}
	// An empty categories array means "no index" to the API and answers nothing.
	if strings.Contains(string(req.Body), `"categories"`) {
		t.Errorf("body = %s, want no categories field", req.Body)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: 3})
	if err != nil {
		t.Fatalf("Request page 3: %v", err)
	}
	if err := json.Unmarshal(req.Body, &body); err != nil {
		t.Fatalf("page-3 body is not JSON: %v", err)
	}
	if body.From != 2*knabenPerPage {
		t.Errorf("page 3 from = %d, want %d", body.From, 2*knabenPerPage)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "ubuntu", PageNo: knabenMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestKnabenResponse(t *testing.T) {
	eng := testKnabenEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://api.knaben.org/v1",
		Body:       knabenFixture(t, "knaben.json"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "ubuntu"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to the request above: 25 hits.
	if len(out.Results) != 25 {
		t.Fatalf("results = %d, want the 25 hits of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url = %q, want an absolute detail page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > knabenSnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, knabenSnippetRunes)
		}
		if res.Metadata["seeders"] == "" || res.Metadata["size"] == "" {
			t.Errorf("result %d (%s): swarm or size missing: %v", i, res.Title, res.Metadata)
		}
		if !strings.HasPrefix(res.Metadata["magnet"], "magnet:?xt=") {
			t.Errorf("result %d: magnet = %q", i, res.Metadata["magnet"])
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): no published date", i, res.Title)
		}
		// hide_unsafe is what keeps the adult rows out of a files search.
		if strings.HasPrefix(res.Metadata["category"], "XXX") {
			t.Errorf("result %d (%s): adult category %q survived hide_unsafe", i, res.Title, res.Metadata["category"])
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	if first.Title != "Ubuntu" {
		t.Errorf("first title = %q, want Ubuntu", first.Title)
	}
	if first.URL != "https://knaben.xyz/thepiratebay/description.php?id=4947113" {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["seeders"] != "1" || first.Metadata["leechers"] != "0" {
		t.Errorf("first swarm = %q/%q, want 1/0", first.Metadata["seeders"], first.Metadata["leechers"])
	}
	if first.Metadata["size"] != "699.0 MB" {
		t.Errorf("first size = %q, want 699.0 MB", first.Metadata["size"])
	}
	if first.Content != "S 1 · L 0 · 699.0 MB · PC" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02"); got != "2009-06-10" {
		t.Errorf("first date = %q, want 2009-06-10", got)
	}
}

// TestKnabenResponseSkipsRowsWithoutDetails pins the drop path: a hit without a
// detail page cannot be linked to, and one bad row must not cost the others.
func TestKnabenResponseSkipsRowsWithoutDetails(t *testing.T) {
	body := `{"hits":[
	  {"title":"No link","details":"","bytes":10,"seeders":1,"peers":2,"category":"PC"},
	  {"title":"Relative","details":"/view/1","bytes":10,"seeders":1,"peers":2,"category":"PC"},
	  {"title":"Good","details":"https://example.test/view/2","bytes":1048576,"seeders":4,"peers":5,"category":"PC","magnetUrl":"magnet:?xt=urn:btih:abc","date":"2026-01-02T03:04:05Z"}
	],"total":{"relation":"eq","value":1}}`
	eng := testKnabenEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.knaben.org/v1",
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1 usable hit", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "Good" || res.URL != "https://example.test/view/2" {
		t.Errorf("result = %+v, want the Good hit", res)
	}
	if res.Content != "S 4 · L 5 · 1.0 MB · PC" {
		t.Errorf("content = %q", res.Content)
	}
	if res.PublishedDate == nil || res.PublishedDate.UTC().Format("2006-01-02") != "2026-01-02" {
		t.Errorf("date = %v, want 2026-01-02", res.PublishedDate)
	}
}

// TestKnabenResponseNullCounters proves a null seeder count is read as zero
// instead of crashing the parser, and that the live counters back it up.
func TestKnabenResponseNullCounters(t *testing.T) {
	body := `{"hits":[
	  {"title":"Silent","details":"https://example.test/1","bytes":0,"seeders":null,"peers":null,"liveSeeders":7,"livePeers":8,"category":"PC"}
	]}`
	eng := testKnabenEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.knaben.org/v1",
		Body:       []byte(body),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	// The tracker said nothing, so the live counters stand in.
	if out.Results[0].Metadata["seeders"] != "7" || out.Results[0].Metadata["leechers"] != "8" {
		t.Errorf("swarm = %v, want the live counters", out.Results[0].Metadata)
	}
	if out.Results[0].Content != "S 7 · L 8 · PC" {
		t.Errorf("content = %q, want no size for 0 bytes", out.Results[0].Content)
	}
}

// TestKnabenResponseRejectsBrokenJSON keeps an HTML block page from looking like
// an empty search.
func TestKnabenResponseRejectsBrokenJSON(t *testing.T) {
	eng := testKnabenEngine(t)
	_, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://api.knaben.org/v1",
		Body:       []byte(`<html>too many requests</html>`),
	}, &models.SearchQuery{Query: "x"})
	if err == nil {
		t.Fatal("Response on a non-JSON body = nil error, want a parse error")
	}
}
