package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"

	"golang.org/x/net/html"
)

// standardebooks searches Standard Ebooks, a volunteer project that takes
// public-domain titles from Project Gutenberg, re-typesets them, and publishes
// them as finished ebooks with proper covers and metadata. It fills the files
// category next to gutenberg: same shelf, different edition.
//
// The site's browse page is server rendered and carries JSON-LD microdata:
//
//	<ol class="ebooks-list list">
//	  <li typeof="schema:Book" about="/ebooks/matthew-arnold/poetry">
//	    <div class="thumbnail-container"><a href="/ebooks/matthew-arnold/poetry">
//	      <img src="/images/covers/matthew-arnold_poetry/<sha>/cover@2x.jpg"
//	           property="schema:image"/></a></div>
//	    <p><a href="/ebooks/matthew-arnold/poetry" property="schema:url">
//	      <span property="schema:name">Poetry</span></a></p>
//	    <div><p class="author"><a href="/ebooks/matthew-arnold">Matthew Arnold</a></p></div>
//	    <div class="details"><p>100,242 words · 74.93 reading ease</p>
//	      <ul class="tags"><li><a href="/subjects/poetry">Poetry</a></li></ul>
//	    </div>
//	  </li>
//	</ol>
//
// `view=list` is what makes the length, the reading ease and the subject tags
// appear; the grid view (the site default) prints only the cover and the title.
// Paging is `page=N` over `per-page=` hits, both plain query parameters, and
// the relevance order is the site's own default.
type standardebooks struct{ *engine.Base }

const (
	// standardebooksBaseURL is the catalogue root; `base_url` overrides it.
	standardebooksBaseURL = "https://standardebooks.org"
	// standardebooksSearchPath is the server rendered browse page.
	standardebooksSearchPath = "/ebooks"
	// standardebooksPerPage is the number of hits asked for per page; the site
	// offers 12, 24 and 48.
	standardebooksPerPage = 24
	// standardebooksDefaultMaxPage caps the page number: relevance decays
	// quickly and every page costs a full document.
	standardebooksDefaultMaxPage = 5
	// standardebooksSnippetChars is the display budget, ellipsis included.
	standardebooksSnippetChars = 300
)

func init() {
	engine.Register("standardebooks", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newStandardEbooksEngine(cfg), nil
	})
}

// newStandardEbooksEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newStandardEbooksEngine(cfg config.EngineConfig) *standardebooks {
	return &standardebooks{Base: engine.NewBase(cfg, engine.Info{
		Name:       "standard ebooks",
		Key:        "standardebooks",
		Shortcut:   "seb",
		Categories: engine.JoinCategories(models.CategoryFiles, models.CategoryGeneral),
		Paging:     true,
		MaxPage:    standardebooksDefaultMaxPage,
		Weight:     1.0,
	})}
}

// baseURL is the catalogue root, honouring a `base_url` setting so a mirror
// can be used.
func (s *standardebooks) baseURL() string {
	return strings.TrimSuffix(strings.TrimSpace(s.Config().ExtraStr("base_url", standardebooksBaseURL)), "/")
}

func (s *standardebooks) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := s.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("query", q.Query)
	args.Set("view", "list")
	args.Set("per-page", strconv.Itoa(standardebooksPerPage))
	if page > 1 {
		args.Set("page", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, s.baseURL()+standardebooksSearchPath+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	return req, nil
}

func (s *standardebooks) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("standardebooks: parse error, empty document")
	}
	base := s.baseURL()
	out := &engine.Results{}

	// One <li typeof="schema:Book"> per ebook; the microdata type is what the
	// page itself uses to describe the item, so it survives a class rename.
	for _, item := range engine.Find(doc, `//li[@typeof="schema:Book"]`) {
		href := engine.AbsURL(base, engine.FindAttr(item, `.//p/a[@property="schema:url"]/@href`))
		if !strings.HasPrefix(href, "http") {
			// about= repeats the same path on the <li>; use it when the anchor
			// is missing.
			href = engine.AbsURL(base, engine.Attr(item, "about"))
		}
		if !strings.HasPrefix(href, "http") {
			continue
		}

		title := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//p/a[@property="schema:url"]/span[@property="schema:name"]`)))
		if title == "" {
			continue
		}

		author := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//p[contains(concat(" ", normalize-space(@class), " "), " author ")]`)))
		details := engine.CleanSpace(engine.Text(engine.FindOne(item, `.//div[@class="details"]/p`)))
		subjects := standardebooksSubjects(item)

		res := models.Result{
			URL:      href,
			Title:    title,
			Content:  standardebooksContent(author, details, subjects),
			Metadata: standardebooksMetadata(author, subjects),
		}
		if cover := engine.AbsURL(base, engine.FindAttr(item, `.//img[@property="schema:image"]/@src`)); cover != "" {
			res.ThumbnailSrc = cover
			res.ImgSrc = cover
		}
		out.Add(s.Info().Name, res)
	}

	return out, nil
}

// standardebooksSubjects collects the subject tags the list view prints under
// the author. The grid view has no tag list, so an empty slice is normal.
func standardebooksSubjects(item *html.Node) []string {
	nodes := engine.Find(item, `.//ul[contains(concat(" ", normalize-space(@class), " "), " tags ")]/li/a`)
	subjects := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if name := engine.CleanSpace(engine.Text(node)); name != "" {
			subjects = append(subjects, name)
		}
	}
	return subjects
}

// standardebooksContent builds the line under a hit: author, length and reading
// ease, subjects. A hit without any of them keeps the contract's "snippet is
// never empty".
func standardebooksContent(author, details string, subjects []string) string {
	parts := make([]string, 0, 3)
	if author != "" {
		parts = append(parts, author)
	}
	if details != "" {
		parts = append(parts, details)
	}
	if len(subjects) > 0 {
		parts = append(parts, strings.Join(subjects, ", "))
	}
	if len(parts) == 0 {
		return "Standard Ebooks ebook"
	}
	return standardebooksClip(strings.Join(parts, " · "), standardebooksSnippetChars)
}

// standardebooksMetadata keeps the structured fields the UI can show later.
func standardebooksMetadata(author string, subjects []string) map[string]string {
	meta := map[string]string{}
	if author != "" {
		meta["author"] = author
	}
	if len(subjects) > 0 {
		meta["subjects"] = strings.Join(subjects, ", ")
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// standardebooksClip trims s to at most max runes, marking the cut with an
// ellipsis. The ellipsis is counted, so the result never exceeds max.
func standardebooksClip(s string, max int) string {
	s = strings.TrimSpace(s)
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
	return strings.TrimSpace(string(runes[:max-1])) + "…"
}
