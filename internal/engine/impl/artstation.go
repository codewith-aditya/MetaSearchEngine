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

// artstation searches ArtStation, the portfolio site the concept-art and game
// art industry publishes on. The search page is a React application, but the
// grid is fed by a plain JSON endpoint the site itself calls:
//
//	GET /api/v2/search/projects.json?query=<q>&page=<n>&per_page=<n>
//
// `per_page` is mandatory — without it the endpoint answers 400 with
// {"data":"per_page should be given"} (verified 2026-12-27). With it, the
// response is {total_count, data[]}, and every record carries the artwork page
// (`url`, https://www.artstation.com/artwork/<hash_id>), the title, an icon
// block describing the media type, and the author in `user`. Paging works:
// page 2 answers 200 with a different set (verified 2026-12-27).
//
// The search records are lean on purpose: they expose `smaller_square_cover_url`
// and no full-resolution asset, so the cover doubles as ImgSrc and thumbnail
// rather than inventing a /large/ path that the CDN may not have.
type artstation struct{ *engine.Base }

const (
	// artstationSearchURL is the JSON endpoint behind the search page.
	artstationSearchURL = "https://www.artstation.com/api/v2/search/projects.json"
	// artstationSiteURL is the site root.
	artstationSiteURL = "https://www.artstation.com"
	// artstationPerPage is the page size; 30 keeps the response near 25 KiB.
	artstationPerPage = 30
	// artstationMaxPage caps paging at the depth where relevance holds up.
	artstationMaxPage = 5
	// artstationSnippetRunes is the display budget, ellipsis included.
	artstationSnippetRunes = 300
)

func init() {
	engine.Register("artstation", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newArtstationEngine(cfg), nil
	})
}

// newArtstationEngine builds the engine with its default metadata.
func newArtstationEngine(cfg config.EngineConfig) *artstation {
	return &artstation{Base: engine.NewBase(cfg, engine.Info{
		Name:       "artstation",
		Key:        "artstation",
		Shortcut:   "as",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    artstationMaxPage,
		Weight:     1.0,
	})}
}

// artstationSearch is the response envelope.
type artstationSearch struct {
	TotalCount int                 `json:"total_count"`
	Data       []artstationProject `json:"data"`
}

// artstationProject is one artwork. The search records carry no likes or
// publication date, only what the card renders.
type artstationProject struct {
	ID     int             `json:"id"`
	HashID string          `json:"hash_id"`
	URL    string          `json:"url"`
	Title  string          `json:"title"`
	Cover  string          `json:"smaller_square_cover_url"`
	Adult  bool            `json:"is_adult_content"`
	Icons  artstationIcons `json:"icons"`
	User   artstationUser  `json:"user"`
}

// artstationIcons says which media the project holds. Several can be true at
// once ("a video inside an image set"), so the kind picker is ordered.
type artstationIcons struct {
	Video          bool `json:"video"`
	Image          bool `json:"image"`
	Model3D        bool `json:"model3d"`
	Marmoset       bool `json:"marmoset"`
	Pano           bool `json:"pano"`
	MultipleImages bool `json:"multiple_images"`
	VideoClip      bool `json:"video_clip"`
}

// artstationUser is the artist. `full_name` is often empty; `username` is the
// handle that always exists.
type artstationUser struct {
	Username string `json:"username"`
	FullName string `json:"full_name"`
}

func (a *artstation) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := a.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("page", strconv.Itoa(page))
	// Without per_page the endpoint answers 400, so it is always sent.
	args.Set("per_page", strconv.Itoa(artstationPerPage))

	req := netx.NewRequest(http.MethodGet, artstationSearchURL+"?"+args.Encode())
	req.SetHeader("Accept", "application/json")
	req.SetHeader("Referer", artstationSiteURL+"/search?query="+url.QueryEscape(q.Query))
	return req, nil
}

func (a *artstation) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var payload artstationSearch
	if err := json.Unmarshal(resp.Body, &payload); err != nil {
		return nil, fmt.Errorf("artstation: decode response: %w", err)
	}

	out := &engine.Results{}
	for _, project := range payload.Data {
		// The API flags adult projects; the images category is served to every
		// client, so they are dropped instead of filtered downstream.
		if project.Adult {
			continue
		}
		pageURL := engine.AbsURL(artstationSiteURL, project.URL)
		imgSrc := engine.AbsURL(artstationSiteURL, project.Cover)
		kind := artstationKind(project)
		author := artstationAuthor(project.User)
		title := engine.CleanSpace(project.Title)
		if title == "" && author != "" {
			title = author + " · " + kind
		}
		if pageURL == "" || imgSrc == "" || title == "" {
			continue
		}

		out.Add(a.Info().Name, models.Result{
			URL:          pageURL,
			Title:        title,
			Content:      artstationClip(artstationContent(author, kind), artstationSnippetRunes),
			ImgSrc:       imgSrc,
			ThumbnailSrc: imgSrc,
			Metadata:     artstationMetaFields(project, kind),
		})
	}

	return out, nil
}

// artstationKind names the media of a project, most specific first.
func artstationKind(p artstationProject) string {
	switch {
	case p.Icons.Model3D || p.Icons.Marmoset:
		return "3D model"
	case p.Icons.Video || p.Icons.VideoClip:
		return "video"
	case p.Icons.Pano:
		return "panorama"
	case p.Icons.MultipleImages:
		return "illustration set"
	case p.Icons.Image:
		return "illustration"
	}
	return "artwork"
}

// artstationAuthor prefers the display name and falls back to the handle.
func artstationAuthor(u artstationUser) string {
	return engine.CleanSpace(engine.FirstNonEmpty(u.FullName, u.Username))
}

// artstationContent builds "by <author> · <kind>".
func artstationContent(author, kind string) string {
	parts := make([]string, 0, 2)
	if author != "" {
		parts = append(parts, "by "+author)
	}
	if kind != "" {
		parts = append(parts, kind)
	}
	return strings.Join(parts, " · ")
}

// artstationMetaFields exposes the author handle and the media kind.
func artstationMetaFields(p artstationProject, kind string) map[string]string {
	meta := map[string]string{}
	if author := engine.CleanSpace(engine.FirstNonEmpty(p.User.FullName, p.User.Username)); author != "" {
		meta["author"] = author
	}
	if handle := engine.CleanSpace(p.User.Username); handle != "" {
		meta["username"] = handle
	}
	if kind != "" {
		meta["kind"] = kind
	}
	if hash := engine.CleanSpace(p.HashID); hash != "" {
		meta["hash_id"] = hash
	}
	return meta
}

// artstationClip caps a snippet at max runes, ellipsis included.
func artstationClip(s string, max int) string {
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
