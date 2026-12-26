package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// metacpan searches CPAN through the MetaCPAN release index. The answer is an
// Elasticsearch response: hits.hits[]._source is one *release* (a distribution
// at one version), which is why the result title is the release name
// ("JSON-0.98") and not the bare distribution: one query returns many versions
// of the same distribution and the version is what tells them apart. The human
// page is the release page, https://metacpan.org/release/<name>.
//
// A release whose _source.abstract is empty still has its version, author and
// license, so the snippet is built from whatever the payload carries instead of
// being left empty.
//
// Note on ordering: the index ranks by relevance with no date tie-break, so an
// old release of the exact distribution name can outrank the current one
// (the "json" fixture starts at JSON-0.98 from 2005). _source.status says
// whether a hit is "latest", a plain "cpan" release or "backpan" (removed from
// CPAN); that label is carried in the result metadata rather than silently
// dropped.
type metacpan struct{ *engine.Base }

const (
	// metacpanSearchURL is the release search endpoint.
	metacpanSearchURL = "https://fastapi.metacpan.org/v1/release/_search"
	// metacpanReleaseURL renders a release page.
	metacpanReleaseURL = "https://metacpan.org/release/"
	// metacpanDistURL renders a distribution page, used when a hit carries no
	// release name.
	metacpanDistURL = "https://metacpan.org/dist/"
	// metacpanPerPage is the page size the endpoint is asked for.
	metacpanPerPage = 20
)

func init() {
	engine.Register("metacpan", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &metacpan{Base: engine.NewBase(cfg, engine.Info{
			Name:       "metacpan",
			Key:        "metacpan",
			Shortcut:   "cpan",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// metacpanReply is the Elasticsearch envelope. hits.total is deliberately not
// decoded: it is a bare number on this cluster and an object
// ({"value":N,"relation":"eq"}) on newer ones, and a type change there must not
// break the result list.
type metacpanReply struct {
	Hits struct {
		Hits []struct {
			Source metacpanRelease `json:"_source"`
		} `json:"hits"`
	} `json:"hits"`
}

// metacpanRelease is one release document. dependency, provides, stat and
// metadata are not decoded because no result field uses them.
type metacpanRelease struct {
	Name         string   `json:"name"`
	Distribution string   `json:"distribution"`
	Version      string   `json:"version"`
	Abstract     string   `json:"abstract"`
	Author       string   `json:"author"`
	Date         string   `json:"date"`
	Status       string   `json:"status"`
	License      []string `json:"license"`
	MainModule   string   `json:"main_module"`
}

func (m *metacpan) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// Elasticsearch pages with a hit offset: from = (page-1)*size.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("size", strconv.Itoa(metacpanPerPage))
	args.Set("from", strconv.Itoa((page-1)*metacpanPerPage))

	req := netx.NewRequest(http.MethodGet, metacpanSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *metacpan) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var reply metacpanReply
	if err := json.Unmarshal(resp.Body, &reply); err != nil {
		return nil, fmt.Errorf("metacpan: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, hit := range reply.Hits.Hits {
		release := hit.Source
		name := engine.CleanSpace(release.Name)
		distribution := engine.CleanSpace(release.Distribution)

		// The release page is the human page for this hit; without a release
		// name the distribution page is the closest equivalent.
		var link string
		switch {
		case name != "":
			link = metacpanReleaseURL + name
		case distribution != "":
			link = metacpanDistURL + distribution
		default:
			continue
		}

		title := name
		if title == "" {
			title = distribution
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       metacpanContent(release),
			PublishedDate: engine.ParseDate(release.Date),
		}
		if meta := metacpanMeta(release); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(m.Info().Name, res)
	}

	return out, nil
}

// metacpanContent builds the snippet: the release abstract followed by the
// author and the license. The version is already part of the title
// ("JSON-0.98"), so it is not repeated here.
func metacpanContent(release metacpanRelease) string {
	parts := make([]string, 0, 3)
	if abstract := engine.CleanSpace(release.Abstract); abstract != "" {
		parts = append(parts, abstract)
	}
	if author := engine.CleanSpace(release.Author); author != "" {
		parts = append(parts, "by "+author)
	}
	if license := metacpanLicense(release); license != "" {
		parts = append(parts, license)
	}
	if len(parts) == 0 {
		// Nothing but the title: name the ecosystem instead of emitting a hit
		// with no snippet at all.
		return "CPAN release"
	}
	return strings.Join(parts, " · ")
}

// metacpanLicense renders the license list, dropping CPAN's "unknown" and
// "none" placeholders that say nothing.
func metacpanLicense(release metacpanRelease) string {
	licenses := make([]string, 0, len(release.License))
	for _, license := range release.License {
		license = engine.CleanSpace(license)
		switch strings.ToLower(license) {
		case "", "unknown", "unknown-license", "none":
			continue
		}
		licenses = append(licenses, license)
	}
	return strings.Join(licenses, ", ")
}

// metacpanMeta keeps the distribution and the index labels the snippet has no
// room for.
func metacpanMeta(release metacpanRelease) map[string]string {
	meta := map[string]string{}
	if distribution := engine.CleanSpace(release.Distribution); distribution != "" {
		meta["distribution"] = distribution
	}
	if version := engine.CleanSpace(release.Version); version != "" {
		meta["version"] = version
	}
	if module := engine.CleanSpace(release.MainModule); module != "" {
		meta["module"] = module
	}
	if author := engine.CleanSpace(release.Author); author != "" {
		meta["author"] = author
	}
	if license := metacpanLicense(release); license != "" {
		meta["license"] = license
	}
	if status := engine.CleanSpace(release.Status); status != "" {
		meta["status"] = status
	}
	return meta
}
