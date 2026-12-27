package search

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"metasucherengine/internal/models"
)

// capResults is the only thing standing between a 334-result fan-out and a
// response nobody wants to parse, so the boundaries get pinned here: the cap
// trims the tail, never reorders, and treats a missing/zero limit as "no cap"
// so a hand-written config cannot blank the page.

func capFixture(n int) []models.Result {
	out := make([]models.Result, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, models.Result{
			URL:     fmt.Sprintf("https://example.com/%d", i),
			Title:   fmt.Sprintf("result %d", i),
			Engines: []string{"fake"},
		})
	}
	return out
}

func TestCapResultsTrimsTail(t *testing.T) {
	in := capFixture(334)
	got := capResults(in, 100)
	if len(got) != 100 {
		t.Fatalf("len = %d, want 100", len(got))
	}
	if got[0].URL != in[0].URL || got[99].URL != in[99].URL {
		t.Fatalf("cap reordered or shifted results: first %q last %q", got[0].URL, got[99].URL)
	}
	if len(in) != 334 {
		t.Fatalf("cap mutated the input slice: len = %d, want 334", len(in))
	}
}

func TestCapResultsUnderLimit(t *testing.T) {
	in := capFixture(7)
	got := capResults(in, 100)
	if len(got) != 7 {
		t.Fatalf("len = %d, want 7", len(got))
	}
}

func TestCapResultsExactLimit(t *testing.T) {
	in := capFixture(100)
	if got := capResults(in, 100); len(got) != 100 {
		t.Fatalf("len = %d, want 100", len(got))
	}
}

func TestCapResultsDisabled(t *testing.T) {
	in := capFixture(250)
	for _, limit := range []int{0, -1} {
		if got := capResults(in, limit); len(got) != len(in) {
			t.Fatalf("limit %d: len = %d, want %d (no cap)", limit, len(got), len(in))
		}
	}
}

func TestCapResultsEmpty(t *testing.T) {
	if got := capResults(nil, 100); len(got) != 0 {
		t.Fatalf("len = %d, want 0", len(got))
	}
}

// TestSearchAppliesPerPageCap drives the cap through a real search: two engines
// answer with 60 hits each, the config keeps 25, and the response must report
// both numbers so a client can say "showing 25 of 120".
func TestSearchAppliesPerPageCap(t *testing.T) {
	var body strings.Builder
	for i := 0; i < 60; i++ {
		fmt.Fprintf(&body, "https://example.com/%d|title %d\n", i, i)
	}
	endpoint := newEndpoint(t, map[string]string{"/a": body.String()})

	s := newTestSearcher(t,
		fakeEntry("fake-a", "ok", endpoint.URL+"/a", 0),
		fakeEntry("fake-b", "ok", endpoint.URL+"/a", 0),
	)
	s.cfg.Search.ResultsPerPage = 25

	resp := s.Search(context.Background(), testQuery())
	if resp == nil {
		t.Fatal("search returned no response")
	}
	if len(resp.Results) != 25 {
		t.Fatalf("len(results) = %d, want 25", len(resp.Results))
	}
	if resp.ResultsReturned != 25 {
		t.Errorf("results_returned = %d, want 25", resp.ResultsReturned)
	}
	if resp.NumberOfResults < 60 {
		t.Fatalf("number_of_results = %d, want the full merged count (>= 60)", resp.NumberOfResults)
	}
	if len(resp.Results) > resp.NumberOfResults {
		t.Errorf("returned %d results but reported only %d found", len(resp.Results), resp.NumberOfResults)
	}
}
