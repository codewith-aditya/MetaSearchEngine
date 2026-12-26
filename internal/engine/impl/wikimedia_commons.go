package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"metasucherengine/internal/config"
	"metasucherengine/internal/engine"
	"metasucherengine/internal/models"
	"metasucherengine/internal/netx"
)

// wikimedia_commons searches the File: namespace of Wikimedia Commons, the
// media repository every other wiki illustrates itself from.
//
// The call is the MediaWiki action API with generator=search restricted to
// gsrnamespace=6: the search returns files, and prop=imageinfo adds — in the
// same round trip — the description page URL, the original upload, a thumbnail
// at iiurlwidth, the MIME type, the pixel size and the extmetadata block that
// carries the description, the author and the licence. There is no HTML to
// scrape and no second request per hit.
//
// A result links to the file description page, because that is where the
// licence and the author live; ImgSrc and ThumbnailSrc point at the image
// itself, so a grid can render without hot-linking the full-size original.
type wikimediaCommons struct{ *engine.Base }

const (
	// commonsAPI is the Commons action API endpoint. Commons has no language
	// subdomains: the repository is multilingual and the descriptions come
	// back in whatever language the uploader wrote, so the engine does not
	// advertise the language trait.
	commonsAPI = "https://commons.wikimedia.org/w/api.php"
	// commonsUA is the identity Wikimedia's robot policy asks for. The browser
	// user agents netx rotates are answered with HTTP 429 ("We suspect this
	// request is automated") by the Wikimedia edge, a descriptive agent with a
	// version is served normally; both outcomes were re-measured from this repo
	// on 2026-12-27 against en.wikiquote.org, and wikidata.go records the same
	// finding. Every Wikimedia engine sets it for that reason.
	commonsUA = "metasucherengine/0.1 (metasearch)"
	// commonsNamespaceFile is the File: namespace — the only one with
	// imageinfo, and the reason a plain article search returns nothing here.
	commonsNamespaceFile = 6
	// commonsPageSize is the number of files requested per page.
	commonsPageSize = 10
	// commonsThumbWidth is the width handed to iiurlwidth. Commons serves a
	// bucket close to it (300 comes back as the 330px bucket, with the real
	// width in thumbwidth), which is fine for a result list.
	commonsThumbWidth = 300
	// commonsProseChars is how much of the description survives before the
	// file facts are appended; commonsContentChars is the budget for the whole
	// line, so the facts are never clipped away by a long description.
	commonsProseChars   = 180
	commonsContentChars = 300
)

func init() {
	engine.Register("wikimedia_commons", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newWikimediaCommonsEngine(cfg), nil
	})
}

// newWikimediaCommonsEngine builds the engine with its default metadata. The
// test calls it directly so it asserts the same Info the registry serves.
func newWikimediaCommonsEngine(cfg config.EngineConfig) *wikimediaCommons {
	return &wikimediaCommons{Base: engine.NewBase(cfg, engine.Info{
		Name:       "wikimedia commons",
		Key:        "wikimedia_commons",
		Shortcut:   "wc",
		Categories: engine.JoinCategories(models.CategoryImages, models.CategoryFiles),
		Paging:     true,
		MaxPage:    10,
		Language:   false,
		Weight:     1.0,
	})}
}

// commonsAnswer is the subset of the MediaWiki answer the engine reads.
type commonsAnswer struct {
	Query struct {
		Pages []commonsPage `json:"pages"`
	} `json:"query"`
	// Error is how the API reports a refused search (a whole answer with HTTP
	// 200), for instance cirrussearch-too-busy-error. Reporting it as an error
	// keeps it visible in unresponsive_engines instead of looking like "no
	// results".
	Error *struct {
		Code string `json:"code"`
		Info string `json:"info"`
	} `json:"error"`
}

// commonsPage is one File: hit.
type commonsPage struct {
	PageID    int            `json:"pageid"`
	Title     string         `json:"title"`
	Index     int            `json:"index"`
	ImageInfo []commonsImage `json:"imageinfo"`
}

