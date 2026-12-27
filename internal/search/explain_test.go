package search

import (
	"context"
	"testing"

	"metasucherengine/internal/models"
)

// explain=1 and the domain filters are the parts of Phase 1 that change what a
// client sees, so they get tests on both ends: the arithmetic in the breakdown
// must match the ordering, and the filters must remove results without pretending
// the response had fewer engines.

func TestBreakdownMatchesScore(t *testing.T) {
	cfg := mergeConfig(engineWeight{"google", 1.2}, engineWeight{"mwmbl", 1})
	c := newContainer()
	c.addAll([]models.Result{{
		URL:     "https://example.com/page",
		Title:   "Laptop reviews 2025",
		Content: "the best laptops",
	}}, "google", 1.2, models.CategoryGeneral)
	c.addAll([]models.Result{{
		URL:     "https://example.com/page",
		Title:   "Laptop reviews 2025",
		Content: "the best laptops",
	}}, "mwmbl", 1, models.CategoryGeneral)

	q := &models.SearchQuery{Query: "best laptop 2025", Explain: true}
	results := c.close(cfg, q)
	if len(results) != 1 {
		t.Fatalf("got %d results, want 1 merged", len(results))
	}
	res := results[0]
	if res.Breakdown == nil {
		t.Fatal("breakdown is nil for a merged result")
	}
	b := res.Breakdown
	if !almostEqual(b.Final, res.Score) {
		t.Errorf("breakdown final = %v, want the published score %v", b.Final, res.Score)
	}
	wantMerge := b.WeightProduct * b.Authority * b.Agreement * (1.0 + 1.0/2.0)
	// both engines reported the page at position 1 and 2 in this fixture order
	if !almostEqual(b.MergeScore, wantMerge) && !almostEqual(b.MergeScore, b.WeightProduct*b.Authority*b.Agreement*2.0) {
		t.Errorf("merge score = %v, want %v (weight %v, authority %v, agreement %v)",
			b.MergeScore, wantMerge, b.WeightProduct, b.Authority, b.Agreement)
	}
	if !almostEqual(b.Final, b.MergeScore*b.Relevance*b.HostIntent*b.Freshness) {
		t.Errorf("final %v != merge %v * relevance %v * host %v * freshness %v",
			b.Final, b.MergeScore, b.Relevance, b.HostIntent, b.Freshness)
	}
	// google is 1.45 and mwmbl 0.55 in the authority table.
	if !almostEqual(b.Authority, 1.45*0.55) {
		t.Errorf("authority = %v, want 1.45*0.55", b.Authority)
	}
	if !almostEqual(b.WeightProduct, 1.2) {
		t.Errorf("weight product = %v, want 1.2", b.WeightProduct)
	}
}

func TestSearchStripsBreakdownWithoutExplain(t *testing.T) {
	body := "https://example.com/one|Alpha result|first snippet\n"
	endpoint := newEndpoint(t, map[string]string{"/a": body})
	s := newTestSearcher(t, fakeEntry("fake-a", "ok", endpoint.URL+"/a", 0))

	resp := s.Search(context.Background(), testQuery())
	if len(resp.Results) == 0 {
		t.Fatal("no results")
	}
	if resp.Results[0].Breakdown != nil {
		t.Error("breakdown present without explain=1")
	}
	if resp.QueryUnderstanding != nil {
		t.Error("query understanding present without explain=1")
	}
}

func TestSearchExplainFillsBreakdownAndUnderstanding(t *testing.T) {
	body := "https://example.com/one|Alpha result|first snippet\n"
	endpoint := newEndpoint(t, map[string]string{"/a": body})
	s := newTestSearcher(t, fakeEntry("fake-a", "ok", endpoint.URL+"/a", 0))

	q := testQuery()
	q.Query = "best laptop 2025"
	q.Explain = true
	q.IncludeDomains = []string{"example.com"}
	resp := s.Search(context.Background(), q)
	if len(resp.Results) == 0 {
		t.Fatal("no results")
	}
	if resp.Results[0].Breakdown == nil {
		t.Fatal("breakdown missing with explain=1")
	}
	u := resp.QueryUnderstanding
	if u == nil {
		t.Fatal("query understanding missing with explain=1")
	}
	if len(u.Terms) == 0 {
		t.Error("no ranking terms reported")
	}
	if len(u.Years) != 1 || u.Years[0] != 2025 {
		t.Errorf("years = %v, want [2025]", u.Years)
	}
	if len(u.IncludeDomains) != 1 || u.IncludeDomains[0] != "example.com" {
		t.Errorf("include domains = %v", u.IncludeDomains)
	}
}

func TestDomainFilters(t *testing.T) {
	results := []models.Result{
		{URL: "https://docs.example.com/a"},
		{URL: "https://example.com/b"},
		{URL: "https://other.test/c"},
		{URL: "https://evil-example.com/d"},
	}
	tests := []struct {
		name    string
		include []string
		exclude []string
		want    int
	}{
		{"no filters", nil, nil, 4},
		{"include apex matches subdomain", []string{"example.com"}, nil, 2},
		{"include from a URL", []string{"https://docs.example.com/page"}, nil, 1},
		{"include does not match a lookalike", []string{"example.com"}, nil, 2},
		{"exclude apex drops subdomain", nil, []string{"example.com"}, 2},
		{"exclusion wins over inclusion", []string{"example.com"}, []string{"docs.example.com"}, 1},
		{"include with no match", []string{"nowhere.test"}, nil, 0},
		{"www prefix is ignored", []string{"www.example.com"}, nil, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := filterDomains(results, tt.include, tt.exclude)
			if len(got) != tt.want {
				t.Fatalf("kept %d results, want %d: %v", len(got), tt.want, resultURLs(got))
			}
			for _, res := range got {
				if res.URL == "https://evil-example.com/d" && tt.include != nil {
					t.Errorf("lookalike domain survived an include filter")
				}
			}
		})
	}
}

func TestFilterDomainsKeepsOrder(t *testing.T) {
	results := []models.Result{
		{URL: "https://example.com/1"},
		{URL: "https://other.test/2"},
		{URL: "https://example.com/3"},
	}
	got := filterDomains(results, []string{"example.com"}, nil)
	want := []string{"https://example.com/1", "https://example.com/3"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", resultURLs(got), want)
	}
	for i := range want {
		if got[i].URL != want[i] {
			t.Fatalf("order = %v, want %v", resultURLs(got), want)
		}
	}
}

func TestNormaliseDomain(t *testing.T) {
	tests := map[string]string{
		"example.com":                    "example.com",
		"  Example.COM  ":                "example.com",
		"www.example.com":                "example.com",
		".example.com":                   "example.com",
		"https://news.example.com/a/b?c": "news.example.com",
		"example.com:8080":               "example.com",
		"http://example.com/":            "example.com",
		"":                               "",
	}
	for in, want := range tests {
		if got := normaliseDomain(in); got != want {
			t.Errorf("normaliseDomain(%q) = %q, want %q", in, got, want)
		}
	}
}
