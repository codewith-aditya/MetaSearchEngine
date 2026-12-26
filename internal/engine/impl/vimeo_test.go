package impl

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// testVimeoEngine builds the engine through its default factory so the test
// asserts against the same metadata the registry sees.
func testVimeoEngine() *vimeo {
	return newVimeoEngine(config.EngineConfig{Name: "vimeo", Engine: "vimeo"})
}

// testVimeoJWT builds a token with the claim layout the anonymous endpoint
// emits (header.payload.signature, exp in seconds). The claims are synthetic so
// the test neither depends on the wall clock nor on a token that expires.
func testVimeoJWT(exp int64) string {
	payload, err := json.Marshal(map[string]any{
		"exp":          exp,
		"user_id":      nil,
		"app_id":       58479,
		"scopes":       "public",
		"team_user_id": nil,
	})
	if err != nil {
		panic(err)
	}
	enc := base64.RawURLEncoding
	header := enc.EncodeToString([]byte(`{"typ":"JWT","alg":"HS256"}`))
	return header + "." + enc.EncodeToString(payload) + ".signature"
}

// TestVimeoInfo pins the contract entry: key, shortcut, category, paging.
func TestVimeoInfo(t *testing.T) {
	info := testVimeoEngine().Info()
	if info.Key != "vimeo" || info.Shortcut != "vm" {
		t.Fatalf("vimeo: key/shortcut = %q/%q, want vimeo/vm", info.Key, info.Shortcut)
	}
	if len(info.Categories) != 1 || info.Categories[0] != models.CategoryVideos {
		t.Fatalf("vimeo: categories = %v, want [videos]", info.Categories)
	}
	if !info.Paging || info.MaxPage < 2 {
		t.Fatalf("vimeo: paging = %v, max page = %d, want paging with several pages",
			info.Paging, info.MaxPage)
	}

	// The init() registration is what a settings entry resolves against.
	registered, err := engine.New(config.EngineConfig{Name: "vimeo", Engine: "vimeo"})
	if err != nil {
		t.Fatalf("vimeo: registry lookup: %v", err)
	}
	if _, ok := registered.(*vimeo); !ok {
		t.Fatalf("vimeo: registry returned %T", registered)
	}
}

// TestVimeoRequest covers both requests the engine can issue: the token
// warm-up when no token is known, and the clip search once one is.
func TestVimeoRequest(t *testing.T) {
	// No token: the only thing the engine can do is mint one.
	cold := testVimeoEngine()
	req, err := cold.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("vimeo: Request without token: %v", err)
	}
	if req.URL != "https://vimeo.com/_next/jwt" {
		t.Fatalf("vimeo: cold request URL = %q, want the token endpoint", req.URL)
	}
	if got := req.Header.Get("X-Requested-With"); got != "XMLHttpRequest" {
		t.Errorf("vimeo: token request X-Requested-With = %q, want XMLHttpRequest", got)
	}

	// A pinned token searches immediately.
	warm := newVimeoEngine(config.EngineConfig{
		Name:   "vimeo",
		Engine: "vimeo",
		Extra:  map[string]any{"jwt": "pinned-token"},
	})
	req, err = warm.Request(context.Background(), &models.SearchQuery{Query: "golang tutorial", PageNo: 1})
	if err != nil {
		t.Fatalf("vimeo: Request with token: %v", err)
	}
	if !strings.HasPrefix(req.URL, "https://api.vimeo.com/search?") {
		t.Fatalf("vimeo: unexpected endpoint %q", req.URL)
	}
	if got := req.Header.Get("Authorization"); got != "jwt pinned-token" {
		t.Errorf("vimeo: Authorization = %q, want %q", got, "jwt pinned-token")
	}
	if got := req.Header.Get("Accept"); got != vimeoAccept {
		t.Errorf("vimeo: Accept = %q, want %q", got, vimeoAccept)
	}
	u, err := url.Parse(req.URL)
	if err != nil {
		t.Fatalf("vimeo: parse request URL: %v", err)
	}
	query := u.Query()
	if got := query.Get("query"); got != "golang tutorial" {
		t.Errorf("vimeo: query = %q, want %q", got, "golang tutorial")
	}
	if got := query.Get("filter_type"); got != "clip" {
		t.Errorf("vimeo: filter_type = %q, want clip", got)
	}
	if got := query.Get("per_page"); got != "20" {
		t.Errorf("vimeo: per_page = %q, want 20", got)
	}
	if got := query.Get("page"); got != "1" {
		t.Errorf("vimeo: page = %q, want 1", got)
	}

	// Page 4 is asked for as page 4.
	req, err = warm.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 4})
	if err != nil {
		t.Fatalf("vimeo: Request page 4: %v", err)
	}
	u, err = url.Parse(req.URL)
	if err != nil {
		t.Fatalf("vimeo: parse request URL: %v", err)
	}
	if got := u.Query().Get("page"); got != "4" {
		t.Errorf("vimeo: page = %q, want 4", got)
	}
}