// commonsImage is the imageinfo entry: the file, its thumbnail and the
// metadata Commons derives from the file description page.
type commonsImage struct {
	Size           int64                   `json:"size"`
	Width          int                     `json:"width"`
	Height         int                     `json:"height"`
	Mime           string                  `json:"mime"`
	URL            string                  `json:"url"`
	DescriptionURL string                  `json:"descriptionurl"`
	ThumbURL       string                  `json:"thumburl"`
	ThumbWidth     int                     `json:"thumbwidth"`
	ThumbHeight    int                     `json:"thumbheight"`
	ExtMetadata    map[string]commonsField `json:"extmetadata"`
}

// commonsField is one extmetadata entry. Value is HTML on Commons — the
// description and the author are rendered wikitext with links — so it is
// flattened before it can reach a result.
//
// Value is kept raw because extmetadata mixes JSON strings and JSON numbers
// (CommonsMetadataExtension is 1.2, not "1.2"); a plain string field fails the
// whole answer on the numeric entries.
type commonsField struct {
	Value  json.RawMessage `json:"value"`
	Source string          `json:"source"`
}

// text decodes the field value: a JSON string keeps its characters, anything
// else (a number, a boolean) keeps its literal form, and null is empty.
func (f commonsField) text() string {
	raw := strings.TrimSpace(string(f.Value))
	if raw == "" || raw == "null" {
		return ""
	}
	if strings.HasPrefix(raw, `"`) {
		var decoded string
		if err := json.Unmarshal(f.Value, &decoded); err == nil {
			return decoded
		}
	}
	return raw
}

func (c *wikimediaCommons) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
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
	args.Set("gsrnamespace", fmt.Sprint(commonsNamespaceFile))
	args.Set("gsrlimit", fmt.Sprint(commonsPageSize))
	args.Set("gsroffset", fmt.Sprint((page-1)*commonsPageSize))
	args.Set("prop", "imageinfo")
	args.Set("iiprop", "url|size|mime|extmetadata")
	args.Set("iiurlwidth", fmt.Sprint(commonsThumbWidth))
	args.Set("redirects", "1")

	req := netx.NewRequest(http.MethodGet, commonsAPI+"?"+args.Encode())
	req.SetHeader("User-Agent", commonsUA)
	req.SetHeader("Accept", "application/json")
	return req, nil
}

func (c *wikimediaCommons) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	var answer commonsAnswer
	if err := json.Unmarshal(resp.Body, &answer); err != nil {
		return nil, fmt.Errorf("wikimedia_commons: parse error: %w", err)
	}
	if answer.Error != nil {
		return nil, fmt.Errorf("wikimedia_commons: %s: %s", answer.Error.Code, engine.CleanSpace(answer.Error.Info))
	}

	pages := answer.Query.Pages
	// A generator does not guarantee the order of the pages it returns.
	sort.SliceStable(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })

	out := &engine.Results{}
	for _, page := range pages {
		// A file can come back without imageinfo (deleted revision, sitelink
		// only); there is nothing to show for it.
		if len(page.ImageInfo) == 0 {
			continue
		}
		info := page.ImageInfo[0]
		title := commonsTitle(page.Title)
		link := wikimediaCleanURL(info.DescriptionURL)
		if title == "" || link == "" {
			continue
		}

		image := engine.FirstNonEmpty(wikimediaCleanURL(info.ThumbURL), wikimediaCleanURL(info.URL))
		res := models.Result{
			URL:          link,
			Title:        title,
			Content:      commonsContent(info),
			ThumbnailSrc: image,
			ImgSrc:       image,
			Metadata:     commonsMetadata(info),
		}
		out.Add(c.Info().Name, res)
	}

	return out, nil
}

// commonsTitle turns "File:Cat November 2010-1a.jpg" into a display title. The
// namespace prefix is noise in a result list and underscores are wikitext; the
// extension is kept because it tells an SVG diagram from a photograph.
func commonsTitle(raw string) string {
	title := engine.CleanSpace(strings.ReplaceAll(raw, "_", " "))
	title = strings.TrimPrefix(title, "File:")
	return engine.CleanSpace(title)
}

