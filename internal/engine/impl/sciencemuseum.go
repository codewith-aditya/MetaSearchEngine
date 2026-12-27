package impl

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// sciencemuseum searches the Science Museum Group collection: the objects of
// the Science Museum, the National Railway Museum, the Science and Industry
// Museum and Locomotion, roughly 425 000 records with the photographed ones
// served from the group's image server.
//
// The collection site has no public API, so this engine reads the server
// rendered search page. One hit is an <a> wrapping an article card:
//
//	<a href="https://collection.sciencemuseumgroup.org.uk/objects/co424467/moon-globe-by-john-russell-england-1797"
//	   aria-label="Moon globe by John Russell, England, 1797">
//	  <article class="resultcard resultcard--objects">
//	    <figure class="resultcard__figure">
//	      <img src="https://coimages.sciencemuseumgroup.org.uk/298/563/large_thumbnail_1949_0117_0001__0001_.jpg" ...>
//	    </figure>
//	    <div class="resultcard__info">
//	      <h2 class="resultcard__title">Moon globe by John Russell, England, 1797</h2>
//	      <p class="resultcard__description">1797</p>
//	      ...
//	    </div>
//	  </article>
//	</a>
//
// The page is behind CloudFront and answers 403 to clients that do not look
// like a browser and 429 to bursts, so the request carries a browser identity
// and the engine asks for one page per query. Paging is page[number], as the
// pagination links of the page itself spell out.
type sciencemuseum struct{ *engine.Base }

const (
	// smgSearchEndpoint is the server rendered search page.
	smgSearchEndpoint = "https://collection.sciencemuseumgroup.org.uk/search"
	// smgSiteURL is the origin the result links are resolved against.
	smgSiteURL = "https://collection.sciencemuseumgroup.org.uk"
	// smgDefaultMaxPage caps paging at what the site itself offers.
	smgDefaultMaxPage = 10
	// smgUserAgent is required: the CloudFront front end answers 403 to the
	// bare Go client.
	smgUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	// smgCard is the XPath of one object card: the anchor that links the object
	// and carries its title as aria-label. The same result list also renders
	// resultcard--people biographies; an image engine leaves those out.
	smgCard = `//a[@aria-label][.//article[contains(@class,'resultcard--objects')]]`
	// smgTitle is the visible headline inside the card.
	smgTitle = `.//h2[contains(@class,'resultcard__title')]`
	// smgImage is the photograph of the object.
	smgImage = `.//img/@src`
	// smgDescription is one of the three metadata lines (date, materials,
	// maker); empty ones are printed by the template and skipped here.
	smgDescription = `.//p[contains(@class,'resultcard__description')]`
)

func init() {
	engine.Register("sciencemuseum", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newScienceMuseumEngine(cfg), nil
	})
}

// newScienceMuseumEngine builds the engine with its default metadata; the test
// calls it directly so it asserts the same Info the registry serves.
func newScienceMuseumEngine(cfg config.EngineConfig) *sciencemuseum {
	return &sciencemuseum{Base: engine.NewBase(cfg, engine.Info{
		Name:       "sciencemuseum",
		Key:        "sciencemuseum",
		Shortcut:   "smg",
		Categories: engine.JoinCategories(models.CategoryImages),
		Paging:     true,
		MaxPage:    smgDefaultMaxPage,
		Weight:     1.0,
	})}
}

func (s *sciencemuseum) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	page := q.PageNo
	if page < 1 {
		page = 1
	}
	if max := s.Info().MaxPage; max > 0 && page > max {
		return nil, nil
	}

	args := url.Values{}
	args.Set("q", q.Query)
	if page > 1 {
		args.Set("page[number]", strconv.Itoa(page))
	}

	req := netx.NewRequest(http.MethodGet, smgSearchEndpoint+"?"+args.Encode())
	req.SetHeader("Accept", "text/html,application/xhtml+xml")
	req.SetHeader("Accept-Language", "en-GB,en;q=0.9")
	req.SetHeader("User-Agent", smgUserAgent)
	return req, nil
}

func (s *sciencemuseum) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	if doc == nil {
		return nil, fmt.Errorf("sciencemuseum: unparsable document")
	}

	out := &engine.Results{}
	for _, card := range engine.Find(doc, smgCard) {
		link := engine.AbsURL(smgSiteURL, engine.Attr(card, "href"))
		if link == "" {
			continue
		}
		title := engine.FindText(card, smgTitle)
		if title == "" {
			title = engine.Unescape(engine.Attr(card, "aria-label"))
		}
		title = engine.CleanSpace(title)
		if title == "" {
			continue
		}
		// Cards without a photograph are the people, documents and topics of
		// the same result list; an image engine leaves them to the object page.
		picture := engine.AbsURL(smgSiteURL, engine.FindAttr(card, smgImage))
		if picture == "" {
			continue
		}

		out.Add(s.Info().Name, models.Result{
			URL:          link,
			Title:        title,
			Content:      sciencemuseumContent(card),
			ImgSrc:       picture,
			ThumbnailSrc: picture,
		})
	}

	if len(out.Results) == 0 {
		return nil, fmt.Errorf("sciencemuseum: no result card found")
	}
	return out, nil
}

// sciencemuseumContent joins the metadata lines the card prints, e.g. the
// production date and the material. Cards with all three lines empty still get
// a label so no hit is shown without a snippet.
func sciencemuseumContent(card *html.Node) string {
	parts := make([]string, 0, 3)
	for _, node := range engine.Find(card, smgDescription) {
		if text := engine.Text(node); text != "" {
			parts = append(parts, text)
		}
	}
	if len(parts) == 0 {
		return "Science Museum Group collection"
	}
	return museumClip(strings.Join(parts, " · "), museumSnippetRunes)
}
