package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// ErrNoAutocomplete is returned by engines that cannot suggest query
// completions. It is a normal answer, not a failure.
var ErrNoAutocomplete = errors.New("engine: autocomplete is not supported")

// Autocomplete is the optional half of an engine: a second request/response
// pair that returns query completions. Engines embed *Base, so implementing it
// is a matter of overriding the two methods below.
type Autocomplete interface {
	// AutocompleteRequest builds the suggestion request. Returning
	// (nil, ErrNoAutocomplete) means "this engine has no suggestions".
	AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error)
	// AutocompleteResponse parses the suggestions.
	AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error)
}

// AutocompleteRequest is the Base implementation: unsupported.
func (b *Base) AutocompleteRequest(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	return nil, ErrNoAutocomplete
}

// AutocompleteResponse is the Base implementation: unsupported.
func (b *Base) AutocompleteResponse(ctx context.Context, resp *netx.Response, q *models.SearchQuery) ([]string, error) {
	return nil, ErrNoAutocomplete
}

// SuggestionSource is one engine that can be asked for completions.
type SuggestionSource struct {
	// Name is the engine display name, used in logs and headers.
	Name string
	// Engine is the implementation.
	Engine Autocomplete
	// Weight orders the merge when several sources are configured. Higher
	// comes first.
	Weight float64
}

// ParseOpenSearchSuggestions reads the widely used OpenSearch suggestion
// payload:
//
//	["query", ["first", "second"], ["description", ...], ["url", ...], {...}]
//
// DuckDuckGo, Google, Bing, Brave and MediaWiki all answer in this shape, so
// one parser serves them all. Trailing extensions are ignored.
func ParseOpenSearchSuggestions(body []byte) ([]string, error) {
	body = []byte(strings.TrimSpace(string(body)))
	if len(body) == 0 {
		return nil, errors.New("autocomplete: empty response")
	}

	var raw []json.RawMessage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("autocomplete: parse: %w", err)
	}
	if len(raw) < 2 {
		return nil, fmt.Errorf("autocomplete: payload has %d fields, want at least 2", len(raw))
	}

	var suggestions []string
	if err := json.Unmarshal(raw[1], &suggestions); err != nil {
		return nil, fmt.Errorf("autocomplete: parse suggestions: %w", err)
	}

	out := make([]string, 0, len(suggestions))
	seen := make(map[string]struct{}, len(suggestions))
	for _, s := range suggestions {
		s = CleanSpace(s)
		if s == "" {
			continue
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out, nil
}
