package impl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

func newOpenStreetMapEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "openstreetmap", Engine: "openstreetmap"})
	if err != nil {
		t.Fatalf("new openstreetmap engine: %v", err)
	}
	return eng
}

func TestOpenStreetMapResponseFixture(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "openstreetmap.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newOpenStreetMapEngine(t)
	info := eng.Info()
	if info.Key != "openstreetmap" || info.Shortcut != "osm" {
		t.Errorf("info: key=%q shortcut=%q, want openstreetmap/osm", info.Key, info.Shortcut)
	}
	if info.Paging {
		t.Error("info: paging must be false")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "map" {
		t.Errorf("info: categories=%v, want [map]", info.Categories)
	}

	q := &models.SearchQuery{Query: "victoria", PageNo: 1}
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://nominatim.openstreetmap.org/search",
	}

	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("results: got %d, want >= 3", len(out.Results))
	}

	for i, res := range out.Results {
		if res.Title == "" {
			t.Errorf("result %d: empty title", i)
		}
		if res.URL == "" {
			t.Errorf("result %d: empty url", i)
		}
		if !strings.HasPrefix(res.URL, "http") {
			t.Errorf("result %d: url %q does not start with http", i, res.URL)
		}
		if !strings.HasPrefix(res.URL, "https://www.openstreetmap.org/") {
			t.Errorf("result %d: url %q is not an openstreetmap.org object", i, res.URL)
		}
		// /R/123 style links are 404s on openstreetmap.org, the spelled out
		// osm_type is what the site accepts.
		if !strings.Contains(res.URL, "/node/") && !strings.Contains(res.URL, "/way/") && !strings.Contains(res.URL, "/relation/") {
			t.Errorf("result %d: url %q does not use node/way/relation", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if res.Engine != "openstreetmap" {
			t.Errorf("result %d: engine %q, want openstreetmap", i, res.Engine)
		}
	}

	first := out.Results[0]
	if first.URL != "https://www.openstreetmap.org/relation/2316741" {
		t.Errorf("first result url = %q, want the Victoria relation", first.URL)
	}
	if first.Title != "Victoria" {
		t.Errorf("first result title = %q, want Victoria", first.Title)
	}
	if !strings.Contains(first.Content, "52.") && !strings.Contains(first.Content, "-36.") {
		t.Errorf("first result content %q does not carry the coordinates", first.Content)
	}
}

func TestOpenStreetMapRequest(t *testing.T) {
	eng := newOpenStreetMapEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "victoria", PageNo: 1})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if req == nil {
		t.Fatal("request: nil request")
	}
	for _, want := range []string{
		"https://nominatim.openstreetmap.org/search?",
		"q=victoria",
		"format=jsonv2",
		"addressdetails=1",
	} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("request url %q does not contain %q", req.URL, want)
		}
	}
	// Nominatim's policy requires a descriptive agent; the browser identities
	// netx rotates are refused.
	ua := req.Header.Get("User-Agent")
	if !strings.HasPrefix(ua, "metasucherengine/") {
		t.Errorf("user agent = %q, want a descriptive metasucherengine agent", ua)
	}
	if req.Header.Get("Accept") != "application/json" {
		t.Errorf("accept = %q, want application/json", req.Header.Get("Accept"))
	}
}

func TestNominatimURL(t *testing.T) {
	cases := []struct {
		osmType string
		osmID   int64
		want    string
	}{
		{"relation", 62422, "https://www.openstreetmap.org/relation/62422"},
		{"node", 7, "https://www.openstreetmap.org/node/7"},
		{"way", 42, "https://www.openstreetmap.org/way/42"},
		{"Relation", 42, "https://www.openstreetmap.org/relation/42"},
		{"", 42, ""},
		{"relation", 0, ""},
	}
	for _, c := range cases {
		if got := nominatimURL(c.osmType, c.osmID); got != c.want {
			t.Errorf("nominatimURL(%q, %d) = %q, want %q", c.osmType, c.osmID, got, c.want)
		}
	}
}

// TestOpenStreetMapResponseDenied keeps the "Access denied" policy page from
// being reported as a JSON syntax error.
func TestOpenStreetMapResponseDenied(t *testing.T) {
	eng := newOpenStreetMapEngine(t)
	resp := &netx.Response{
		StatusCode: 200,
		Body:       []byte("Access denied. See https://operations.osmfoundation.org/policies/nominatim/"),
		URL:        "https://nominatim.openstreetmap.org/search",
	}
	_, err := eng.Response(context.Background(), resp, &models.SearchQuery{})
	if err == nil {
		t.Fatal("response: expected an error for the access denied page")
	}
	if !strings.Contains(err.Error(), "access denied") {
		t.Errorf("error = %v, want an access denied message", err)
	}
}

// TestOpenStreetMapLive talks to the real endpoint; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestOpenStreetMapLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query nominatim.openstreetmap.org")
	}

	eng := newOpenStreetMapEngine(t)
	q := &models.SearchQuery{Query: "victoria", PageNo: 1}
	req, err := eng.Request(context.Background(), q)
	if err != nil {
		t.Fatalf("request: %v", err)
	}

	client := netx.NewClient(config.Outgoing{RequestTimeout: 20, MaxRequestTimeout: 20})
	resp, err := client.Do(context.Background(), req)
	if err != nil {
		t.Fatalf("live fetch: %v", err)
	}

	out, err := eng.Response(context.Background(), resp, q)
	if err != nil {
		t.Fatalf("response: %v", err)
	}
	if len(out.Results) < 3 {
		t.Fatalf("live results: got %d, want >= 3", len(out.Results))
	}
	t.Logf("openstreetmap live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
