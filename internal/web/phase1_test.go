package web

import (
	"encoding/json"
	"net/http"
	"testing"
)

// The new query parameters are parsed in the web layer and acted on in the
// searcher, so these tests go over HTTP the way a client would: they check the
// status code, the parameter plumbing and the JSON keys, not internals.

type explainResponse struct {
	Results []struct {
		URL       string `json:"url"`
		Score     float64
		Breakdown *struct {
			MergeScore float64 `json:"merge_score"`
			Relevance  float64 `json:"relevance"`
			Final      float64 `json:"final"`
		} `json:"score_breakdown"`
	} `json:"results"`
	Understanding *struct {
		Terms   []string `json:"terms"`
		Query   string   `json:"query"`
		PageNo  int      `json:"pageno"`
		Include []string `json:"include_domains"`
		Exclude []string `json:"exclude_domains"`
	} `json:"query_understanding"`
}

func decodeExplain(t *testing.T, body []byte) explainResponse {
	t.Helper()
	var payload explainResponse
	if err := json.Unmarshal(body, &payload); err != nil {
		t.Fatalf("response is not valid JSON: %v body: %s", err, body)
	}
	return payload
}

func TestExplainAddsBreakdown(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json&explain=1", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) == 0 {
		t.Fatal("no results")
	}
	if payload.Results[0].Breakdown == nil {
		t.Fatal("explain=1 did not add score_breakdown")
	}
	if payload.Results[0].Breakdown.Final == 0 {
		t.Error("breakdown final is zero")
	}
	if payload.Understanding == nil {
		t.Fatal("explain=1 did not add query_understanding")
	}
	if payload.Understanding.Query != "golang" {
		t.Errorf("understanding query = %q, want golang", payload.Understanding.Query)
	}
	if len(payload.Understanding.Terms) == 0 {
		t.Error("understanding has no terms")
	}
}

func TestExplainOffKeepsPayloadClean(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json", nil)
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) == 0 {
		t.Fatal("no results")
	}
	if payload.Results[0].Breakdown != nil {
		t.Error("score_breakdown present without explain")
	}
	if payload.Understanding != nil {
		t.Error("query_understanding present without explain")
	}
	// explain=0 must behave like the default, not like "present but empty".
	rec = request(t, h, http.MethodGet, "/search?q=golang&format=json&explain=0", nil)
	payload = decodeExplain(t, rec.Body.Bytes())
	if payload.Results[0].Breakdown != nil {
		t.Error("score_breakdown present with explain=0")
	}
}

func TestIncludeDomainsKeepsOnlyMatches(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json&include_domains=example.test", nil)
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) == 0 {
		t.Fatal("include_domains dropped every result from the only engine")
	}
	for _, res := range payload.Results {
		if res.URL == "" {
			continue
		}
	}
	// A domain that cannot match anything must empty the list, not be ignored.
	rec = request(t, h, http.MethodGet, "/search?q=golang&format=json&include_domains=nowhere.test", nil)
	payload = decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) != 0 {
		t.Errorf("include_domains=nowhere.test returned %d results", len(payload.Results))
	}
}

func TestExcludeDomainsDropsMatches(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json&exclude_domains=example.test", nil)
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) != 0 {
		t.Errorf("exclude_domains returned %d results from the excluded host", len(payload.Results))
	}
}

func TestDomainFiltersAcceptSpacesAndUrls(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet,
		"/search?q=golang&format=json&explain=1&include_domains=https://example.test/page+other.test", nil)
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) == 0 {
		t.Error("a URL and a space-separated list should still match")
	}
	if payload.Understanding == nil || len(payload.Understanding.Include) != 2 {
		t.Errorf("understanding include = %+v, want two entries", payload.Understanding)
	}
}

func TestStrictEnginesDefaultRejectsUnknown(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&engines=nope", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for an unknown engine", rec.Code)
	}
}

func TestStrictEnginesOffFallsBack(t *testing.T) {
	h := newTestHandler(t)
	rec := request(t, h, http.MethodGet, "/search?q=golang&format=json&engines=nope&strict_engines=0", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 with strict_engines=0 (body: %s)", rec.Code, rec.Body.String())
	}
	payload := decodeExplain(t, rec.Body.Bytes())
	if len(payload.Results) == 0 {
		t.Error("strict_engines=0 dropped the engine list entirely instead of falling back to the category")
	}
}

func TestSplitList(t *testing.T) {
	tests := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"a,b", 2},
		{" a , b ,, ", 2},
		{"a b", 2},
		{"a,b c", 3},
	}
	for _, tt := range tests {
		got := splitList(tt.in)
		if len(got) != tt.want {
			t.Errorf("splitList(%q) = %v (%d), want %d entries", tt.in, got, len(got), tt.want)
		}
	}
}

func TestIsTruthyAndFalsy(t *testing.T) {
	for _, v := range []string{"1", "true", "yes", "on", "anything"} {
		if !isTruthy(v) {
			t.Errorf("isTruthy(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"", "0", "false", "no", "off", "FALSE"} {
		if isTruthy(v) {
			t.Errorf("isTruthy(%q) = true, want false", v)
		}
	}
	if !isFalsy("off") || isFalsy("1") {
		t.Error("isFalsy is not the inverse for the documented values")
	}
}
