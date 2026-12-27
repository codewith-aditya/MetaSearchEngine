// SPDX-License-Identifier: AGPL-3.0-or-later

package impl

import (
	"bytes"
	"context"
	"encoding/xml"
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

// torznab searches a Torznab endpoint — Prowlarr, Jackett, or a tracker that
// speaks the specification directly. Torznab is Newznab's RSS dialect with
// torrent facts bolted on, so one adapter reaches every indexer an operator has
// already configured in those tools.
//
// Request shape (SearXNG's searx/engines/torznab.py):
//
//	GET <base_url>?t=search&q=<query>[&apikey=<api_key>][&cat=2000,5000]
//
// Response shape (torznab spec 1.3, Newznab RSS):
//
//	<rss xmlns:torznab="http://torznab.com/schemas/2015/feed">
//	 <channel><item>
//	  <title>Some.Release.1080p.WEB-DL</title>
//	  <guid>https://tracker.example/torrent/1234</guid>
//	  <link>https://tracker.example/download/1234.torrent</link>
//	  <comments>https://tracker.example/torrent/1234</comments>
//	  <pubDate>Mon, 06 May 2024 09:00:00 +0000</pubDate>
//	  <size>2147483648</size>
//	  <enclosure url="https://tracker.example/download/1234.torrent"
//	    length="2147483648" type="application/x-bittorrent"/>
//	  <torznab:attr name="seeders" value="41"/>
//	  <torznab:attr name="peers" value="55"/>
//	  <torznab:attr name="magneturl" value="magnet:?xt=urn:btih:..."/>
//	 </item></channel></rss>
//
// A rejected request answers a *different* root element:
//
//	<error code="100" description="Incorrect user credentials"/>
//
// Result URLs follow the spec's preference order: an http `guid`, then
// `comments`, then `link`, then the enclosure. An item whose only address is a
// magnet link keeps that magnet as its URL, because a result without any
// address would be dropped by the search layer.
type torznab struct {
	*engine.Base

	baseURL    string
	apiKey     string
	categories []string
}

const (
	// torznabSearchType is the Newznab function the request asks for.
	torznabSearchType = "search"
	// torznabSnippet caps the fact line shown under the title.
	torznabSnippet = 300
)

func init() {
	engine.Register("torznab", func(cfg config.EngineConfig) (engine.Engine, error) {
		return newTorznab(cfg)
	})
}

// newTorznab validates the settings entry: the endpoint and its API key are
// mandatory, because a Torznab indexer refuses anonymous searches with an
// <error> document rather than an answer.
func newTorznab(cfg config.EngineConfig) (*torznab, error) {
	raw := strings.TrimSpace(cfg.ExtraStr("base_url", ""))
	if raw == "" {
		return nil, fmt.Errorf(`torznab: option "base_url" is required, e.g. "http://localhost:9117/api/v2.0/indexers/all/results/torznab"`)
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("torznab: base_url %q is not a URL: %w", raw, err)
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return nil, fmt.Errorf("torznab: base_url %q needs an http or https scheme", raw)
	}
	if parsed.Host == "" {
		return nil, fmt.Errorf("torznab: base_url %q has no host", raw)
	}
	key := strings.TrimSpace(cfg.ExtraStr("api_key", ""))
	if key == "" {
		return nil, fmt.Errorf(`torznab: option "api_key" is required (the indexer's Torznab API key)`)
	}
	// Keep the endpoint's own query string: Prowlarr puts the indexer id in the
	// path, Jackett sometimes in a parameter.
	parsed.Fragment = ""

	return &torznab{
		Base: engine.NewBase(cfg, engine.Info{
			Name:       "torznab",
			Key:        "torznab",
			Shortcut:   "torznab",
			Categories: engine.JoinCategories(models.CategoryFiles),
			Paging:     false,
			MaxPage:    1,
			Weight:     1.0,
		}),
		baseURL:    parsed.String(),
		apiKey:     key,
		categories: torznabCategoryList(cfg.ExtraList("torznab_categories")),
	}, nil
}

func (t *torznab) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	text := engine.CleanSpace(q.Query)
	if text == "" {
		return nil, nil
	}
	if q.PageNo > 1 {
		// The engine asks for one page only, so page 2 would repeat page 1.
		return nil, nil
	}

	// The endpoint may already carry a query string, so the parameters are
	// appended rather than assigned.
	endpoint := t.baseURL
	separator := "?"
	if strings.Contains(endpoint, "?") {
		separator = "&"
	}
	args := url.Values{}
	args.Set("t", torznabSearchType)
	args.Set("q", text)
	args.Set("apikey", t.apiKey)
	if len(t.categories) > 0 {
		args.Set("cat", strings.Join(t.categories, ","))
	}

	req := netx.NewRequest(http.MethodGet, endpoint+separator+args.Encode())
	req.SetHeader("Accept", "application/rss+xml,application/xml;q=0.9")
	return req, nil
}

