package search

import (
	"math"
	"testing"
	"time"

	"metasucherengine/internal/models"
)

// These tests pin the relevance pass: the five signals that decide whether a
// merged result deserves the top of the answer. They are table tests on purpose —
// each number is a product decision, so changing one should require changing a
// test and reading the comment that explains why.

func TestAuthorityTiers(t *testing.T) {
	tests := []struct {
		engine string
		want   float64
	}{
		{"google", 1.45},
		{"Google", 1.45}, // engine names are matched case-insensitively
		{"bing", 1.35},
		{"mwmbl", 0.55},
		{"rawweb", 0.5},
		{"some new adapter", 1}, // absent from the table means neutral
	}
	for _, tt := range tests {
		if got := authority(tt.engine); got != tt.want {
			t.Errorf("authority(%q) = %v, want %v", tt.engine, got, tt.want)
		}
	}

	// The tiers exist so a big index outranks a tiny one at the same position.
	if authority("google") <= authority("seznam") {
		t.Error("google must outrank seznam")
	}
	if authority("seznam") <= authority("mwmbl") {
		t.Error("a working index must outrank mwmbl")
	}
}

func TestAgreementFactor(t *testing.T) {
	tests := []struct {
		positions int
		want      float64
	}{
		{0, 1}, // defensive: a result with no recorded position counts once
		{1, 1},
		{2, 2},
		{3, 1 + math.Log2(3)},
		{4, 3},
	}
	for _, tt := range tests {
		if got := agreementFactor(tt.positions); !almostEqual(got, tt.want) {
			t.Errorf("agreementFactor(%d) = %v, want %v", tt.positions, got, tt.want)
		}
	}
	// Damping is the point: four engines agreeing must be worth less than the
	// SearXNG multiplier of 4.
	if agreementFactor(4) >= 4 {
		t.Error("agreement must be damped below the raw engine count")
	}
}

func TestRelevanceTermsDropsStopwords(t *testing.T) {
	q := &models.SearchQuery{Query: "Best Laptops 2025 for Programming", Raw: "!g Best Laptops 2025 for Programming"}
	got := relevanceTerms(q)
	want := []string{"laptops", "2025", "programming"}
	if len(got) != len(want) {
		t.Fatalf("terms = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("terms = %v, want %v", got, want)
		}
	}
	if terms := relevanceTerms(nil); terms != nil {
		t.Errorf("relevanceTerms(nil) = %v, want nil", terms)
	}
	if terms := relevanceTerms(&models.SearchQuery{Query: "the and for"}); len(terms) != 0 {
		t.Errorf("all-stopword query produced %v, want none", terms)
	}
}

func TestTermVariants(t *testing.T) {
	tests := []struct {
		in   string
		want []string
	}{
		{"laptops", []string{"laptops", "laptop"}},
		{"boxes", []string{"boxes", "box", "boxe"}},
		{"caching", []string{"caching", "cach"}},
		{"go", []string{"go"}}, // too short to trim
	}
	for _, tt := range tests {
		got := termVariants(tt.in)
		if len(got) != len(tt.want) {
			t.Fatalf("termVariants(%q) = %v, want %v", tt.in, got, tt.want)
		}
		for i := range tt.want {
			if got[i] != tt.want[i] {
				t.Fatalf("termVariants(%q) = %v, want %v", tt.in, got, tt.want)
			}
		}
	}

	// A plural query word matches the singular on the page and vice versa.
	if !termMatches("the best laptop of the year", "laptops") {
		t.Error("plural query word must match the singular page word")
	}
	if !termMatches("cached pages and proxies", "cache") {
		t.Error("query word must match its inflected page word")
	}
	if termMatches("quantum computing", "laptops") {
		t.Error("unrelated text matched")
	}
}

