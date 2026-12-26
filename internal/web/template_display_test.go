package web

// Display tests for the result templates: the images and videos categories
// render as a card grid, everything else keeps the text list, and the cards
// degrade instead of breaking (no thumbnail -> text card, no length -> no
// duration badge).
//
// The engine registry is global, so the fake engine below registers its own
// key and serves every category the grid uses. It answers from a loopback
// endpoint, like internal/web/server_test.go does, so the whole request path
// runs without leaving the machine.

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
	"metasucherengine/internal/search"
)

// displayTestEngineKey is the registry key of the engine these tests use; it
// deliberately differs from the keys other test files register.
const displayTestEngineKey = "displaytestfake"

// displayTestEngineName is the display name in the settings entry, which is
// also what the templates show in the sidebar and the timing list.
const displayTestEngineName = "displayfake"

func init() {
	engine.Register(displayTestEngineKey, func(ec config.EngineConfig) (engine.Engine, error) {
		return &displayTestEngine{Base: engine.NewBase(ec, engine.Info{
			Categories: engine.JoinCategories(
				models.CategoryImages, models.CategoryVideos, models.CategoryGeneral),
			Weight: 1,
		})}, nil
	})
}

// displayTestEngine returns a fixed result set per category, so the test can
// assert on markup it owns instead of on network fixtures.
type displayTestEngine struct {
	*engine.Base
}

func (f *displayTestEngine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	url := f.Config().ExtraStr("url", "")
	if url == "" {
		return nil, errors.New("display test engine has no url configured")
	}
	return netx.NewRequest(http.MethodGet, url), nil
}

func (f *displayTestEngine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	out := &engine.Results{}
	name := f.Info().Name

	switch displayTestQueryCategory(q) {
	case models.CategoryImages:
		out.Add(name,
			// Both sources: the card must prefer the thumbnail.
			models.Result{
				URL:          "https://img.example.test/gopher.png",
				Title:        "Gopher diagram",
				Content:      "image result with a thumbnail",
				ThumbnailSrc: "https://img.example.test/gopher-thumb.png",
				ImgSrc:       "https://img.example.test/gopher.png",
			},
			// ImgSrc only: the card must fall back to it.
			models.Result{
				URL:    "https://img.example.test/only-img.png",
				Title:  "Only an image source",
				ImgSrc: "https://img.example.test/only-img.png",
			},
			// No image at all: the card must degrade to text.
			models.Result{
				URL:     "https://img.example.test/no-thumb",
				Title:   "No image source",
				Content: "nothing to show as a picture",
			},
		)
	case models.CategoryVideos:
		out.Add(name,
			// Length in Metadata: poster plus duration badge.
			models.Result{
				URL:          "https://video.example.test/talk",
				Title:        "A recorded talk",
				ThumbnailSrc: "https://video.example.test/talk.jpg",
				Metadata:     map[string]string{"length": "12:34"},
			},
			// Poster but no length: the badge must not appear.
			models.Result{
				URL:          "https://video.example.test/silent",
				Title:        "A clip without a length",
				ThumbnailSrc: "https://video.example.test/silent.jpg",
			},
		)
	default:
		out.Add(name,
			models.Result{
				URL:     "https://example.test/text-one",
				Title:   "Text result one",
				Content: "first snippet",
			},
			models.Result{
				URL:     "https://example.test/text-two",
				Title:   "Text result two",
				Content: "second snippet",
			},
		)
	}
	return out, nil
}

// displayTestQueryCategory picks the result set: the images and videos
// categories get their own, everything else gets plain text results.
func displayTestQueryCategory(q *models.SearchQuery) string {
	if q == nil {
		return models.CategoryGeneral
	}
	for _, cat := range q.Categories {
		switch models.NormalizeCategory(cat) {
		case models.CategoryImages, models.CategoryVideos:
			return models.NormalizeCategory(cat)
		}
	}
	return models.CategoryGeneral
}

// newDisplayTestHandler wires a Server with the fake engine above, the same
// way internal/web/server_test.go's newTestHandler does.
func newDisplayTestHandler(t *testing.T) http.Handler {
	t.Helper()

	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = io.WriteString(w, "ok\n")
	}))
	t.Cleanup(endpoint.Close)

	cfg := config.Default()
	cfg.Engines = []config.EngineConfig{{
		Name:     displayTestEngineName,
		Engine:   displayTestEngineKey,
		Shortcut: "df",
		Categories: []string{
			models.CategoryImages, models.CategoryVideos, models.CategoryGeneral,
		},
		Extra: map[string]any{"url": endpoint.URL + "/results"},
	}}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	searcher, err := search.New(cfg, nil)
	if err != nil {
		t.Fatalf("new searcher: %v", err)
	}
	srv, err := New(cfg, searcher, nil)
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	t.Cleanup(srv.Close)
	return srv.Handler()
}