// torznabAnswer is the RSS envelope. Only the item list is read.
type torznabAnswer struct {
	XMLName xml.Name `xml:"rss"`
	Channel struct {
		Items []torznabItem `xml:"item"`
	} `xml:"channel"`
}

// torznabErrorDoc is the rejected-request document.
type torznabErrorDoc struct {
	Code        string `xml:"code,attr"`
	Description string `xml:"description,attr"`
}

// torznabItem is one release. `Attr` collects the torznab:attr elements, whose
// names carry the torrent facts Newznab never had.
type torznabItem struct {
	Title     string          `xml:"title"`
	GUID      *torznabGUID    `xml:"guid"`
	Link      string          `xml:"link"`
	Comments  string          `xml:"comments"`
	PubDate   string          `xml:"pubDate"`
	Size      string          `xml:"size"`
	Files     string          `xml:"files"`
	Category  string          `xml:"category"`
	Enclosure *torznabEnclose `xml:"enclosure"`
	Attrs     []torznabAttr   `xml:"attr"`
}

// torznabGUID is the release's identity element. `isPermaLink="false"` marks a
// guid that is not a URL a browser can open, so it is not used as the result
// link.
type torznabGUID struct {
	Value       string `xml:",chardata"`
	IsPermaLink string `xml:"isPermaLink,attr"`
}

// torznabEnclose is the torrent file attachment.
type torznabEnclose struct {
	URL    string `xml:"url,attr"`
	Length string `xml:"length,attr"`
	Type   string `xml:"type,attr"`
}

// torznabAttr is one torznab:attr name/value pair.
type torznabAttr struct {
	Name  string `xml:"name,attr"`
	Value string `xml:"value,attr"`
}

func (t *torznab) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	body := bytes.TrimSpace(resp.Body)
	if len(body) == 0 {
		return nil, fmt.Errorf("torznab: empty response from %s", t.baseURL)
	}

	switch root := torznabRootName(body); root {
	case "rss":
	case "error":
		var doc torznabErrorDoc
		if err := xml.Unmarshal(body, &doc); err != nil {
			return nil, fmt.Errorf("torznab: parse error document: %w", err)
		}
		return nil, fmt.Errorf("torznab: indexer error %s: %s", doc.Code, engine.CleanSpace(doc.Description))
	default:
		return nil, fmt.Errorf("torznab: unexpected document root %q", root)
	}

	var answer torznabAnswer
	if err := xml.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("torznab: parse error: %w", err)
	}

	out := &engine.Results{}
	for _, item := range answer.Channel.Items {
		title := engine.CleanSpace(item.Title)
		link := torznabResultURL(item)
		if title == "" || link == "" {
			continue
		}

		res := models.Result{
			URL:           link,
			Title:         title,
			Content:       torznabClip(torznabFacts(item), torznabSnippet),
			Engine:        t.Info().Name,
			PublishedDate: engine.ParseDate(item.PubDate),
		}
		meta := map[string]string{}
		for _, name := range []string{"seeders", "leechers", "peers", "infohash", "category", "size"} {
			if value := item.attr(name); value != "" {
				meta[name] = value
			}
		}
		if size := torznabSize(item); size != "" {
			meta["size_human"] = size
		}
		if files := engine.FirstNonEmpty(item.Files, item.attr("files")); files != "" {
			meta["files"] = files
		}
		if dig := torznabDownload(item); dig != "" {
			meta["download"] = dig
		}
		if magnet := torznabMagnet(item); magnet != "" {
			meta["magnet"] = magnet
		}
		if len(meta) > 0 {
			res.Metadata = meta
		}
		out.Add(t.Info().Name, res)
	}
	return out, nil
}

// attr reads one torznab:attr value by name (the first match wins).
func (i torznabItem) attr(name string) string {
	for _, a := range i.Attrs {
		if strings.EqualFold(a.Name, name) {
			return strings.TrimSpace(a.Value)
		}
	}
	return ""
}

// torznabRootName returns the local name of the document element.
func torznabRootName(body []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(body))
	for {
		token, err := dec.Token()
		if err != nil {
			return ""
		}
		if start, ok := token.(xml.StartElement); ok {
			return start.Name.Local
		}
	}
}

// torznabResultURL follows the spec's preference order for a clickable page and
// falls back to the magnet link, which is the only address some indexers mint.
func torznabResultURL(item torznabItem) string {
	for _, candidate := range []string{item.guidURL(), item.Comments, item.Link} {
		if candidate = strings.TrimSpace(candidate); strings.HasPrefix(candidate, "http") {
			return candidate
		}
	}
	if item.Enclosure != nil {
		if enclosure := strings.TrimSpace(item.Enclosure.URL); strings.HasPrefix(enclosure, "http") {
			return enclosure
		}
	}
	return torznabMagnet(item)
}

