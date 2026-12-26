package engine

import (
	"strings"
	"testing"

	"metasucherengine/internal/config"
)

func TestParseOpenSearchSuggestions(t *testing.T) {
	tests := []struct {
		name string
		body string
		want []string
	}{
		{
			name: "duckduckgo shape",
			body: `["golang gen",["golang generics","golang generate uuid"]]`,
			want: []string{"golang generics", "golang generate uuid"},
		},
		{
			name: "google shape with extensions",
			body: `["golang gen",["golang generics"],[],{"google:suggestsubtypes":[[512]]}]`,
			want: []string{"golang generics"},
		},
		{
			name: "mediawiki shape with urls",
			body: `["golang",["Golang","Golan"],["",""],["https://a","https://b"]]`,
			want: []string{"Golang", "Golan"},
		},
		{
			name: "duplicates collapse case sensitively",
			body: `["q",["Go","Go","go","Go"]]`,
			want: []string{"Go", "go"},
		},
		{
			name: "whitespace is normalised and blanks dropped",
			body: `["q",["  spaced   out  ","","   ","ok"]]`,
			want: []string{"spaced out", "ok"},
		},
		{
			name: "entity-looking text is kept verbatim",
			body: `["q",["c++ & rust"]]`,
			want: []string{"c++ & rust"},
		},
		{
			name: "empty suggestion list",
			body: `["q",[]]`,
			want: []string{},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseOpenSearchSuggestions([]byte(tc.body))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			for i := range got {
				if got[i] != tc.want[i] {
					t.Fatalf("got %v, want %v", got, tc.want)
				}
			}
		})
	}
}

func TestParseOpenSearchSuggestionsRejects(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"empty body", ""},
		{"whitespace body", "   \n\t"},
		{"html error page", "<!doctype html><title>Error</title>"},
		{"json object", `{"error":"nope"}`},
		{"single field", `["only a query"]`},
		{"second field is not a list", `["q","oops"]`},
		{"truncated json", `["q",["a","b"`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseOpenSearchSuggestions([]byte(tc.body))
			if err == nil {
				t.Fatalf("expected an error, got %v", got)
			}
			if got != nil {
				t.Fatalf("expected no suggestions with an error, got %v", got)
			}
			if !strings.Contains(err.Error(), "autocomplete") {
				t.Fatalf("error should name the subsystem: %v", err)
			}
		})
	}
}

// testEngineConfig is the minimal settings entry an engine needs.
func testEngineConfig() config.EngineConfig {
	return config.EngineConfig{Name: "plain", Engine: "plain", Categories: []string{"general"}}
}

func TestBaseRejectsAutocomplete(t *testing.T) {
	base := NewBase(testEngineConfig(), Info{Name: "plain", Key: "plain"})

	if _, err := base.AutocompleteRequest(nil, nil); err != ErrNoAutocomplete {
		t.Fatalf("AutocompleteRequest error = %v, want ErrNoAutocomplete", err)
	}
	if _, err := base.AutocompleteResponse(nil, nil, nil); err != ErrNoAutocomplete {
		t.Fatalf("AutocompleteResponse error = %v, want ErrNoAutocomplete", err)
	}
}