// displayPage fetches target and returns the body, failing on a non-200.
func displayPage(t *testing.T, h http.Handler, target string) string {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s: status = %d, want 200 (body: %s)", target, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// displayWant fails the test for every fragment the page must contain.
func displayWant(t *testing.T, page string, wanted ...string) {
	t.Helper()

	for _, want := range wanted {
		if !strings.Contains(page, want) {
			t.Errorf("page does not contain %q", want)
		}
	}
}

// displayWantNot fails the test for every fragment the page must not contain.
func displayWantNot(t *testing.T, page string, forbidden ...string) {
	t.Helper()

	for _, not := range forbidden {
		if strings.Contains(page, not) {
			t.Errorf("page unexpectedly contains %q", not)
		}
	}
}

func TestDisplayImagesCategoryUsesCardsGrid(t *testing.T) {
	h := newDisplayTestHandler(t)
	page := displayPage(t, h, "/search?q=gopher&category=images")

	// The grid replaces the text list for this category.
	displayWant(t, page,
		`<ol class="cards-grid"`,
		`class="media-card media-card-text"`,
		`class="media-card-link"`,
		`class="media-card-thumb"`,
		`class="media-card-title"`,
		`class="media-card-host"`,
	)
	displayWantNot(t, page, `<ol class="results">`)

	// The thumbnail wins over ImgSrc, and ImgSrc is the fallback.
	displayWant(t, page,
		`src="https://img.example.test/gopher-thumb.png"`,
		`src="https://img.example.test/only-img.png"`,
		`href="https://img.example.test/gopher.png"`,
		`<span class="media-card-title">Gopher diagram</span>`,
		`<span class="media-card-host">img.example.test/gopher.png</span>`,
	)
	displayWantNot(t, page, `src="https://img.example.test/gopher.png"`)

	// Two of the three results carry a picture; the third is a text card.
	if got, want := strings.Count(page, `class="media-card-thumb"`), 2; got != want {
		t.Errorf("cards with a thumbnail = %d, want %d", got, want)
	}
	if got, want := strings.Count(page, `class="media-card media-card-text"`), 1; got != want {
		t.Errorf("text cards = %d, want %d", got, want)
	}
	// No poster on the degraded card means no empty image element.
	if strings.Contains(page, `src=""`) {
		t.Error("page renders an image with an empty src")
	}
}

func TestDisplayVideosCategoryShowsPosterWithDurationBadge(t *testing.T) {
	h := newDisplayTestHandler(t)
	page := displayPage(t, h, "/search?q=talk&category=videos")

	displayWant(t, page,
		`<ol class="cards-grid"`,
		`class="media-card media-card-video"`,
		`class="media-card-poster"`,
		`class="media-card-duration">12:34<`,
		`src="https://video.example.test/talk.jpg"`,
		`src="https://video.example.test/silent.jpg"`,
	)
	displayWantNot(t, page, `<ol class="results">`)

	// Two posters, exactly one of which carries a length.
	if got, want := strings.Count(page, `class="media-card-thumb"`), 2; got != want {
		t.Errorf("video posters = %d, want %d", got, want)
	}
	if got, want := strings.Count(page, `class="media-card-duration"`), 1; got != want {
		t.Errorf("duration badges = %d, want %d (a result without a length has no badge)", got, want)
	}
	if strings.Contains(page, `class="media-card media-card-text"`) {
		t.Error("a video with a poster is rendered as a text card")
	}
}

func TestDisplayGeneralCategoryKeepsTextLayout(t *testing.T) {
	h := newDisplayTestHandler(t)
	page := displayPage(t, h, "/search?q=text")

	displayWant(t, page,
		`<ol class="results">`,
		`class="result-title"`,
		`class="result-url"`,
		`Text result one`,
		`Text result two`,
	)
	// The card grid is for the media categories only.
	displayWantNot(t, page, `cards-grid`, `media-card`)
}

func TestDisplayPagesContainNoScriptOrInlineStyle(t *testing.T) {
	h := newDisplayTestHandler(t)

	for _, target := range []string{
		"/",
		"/search?q=text",
		"/search?q=gopher&category=images",
		"/search?q=talk&category=videos",
	} {
		page := displayPage(t, h, target)
		// The CSP allows style-src 'self' and default-src 'self' only: the
		// pages must carry their styling in /static/style.css.
		displayWantNot(t, page, "<script", "style=", "<style")
		displayWant(t, page, `rel="stylesheet" href="/static/style.css"`)
	}
}