// guidValue returns the guid text, whatever it is.
func (i torznabItem) guidValue() string {
	if i.GUID == nil {
		return ""
	}
	return strings.TrimSpace(i.GUID.Value)
}

// guidURL returns the guid when it is a permalink, which is what the spec's
// isPermaLink attribute decides.
func (i torznabItem) guidURL() string {
	if i.GUID == nil || strings.EqualFold(strings.TrimSpace(i.GUID.IsPermaLink), "false") {
		return ""
	}
	return strings.TrimSpace(i.GUID.Value)
}

// torznabMagnet returns the magnet link of a release, wherever the indexer put
// it.
func torznabMagnet(item torznabItem) string {
	for _, candidate := range []string{item.attr("magneturl"), item.guidValue()} {
		if candidate = strings.TrimSpace(candidate); strings.HasPrefix(candidate, "magnet:") {
			return candidate
		}
	}
	if item.Enclosure != nil {
		if enclosure := strings.TrimSpace(item.Enclosure.URL); strings.HasPrefix(enclosure, "magnet:") {
			return enclosure
		}
	}
	if link := strings.TrimSpace(item.Link); strings.HasPrefix(link, "magnet:") {
		return link
	}
	return ""
}

// torznabDownload returns the .torrent address, which is the enclosure unless
// the indexer reused `link` for it.
func torznabDownload(item torznabItem) string {
	if item.Enclosure != nil {
		if enclosure := strings.TrimSpace(item.Enclosure.URL); strings.HasPrefix(enclosure, "http") {
			return enclosure
		}
	}
	if link := strings.TrimSpace(item.Link); strings.HasPrefix(link, "http") && strings.HasSuffix(strings.ToLower(link), ".torrent") {
		return link
	}
	return ""
}

// torznabFacts builds the snippet: the facts a release page shows in its list
// view, in a fixed order so the column reads the same for every indexer.
func torznabFacts(item torznabItem) string {
	var parts []string
	if size := torznabSize(item); size != "" {
		parts = append(parts, "Size "+size)
	}
	seeders := item.attr("seeders")
	leechers := engine.FirstNonEmpty(item.attr("leechers"), torznabLeechers(item))
	if seeders != "" {
		parts = append(parts, "Seeders "+seeders)
	}
	if leechers != "" {
		parts = append(parts, "Leechers "+leechers)
	}
	if cat := engine.FirstNonEmpty(item.attr("category"), item.Category); cat != "" {
		parts = append(parts, "Category "+cat)
	}
	if files := engine.FirstNonEmpty(item.Files, item.attr("files")); files != "" {
		parts = append(parts, files+" files")
	}
	return strings.Join(parts, " · ")
}

// torznabLeechers derives the leecher count from peers and seeders, which is the
// only arithmetic the Newznab dialect offers when `leechers` is absent.
func torznabLeechers(item torznabItem) string {
	leechers := item.attr("leechers")
	if leechers != "" {
		return leechers
	}
	peers, errPeers := strconv.Atoi(item.attr("peers"))
	seeders, errSeeders := strconv.Atoi(item.attr("seeders"))
	if errPeers != nil || errSeeders != nil || peers < seeders {
		return ""
	}
	return strconv.Itoa(peers - seeders)
}

// torznabSize reads the release size in bytes, from the `size` element first.
func torznabSize(item torznabItem) string {
	raw := engine.FirstNonEmpty(item.Size, item.attr("size"))
	if item.Enclosure != nil {
		raw = engine.FirstNonEmpty(raw, item.Enclosure.Length)
	}
	value, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil || value <= 0 {
		return ""
	}
	return torznabHumanBytes(value)
}

// torznabHumanBytes renders a byte count the way a release list does.
func torznabHumanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(size)/float64(div), "KMGTPE"[exp])
}

// torznabCategoryList normalises the configured category ids: the spec's values
// are integers, but they arrive as strings from YAML.
func torznabCategoryList(raw []string) []string {
	out := make([]string, 0, len(raw))
	for _, value := range raw {
		if value = strings.TrimSpace(value); value != "" {
			out = append(out, value)
		}
	}
	return out
}

// torznabClip truncates on rune boundaries; the ellipsis counts against the
// budget.
func torznabClip(s string, limit int) string {
	if limit <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= limit {
		return s
	}
	if limit == 1 {
		return "…"
	}
	return strings.TrimSpace(string(runes[:limit-1])) + "…"
}
