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

// snapcraft searches the Snap Store through the HAL API the snap client uses.
//
// The v2 search endpoint named in the ports notes is gone:
// /v2/snaps/search answers 404 and /v2/snaps/find answers 200 with only
// {"name":…,"snap":{}} stubs, no summary, version or publisher (verified
// 2026-12-27). The v1 endpoint still answers the full document, so that is what
// this engine reads: _embedded["clickindex:package"][] with one object per
// snap, total in the envelope.
//
// The Snap-Device-Series header is sent because that is what the client sends
// and what the v2 API enforces; v1 answers 200 without it too (verified), so
// the header is insurance, not a requirement.
//
// Paging stays off: page 2 of the v1 answer for "yaml" is already unrelated
// (rich-tab, formato, tooka — verified 2026-12-27), so the first page is all
// this engine asks for.
type snapcraft struct{ *engine.Base }

const (
	// snapcraftSearchURL is the v1 search endpoint behind the store.
	snapcraftSearchURL = "https://api.snapcraft.io/api/v1/snaps/search"
	// snapcraftPageURL renders a snap page.
	snapcraftPageURL = "https://snapcraft.io/"
	// snapcraftPerPage bounds the answer; the store accepts it as size.
	snapcraftPerPage = 20
	// snapcraftDeviceSeries is the channel series the snap client announces.
	snapcraftDeviceSeries = "16"
	// snapcraftSnippetRunes is the display budget, ellipsis included.
	snapcraftSnippetRunes = 300
)

func init() {
	engine.Register("snapcraft", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newSnapcraftEngine(cfg), nil
	})
}

// newSnapcraftEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newSnapcraftEngine(cfg config.EngineConfig) *snapcraft {
	return &snapcraft{Base: engine.NewBase(cfg, engine.Info{
		Name:       "snapcraft",
		Key:        "snapcraft",
		Shortcut:   "snap",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// snapcraftSearch is the HAL envelope. Only the package list and the total are
// read; _links points back at the request itself.
type snapcraftSearch struct {
	Embedded struct {
		// Packages is the "clickindex:package" member, which is why the tag
		// cannot be derived from the field name.
		Packages []snapcraftSnap `json:"clickindex:package"`
	} `json:"_embedded"`
	Total int `json:"total"`
}

// snapcraftSnap is one snap. The store returns far more (download hashes,
// revision, architectures, prices); only what the snippet shows is decoded.
type snapcraftSnap struct {
	PackageName   string `json:"package_name"`
	Name          string `json:"name"`
	Title         string `json:"title"`
	Summary       string `json:"summary"`
	Description   string `json:"description"`
	Version       string `json:"version"`
	License       string `json:"license"`
	Publisher     string `json:"publisher"`
	DeveloperName string `json:"developer_name"`
	DatePublished string `json:"date_published"`
	LastUpdated   string `json:"last_updated"`
	IconURL       string `json:"icon_url"`
	SnapID        string `json:"snap_id"`
	Links         struct {
		Website []string `json:"website"`
	} `json:"links"`
}

func (s *snapcraft) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Single page: page 2 is outside the relevance window (see the type comment).
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	// size bounds the answer: without it the store returns its default page,
	// which is several times larger than a result page needs.
	args.Set("size", strconv.Itoa(snapcraftPerPage))

	req := netx.NewRequest(http.MethodGet, snapcraftSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("Snap-Device-Series", snapcraftDeviceSeries)
	return req, nil
}

func (s *snapcraft) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api snapcraftSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("snapcraft: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, snap := range api.Embedded.Packages {
		// name carries the publisher suffix ("yaml-tool.ronas"); package_name
		// is the slug the store page uses, so the URL is built from that.
		name := engine.CleanSpace(snap.PackageName)
		if name == "" {
			continue
		}
		title := engine.CleanSpace(snap.Title)
		if title == "" {
			title = name
		}
		res := models.Result{
			URL:           snapcraftPageURL + url.PathEscape(name),
			Title:         title,
			Content:       snapcraftClip(snapcraftContent(snap), snapcraftSnippetRunes),
			PublishedDate: snapcraftDate(snap.DatePublished),
			Metadata:      snapcraftMeta(snap),
		}
		if icon := engine.CleanSpace(snap.IconURL); strings.HasPrefix(icon, "http") {
			res.ThumbnailSrc = icon
		}
		out.Add(s.Info().Name, res)
	}

	return out, nil
}

// snapcraftContent builds the snippet: the summary, the version, the publisher
// and the license, skipping whatever the snap lacks.
func snapcraftContent(snap snapcraftSnap) string {
	parts := make([]string, 0, 4)
	if summary := engine.CleanSpace(snap.Summary); summary != "" {
		parts = append(parts, summary)
	} else if description := snapcraftFirstLine(snap.Description); description != "" {
		parts = append(parts, description)
	}
	if version := engine.CleanSpace(snap.Version); version != "" {
		parts = append(parts, "v"+version)
	}
	if publisher := engine.CleanSpace(snap.Publisher); publisher != "" {
		parts = append(parts, "by "+publisher)
	}
	if license := engine.CleanSpace(snap.License); license != "" {
		parts = append(parts, license)
	}
	if len(parts) == 0 {
		return "Snap package"
	}
	return strings.Join(parts, " · ")
}

// snapcraftFirstLine returns the first non-empty line of a description, which
// is what the store page shows under the title.
func snapcraftFirstLine(s string) string {
	for _, line := range strings.Split(s, "\n") {
		if line = engine.CleanSpace(line); line != "" {
			return line
		}
	}
	return ""
}

// snapcraftMeta keeps the fields the snippet cannot hold.
func snapcraftMeta(snap snapcraftSnap) map[string]string {
	meta := map[string]string{"package_name": snap.PackageName}
	if snap.SnapID != "" {
		meta["snap_id"] = snap.SnapID
	}
	if license := engine.CleanSpace(snap.License); license != "" {
		meta["license"] = license
	}
	if len(snap.Links.Website) > 0 {
		if website := engine.CleanSpace(snap.Links.Website[0]); strings.HasPrefix(website, "http") {
			meta["website"] = website
		}
	}
	return meta
}

// snapcraftDate parses the store's timestamps ("2026-11-30T17:47:42.665494Z").
// The fractional seconds are why engine.ParseDate alone is not enough: its
// layouts stop at whole seconds.
func snapcraftDate(value string) *time.Time {
	value = engine.CleanSpace(value)
	if value == "" {
		return nil
	}
	if date := engine.ParseDate(value); date != nil {
		return date
	}
	if t, err := time.Parse(time.RFC3339Nano, value); err == nil {
		utc := t.UTC()
		return &utc
	}
	return nil
}

// snapcraftClip caps a snippet at max runes, ellipsis included.
func snapcraftClip(s string, max int) string {
	s = engine.CleanSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max == 1 {
		return "…"
	}
	// The ellipsis counts against the budget, so a snippet never exceeds max runes.
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
