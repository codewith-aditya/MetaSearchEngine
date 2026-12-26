package suggest

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// fakeSource is an engine whose suggestion endpoint is a loopback server, so
// the service's real HTTP path (client, timeout, parse) is exercised.
type fakeSource struct {
	*engine.Base
	endpoint string
	weight   float64
	hits     atomic.Int64
}

func newFakeSource(t *testing.T, name string, payload string, weight float64) *fakeSource {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, payload)
	}))
	t.Cleanup(srv.Close)

	f := &fakeSource{endpoint: srv.URL, weight: weight}
	f.Base = engine.NewBase(config.EngineConfig{
		Name:       name,
		Engine:     "fakesuggest",
		Categories: []string{"general"},
	}, engine.Info{Name: name, Key: "fakesuggest", Weight: weight})
	return f
}

func (f *fakeSource) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	f.hits.Add(1)
	return netx.NewRequest(http.MethodGet, f.endpoint+"?q="+q.Query), nil
}

func (f *fakeSource) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return engine.ParseOpenSearchSuggestions(resp.Body)
}

// newService builds a service over the given fakes.
func newService(t *testing.T, cfg *config.Config, sources ...*fakeSource) *Service {
	t.Helper()
	engines := make([]engine.Engine, 0, len(sources))
	for _, s := range sources {
		engines = append(engines, s)
	}
	return New(cfg, engines, nil)
}

func payload(items ...string) string {
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, fmt.Sprintf("%q", item))
	}
	return `["q",[` + strings.Join(quoted, ",") + `]]`
}

func TestSuggestMergesAndDeduplicates(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("one", "two"), 1)
	beta := newFakeSource(t, "beta", payload("two", "three"), 1)

	svc := newService(t, config.Default(), alpha, beta)
	got, err := svc.Suggest(context.Background(), "golang", "")
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}

	want := []string{"one", "two", "three"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}

func TestSuggestRespectsLimit(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("a", "b", "c", "d", "e"), 1)

	svc := newService(t, config.Default(), alpha)
	svc.opts.Limit = 3

	got, err := svc.Suggest(context.Background(), "golang", "")
	if err != nil {
		t.Fatalf("Suggest: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d suggestions, want 3: %v", len(got), got)
	}
}

func TestSuggestCachesAnswers(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("one"), 1)
	svc := newService(t, config.Default(), alpha)
	svc.opts.CacheTTL = time.Minute

	for i := 0; i < 3; i++ {
		if _, err := svc.Suggest(context.Background(), "golang", ""); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if hits := alpha.hits.Load(); hits != 1 {
		t.Fatalf("upstream was asked %d times, want 1 (cache)", hits)
	}

	// A different language is a different cache entry.
	if _, err := svc.Suggest(context.Background(), "golang", "de"); err != nil {
		t.Fatalf("language variant: %v", err)
	}
	if hits := alpha.hits.Load(); hits != 2 {
		t.Fatalf("upstream was asked %d times, want 2", hits)
	}
}

func TestSuggestCacheExpires(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("one"), 1)
	svc := newService(t, config.Default(), alpha)
	svc.opts.CacheTTL = 10 * time.Millisecond

	if _, err := svc.Suggest(context.Background(), "golang", ""); err != nil {
		t.Fatalf("first: %v", err)
	}
	time.Sleep(25 * time.Millisecond)
	if _, err := svc.Suggest(context.Background(), "golang", ""); err != nil {
		t.Fatalf("second: %v", err)
	}
	if hits := alpha.hits.Load(); hits != 2 {
		t.Fatalf("upstream was asked %d times, want 2 after expiry", hits)
	}
}

func TestSuggestTooShort(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("one"), 1)
	svc := newService(t, config.Default(), alpha)

	for _, q := range []string{"", "a", "ab", "   "} {
		if _, err := svc.Suggest(context.Background(), q, ""); !errors.Is(err, ErrTooShort) {
			t.Fatalf("query %q error = %v, want ErrTooShort", q, err)
		}
	}
	if hits := alpha.hits.Load(); hits != 0 {
		t.Fatalf("a short query must not reach the backend, got %d hits", hits)
	}
}

func TestSuggestDisabled(t *testing.T) {
	svc := newService(t, config.Default())
	if svc.Enabled() {
		t.Fatal("a service without sources must report disabled")
	}
	if _, err := svc.Suggest(context.Background(), "golang", ""); !errors.Is(err, ErrDisabled) {
		t.Fatalf("error = %v, want ErrDisabled", err)
	}
	if stats := svc.Stats(); stats["enabled"] != false {
		t.Fatalf("stats = %v", stats)
	}
}

