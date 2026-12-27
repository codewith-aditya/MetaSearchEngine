package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// flathub searches Flathub, the Flatpak application store, through the search
// API the website itself calls.
//
// The endpoint is a POST with a JSON body, not a GET with a query string:
// GET /api/v2/search answers 405 {"detail":"Method Not Allowed"} (verified
// 2026-12-27). POST {"query":"…"} answers 200 with a Meilisearch-shaped
// envelope: hits[] plus totalHits/totalPages/hitsPerPage for the client side.
//
// Paging stays off. The API does accept page, but page 2 is already outside the
// relevance window — for "json" it answered queue apps and note keepers
// (verified 2026-12-27), so asking for it would only add noise.
type flathub struct{ *engine.Base }

const (
	// flathubSearchURL is the POST endpoint behind the site's search box.
	flathubSearchURL = "https://flathub.org/api/v2/search"
	// flathubAppURL renders an application page.
	flathubAppURL = "https://flathub.org/apps/"
	// flathubSnippetRunes is the display budget, ellipsis included.
	flathubSnippetRunes = 300
)

func init() {
	engine.Register("flathub", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newFlathubEngine(cfg), nil
	})
}

// newFlathubEngine builds the engine with its default metadata. The test calls
// it directly, so it asserts the same Info the registry serves.
func newFlathubEngine(cfg config.EngineConfig) *flathub {
	return &flathub{Base: engine.NewBase(cfg, engine.Info{
		Name:       "flathub",
		Key:        "flathub",
		Shortcut:   "flathub",
		Categories: engine.JoinCategories("it", "repos"),
		Paging:     false,
		MaxPage:    1,
		Weight:     1.0,
	})}
}

// flathubSearch is the envelope. The facet fields are ignored: they describe
// the result set, not a result.
type flathubSearch struct {
	Hits       []flathubApp `json:"hits"`
	TotalHits  int          `json:"totalHits"`
	TotalPages int          `json:"totalPages"`
	Page       int          `json:"page"`
}

// flathubApp is one application. The API returns a lot more (icons, runtime,
// verification details, trending score); only what the snippet shows is
// decoded, except main_categories, which names the app's purpose.
type flathubApp struct {
	AppID          string `json:"app_id"`
	Name           string `json:"name"`
	Summary        string `json:"summary"`
	Description    string `json:"description"`
	DeveloperName  string `json:"developer_name"`
	ProjectLicense string `json:"project_license"`
	// MainCategories is a single slug ("development", "utility"), not a list;
	// sub_categories is the array next to it and is not shown.
	MainCategories    string `json:"main_categories"`
	InstallsLastMonth int    `json:"installs_last_month"`
	UpdatedAt         int64  `json:"updated_at"`
	IsFreeLicense     bool   `json:"is_free_license"`
}

func (f *flathub) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	// Single page: page 2 is past the relevance window (see the type comment).
	if page := q.PageNo; page > 1 {
		return nil, nil
	}

	payload, err := json.Marshal(map[string]string{"query": q.Query})
	if err != nil {
		return nil, fmt.Errorf("flathub: build body: %w", err)
	}

	req := netx.NewRequest(http.MethodPost, flathubSearchURL)
	// netx only adds the urlencoded content type for Form; a raw JSON body
	// needs the header set here.
	req.SetHeader("Content-Type", "application/json")
	req.SetHeader("Accept", "application/json")
	req.Body = payload
	return req, nil
}

func (f *flathub) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api flathubSearch
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("flathub: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, app := range api.Hits {
		appID := engine.CleanSpace(app.AppID)
		if appID == "" {
			continue
		}
		title := engine.CleanSpace(app.Name)
		if title == "" {
			title = appID
		}
		res := models.Result{
			URL:           flathubAppURL + url.PathEscape(appID),
			Title:         title,
			Content:       flathubClip(flathubContent(app), flathubSnippetRunes),
			PublishedDate: flathubDate(app.UpdatedAt),
			Metadata:      flathubMeta(app),
		}
		out.Add(f.Info().Name, res)
	}

	return out, nil
}

// flathubContent builds the snippet: the summary, who publishes the app, how
// many people installed it last month and what it is for.
func flathubContent(app flathubApp) string {
	parts := make([]string, 0, 4)
	if summary := engine.CleanSpace(app.Summary); summary != "" {
		parts = append(parts, summary)
	} else if description := firstSentence(app.Description); description != "" {
		// Some apps only fill the long description; its first sentence still
		// says what the app does.
		parts = append(parts, description)
	}
	if developer := engine.CleanSpace(app.DeveloperName); developer != "" {
		parts = append(parts, "by "+developer)
	}
	if app.InstallsLastMonth > 0 {
		parts = append(parts, fmt.Sprintf("%d installs last month", app.InstallsLastMonth))
	}
	if category := engine.CleanSpace(app.MainCategories); category != "" {
		parts = append(parts, category)
	}
	if len(parts) == 0 {
		return "Flatpak application"
	}
	return strings.Join(parts, " · ")
}

// flathubMeta keeps the fields the snippet cannot hold.
func flathubMeta(app flathubApp) map[string]string {
	meta := map[string]string{"app_id": app.AppID}
	if license := engine.CleanSpace(app.ProjectLicense); license != "" {
		meta["license"] = license
	}
	if developer := engine.CleanSpace(app.DeveloperName); developer != "" {
		meta["developer"] = developer
	}
	if app.InstallsLastMonth > 0 {
		meta["installs_last_month"] = fmt.Sprintf("%d", app.InstallsLastMonth)
	}
	return meta
}

// firstSentence returns the opening sentence of a description, flattened to one
// line. Flathub descriptions are Markdown, so blank lines and bullet markers
// are dropped before the first full stop is looked for.
func firstSentence(s string) string {
	s = engine.CleanSpace(s)
	if s == "" {
		return ""
	}
	if idx := strings.IndexAny(s, ".!?"); idx > 0 && idx < 160 {
		return strings.TrimSpace(s[:idx+1])
	}
	runes := []rune(s)
	if len(runes) > 160 {
		return strings.TrimSpace(string(runes[:160]))
	}
	return s
}

// flathubDate turns the API's unix timestamps into a time.
func flathubDate(epoch int64) *time.Time {
	if epoch <= 0 {
		return nil
	}
	t := time.Unix(epoch, 0).UTC()
	return &t
}

// flathubClip caps a snippet at max runes, ellipsis included.
func flathubClip(s string, max int) string {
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
