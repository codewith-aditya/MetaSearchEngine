package impl

import (
	"context"
	"os"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// TestGoogleBreadcrumbURL covers the URL reconstruction Google forces on
// clients it does not run JavaScript for: the card links are "#", the target
// only appears as a visible breadcrumb.
func TestGoogleBreadcrumbURL(t *testing.T) {
	tests := []struct {
		name       string
		href       string
		breadcrumb string
		want       string
	}{
		{
			name:       "breadcrumb",
			href:       "#",
			breadcrumb: "www.geeksforgeeks.org › computer-networks › what-is-a-distributed-system",
			want:       "https://www.geeksforgeeks.org/computer-networks/what-is-a-distributed-system",
		},
		{
			name:       "breadcrumb with root only",
			href:       "#",
			breadcrumb: "en.wikipedia.org › wiki › Distributed_computing",
			want:       "https://en.wikipedia.org/wiki/Distributed_computing",
		},
		{
			name:       "real href wins",
			href:       "https://example.org/a/b",
			breadcrumb: "example.org › wrong › path",
			want:       "https://example.org/a/b",
		},
		{
			name:       "google redirect is unwrapped",
			href:       "/url?q=https://example.net/page&sa=U&ved=x",
			breadcrumb: "",
			want:       "https://example.net/page",
		},
		{
			name:       "internal search link is refused",
			href:       "/search?q=distributed+systems&udm=books",
			breadcrumb: "",
			want:       "",
		},
		{
			name:       "no dot in host is refused",
			href:       "#",
			breadcrumb: "localhost › admin",
			want:       "",
		},
		{
			name:       "truncated breadcrumb stops at the ellipsis",
			href:       "#",
			breadcrumb: "example.com › docs › intro…",
			want:       "https://example.com/docs",
		},
		{
			name:       "empty",
			href:       "",
			breadcrumb: "",
			want:       "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := googleCardURL(tc.href, tc.breadcrumb)
			if got != tc.want {
				t.Fatalf("googleCardURL(%q, %q) = %q, want %q", tc.href, tc.breadcrumb, got, tc.want)
			}
		})
	}
}

// TestGoogleResponseCards parses a real Google response captured from the
// network. Google answers a non-JS client with the card layout and cloaked
// links, so this asserts that every emitted result has a usable absolute URL.
func TestGoogleResponseCards(t *testing.T) {
	body, err := os.ReadFile("testdata/google_adtest.html")
	if err != nil {
		t.Skipf("fixture missing: %v", err)
	}

	eng, err := engine.New(config.EngineConfig{
		Name:       "google",
		Engine:     "google",
		Categories: []string{"general"},
	})
	if err != nil {
		t.Fatalf("build engine: %v", err)
	}

	res, err := eng.Response(context.Background(), &netx.Response{
		StatusCode: 200,
		Body:       body,
		URL:        "https://www.google.com/search",
	}, &models.SearchQuery{Query: "distributed systems", PageNo: 1})
	if err != nil {
		t.Fatalf("parse: %v", err)
	}

	if len(res.Results) < 3 {
		t.Fatalf("got %d results, want at least 3", len(res.Results))
	}
	for i, r := range res.Results {
		if r.Title == "" {
			t.Errorf("result %d has no title", i)
		}
		if !strings.HasPrefix(r.URL, "http") {
			t.Errorf("result %d has a non-absolute URL: %q", i, r.URL)
		}
		if strings.Contains(r.URL, "google.com/search") {
			t.Errorf("result %d points back at a Google search page: %q", i, r.URL)
		}
		if r.URL == "#" {
			t.Errorf("result %d has a dead link", i)
		}
	}
}