// TestVimeoToken covers the warm-up response: the token is stored, the run
// contributes no results, and the cached token is reused until it expires.
func TestVimeoToken(t *testing.T) {
	eng := testVimeoEngine()
	fresh := testVimeoJWT(4102444800) // 2100-01-01, never expires during a test run
	body, err := json.Marshal(map[string]string{"token": fresh})
	if err != nil {
		t.Fatalf("vimeo: build token answer: %v", err)
	}

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://vimeo.com/_next/jwt",
	}, &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("vimeo: Response on token answer: %v", err)
	}
	if res == nil || len(res.Results) != 0 {
		t.Fatalf("vimeo: token answer produced results: %v", res)
	}
	if got := eng.credentials(); got != fresh {
		t.Fatalf("vimeo: cached token not reusable (got %q)", got)
	}

	// The next request searches with the cached token instead of minting again.
	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("vimeo: Request after token: %v", err)
	}
	if got := req.Header.Get("Authorization"); got != "jwt "+fresh {
		t.Errorf("vimeo: Authorization = %q, want the cached token", got)
	}

	// An expired token is not reused: the engine mints a new one.
	expired := testVimeoEngine()
	old := testVimeoJWT(946684800) // 2000-01-01
	oldBody, err := json.Marshal(map[string]string{"token": old})
	if err != nil {
		t.Fatalf("vimeo: build expired token answer: %v", err)
	}
	if _, err := expired.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       oldBody,
		URL:        "https://vimeo.com/_next/jwt",
	}, &models.SearchQuery{Query: "golang"}); err != nil {
		t.Fatalf("vimeo: Response on expired token: %v", err)
	}
	if got := expired.credentials(); got != "" {
		t.Errorf("vimeo: expired token still used (%q)", got)
	}
	req, err = expired.Request(context.Background(), &models.SearchQuery{Query: "golang"})
	if err != nil {
		t.Fatalf("vimeo: Request with expired token: %v", err)
	}
	if req.URL != "https://vimeo.com/_next/jwt" {
		t.Errorf("vimeo: request with expired token went to %q", req.URL)
	}

	// A token answer without a token is an error, not a silent no-op.
	if _, err := testVimeoEngine().Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"unexpected":"body"}`),
		URL:        "https://vimeo.com/_next/jwt",
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("vimeo: token answer without a token was not reported as an error")
	}

	// The expiry is read from the exp claim, less the refresh margin.
	if got, want := vimeoTokenExpiry(fresh), time.Unix(4102444800, 0).Add(-vimeoTokenMargin); !got.Equal(want) {
		t.Errorf("vimeo: token expiry = %v, want %v", got, want)
	}
	if got := vimeoTokenExpiry("not-a-jwt"); !got.IsZero() {
		t.Errorf("vimeo: expiry of a malformed token = %v, want zero", got)
	}
}

// TestVimeoResponse parses the saved answer of the exact request the engine
// builds:
// https://api.vimeo.com/search?filter_type=clip&page=1&per_page=20&query=golang
// Captured 2026-12-26 with a desktop Chrome user agent and the anonymous JWT
// https://vimeo.com/_next/jwt mints for logged-out visitors; 20 clips, total 494.
func TestVimeoResponse(t *testing.T) {
	body, err := os.ReadFile("testdata/vimeo.json")
	if err != nil {
		t.Fatalf("vimeo: read fixture: %v", err)
	}

	eng := testVimeoEngine()
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://api.vimeo.com/search?filter_type=clip&query=golang&page=1&per_page=20",
	}
	res, err := eng.Response(context.Background(), resp, &models.SearchQuery{Query: "golang", PageNo: 1})
	if err != nil {
		t.Fatalf("vimeo: Response: %v", err)
	}
	if len(res.Results) < 3 {
		t.Fatalf("vimeo: got %d results, want >= 3", len(res.Results))
	}

	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("vimeo: result %d has an empty title", i)
		}
		if r.URL == "" {
			t.Errorf("vimeo: result %d has an empty URL", i)
		}
		if !strings.HasPrefix(r.URL, "https://vimeo.com/") {
			t.Errorf("vimeo: result %d URL %q is not a vimeo page", i, r.URL)
		}
		if r.Engine != "vimeo" {
			t.Errorf("vimeo: result %d engine = %q, want vimeo", i, r.Engine)
		}
		if !strings.HasPrefix(r.ThumbnailSrc, "https://i.vimeocdn.com/") {
			t.Errorf("vimeo: result %d thumbnail = %q", i, r.ThumbnailSrc)
		}
		if !strings.HasPrefix(r.ImgSrc, "https://i.vimeocdn.com/") {
			t.Errorf("vimeo: result %d poster = %q", i, r.ImgSrc)
		}
		if r.Content == "" {
			t.Errorf("vimeo: result %d has empty content", i)
		}
		if r.Metadata["length"] == "" {
			t.Errorf("vimeo: result %d metadata = %v, want a length", i, r.Metadata)
		}
		if r.PublishedDate == nil {
			t.Errorf("vimeo: result %d has no published date", i)
		}
	}

	// The fixture's first hit: Halihax, 2681 s, released 2014-07-04.
	first := res.Results[0]
	if first.URL != "https://vimeo.com/halihax/james-bowes-intro-to-go" {
		t.Errorf("vimeo: first URL = %q", first.URL)
	}
	if !strings.Contains(first.Title, "GoLang") {
		t.Errorf("vimeo: first title = %q", first.Title)
	}
	if first.Metadata["channel"] != "Halihax" {
		t.Errorf("vimeo: first channel = %q, want Halihax", first.Metadata["channel"])
	}
	if !strings.Contains(first.Content, "44:41") {
		t.Errorf("vimeo: first content = %q, want the 44:41 duration", first.Content)
	}
	if first.PublishedDate == nil || first.PublishedDate.UTC().Format("2006-01-02") != "2014-07-04" {
		t.Errorf("vimeo: first published date = %v, want 2014-07-04", first.PublishedDate)
	}
}

// TestVimeoErrorAndPictures covers the error answer and the picture chooser.
func TestVimeoErrorAndPictures(t *testing.T) {
	eng := testVimeoEngine()
	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"error":"Something strange occurred","developer_message":"The app didn't receive the user's credentials."}`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("vimeo: error answer was not reported as an error")
	}

	if got := vimeoSnippet("short blurb"); got != "short blurb" {
		t.Errorf("vimeo: short snippet = %q, want it unchanged", got)
	}
	long := vimeoSnippet(strings.Repeat("word ", 100))
	if !strings.HasSuffix(long, "…") {
		t.Errorf("vimeo: long snippet = %q, want an ellipsis", long)
	}
	if size := len([]rune(long)); size > 301 {
		t.Errorf("vimeo: long snippet is %d runes, want it bounded", size)
	}
	if cut := strings.TrimSuffix(long, "…"); !strings.HasSuffix(cut, "word") {
		t.Errorf("vimeo: long snippet = %q, want a whole word before the ellipsis", long)
	}

	if _, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       []byte(`{"data":[`),
	}, &models.SearchQuery{Query: "golang"}); err == nil {
		t.Fatal("vimeo: truncated answer was not reported as an error")
	}

	var clip vimeoClip
	if err := json.Unmarshal([]byte(`{"pictures":{"sizes":[
		{"width":100,"link":"https://i.vimeocdn.com/small"},
		{"width":295,"link":"https://i.vimeocdn.com/card"},
		{"width":1280,"link":"https://i.vimeocdn.com/poster"}]}}`), &clip); err != nil {
		t.Fatalf("vimeo: build clip: %v", err)
	}
	if got := vimeoPicture(clip, vimeoThumbnailWidth); got != "https://i.vimeocdn.com/card" {
		t.Errorf("vimeo: thumbnail = %q, want the 295 px size", got)
	}
	if got := vimeoPicture(clip, 5000); got != "https://i.vimeocdn.com/poster" {
		t.Errorf("vimeo: oversized request = %q, want the largest size", got)
	}
	if got := vimeoPicture(vimeoClip{}, 295); got != "" {
		t.Errorf("vimeo: picture of a clipless record = %q, want empty", got)
	}
}

