package search

import (
	"math"
	"reflect"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// engineWeight names a configured engine and the weight settings.yml would
// carry for it.
type engineWeight struct {
	name   string
	weight float64
}

// mergeConfig builds a configuration whose engines: list carries exactly the
// given weights. container.close() reads the weights from there.
func mergeConfig(engines ...engineWeight) *config.Config {
	cfg := config.Default()
	cfg.Engines = make([]config.EngineConfig, 0, len(engines))
	for _, e := range engines {
		weight := e.weight
		cfg.Engines = append(cfg.Engines, config.EngineConfig{
			Name:       e.name,
			Engine:     e.name,
			Categories: []string{models.CategoryGeneral},
			Weight:     &weight,
		})
	}
	return cfg
}

// engineHits is one engine's ordered result list: the index in the slice is
// the position the engine ranked that URL at.
type engineHits struct {
	name string
	urls []string
}

// collect merges the per-engine hit lists and returns the resulting results.
func collect(engines []engineHits, weights ...engineWeight) []models.Result {
	c := newContainer()
	for _, e := range engines {
		results := make([]models.Result, 0, len(e.urls))
		for _, u := range e.urls {
			results = append(results, models.Result{URL: u, Title: "title of " + u})
		}
		c.addAll(results, e.name, 1, models.CategoryGeneral)
	}
	if len(weights) == 0 {
		weights = []engineWeight{{"alpha", 1}, {"beta", 1}, {"gamma", 1}}
	}
	return c.close(mergeConfig(weights...), nil)
}

func scoreOf(t *testing.T, results []models.Result, url string) float64 {
	t.Helper()
	for _, res := range results {
		if res.URL == url {
			return res.Score
		}
	}
	t.Fatalf("result %q not found in %d results", url, len(results))
	return 0
}

func almostEqual(a, b float64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d < 1e-9
}

func TestMergeDuplicateURL(t *testing.T) {
	cfg := mergeConfig(engineWeight{"alpha", 1}, engineWeight{"beta", 1})

	c := newContainer()
	c.addAll([]models.Result{
		{URL: "https://example.com/page", Title: "Short", Content: "short snippet"},
	}, "alpha", 1, models.CategoryGeneral)
	c.addAll([]models.Result{
		{URL: "https://example.com/page", Title: "A much longer title", Content: "a considerably longer snippet"},
	}, "beta", 1, models.CategoryGeneral)

	got := c.close(cfg, nil)
	if len(got) != 1 {
		t.Fatalf("expected the two hits to merge into 1 result, got %d: %+v", len(got), got)
	}

	res := got[0]
	if !reflect.DeepEqual(res.Engines, []string{"alpha", "beta"}) {
		t.Errorf("Engines = %v, want [alpha beta]", res.Engines)
	}
	if !reflect.DeepEqual(res.Positions, []int{1, 1}) {
		t.Errorf("Positions = %v, want [1 1]", res.Positions)
	}
	if res.Title != "A much longer title" {
		t.Errorf("Title = %q, want the longer title", res.Title)
	}
	if res.Content != "a considerably longer snippet" {
		t.Errorf("Content = %q, want the longer snippet", res.Content)
	}
	// weight = 1 (alpha) * 1 (beta) = 1, multiplied by len(positions) = 2;
	// score = 2/1 + 2/1 = 4.
	if !almostEqual(res.Score, 4.0) {
		t.Errorf("Score = %v, want 4.0 (weight 1*1, two positions at 1)", res.Score)
	}
}

func TestMergeScoreFormula(t *testing.T) {
	// The formula is the one documented in ARCHITECTURE.md §5 and implemented
	// by score(): weight = product(engine weights) * len(positions),
	// score = sum(weight / position).
	tests := []struct {
		name    string
		engines []engineHits
		target  string
		want    float64
	}{
		{
			name:    "single engine, weight 1, position 1",
			engines: []engineHits{{"alpha", []string{"https://a.test/1"}}},
			target:  "https://a.test/1",
			want:    1.0,
		},
		{
			name:    "single engine, position 2",
			engines: []engineHits{{"alpha", []string{"https://a.test/x", "https://a.test/2"}}},
			target:  "https://a.test/2",
			want:    0.5,
		},
		{
			name:    "single engine, position 3",
			engines: []engineHits{{"alpha", []string{"https://a.test/x", "https://a.test/y", "https://a.test/3"}}},
			target:  "https://a.test/3",
			want:    1.0 / 3.0,
		},
		{
			// Two engines at positions 1 and 2 merge into one result:
			// weight = 1*1*2 = 2, score = 2/1 + 2/2 = 3.
			name: "two engines, positions 1 and 2, merged",
			engines: []engineHits{
				{"alpha", []string{"https://shared.test/page"}},
				{"beta", []string{"https://b.test/x", "https://shared.test/page"}},
			},
			target: "https://shared.test/page",
			want:   3.0,
		},
		{
			name: "two engines, both first, merged",
			engines: []engineHits{
				{"alpha", []string{"https://shared.test/page"}},
				{"beta", []string{"https://shared.test/page"}},
			},
			target: "https://shared.test/page",
			want:   4.0,
		},
		{
			// Three engines that rank the page 1, 2 and 5 beat a single
			// engine ranking it 1, but agreement is damped:
			// weight = 1 + log2(3) = 2.585, score = 2.585 * (1 + 1/2 + 1/5).
			name: "three engines, positions 1, 2 and 5, merged",
			engines: []engineHits{
				{"alpha", []string{"https://shared.test/page"}},
				{"beta", []string{"https://b.test/x", "https://shared.test/page"}},
				{"gamma", []string{"https://g.test/1", "https://g.test/2", "https://g.test/3", "https://g.test/4", "https://shared.test/page"}},
			},
			target: "https://shared.test/page",
			want:   (1 + math.Log2(3)) * 1.7,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results := collect(tt.engines)
			if got := scoreOf(t, results, tt.target); !almostEqual(got, tt.want) {
				t.Fatalf("score of %q = %v, want %v", tt.target, got, tt.want)
			}
		})
	}
}

