package impl

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// dmhyFixture loads the saved list page from testdata. The file is a real
// capture: GET https://share.dmhy.org/topics/list?keyword=mononoke taken
// 2026-12-27.
func dmhyFixture(t *testing.T, name string) []byte {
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

// testDmhyEngine builds the engine through the registry, so the test also covers
// registration and the settings mapping.
func testDmhyEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{
		Name:       "dmhy",
		Engine:     "dmhy",
		Shortcut:   "dmhy",
		Categories: []string{"files"},
	})
	if err != nil {
		t.Fatalf("engine.New(dmhy): %v", err)
	}
	return eng
}

func TestDmhyInfo(t *testing.T) {
	info := testDmhyEngine(t).Info()
	if info.Key != "dmhy" {
		t.Errorf("key = %q, want %q", info.Key, "dmhy")
	}
	if info.Shortcut != "dmhy" {
		t.Errorf("shortcut = %q, want %q", info.Shortcut, "dmhy")
	}
	if !info.Paging {
		t.Error("paging = false, want true: /topics/list/page/N answers other rows")
	}
	if info.MaxPage != dmhyMaxPage {
		t.Errorf("MaxPage = %d, want %d", info.MaxPage, dmhyMaxPage)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryFiles {
		t.Errorf("categories = %v, want [files]", info.Categories)
	}
}

func TestDmhyRequest(t *testing.T) {
	eng := testDmhyEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "mononoke"})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if req == nil {
		t.Fatal("Request returned nil for page 1")
	}
	if req.Method != "GET" {
		t.Errorf("method = %q, want GET", req.Method)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if u.Scheme != "https" || u.Host != "share.dmhy.org" || u.Path != "/topics/list" {
		t.Errorf("url = %q, want https://share.dmhy.org/topics/list", req.URL)
	}
	if got := u.Query().Get("keyword"); got != "mononoke" {
		t.Errorf("keyword = %q, want mononoke", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "mononoke", PageNo: 2})
	if err != nil {
		t.Fatalf("Request page 2: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("parse request url: %v", err)
	}
	if u.Path != "/topics/list/page/2" {
		t.Errorf("path = %q, want /topics/list/page/2", u.Path)
	}
	if got := u.Query().Get("keyword"); got != "mononoke" {
		t.Errorf("keyword = %q on page 2, want it kept", got)
	}

	req, err = eng.Request(context.Background(), &models.SearchQuery{Query: "mononoke", PageNo: dmhyMaxPage + 1})
	if err != nil {
		t.Fatalf("Request past MaxPage: %v", err)
	}
	if req != nil {
		t.Errorf("Request past MaxPage = %q, want nil", req.URL)
	}
}

func TestDmhyResponse(t *testing.T) {
	eng := testDmhyEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		URL:        "https://share.dmhy.org/topics/list?keyword=mononoke",
		Body:       dmhyFixture(t, "dmhy.html"),
	}
	out, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "mononoke"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}

	// The capture is the real answer to keyword=mononoke: 27 topic rows.
	if len(out.Results) != 27 {
		t.Fatalf("results = %d, want the 27 rows of the fixture", len(out.Results))
	}
	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if !strings.HasPrefix(res.URL, "https://share.dmhy.org/topics/view/") {
			t.Errorf("result %d: url = %q, want the absolute topic page", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d (%s): empty snippet", i, res.URL)
		}
		if got := len([]rune(res.Content)); got > dmhySnippetRunes {
			t.Errorf("result %d: content = %d runes, want <= %d", i, got, dmhySnippetRunes)
		}
		if res.Metadata["size"] == "" {
			t.Errorf("result %d (%s): empty size", i, res.Title)
		}
		if !strings.HasPrefix(res.Metadata["magnet"], "magnet:?xt=urn:btih:") {
			t.Errorf("result %d: magnet = %q", i, res.Metadata["magnet"])
		}
		if res.PublishedDate == nil {
			t.Errorf("result %d (%s): no published date", i, res.Title)
		}
		if res.Engine != eng.Info().Name {
			t.Errorf("result %d: engine = %q, want %q", i, res.Engine, eng.Info().Name)
		}
	}

	first := out.Results[0]
	// The title is the anchor text of the row; the search hit sits inside a
	// <span class="keyword"> that has to be folded in, not treated as markup.
	if !strings.HasPrefix(first.Title, "[SweetSub&VCB-Studio] 物怪剧场版：第二章 火鼠 / Mononoke: The Ashes of Rage") {
		t.Errorf("first title = %q", first.Title)
	}
	if !strings.HasPrefix(first.URL, "https://share.dmhy.org/topics/view/712743_") {
		t.Errorf("first url = %q", first.URL)
	}
	if first.Metadata["size"] != "13.1GB" {
		t.Errorf("first size = %q, want 13.1GB", first.Metadata["size"])
	}
	if first.Metadata["seeders"] != "0" || first.Metadata["leechers"] != "0" {
		t.Errorf("first swarm = %q/%q, want 0/0", first.Metadata["seeders"], first.Metadata["leechers"])
	}
	if first.Metadata["completed"] != "6" {
		t.Errorf("first completed = %q, want 6", first.Metadata["completed"])
	}
	if first.Content != "S 0 · L 0 · 13.1GB · 動畫" {
		t.Errorf("first content = %q", first.Content)
	}
	if got := first.PublishedDate.UTC().Format("2006-01-02T15:04"); got != "2026-02-06T12:41" {
		t.Errorf("first date = %q, want 2026-02-06T12:41", got)
	}
}