// TestVimeoLive runs the two requests a cold engine needs - mint the anonymous
// token, then search with it - against the live endpoints. It is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that `go test ./...` stays offline and deterministic.
func TestVimeoLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") != "1" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query the live Vimeo API")
	}
	eng := testVimeoEngine()
	client := netx.NewClient(config.Outgoing{})
	q := &models.SearchQuery{Query: "golang tutorial", PageNo: 1}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	var out *engine.Results
	// The first round is the token warm-up: two requests are the documented
	// price of an account-less token.
	for round := 0; round < 3; round++ {
		req, err := eng.Request(ctx, q)
		if err != nil {
			t.Fatalf("vimeo: Request (round %d): %v", round, err)
		}
		resp, err := client.Do(ctx, req)
		if err != nil {
			t.Fatalf("vimeo: live GET %s: %v", req.URL, err)
		}
		out, err = eng.Response(ctx, resp, q)
		if err != nil {
			t.Fatalf("vimeo: Response (round %d): %v", round, err)
		}
		if len(out.Results) > 0 {
			break
		}
	}
	if out == nil || len(out.Results) < 3 {
		t.Fatalf("vimeo: live response gave no usable results after the token warm-up")
	}
	for i, res := range out.Results {
		if res.Title == "" || !strings.HasPrefix(res.URL, "http") {
			t.Fatalf("vimeo: live result %d is incomplete: %+v", i, res)
		}
	}
	t.Logf("vimeo live: %d results, first = %q", len(out.Results), out.Results[0].Title)
}