// commonsContent renders the line under an image hit: what the file shows,
// followed by the author, the pixel size, the MIME type and the licence. The
// facts are what makes an image result verifiable, so the prose is clipped
// first and the budget for the joined line keeps them intact.
func commonsContent(info commonsImage) string {
	prose := commonsText(info.ExtMetadata, "ImageDescription")
	if prose == "" {
		prose = commonsText(info.ExtMetadata, "ObjectName")
	}
	prose = wikimediaClip(prose, commonsProseChars)

	parts := make([]string, 0, 5)
	if prose != "" {
		parts = append(parts, prose)
	}
	if author := commonsText(info.ExtMetadata, "Artist"); author != "" {
		parts = append(parts, author)
	}
	if info.Width > 0 && info.Height > 0 {
		parts = append(parts, fmt.Sprintf("%d×%d px", info.Width, info.Height))
	}
	if mime := engine.CleanSpace(info.Mime); mime != "" {
		parts = append(parts, mime)
	}
	if licence := commonsText(info.ExtMetadata, "LicenseShortName"); licence != "" {
		parts = append(parts, licence)
	}
	if len(parts) == 0 {
		return "Wikimedia Commons file"
	}
	return wikimediaClip(strings.Join(parts, " · "), commonsContentChars)
}

// commonsMetadata keeps the structured fields so the JSON API carries more than
// the rendered line.
func commonsMetadata(info commonsImage) map[string]string {
	meta := map[string]string{}
	if mime := engine.CleanSpace(info.Mime); mime != "" {
		meta["mime"] = mime
	}
	if info.Width > 0 {
		meta["width"] = fmt.Sprint(info.Width)
	}
	if info.Height > 0 {
		meta["height"] = fmt.Sprint(info.Height)
	}
	if info.Size > 0 {
		meta["size"] = fmt.Sprint(info.Size)
	}
	if author := commonsText(info.ExtMetadata, "Artist"); author != "" {
		meta["author"] = author
	}
	if licence := commonsText(info.ExtMetadata, "LicenseShortName"); licence != "" {
		meta["license"] = licence
	}
	if len(meta) == 0 {
		return nil
	}
	return meta
}

// commonsText flattens one extmetadata value to plain text: the entries carry
// rendered HTML and HTML entities, which must not leak into a snippet.
func commonsText(fields map[string]commonsField, key string) string {
	field, ok := fields[key]
	if !ok {
		return ""
	}
	raw := strings.TrimSpace(field.text())
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "<") {
		return engine.CleanSpace(engine.Unescape(raw))
	}
	// engine.Text decodes the entities and collapses the whitespace the markup
	// left behind.
	return engine.Text(engine.ParseHTML([]byte(raw)))
}

// wikimediaCleanURL keeps only absolute http(s) URLs and drops the utm_*
// parameters the Wikimedia edge now appends to upload and thumbnail URLs, so a
// tracking parameter never reaches the UI or the JSON API (the post-search
// tracker pipeline only sees result URLs, and treats utm_* as noise too).
//
// Shared by the three Wikimedia engines in this package: commons, wikisource
// and wikiquote all receive upload.wikimedia.org / thumb.wikimedia.org URLs.
func wikimediaCleanURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "http://") && !strings.HasPrefix(raw, "https://") {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	query := u.Query()
	dropped := false
	// Deleting the current key while ranging is well defined in Go and visits
	// every remaining key, so this removes all of them.
	for key := range query {
		if strings.HasPrefix(strings.ToLower(key), "utm_") {
			query.Del(key)
			dropped = true
		}
	}
	if dropped {
		u.RawQuery = query.Encode()
	}
	return u.String()
}

// wikimediaClip trims s to at most max runes, marking the cut with an ellipsis.
// Counting runes keeps the cut on a character boundary, which byte slicing
// breaks for the non-Latin scripts these wikis serve.
func wikimediaClip(s string, max int) string {
	s = strings.TrimSpace(s)
	if s == "" || max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return strings.TrimSpace(string(runes[:max])) + "…"
}