func TestMergeScoreUsesEngineWeight(t *testing.T) {
	// weight 0.5 halves a single hit at position 1.
	half := collect(
		[]engineHits{{"alpha", []string{"https://a.test/1"}}},
		engineWeight{"alpha", 0.5},
		engineWeight{"beta", 1},
	)
	if got := scoreOf(t, half, "https://a.test/1"); !almostEqual(got, 0.5) {
		t.Errorf("weighted score = %v, want 0.5", got)
	}

	// Two engines of weight 0.5 both ranking the page first:
	// weight = 0.5*0.5*2 = 0.5, score = 0.5 + 0.5 = 1.0.
	both := collect(
		[]engineHits{
			{"alpha", []string{"https://shared.test/page"}},
			{"beta", []string{"https://shared.test/page"}},
		},
		engineWeight{"alpha", 0.5},
		engineWeight{"beta", 0.5},
	)
	if got := scoreOf(t, both, "https://shared.test/page"); !almostEqual(got, 1.0) {
		t.Errorf("merged weighted score = %v, want 1.0", got)
	}
}

func TestMergeScoresTwoSeparateResults(t *testing.T) {
	// "1 + 0.5": each engine ranks its own hit, so the first result scores 1
	// and the second 0.5 (positions are per engine, not global).
	results := collect([]engineHits{
		{"alpha", []string{"https://a.test/1"}},
		{"beta", []string{"https://b.test/x", "https://b.test/2"}},
	})
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	if got := scoreOf(t, results, "https://a.test/1"); !almostEqual(got, 1.0) {
		t.Errorf("score of the engine's first hit = %v, want 1.0", got)
	}
	if got := scoreOf(t, results, "https://b.test/2"); !almostEqual(got, 0.5) {
		t.Errorf("score of the second hit = %v, want 0.5", got)
	}
}

func TestMergePrefersHTTPS(t *testing.T) {
	tests := []struct {
		name    string
		engines []engineHits
		want    string
	}{
		{
			name: "http first, https second",
			engines: []engineHits{
				{"alpha", []string{"http://example.com/page"}},
				{"beta", []string{"https://example.com/page"}},
			},
			want: "https://example.com/page",
		},
		{
			name: "https first, http second",
			engines: []engineHits{
				{"alpha", []string{"https://example.com/page"}},
				{"beta", []string{"http://example.com/page"}},
			},
			want: "https://example.com/page",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			results := collect(tt.engines)
			if len(results) != 1 {
				t.Fatalf("expected 1 merged result, got %d: %+v", len(results), results)
			}
			if results[0].URL != tt.want {
				t.Fatalf("URL = %q, want %q", results[0].URL, tt.want)
			}
			if len(results[0].Engines) != 2 {
				t.Fatalf("Engines = %v, want both engines", results[0].Engines)
			}
		})
	}
}

func TestMergeTrackingParametersDoNotPreventDedup(t *testing.T) {
	results := collect([]engineHits{
		{"alpha", []string{"https://example.com/page?utm_source=news&fbclid=abc&id=7"}},
		{"beta", []string{"https://example.com/page?id=7"}},
	})
	if len(results) != 1 {
		t.Fatalf("tracking parameters broke deduplication: got %d results (%+v)", len(results), results)
	}
	if !reflect.DeepEqual(results[0].Engines, []string{"alpha", "beta"}) {
		t.Errorf("Engines = %v, want [alpha beta]", results[0].Engines)
	}
	// Trackers are stripped by the plugin pipeline, not the container: the
	// merged URL is still the one the first engine reported.
	if !reflect.DeepEqual(results[0].Positions, []int{1, 1}) {
		t.Errorf("Positions = %v, want [1 1]", results[0].Positions)
	}
}

