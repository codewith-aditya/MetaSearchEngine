package plugins

import (
	"reflect"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
)

// apply runs the full pipeline over one result and returns it.
func apply(t *testing.T, res models.Result) models.Result {
	t.Helper()
	p := New(config.Default())
	results := []models.Result{res}
	p.Apply(results)
	return results[0]
}

func TestPipelineStripsTrackingParameters(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "utm parameters are removed, real ones kept",
			in:   "https://example.com/page?utm_source=news&utm_medium=email&id=7",
			want: "https://example.com/page?id=7",
		},
		{
			name: "fbclid is removed",
			in:   "https://example.com/page?fbclid=abc&q=golang",
			want: "https://example.com/page?q=golang",
		},
		{
			name: "several trackers are removed at once",
			in:   "https://example.com/page?utm_campaign=x&fbclid=y&gclid=z",
			want: "https://example.com/page",
		},
		{
			name: "tracking check is case insensitive",
			in:   "https://example.com/page?UTM_Source=x&keep=1",
			want: "https://example.com/page?keep=1",
		},
		{
			name: "non-tracking look-alikes are kept",
			// No tracker is present, so the URL is returned untouched,
			// parameter order included.
			in:   "https://example.com/page?ref=home&utm=x&id=2",
			want: "https://example.com/page?ref=home&utm=x&id=2",
		},
		{
			name: "the utm_ prefix alone is a tracking parameter",
			in:   "https://example.com/page?utm_=x&keep=1",
			want: "https://example.com/page?keep=1",
		},
		{
			name: "a URL without query is untouched",
			in:   "https://example.com/page",
			want: "https://example.com/page",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apply(t, models.Result{URL: tt.in, Title: "title"})
			if got.URL != tt.want {
				t.Fatalf("URL = %q, want %q", got.URL, tt.want)
			}
		})
	}
}

func TestPipelineUnwrapsRedirects(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "google /url?q=",
			in:   "https://www.google.com/url?q=https%3A%2F%2Fexample.com%2Ftarget&sa=U",
			want: "https://example.com/target",
		},
		{
			name: "duckduckgo /l/?uddg=",
			in:   "https://duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fddg&rut=abc",
			want: "https://example.com/ddg",
		},
		{
			name: "trackers of the unwrapped target are stripped too",
			in:   "https://www.google.com/url?q=https%3A%2F%2Fexample.com%2Ft%3Futm_source%3Dx%26id%3D1",
			want: "https://example.com/t?id=1",
		},
		{
			name: "a relative target is not followed",
			in:   "https://www.google.com/url?q=/local",
			want: "https://www.google.com/url?q=/local",
		},
		{
			name: "plain links are untouched",
			in:   "https://example.com/target",
			want: "https://example.com/target",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := apply(t, models.Result{URL: tt.in, Title: "title"})
			if got.URL != tt.want {
				t.Fatalf("URL = %q, want %q", got.URL, tt.want)
			}
		})
	}
}

func TestPipelineCollapsesWhitespace(t *testing.T) {
	got := apply(t, models.Result{
		URL:     "https://example.com/page",
		Title:   "  Go   scheduler \n explained\tby  the docs ",
		Content: "\n  A snippet   with\ttabs\nand   newlines.  ",
	})

	if want := "Go scheduler explained by the docs"; got.Title != want {
		t.Errorf("Title = %q, want %q", got.Title, want)
	}
	if want := "A snippet with tabs and newlines."; got.Content != want {
		t.Errorf("Content = %q, want %q", got.Content, want)
	}

	empty := apply(t, models.Result{URL: "https://example.com/page", Title: "title", Content: ""})
	if empty.Content != "" {
		t.Errorf("Content = %q, want it to stay empty", empty.Content)
	}
}

func TestPipelineNormalizesScheme(t *testing.T) {
	got := apply(t, models.Result{URL: "http://example.com/a", Title: "title"})
	if got.URL != "https://example.com/a" {
		t.Fatalf("URL = %q, want the https variant", got.URL)
	}
}

func TestPipelineSetsParsedURL(t *testing.T) {
	got := apply(t, models.Result{URL: "https://www.example.com/page", Title: "title"})
	if got.PrettyURL != "example.com/page" {
		t.Errorf("PrettyURL = %q, want example.com/page", got.PrettyURL)
	}
	if len(got.ParsedURL) != 5 {
		t.Errorf("ParsedURL = %v, want 5 components", got.ParsedURL)
	}
}

func TestPipelineApplyMany(t *testing.T) {
	p := New(config.Default())
	results := []models.Result{
		{URL: "https://example.com/a?utm_source=x", Title: " a "},
		{URL: "http://www.google.com/url?q=https%3A%2F%2Fexample.com%2Fb", Title: "  b  "},
	}
	p.Apply(results)

	if results[0].URL != "https://example.com/a" || results[0].Title != "a" {
		t.Errorf("result 0 = (%q, %q), want (https://example.com/a, a)", results[0].URL, results[0].Title)
	}
	if results[1].URL != "https://example.com/b" || results[1].Title != "b" {
		t.Errorf("result 1 = (%q, %q), want (https://example.com/b, b)", results[1].URL, results[1].Title)
	}
}

func TestNilPipelineApplyIsSafe(t *testing.T) {
	var p *Pipeline
	results := []models.Result{{URL: "https://example.com/a?utm_source=x", Title: " a "}}
	p.Apply(results) // must not panic

	if results[0].URL != "https://example.com/a?utm_source=x" {
		t.Errorf("a nil pipeline modified the result: %q", results[0].URL)
	}
}

func TestIsTrackingParam(t *testing.T) {
	tests := []struct {
		key  string
		want bool
	}{
		{"utm_source", true},
		{"utm_medium", true},
		{"utm_anything", true}, // the utm_ prefix is generic
		{"UTM_Source", true},
		{"fbclid", true},
		{"gclid", true},
		{"msclkid", true},
		{"_openstat", true},
		{"id", false},
		{"q", false},
		{"ref", false},
		{"page", false},
		{"", false},
	}

	for _, tt := range tests {
		if got := IsTrackingParam(tt.key); got != tt.want {
			t.Errorf("IsTrackingParam(%q) = %v, want %v", tt.key, got, tt.want)
		}
	}
}

func TestPipelineStepsOrder(t *testing.T) {
	// Unwrap runs before tracker removal: a redirect target keeps its own
	// trackers stripped, which only works in that order.
	got := apply(t, models.Result{
		URL:   "https://www.google.com/url?q=https%3A%2F%2Fexample.com%2Fp%3Ffbclid%3D1%26keep%3D2",
		Title: "  spaced   title ",
	})
	if got.URL != "https://example.com/p?keep=2" {
		t.Errorf("URL = %q, want https://example.com/p?keep=2", got.URL)
	}
	if want := "spaced title"; got.Title != want {
		t.Errorf("Title = %q, want %q", got.Title, want)
	}
	if !reflect.DeepEqual(got.ParsedURL[0:2], []string{"https", "example.com"}) {
		t.Errorf("ParsedURL = %v, want the https scheme and the host", got.ParsedURL)
	}
}