// TestDmhyResponseDashCells pins the "-" handling: a tracker that did not answer
// must leave the field empty instead of printing a zero.
func TestDmhyResponseDashCells(t *testing.T) {
	doc := `<html><body><table><tbody>
	  <tr><td>2025/11/21 14:01<span style="display: none;">2025/11/21 14:01</span></td>
	      <td><a href="/topics/list/sort_id/1"><font>動畫</font></a></td>
	      <td class="title"><a href="/topics/view/1_dash.html">Dash <span class="keyword">row</span></a></td>
	      <td><a class="download-arrow arrow-magnet" href="magnet:?xt=urn:btih:QQRX">m</a></td>
	      <td>4.2GB</td>
	      <td><span class="btl_1">-</span></td><td><span class="bts_1">-</span></td>
	      <td>-</td>
	      <td><a href="/topics/list/user_id/1">someone</a></td></tr>
	</tbody></table></body></html>`
	eng := testDmhyEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://share.dmhy.org/topics/list?keyword=x",
		Body:       []byte(doc),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(out.Results))
	}
	res := out.Results[0]
	if res.Title != "Dash row" {
		t.Errorf("title = %q, want the keyword span folded in", res.Title)
	}
	if res.Content != "4.2GB · 動畫" {
		t.Errorf("content = %q, want no swarm numbers", res.Content)
	}
	for _, key := range []string{"seeders", "leechers", "completed"} {
		if _, ok := res.Metadata[key]; ok {
			t.Errorf("metadata %q = %q, want it absent for a dash cell", key, res.Metadata[key])
		}
	}
}

// TestDmhyResponseSkipsRowsWithoutTopicLink keeps the advertisement rows and a
// header row from becoming results.
func TestDmhyResponseSkipsRowsWithoutTopicLink(t *testing.T) {
	doc := `<html><body><table>
	  <thead><tr><th><span class="title">標題</span></th></tr></thead>
	  <tbody>
	    <tr><td>2025/11/21 14:01</td><td>x</td>
	        <td class="title">No anchor at all</td><td>m</td><td>1GB</td>
	        <td>-</td><td>-</td><td>-</td><td>u</td></tr>
	  </tbody></table></body></html>`
	eng := testDmhyEngine(t)
	out, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		URL:        "https://share.dmhy.org/topics/list?keyword=x",
		Body:       []byte(doc),
	}, &models.SearchQuery{Query: "x"})
	if err != nil {
		t.Fatalf("Response: %v", err)
	}
	if len(out.Results) != 0 {
		t.Errorf("results = %d, want 0", len(out.Results))
	}
}
