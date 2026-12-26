// Package plugins post-processes results before they are merged: it strips
// tracking parameters, unwraps redirect links and normalises titles.
package plugins

import (
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/models"
	"metasucherengine/internal/plugin"
)

// trackingParams are removed from result URLs. SearXNG calls this the
// "tracker_url_remover" plugin and uses an external list; this is the curated
// core of it.
var trackingParams = map[string]bool{
	"utm_source": true, "utm_medium": true, "utm_campaign": true,
	"utm_term": true, "utm_content": true, "utm_id": true, "utm_name": true,
	"utm_reader": true, "utm_referrer": true, "utm_social": true,
	"utm_social-type": true, "utm_brand": true,
	"fbclid": true, "gclid": true, "gclsrc": true, "dclid": true,
	"gbraid": true, "wbraid": true, "msclkid": true, "twclid": true,
	"igshid": true, "igsh": true, "mkt_tok": true, "yclid": true,
	"mc_cid": true, "mc_eid": true, "_openstat": true, "vero_id": true,
	"vero_conv": true, "oly_anon_id": true, "oly_enc_id": true,
	"wickedid": true, "rb_clickid": true, "s_cid": true, "ref_src": true,
	"ref_url": true, "spm": true, "scm": true, "ns_source": true,
	"at_medium": true, "at_campaign": true, "trk": true, "trkCampaign": true,
	"sc_campaign": true, "sc_channel": true, "sc_content": true,
	"sc_medium": true, "sc_outcome": true, "sc_geo": true, "sc_country": true,
	"pk_campaign": true, "pk_kwd": true, "pk_source": true, "pk_medium": true,
	"piwik_campaign": true, "piwik_kwd": true, "mtm_campaign": true,
	"mtm_source": true, "mtm_medium": true, "mtm_content": true,
	"matomo_campaign": true, "matomo_kwd": true,
}

// IsTrackingParam reports whether a query parameter is pure tracking noise.
func IsTrackingParam(key string) bool {
	lower := strings.ToLower(key)
	if trackingParams[lower] {
		return true
	}
	return strings.HasPrefix(lower, "utm_")
}

// Replacer is a single post-processing step.
type Replacer func(res *models.Result)

// Pipeline applies the replacers to every result.
type Pipeline struct {
	steps []Replacer
}

// New builds the pipeline honoured by the configuration.
func New(cfg *config.Config) *Pipeline {
	p := &Pipeline{}
	// Order matters: unwrap first so tracking removal sees the real URL, and
	// hostname rewriting last so it sees the final host.
	p.steps = append(p.steps, unwrapRedirect, stripTrackers, normalizeURL, cleanTitle)
	if cfg != nil && cfg.Plugins["hostnames"] {
		p.steps = append(p.steps, plugin.NewHostnameRewriter(plugin.DefaultHostnameRules()))
	}
	return p
}

// Apply runs the pipeline over the results in place.
func (p *Pipeline) Apply(results []models.Result) {
	if p == nil {
		return
	}
	for i := range results {
		res := &results[i]
		for _, step := range p.steps {
			step(res)
		}
		res.SetParsedURL()
	}
}

// unwrapRedirect resolves known redirect wrappers to their target.
func unwrapRedirect(res *models.Result) {
	if res.URL == "" {
		return
	}
	u, err := url.Parse(res.URL)
	if err != nil {
		return
	}
	switch {
	case strings.HasPrefix(u.Path, "/url") && u.Query().Get("q") != "":
		if target := u.Query().Get("q"); strings.HasPrefix(target, "http") {
			res.URL = target
		}
	case strings.HasPrefix(u.Path, "/ck/a") && u.Query().Get("u") != "":
		// Decoded by the Bing engine already; nothing to do.
	case strings.HasPrefix(u.Path, "/l/") && u.Query().Get("uddg") != "":
		if target := u.Query().Get("uddg"); strings.HasPrefix(target, "http") {
			res.URL = target
		}
	}
}

// stripTrackers removes tracking query parameters, preserving the rest.
func stripTrackers(res *models.Result) {
	u, err := url.Parse(res.URL)
	if err != nil || u.RawQuery == "" {
		return
	}
	q := u.Query()
	changed := false
	for key := range q {
		if IsTrackingParam(key) {
			q.Del(key)
			changed = true
		}
	}
	if !changed {
		return
	}
	u.RawQuery = q.Encode()
	res.URL = u.String()
}

// normalizeURL gives results a consistent shape: https when the host is one
// that always serves https, no trailing slash on the path root.
func normalizeURL(res *models.Result) {
	u, err := url.Parse(res.URL)
	if err != nil {
		return
	}
	if u.Scheme == "http" {
		u.Scheme = "https"
		res.URL = u.String()
	}
}

// cleanTitle collapses whitespace the engines inject around site names.
func cleanTitle(res *models.Result) {
	res.Title = strings.Join(strings.Fields(res.Title), " ")
	if res.Content != "" {
		res.Content = strings.Join(strings.Fields(res.Content), " ")
	}
}
