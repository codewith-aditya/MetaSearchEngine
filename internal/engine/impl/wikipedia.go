package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wikipedia uses the MediaWiki action API with generator=search, which
// returns intros, links and thumbnails in one round trip. The top hit is also
// surfaced as an infobox, which is what makes the engine useful in the UI.
type wikipedia struct{ *engine.Base }

func init() {
	engine.Register("wikipedia", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &wikipedia{Base: engine.NewBase(cfg, engine.Info{
			Name:       "wikipedia",
			Key:        "wikipedia",
			Shortcut:   "wp",
			Categories: engine.JoinCategories("general", "science"),
			Paging:     true,
			MaxPage:    10,
			Language:   true,
			Weight:     1.0,
		})}, nil
	})
}

// wikiAPI is the subset of the MediaWiki response the engine reads.
type wikiAPI struct {
	Query struct {
		Pages []struct {
			PageID    int    `json:"pageid"`
			Title     string `json:"title"`
			Extract   string `json:"extract"`
			FullURL   string `json:"fullurl"`
			Index     int    `json:"index"`
			Thumbnail *struct {
				Source string `json:"source"`
			} `json:"thumbnail"`
		} `json:"pages"`
	} `json:"query"`
}

// wikiHost resolves the language subdomain, defaulting to English.
func wikiHost(language string) string {
	lang := googleLang(language)
	if lang == "" || lang == "auto" {
		lang = "en"
	}
	// MediaWiki language codes are lower case and use a dash for variants.
	lang = strings.ReplaceAll(strings.ToLower(lang), "_", "-")
	if len(lang) > 2 && strings.Contains(lang, "-") {
		lang = strings.SplitN(lang, "-", 2)[0]
	}
	return lang
}

func (w *wikipedia) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	locale := queryLocale(q)
	host := ""
	if region := traitRegion("wikipedia", locale); region != "" {
		host = region
	} else if lang := traitLanguage("wikipedia", locale); lang != "" {
		host = lang
	}
	if host == "" {
		host = wikiHost(q.Language)
	}
	// A pinned language lives in the typed settings field, not in Extra; read
	// both so an operator's pin actually wins over the query language.
	if pinned := w.Config().Language; strings.TrimSpace(pinned) != "" {
		host = strings.TrimSpace(pinned)
	} else if override := w.Config().ExtraStr("language", ""); override != "" {
		host = override
	}

	page := q.PageNo
	if page < 1 {
		page = 1
	}

	args := url.Values{}
	args.Set("action", "query")
	args.Set("format", "json")
	args.Set("formatversion", "2")
	args.Set("generator", "search")
	args.Set("gsrsearch", q.Query)
	args.Set("gsrlimit", "10")
	args.Set("gsroffset", fmt.Sprint((page-1)*10))
	args.Set("prop", "extracts|pageimages|info")
	args.Set("inprop", "url")
	args.Set("exintro", "1")
	args.Set("explaintext", "1")
	args.Set("exchars", "600")
	args.Set("piprop", "thumbnail")
	args.Set("pithumbsize", "300")
	args.Set("redirects", "1")

	u := fmt.Sprintf("https://%s.wikipedia.org/w/api.php?%s", host, args.Encode())
	req := netx.NewRequest(http.MethodGet, u)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (w *wikipedia) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var api wikiAPI
	if err := json.Unmarshal(resp.Body, &api); err != nil {
		return nil, fmt.Errorf("wikipedia: parse error: %w", err)
	}
	out := &engine.Results{}

	pages := api.Query.Pages
	// The API does not guarantee ordering when a generator is used.
	for i := 1; i < len(pages); i++ {
		for j := i; j > 0 && pages[j-1].Index > pages[j].Index; j-- {
			pages[j-1], pages[j] = pages[j], pages[j-1]
		}
	}

	for _, page := range pages {
		if page.Title == "" || page.FullURL == "" {
			continue
		}
		content := engine.CleanSpace(page.Extract)
		if len(content) > 400 {
			content = strings.TrimSpace(content[:400]) + "…"
		}
		res := models.Result{
			URL:     page.FullURL,
			Title:   page.Title,
			Content: content,
		}
		if page.Thumbnail != nil {
			res.ThumbnailSrc = page.Thumbnail.Source
			res.ImgSrc = page.Thumbnail.Source
		}
		out.Add(w.Info().Name, res)
	}

	if len(pages) > 0 && pages[0].Extract != "" {
		out.Infoboxes = append(out.Infoboxes, models.Infobox{
			Infobox: "wikipedia",
			ID:      pages[0].Title,
			Content: engine.CleanSpace(pages[0].Extract),
			Engine:  w.Info().Name,
			URLs: []models.InfoboxURL{{
				Title: pages[0].Title,
				URL:   pages[0].FullURL,
			}},
		})
	}

	return out, nil
}
