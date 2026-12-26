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

func newPhotonEngine(t *testing.T) engine.Engine {
	t.Helper()
	eng, err := engine.New(config.EngineConfig{Name: "photon", Engine: "photon"})
	if err != nil {
		t.Fatalf("new photon engine: %v", err)
	}
	return eng
}

func TestPhotonResponseFixture(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("testdata", "photon.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}

	eng := newPhotonEngine(t)
	info := eng.Info()
	if info.Key != "photon" || info.Shortcut != "ph" {
		t.Errorf("info: key=%q shortcut=%q, want photon/ph", info.Key, info.Shortcut)
	}
	if info.Paging {
		t.Error("info: paging must be false")
	}
	if len(info.Categories) != 1 || info.Categories[0] != "map" {
		t.Errorf("info: categories=%v, want [map]", info.Categories)
	}

	q := &models.SearchQuery{Query: "berlin", PageNo: 1}
	resp := &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://photon.komoot.io/api/",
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
			t.Errorf("result %d: url %q is not an openstreetmap.org link", i, res.URL)
		}
		if res.Content == "" {
			t.Errorf("result %d: empty content", i)
		}
		if res.Engine != "photon" {
			t.Errorf("result %d: engine %q, want photon", i, res.Engine)
		}
	}

	first := out.Results[0]
	if first.URL != "https://www.openstreetmap.org/relation/62422" {
		t.Errorf("first result url = %q, want the Berlin relation 62422", first.URL)
	}
	if first.Title != "Berlin" {
		t.Errorf("first result title = %q, want Berlin", first.Title)
	}
	// geometry.coordinates is [lon, lat]; the snippet must show lat first.
	if !strings.Contains(first.Content, "52.51739") || !strings.Contains(first.Content, "13.39513") {
		t.Errorf("first result content %q does not carry lat 52.51739 / lon 13.39513", first.Content)
	}
}

func TestPhotonRequest(t *testing.T) {
	eng := newPhotonEngine(t)

	req, err := eng.Request(context.Background(), &models.SearchQuery{Query: "berlin", PageNo: 1})
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if req == nil {
		t.Fatal("request: nil request")
	}
	for _, want := range []string{
		"https://photon.komoot.io/api/?",
		"q=berlin",
		"limit=10",
	} {
		if !strings.Contains(req.URL, want) {
			t.Errorf("request url %q does not contain %q", req.URL, want)
		}
	}
}

func TestPhotonURL(t *testing.T) {
	cases := []struct {
		name      string
		props     photonProps
		lat, lon  float64
		hasCoords bool
		want      string
	}{
		{"relation letter", photonProps{OSMType: "R", OSMID: 62422}, 52.5, 13.4, true, "https://www.openstreetmap.org/relation/62422"},
		{"node letter", photonProps{OSMType: "N", OSMID: 7}, 0, 0, false, "https://www.openstreetmap.org/node/7"},
		{"way letter", photonProps{OSMType: "W", OSMID: 9}, 0, 0, false, "https://www.openstreetmap.org/way/9"},
		{"spelled out", photonProps{OSMType: "relation", OSMID: 42}, 0, 0, false, "https://www.openstreetmap.org/relation/42"},
		{"no id falls back to coordinates", photonProps{}, 52.51739, 13.39513, true, "https://www.openstreetmap.org/#map=17/52.51739/13.39513"},
		{"nothing usable", photonProps{}, 0, 0, false, ""},
	}
	for _, c := range cases {
		if got := photonURL(c.props, c.lat, c.lon, c.hasCoords); got != c.want {
			t.Errorf("%s: photonURL = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPhotonTitle(t *testing.T) {
	cases := []struct {
		props photonProps
		want  string
	}{
		{photonProps{Name: "Berlin", City: "Berlin"}, "Berlin"},
		{photonProps{HouseNumber: "10", Street: "Downing Street"}, "10 Downing Street"},
		{photonProps{City: "Springfield"}, "Springfield"},
		{photonProps{Country: "Deutschland"}, "Deutschland"},
		{photonProps{OSMValue: "bench"}, "bench"},
		{photonProps{}, ""},
	}
	for _, c := range cases {
		if got := photonTitle(c.props); got != c.want {
			t.Errorf("photonTitle(%+v) = %q, want %q", c.props, got, c.want)
		}
	}
}

// TestPhotonLive talks to the real endpoint; it is skipped unless
// METASUCHERENGINE_LIVE_TESTS=1 so that go test stays offline and deterministic.
func TestPhotonLive(t *testing.T) {
	if os.Getenv("METASUCHERENGINE_LIVE_TESTS") == "" {
		t.Skip("set METASUCHERENGINE_LIVE_TESTS=1 to query photon.komoot.io")
	}

	eng := newPhotonEngine(t)
	q := &models.SearchQuery{Query: "berlin", PageNo: 1}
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
	t.Logf("photon live: %d results, first=%s %q", len(out.Results), out.Results[0].URL, out.Results[0].Title)
}