func TestTermCoverageCountsTitleSeparately(t *testing.T) {
	res := &models.Result{
		URL:     "https://example.com/laptop-review",
		Title:   "Laptop reviews 2025",
		Content: "the best programming machines",
	}
	matched, inTitle := termCoverage([]string{"laptops", "2025", "programming", "quantum"}, res)
	if matched != 3 {
		t.Errorf("matched = %d, want 3", matched)
	}
	if inTitle != 2 {
		t.Errorf("inTitle = %d, want 2 (laptops via stem, 2025)", inTitle)
	}
	if matched, inTitle := termCoverage(nil, res); matched != 0 || inTitle != 0 {
		t.Errorf("no terms matched %d/%d, want 0/0", matched, inTitle)
	}
}

func TestRelevanceBoost(t *testing.T) {
	res := &models.Result{URL: "https://example.com/x", Title: "laptop reviews"}
	tests := []struct {
		name  string
		terms []string
		want  float64
	}{
		{"no terms", nil, 1},
		{"nothing matches", []string{"quantum"}, 0.35},
		{"full coverage", []string{"laptop"}, 1.2},
		{"half coverage", []string{"laptop", "quantum"}, 0.95},
	}
	for _, tt := range tests {
		if got := relevanceBoost(tt.terms, res); !almostEqual(got, tt.want) {
			t.Errorf("%s: boost = %v, want %v", tt.name, got, tt.want)
		}
	}

	// A title that carries nearly every term is worth more than a snippet hit.
	titled := &models.Result{Title: "laptop review 2025", URL: "https://example.com/a"}
	snippet := &models.Result{Title: "something else", Content: "laptop review 2025"}
	terms := []string{"laptop", "review", "2025"}
	if relevanceBoost(terms, titled) <= relevanceBoost(terms, snippet) {
		t.Errorf("title coverage (%v) must beat snippet coverage (%v)",
			relevanceBoost(terms, titled), relevanceBoost(terms, snippet))
	}
}