func TestMergeSameEngineTwiceKeepsOneEngineEntry(t *testing.T) {
	c := newContainer()
	c.addAll([]models.Result{{URL: "https://example.com/page"}}, "alpha", 1, models.CategoryGeneral)
	c.addAll([]models.Result{{URL: "https://example.com/page"}}, "alpha", 1, models.CategoryGeneral)

	got := c.close(mergeConfig(engineWeight{"alpha", 1}), nil)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d", len(got))
	}
	if !reflect.DeepEqual(got[0].Engines, []string{"alpha"}) {
		t.Errorf("Engines = %v, want [alpha] exactly once", got[0].Engines)
	}
	if !reflect.DeepEqual(got[0].Positions, []int{1, 1}) {
		t.Errorf("Positions = %v, want [1 1]", got[0].Positions)
	}
}

func TestMergeSkipsResultsWithoutURL(t *testing.T) {
	c := newContainer()
	c.addAll([]models.Result{
		{Title: "no url"},
		{URL: "https://example.com/page", Title: "with url"},
	}, "alpha", 1, models.CategoryGeneral)

	got := c.close(mergeConfig(engineWeight{"alpha", 1}), nil)
	if len(got) != 1 {
		t.Fatalf("expected 1 result, got %d: %+v", len(got), got)
	}
	if got[0].URL != "https://example.com/page" {
		t.Errorf("URL = %q", got[0].URL)
	}
}

func TestMergeOrderIsScoreDescendingThenURL(t *testing.T) {
	// alpha: b.test/1 at position 1, dup.test/x at position 2.
	// beta:  a.test/1 at position 1, dup.test/x at position 2.
	// dup.test/x merges to positions [2 2] -> weight 2, score 2/2+2/2 = 2.
	// The two single hits both score 1, so the tie is broken by URL.
	results := collect([]engineHits{
		{"alpha", []string{"https://b.test/1", "https://dup.test/x"}},
		{"beta", []string{"https://a.test/1", "https://dup.test/x"}},
	})

	want := []string{"https://dup.test/x", "https://a.test/1", "https://b.test/1"}
	if len(results) != len(want) {
		t.Fatalf("got %d results, want %d: %+v", len(results), len(want), results)
	}
	for i := range want {
		if results[i].URL != want[i] {
			t.Fatalf("result %d = %q, want %q (order: %+v)", i, results[i].URL, want[i], urlsOf(results))
		}
	}
	if !almostEqual(results[0].Score, 2.0) {
		t.Errorf("merged score = %v, want 2.0", results[0].Score)
	}
	for _, res := range results[1:] {
		if !almostEqual(res.Score, 1.0) {
			t.Errorf("tie score of %q = %v, want 1.0", res.URL, res.Score)
		}
	}
}

func urlsOf(results []models.Result) []string {
	out := make([]string, 0, len(results))
	for _, res := range results {
		out = append(out, res.URL)
	}
	return out
}

func TestDedupKey(t *testing.T) {
	tests := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "scheme, www, trailing slash and fragment are normalised",
			url:  "https://www.example.com/a/#frag",
			want: "example.com/a?",
		},
		{
			name: "http is treated as https",
			url:  "http://example.com/a",
			want: "example.com/a?",
		},
		{
			name: "tracking parameters are removed, real ones kept",
			url:  "https://example.com/a?utm_source=1&id=2",
			want: "example.com/a?id=2",
		},
		{
			name: "several tracking parameters are removed",
			url:  "https://example.com/a?utm_source=1&fbclid=2&gclid=3",
			want: "example.com/a?",
		},
		{
			name: "host is lower-cased, path case is kept",
			url:  "https://EXAMPLE.com/Path",
			want: "example.com/Path?",
		},
		{
			name: "query parameters are sorted",
			url:  "https://example.com/a?b=2&a=1",
			want: "example.com/a?a=1&b=2",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DedupKey(tt.url); got != tt.want {
				t.Fatalf("DedupKey(%q) = %q, want %q", tt.url, got, tt.want)
			}
		})
	}

	// The same page reported with and without http/www/trackers collapses.
	if DedupKey("http://www.example.com/a/?utm_source=x&b=1") != DedupKey("https://example.com/a?b=1") {
		t.Errorf("dedup keys differ for the same page:\n %q\n %q",
			DedupKey("http://www.example.com/a/?utm_source=x&b=1"), DedupKey("https://example.com/a?b=1"))
	}
	// Different pages stay apart.
	if DedupKey("https://example.com/a") == DedupKey("https://example.com/b") {
		t.Error("different paths produced the same dedup key")
	}
}