func TestSuggestCollapsesConcurrentRequests(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(60 * time.Millisecond)
		_, _ = io.WriteString(w, payload("one"))
	}))
	t.Cleanup(srv.Close)

	fake := &fakeSource{endpoint: srv.URL}
	fake.Base = engine.NewBase(config.EngineConfig{Name: "alpha", Engine: "fakesuggest"},
		engine.Info{Name: "alpha", Key: "fakesuggest", Weight: 1})

	svc := newService(t, config.Default(), fake)

	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = svc.Suggest(context.Background(), "golang", "")
		}(i)
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("caller %d failed: %v", i, err)
		}
	}
	if hits := fake.hits.Load(); hits != 1 {
		t.Fatalf("upstream was asked %d times, want 1 (single flight)", hits)
	}
}

func TestSuggestIsolatesFailingBackend(t *testing.T) {
	good := newFakeSource(t, "good", payload("one"), 1)

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	t.Cleanup(broken.Close)
	bad := &fakeSource{endpoint: broken.URL}
	bad.Base = engine.NewBase(config.EngineConfig{Name: "bad", Engine: "fakesuggest"},
		engine.Info{Name: "bad", Key: "fakesuggest", Weight: 1})

	svc := newService(t, config.Default(), good, bad)
	got, err := svc.Suggest(context.Background(), "golang", "")
	if err != nil {
		t.Fatalf("a failing backend must not fail the request: %v", err)
	}
	if len(got) != 1 || got[0] != "one" {
		t.Fatalf("got %v, want the healthy backend's suggestion", got)
	}
}

func TestSuggestReportsTotalFailure(t *testing.T) {
	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusBadGateway)
	}))
	t.Cleanup(broken.Close)
	bad := &fakeSource{endpoint: broken.URL}
	bad.Base = engine.NewBase(config.EngineConfig{Name: "bad", Engine: "fakesuggest"},
		engine.Info{Name: "bad", Key: "fakesuggest", Weight: 1})

	svc := newService(t, config.Default(), bad)
	if _, err := svc.Suggest(context.Background(), "golang", ""); err == nil {
		t.Fatal("expected an error when every backend fails")
	}
}

func TestSuggestTimesOutSlowBackend(t *testing.T) {
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(400 * time.Millisecond)
		_, _ = io.WriteString(w, payload("late"))
	}))
	t.Cleanup(slow.Close)

	fake := &fakeSource{endpoint: slow.URL}
	fake.Base = engine.NewBase(config.EngineConfig{Name: "slow", Engine: "fakesuggest"},
		engine.Info{Name: "slow", Key: "fakesuggest", Weight: 1})

	svc := newService(t, config.Default(), fake)
	svc.opts.Timeout = 50 * time.Millisecond

	start := time.Now()
	got, err := svc.Suggest(context.Background(), "golang", "")
	elapsed := time.Since(start)

	if err == nil {
		t.Fatalf("expected a timeout error, got %v", got)
	}
	if elapsed > 300*time.Millisecond {
		t.Fatalf("Suggest took %v, the timeout was not applied", elapsed)
	}
}

func TestNewSelectsConfiguredBackends(t *testing.T) {
	alpha := newFakeSource(t, "alpha", payload("a"), 1)
	beta := newFakeSource(t, "beta", payload("b"), 1)

	cfg := config.Default()
	cfg.Search.Autocomplete = "alpha"
	svc := newService(t, cfg, alpha, beta)

	backends := svc.Backends()
	if len(backends) != 1 || backends[0] != "alpha" {
		t.Fatalf("backends = %v, want [alpha]", backends)
	}

	// A list works too.
	cfg.Search.Autocomplete = "alpha,beta"
	svc = newService(t, cfg, alpha, beta)
	if len(svc.Backends()) != 2 {
		t.Fatalf("backends = %v, want both", svc.Backends())
	}

	// Empty means every capable engine.
	cfg.Search.Autocomplete = ""
	svc = newService(t, cfg, alpha, beta)
	if len(svc.Backends()) != 2 {
		t.Fatalf("backends = %v, want all capable engines", svc.Backends())
	}
}

func TestSuggestWeightsOrderBackends(t *testing.T) {
	low := newFakeSource(t, "low", payload("low"), 0.5)
	high := newFakeSource(t, "high", payload("high"), 2)

	svc := newService(t, config.Default(), low, high)
	backends := svc.Backends()
	if backends[0] != "high" || backends[1] != "low" {
		t.Fatalf("backends = %v, want weight order [high low]", backends)
	}
}