func TestHostAdjustment(t *testing.T) {
	tests := []struct {
		name  string
		query string
		url   string
		want  float64
	}{
		{"dictionary for a product query", "best laptop 2025", "https://www.merriam-webster.com/dictionary/laptop", 0.55},
		{"dictionary for a definition query", "laptop meaning", "https://www.merriam-webster.com/dictionary/laptop", 1},
		{"wiktionary for a translation query", "translate laptop", "https://en.wiktionary.org/wiki/laptop", 1},
		{"archived page", "golang scheduler", "https://web.archive.org/web/2020/https://example.com/a", 0.6},
		{"archived page, asked for it", "golang archive snapshot", "https://web.archive.org/web/2020/https://example.com/a", 1},
		{"ordinary host", "golang scheduler", "https://go.dev/doc/", 1},
		{"unparsable url", "golang", "::::", 1},
	}
	for _, tt := range tests {
		res := &models.Result{URL: tt.url, Title: tt.query}
		if got := hostAdjustment(tt.query, res); !almostEqual(got, tt.want) {
			t.Errorf("%s: hostAdjustment = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestFreshnessBoost(t *testing.T) {
	now := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	date := func(y int) *time.Time {
		d := time.Date(y, 6, 1, 0, 0, 0, 0, time.UTC)
		return &d
	}
	tests := []struct {
		name  string
		query string
		dated *time.Time
		want  float64
	}{
		{"no year in the query", "golang scheduler", date(2015), 1},
		{"same year", "best laptop 2025", date(2025), 1.25},
		{"year either side", "best laptop 2025", date(2026), 1.25},
		{"stale for a dated query", "best laptop 2025", date(2015), 0.85},
		{"undated", "best laptop 2025", nil, 0.92},
		{"future year is a product name", "best laptop 2035", nil, 1},
		{"year before", "best laptop 2025", date(2024), 1.25},
		{"outside the window but recent", "best laptop 2025", date(2022), 1.05},
		{"older than the window", "best laptop 2025", date(2019), 0.85},
	}
	for _, tt := range tests {
		res := &models.Result{PublishedDate: tt.dated}
		if got := freshnessBoost(tt.query, res, now); !almostEqual(got, tt.want) {
			t.Errorf("%s: freshnessBoost = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestQueryYears(t *testing.T) {
	if got := queryYears("best laptop 2025"); len(got) != 1 || got[0] != 2025 {
		t.Errorf("queryYears = %v, want [2025]", got)
	}
	if got := queryYears("mp3 player 1999 vs 2024"); len(got) != 2 {
		t.Errorf("queryYears = %v, want two years", got)
	}
	if got := queryYears("python 3.12"); len(got) != 0 {
		t.Errorf("queryYears = %v, want none (3.12 is a version)", got)
	}
}

func TestDiversifyDemotesRepeats(t *testing.T) {
	results := []models.Result{
		{URL: "https://a.test/1", Title: "a1"},
		{URL: "https://a.test/2", Title: "a2"},
		{URL: "https://a.test/3", Title: "a3"},
		{URL: "https://b.test/1", Title: "b1"},
	}
	got := diversify(results, 4, 2)
	urls := resultURLs(got)
	want := []string{"https://a.test/1", "https://a.test/2", "https://b.test/1", "https://a.test/3"}
	if len(urls) != len(want) {
		t.Fatalf("got %d results, want %d: %v", len(urls), len(want), urls)
	}
	for i := range want {
		if urls[i] != want[i] {
			t.Fatalf("order = %v, want %v", urls, want)
		}
	}
}

func TestDiversifyKeepsEverything(t *testing.T) {
	results := make([]models.Result, 0, 40)
	for i := 0; i < 40; i++ {
		host := "a.test"
		if i%2 == 1 {
			host = "b.test"
		}
		results = append(results, models.Result{URL: "https://" + host + "/x" + string(rune('a'+i))})
	}
	for _, tt := range []struct {
		name      string
		window    int
		perDomain int
	}{
		{"cap on", 10, 2},
		{"cap off", 10, 0},
		{"window larger than the list", 100, 2},
	} {
		got := diversify(results, tt.window, tt.perDomain)
		if len(got) != len(results) {
			t.Errorf("%s: diversify lost results: %d of %d", tt.name, len(got), len(results))
		}
	}
}

// TestRankingDemotesDictionaryPage is the failure this pass exists to fix: three
// small indexes agree on a dictionary page while Google ranks a real review
// first. Before the pass, agreement (weight 3) buried the review; now the
// authority tiers, the damped agreement and the host rule all point the same way.
func TestRankingDemotesDictionaryPage(t *testing.T) {
	c := newContainer()
	c.addAll([]models.Result{{
		URL:     "https://www.merriam-webster.com/dictionary/laptop",
		Title:   "Laptop Definition & Meaning",
		Content: "a portable computer",
	}}, "mwmbl", 1, models.CategoryGeneral)
	c.addAll([]models.Result{{
		URL:     "https://www.merriam-webster.com/dictionary/laptop",
		Title:   "Laptop Definition & Meaning",
		Content: "a portable computer",
	}}, "rightdao", 1, models.CategoryGeneral)
	c.addAll([]models.Result{{
		URL:     "https://www.merriam-webster.com/dictionary/laptop",
		Title:   "Laptop Definition & Meaning",
		Content: "a portable computer",
	}}, "fynd", 1, models.CategoryGeneral)
	c.addAll([]models.Result{{
		URL:     "https://www.laptopmag.com/best-laptops-2025",
		Title:   "The best laptops 2025: tested and ranked",
		Content: "Our picks for the best laptops this year.",
	}}, "google", 1, models.CategoryGeneral)

	cfg := mergeConfig(
		engineWeight{"mwmbl", 1},
		engineWeight{"rightdao", 1},
		engineWeight{"fynd", 1},
		engineWeight{"google", 1},
	)
	results := c.close(cfg, &models.SearchQuery{Query: "best laptop 2025"})
	if len(results) != 2 {
		t.Fatalf("got %d results, want 2", len(results))
	}
	if results[0].URL != "https://www.laptopmag.com/best-laptops-2025" {
		t.Fatalf("top result = %q, want the review, not the dictionary page", results[0].URL)
	}
	if results[0].Score <= results[1].Score {
		t.Errorf("review scored %v, dictionary page %v: the review must win", results[0].Score, results[1].Score)
	}
}
