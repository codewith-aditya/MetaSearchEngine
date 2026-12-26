package plugin

import (
	"context"
	"regexp"
	"strings"

	"metasucherengine/internal/models"
)

// This file ports SearXNG's "oa_doi_rewrite" plugin, cut down to what can be
// done without touching the network: when the query names a DOI, the answer
// offers the open-access resolver link for it.
//
// Upstream asks Unpaywall for a free copy and rewrites result URLs; that needs
// an API round trip and an e-mail address, so it is deliberately not done here.
// Instead the plugin states the one fact it can derive locally — the resolver
// URL — and leaves the fetch to the reader. The answer label says "open access
// lookup" rather than "open access copy" for the same reason: the plugin knows
// a DOI, not that a free copy exists.

// oaDoiResolver is the canonical resolver host. doi.org redirects to the
// publisher, and the Open Access Button / Unpaywall live behind the same DOI.
const oaDoiResolver = "https://doi.org/"

// oaDoiPattern is the registered DOI shape: the "10." prefix, a 4-9 digit
// registrant code, a slash, then the suffix. The suffix charset is DOI's own
// handle alphabet without the characters that would break a URL in a page
// (space, quotes, angle brackets, "?", "#", "%", ","), so the match stops
// cleanly at the end of a sentence or at a query separator.
//
// A prefix ("https://doi.org/", "doi:", "DOI: ") is not required: the pattern
// only fires on strings that already look like a DOI, and "10.1234/xyz" in a
// query means the same thing as "doi:10.1234/xyz".
var oaDoiPattern = regexp.MustCompile(`10\.[0-9]{4,9}/[-._;()/:a-zA-Z0-9]+`)

// oaDoiPlugin answers queries that carry a DOI.
type oaDoiPlugin struct{}

// newOADoiPlugin builds the plugin. It holds no state and makes no request.
func newOADoiPlugin() *oaDoiPlugin { return &oaDoiPlugin{} }

// Name is the settings key that enables the plugin.
func (p *oaDoiPlugin) Name() string { return "oa_doi_rewrite" }

// Answer reports the resolver link for the first DOI in the query, or declines.
func (p *oaDoiPlugin) Answer(ctx context.Context, q Query) (*Answer, error) {
	doi, ok := oaDoiExtract(q.Text)
	if !ok {
		return nil, nil
	}

	url := oaDoiResolver + doi
	return &Answer{
		Answers: []models.Answer{{
			Answer: "Open access lookup: " + url,
			URL:    url,
			Engine: p.Name(),
		}},
		// The suggestion repeats the same link: a client that renders only the
		// suggestion strip still shows the target, and there is no second fact
		// (no Unpaywall lookup) to suggest instead.
		Suggestion: url,
	}, nil
}

// oaDoiExtract returns the first well-formed DOI in text.
func oaDoiExtract(text string) (string, bool) {
	for _, candidate := range oaDoiPattern.FindAllString(text, 8) {
		if doi, ok := oaDoiNormalize(candidate); ok {
			return doi, true
		}
	}
	return "", false
}

// oaDoiNormalize trims the punctuation a sentence or a URL adds around a DOI
// and verifies that what is left is still a DOI, not just its prefix.
func oaDoiNormalize(raw string) (string, bool) {
	doi := strings.TrimRight(raw, ".,;:")

	// A closing parenthesis belongs to the DOI only when it is balanced
	// ("10.1000/xyz(459)"); a stray ")" from prose is dropped.
	for strings.HasSuffix(doi, ")") && strings.Count(doi, ")") > strings.Count(doi, "(") {
		doi = strings.TrimRight(doi[:len(doi)-1], ".,;:")
	}

	slash := strings.Index(doi, "/")
	if slash < 0 || slash == len(doi)-1 {
		return "", false
	}
	// "10.1234/..." and "10.1234/()" carry no identifier at all.
	if !oaDoiHasAlnum(doi[slash+1:]) {
		return "", false
	}
	return doi, true
}

// oaDoiHasAlnum reports whether s contains a letter or a digit. DOIs are
// case-insensitive, so no case folding is needed.
func oaDoiHasAlnum(s string) bool {
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return true
		}
	}
	return false
}
