package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// maven searches Maven Central through the Solr endpoint the old search page
// uses. Nothing is scraped: the payload is JSON and a hit is one
// response.docs[] entry, identified by its coordinate and carrying the newest
// version, its publication timestamp and the number of published versions.
//
// The endpoint has no free-text description field (the Solr document is
// qf=text^20 g^5 a^10 over coordinate, group and artifact), so the snippet is
// built from the version, the version count and the packaging - the only facts
// the payload actually carries. A hit whose version fields are empty is skipped
// rather than emitted with an empty snippet.
//
// Artifact links point at central.sonatype.com: search.maven.org/artifact/...
// answers 403 to clients that do not look like a browser (verified
// 2026-12-27), while the Central portal serves the same artifact page without
// JavaScript.
type maven struct{ *engine.Base }

const (
	// mavenSearchURL is the Solr search endpoint.
	mavenSearchURL = "https://search.maven.org/solrsearch/select"
	// mavenArtifactURL renders an artifact page as /artifact/<group>/<artifact>.
	mavenArtifactURL = "https://central.sonatype.com/artifact/"
	// mavenPerPage is the page size the endpoint is asked for.
	mavenPerPage = 20
)

func init() {
	engine.Register("maven", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &maven{Base: engine.NewBase(cfg, engine.Info{
			Name:       "maven",
			Key:        "maven",
			Shortcut:   "mvn",
			Categories: engine.JoinCategories("it", "repos"),
			Paging:     true,
			MaxPage:    10,
			Weight:     1.0,
		})}, nil
	})
}

// mavenReply is the Solr envelope: responseHeader.status is 0 when the query
// was accepted, and the hits live under response.docs. numFound and start are
// informational - paging is driven by the page number.
type mavenReply struct {
	ResponseHeader struct {
		Status int `json:"status"`
	} `json:"responseHeader"`
	Response struct {
		NumFound int        `json:"numFound"`
		Start    int        `json:"start"`
		Docs     []mavenDoc `json:"docs"`
	} `json:"response"`
}

// mavenDoc is one artifact. The coordinate appears as id ("group:artifact") and
// is repeated as g and a; text/ec (the file list) and the score are not decoded
// because no result field uses them.
type mavenDoc struct {
	ID            string `json:"id"`
	Group         string `json:"g"`
	Artifact      string `json:"a"`
	LatestVersion string `json:"latestVersion"`
	VersionCount  int    `json:"versionCount"`
	Packaging     string `json:"p"`
	Repository    string `json:"repositoryId"`
	// Timestamp is the publication time of latestVersion in milliseconds.
	Timestamp int64 `json:"timestamp"`
}

func (m *maven) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := m.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	// Solr pages with a hit offset, not with an index: start = (page-1)*rows.
	args := url.Values{}
	args.Set("q", q.Query)
	args.Set("rows", strconv.Itoa(mavenPerPage))
	args.Set("start", strconv.Itoa((page-1)*mavenPerPage))
	args.Set("wt", "json")

	req := netx.NewRequest(http.MethodGet, mavenSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (m *maven) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var reply mavenReply
	if err := json.Unmarshal(resp.Body, &reply); err != nil {
		return nil, fmt.Errorf("maven: parse error: %w", err)
	}
	// A malformed query still arrives as HTTP 200: the envelope carries a
	// non-zero status and no response.docs. Report it instead of claiming the
	// query had no hits.
	if reply.ResponseHeader.Status != 0 {
		return nil, fmt.Errorf("maven: query rejected (status %d)", reply.ResponseHeader.Status)
	}

	out := &engine.Results{}
	for _, doc := range reply.Response.Docs {
		group := engine.CleanSpace(doc.Group)
		artifact := engine.CleanSpace(doc.Artifact)
		coordinate := engine.CleanSpace(doc.ID)
		if coordinate == "" {
			coordinate = mavenCoordinate(group, artifact)
		}
		if coordinate == "" {
			continue
		}

		res := models.Result{
			URL:           mavenArtifactURL + mavenPath(group, artifact, coordinate),
			Title:         coordinate,
			Content:       mavenContent(doc),
			PublishedDate: mavenDate(doc.Timestamp),
		}
		if res.Content == "" {
			// Nothing but the coordinate: say what the page is instead of
			// emitting a hit with no snippet at all.
			res.Content = "Maven Central artifact"
		}
		if meta := mavenMeta(doc, group, artifact); len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(m.Info().Name, res)
	}

	return out, nil
}

// mavenCoordinate joins the two halves the endpoint splits a coordinate into.
func mavenCoordinate(group, artifact string) string {
	switch {
	case group == "":
		return artifact
	case artifact == "":
		return group
	default:
		return group + ":" + artifact
	}
}

// mavenPath builds the /<group>/<artifact> tail of an artifact page. A hit that
// only carries the coordinate is split on its last ":" so a missing group does
// not produce "//artifact".
func mavenPath(group, artifact, coordinate string) string {
	if group != "" && artifact != "" {
		return group + "/" + artifact
	}
	if idx := strings.LastIndex(coordinate, ":"); idx > 0 && idx < len(coordinate)-1 {
		return coordinate[:idx] + "/" + coordinate[idx+1:]
	}
	return coordinate
}

// mavenContent builds the snippet: the newest version followed by the version
// count and the packaging, which is everything the payload publishes.
func mavenContent(doc mavenDoc) string {
	parts := make([]string, 0, 3)
	if version := engine.CleanSpace(doc.LatestVersion); version != "" {
		parts = append(parts, "v"+version)
	}
	switch {
	case doc.VersionCount == 1:
		parts = append(parts, "1 version")
	case doc.VersionCount > 1:
		parts = append(parts, strconv.Itoa(doc.VersionCount)+" versions")
	}
	if packaging := engine.CleanSpace(doc.Packaging); packaging != "" {
		parts = append(parts, packaging)
	}
	return strings.Join(parts, " · ")
}

// mavenMeta keeps the coordinate halves and the counters the snippet does not
// spell out.
func mavenMeta(doc mavenDoc, group, artifact string) map[string]string {
	meta := map[string]string{}
	if group != "" {
		meta["group"] = group
	}
	if artifact != "" {
		meta["artifact"] = artifact
	}
	if version := engine.CleanSpace(doc.LatestVersion); version != "" {
		meta["version"] = version
	}
	if doc.VersionCount > 0 {
		meta["versions"] = strconv.Itoa(doc.VersionCount)
	}
	if packaging := engine.CleanSpace(doc.Packaging); packaging != "" {
		meta["packaging"] = packaging
	}
	if repository := engine.CleanSpace(doc.Repository); repository != "" {
		meta["repository"] = repository
	}
	return meta
}

// mavenDate converts the millisecond timestamp the endpoint publishes. A
// missing or nonsensical value stays nil instead of becoming 1970.
func mavenDate(ms int64) *time.Time {
	if ms <= 0 {
		return nil
	}
	// Milliseconds since the epoch; values that would land before 1990 are
	// treated as garbage rather than as a publication date.
	t := time.UnixMilli(ms).UTC()
	if t.Year() < 1990 {
		return nil
	}
	return &t
}
