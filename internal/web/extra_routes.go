package web

// The routes SearXNG has that the core router does not: the PWA manifest, the
// scalable logo, the RSS stylesheet, the per-client stylesheet and the static
// info pages.
//
// They live in this file so internal/web/server.go stays untouched — the owner
// of the router adds one mux line per handler, listed in the report and
// mirrored by extraRoutesMux in extra_routes_test.go:
//
//	mux.HandleFunc("GET /manifest.json", srv.handleManifest)
//	mux.HandleFunc("GET /logo/{size}", srv.handleLogo)
//	mux.HandleFunc("GET /rss.xsl", srv.handleRSSXSL)
//	mux.HandleFunc("GET /client.css", srv.handleClientCSS)
//	mux.HandleFunc("GET /info/{page}", srv.handleInfo)
//
// Nothing here searches, writes files or keeps state: every response is derived
// from the configuration, the preferences cookie and the engine registry.

import (
	"encoding/json"
	"fmt"
	"html"
	"html/template"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"metasucherengine/internal/prefs"
	"metasucherengine/internal/version"
)

// ---------------------------------------------------------------------------
// GET /manifest.json
// ---------------------------------------------------------------------------

// manifestIcon is one entry of the manifest's icons array.
type manifestIcon struct {
	Src   string `json:"src"`
	Sizes string `json:"sizes"`
	Type  string `json:"type"`
}

// manifestDocument is the Web App Manifest served at /manifest.json.
type manifestDocument struct {
	Name            string         `json:"name"`
	ShortName       string         `json:"short_name"`
	StartURL        string         `json:"start_url"`
	Display         string         `json:"display"`
	BackgroundColor string         `json:"background_color"`
	ThemeColor      string         `json:"theme_color"`
	Icons           []manifestIcon `json:"icons"`
}

const (
	// The manifest colours are the stylesheet's: #0f1115 is the dark page
	// background, #2563eb the light accent.
	manifestBackgroundColor = "#0f1115"
	manifestThemeColor      = "#2563eb"
	// manifestShortNameMax is how many runes short_name keeps. Launchers cut
	// the label under an icon roughly there anyway, and the full name stays in
	// "name".
	manifestShortNameMax = 20
)

// handleManifest serves the Web App Manifest, so a browser can install the
// instance as a standalone app: no browser chrome, the search page as start
// URL, and the same colours the pages use.
func (srv *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	name := instanceName(srv)
	doc := manifestDocument{
		Name:            name,
		ShortName:       manifestShortName(name),
		StartURL:        "/",
		Display:         "standalone",
		BackgroundColor: manifestBackgroundColor,
		ThemeColor:      manifestThemeColor,
		// The icon is the same SVG /logo/{size} serves; SVG scales to every
		// launcher size, hence one entry.
		Icons: []manifestIcon{{
			Src:   "/logo/192",
			Sizes: "192x192",
			Type:  "image/svg+xml",
		}},
	}

	w.Header().Set("Content-Type", "application/manifest+json")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(doc); err != nil {
		srv.log.Error("encode manifest", "error", err)
	}
}

// manifestShortName derives short_name from the instance name: its first word,
// cut to a length that fits under an icon.
func manifestShortName(name string) string {
	short := name
	if fields := strings.Fields(name); len(fields) > 0 {
		short = fields[0]
	}
	short = strings.Trim(short, "-–—·|")
	if short == "" {
		return "metasucherengine"
	}
	if runes := []rune(short); len(runes) > manifestShortNameMax {
		short = strings.TrimSpace(string(runes[:manifestShortNameMax]))
	}
	if short == "" {
		return "metasucherengine"
	}
	return short
}

// instanceName is the configured name, never empty, because it is interpolated
// into JSON, SVG, CSS and HTML.
func instanceName(srv *Server) string {
	if name := strings.TrimSpace(srv.cfg.General.InstanceName); name != "" {
		return name
	}
	return "metasucherengine"
}

// ---------------------------------------------------------------------------
// GET /logo/{size}
// ---------------------------------------------------------------------------

const (
	// logoMinPx and logoMaxPx bound the rendered width. A request outside the
	// range is clamped rather than refused: browsers and old links ask for 16
	// or 32 px favicon sizes, and an SVG looks the same at any size.
	logoMinPx = 48
	logoMaxPx = 512

	// logoWordmarkMax keeps the wordmark inside the square viewBox.
	logoWordmarkMax = 14
)

// handleLogo serves the magnifier-and-wordmark logo at /logo/{size}.
//
// A non-positive or non-numeric size is a malformed request (400); a valid size
// outside [48, 512] is clamped.
func (srv *Server) handleLogo(w http.ResponseWriter, r *http.Request) {
	raw := strings.TrimSpace(r.PathValue("size"))
	px, err := strconv.Atoi(raw)
	if err != nil || px <= 0 {
		http.Error(w, "logo size must be a positive integer", http.StatusBadRequest)
		return
	}
	px = min(max(px, logoMinPx), logoMaxPx)

	w.Header().Set("Content-Type", "image/svg+xml")
	// The mark changes only with a release, so a day of caching is safe.
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = io.WriteString(w, logoSVG(logoWordmark(instanceName(srv)), px))
}

// logoWordmark shortens the instance name to what fits under the glyph.
func logoWordmark(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "metasucherengine"
	}
	runes := []rune(name)
	if len(runes) > logoWordmarkMax {
		name = strings.TrimSpace(string(runes[:logoWordmarkMax]))
	}
	if name == "" {
		return "metasucherengine"
	}
	return name
}

// logoSVG renders the mark at px×px: a magnifier over the wordmark, in the same
// blue /favicon.ico uses, on a transparent square so it sits on either theme.
func logoSVG(word string, px int) string {
	safe := html.EscapeString(word)

	// Keep the wordmark inside the 128-unit viewBox. A glyph is roughly 0.6em
	// wide, so 8 units of margin on each side allow about 193/n as the largest
	// font size; the cap is the size that fits the default name.
	fontSize := 22
	if n := len([]rune(word)); n > 0 {
		fontSize = min(fontSize, 193/n)
	}
	fontSize = max(fontSize, 10)

	var b strings.Builder
	b.Grow(640)
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" viewBox="0 0 128 128" role="img" aria-label="%s">`, px, px, safe)
	fmt.Fprintf(&b, `<title>%s</title>`, safe)
	b.WriteString(`<g fill="none" stroke="#3b82f6" stroke-linecap="round">`)
	b.WriteString(`<circle cx="60" cy="52" r="32" stroke-width="10"/>`)
	b.WriteString(`<line x1="83" y1="76" x2="101" y2="95" stroke-width="12"/>`)
	b.WriteString(`</g>`)
	fmt.Fprintf(&b, `<text x="64" y="119" text-anchor="middle" font-family="system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif" font-size="%d" font-weight="600" fill="#3b82f6">`, fontSize)
	b.WriteString(safe)
	b.WriteString(`</text>`)
	b.WriteString(`</svg>`)
	return b.String()
}

// ---------------------------------------------------------------------------
// GET /rss.xsl
// ---------------------------------------------------------------------------

// rssXSL renders an RSS 2.0 document — the shape writeRSS emits — as a readable
// page. Browsers apply it when the feed is opened directly. It links the
// instance stylesheet instead of inlining <style>, because the CSP this server
// sends forbids inline style.
const rssXSL = `<?xml version="1.0" encoding="UTF-8"?>
<xsl:stylesheet version="1.0" xmlns:xsl="http://www.w3.org/1999/XSL/Transform">
  <xsl:output method="html" encoding="UTF-8" indent="yes"/>
  <xsl:template match="/">
    <html lang="en">
      <head>
        <meta charset="utf-8"/>
        <meta name="viewport" content="width=device-width, initial-scale=1"/>
        <title><xsl:value-of select="/rss/channel/title"/></title>
        <link rel="stylesheet" href="/static/style.css"/>
      </head>
      <body>
        <main class="single about">
          <h1><xsl:value-of select="/rss/channel/title"/></h1>
          <p class="muted"><xsl:value-of select="/rss/channel/description"/></p>
          <p class="muted"><a href="{/rss/channel/link}">open this query as HTML</a></p>
          <ul class="results">
            <xsl:for-each select="/rss/channel/item">
              <li>
                <a class="result-title" href="{link}"><xsl:value-of select="title"/></a>
                <p class="result-url"><xsl:value-of select="link"/></p>
                <p class="result-content"><xsl:value-of select="description"/></p>
              </li>
            </xsl:for-each>
          </ul>
        </main>
      </body>
    </html>
  </xsl:template>
</xsl:stylesheet>
`

// handleRSSXSL serves the stylesheet that turns the RSS output into HTML.
func (srv *Server) handleRSSXSL(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	_, _ = io.WriteString(w, rssXSL)
}

// ---------------------------------------------------------------------------
// GET /client.css
// ---------------------------------------------------------------------------

const (
	// The accents are the two the base stylesheet declares, repeated here
	// because this file is what overrides them per client.
	clientAccentLight     = "#2563eb"
	clientAccentLightSoft = "#eaf0ff"
	clientAccentDark      = "#6ea8fe"
	clientAccentDarkSoft  = "#172238"

	// clientCSSMaxAge is how long a client may reuse the sheet. Short enough
	// that a changed preference shows up on the next reload.
	clientCSSMaxAge = 300
)

// handleClientCSS serves the per-client variable overrides built from the
// preferences cookie. The base stylesheet stays /static/style.css; this file
// only re-declares theme variables, which is how SearXNG's /client<token>.css
// works too.
func (srv *Server) handleClientCSS(w http.ResponseWriter, r *http.Request) {
	theme := srv.preferences(r).Normalized().Theme

	h := w.Header()
	h.Set("Content-Type", "text/css; charset=utf-8")
	// The body depends on a cookie: private to this client, and only briefly
	// cacheable. Vary keeps a shared cache from handing it to somebody else.
	h.Set("Cache-Control", fmt.Sprintf("private, max-age=%d", clientCSSMaxAge))
	h.Set("Vary", "Cookie")

	_, _ = io.WriteString(w, clientStylesheet(theme, instanceName(srv)))
}

// clientStylesheet renders the overrides for one theme.
//
// The preferences cookie carries a theme but no accent, so the accent follows
// the theme: the light and dark blues the base sheet already uses. Adding an
// Accent field to prefs.Preferences would be a one-line change here and the
// only place that has to know about it.
func clientStylesheet(theme prefs.Theme, instance string) string {
	var b strings.Builder
	b.WriteString("/* metasucherengine per-client stylesheet: variables only, the base sheet is /static/style.css. */\n")
	fmt.Fprintf(&b, "/* instance: %s */\n", cssCommentSafe(instance))

	switch theme {
	case prefs.ThemeLight:
		fmt.Fprintf(&b, "html[data-theme=\"light\"]{--accent:%s;--accent-soft:%s}\n",
			clientAccentLight, clientAccentLightSoft)
	case prefs.ThemeDark:
		fmt.Fprintf(&b, "html[data-theme=\"dark\"]{--accent:%s;--accent-soft:%s}\n",
			clientAccentDark, clientAccentDarkSoft)
	default:
		// "auto" leaves the choice to the system, exactly like the base sheet's
		// media query.
		fmt.Fprintf(&b, "@media (prefers-color-scheme: light){html[data-theme=\"auto\"]{--accent:%s;--accent-soft:%s}}\n",
			clientAccentLight, clientAccentLightSoft)
		fmt.Fprintf(&b, "@media (prefers-color-scheme: dark){html[data-theme=\"auto\"]{--accent:%s;--accent-soft:%s}}\n",
			clientAccentDark, clientAccentDarkSoft)
	}
	return b.String()
}

// cssCommentSafe keeps a value from escaping the /* */ comment it is written
// into: control characters become spaces and a closing marker is defused.
func cssCommentSafe(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	s = strings.ReplaceAll(s, "*/", "* /")
	if s = strings.TrimSpace(s); s == "" {
		return "metasucherengine"
	}
	return s
}

// ---------------------------------------------------------------------------
// GET /info/{page}
// ---------------------------------------------------------------------------

// infoPages maps the URL segment to the page title. The map is the allow-list:
// anything else is a 404, so the handler cannot be talked into rendering an
// arbitrary template name.
var infoPages = map[string]string{
	"about":   "About",
	"privacy": "Privacy",
	"engines": "Engines",
}

// infoEngine is one row of the engines table.
type infoEngine struct {
	Name       string
	Shortcut   string
	Categories string
	Paging     bool
	TimeRange  bool
}

// infoPageData is the context the three static pages share.
type infoPageData struct {
	Page          string
	Title         string
	InstanceName  string
	Theme         string
	Version       string
	GoVersion     string
	Formats       string
	EngineCount   int
	CategoryCount int

	// Facts the privacy page reports, so it describes this instance instead of
	// a hypothetical deployment.
	ImageProxy bool
	Limiter    bool
	Debug      bool

	// Engines is filled for the engines page only.
	Engines []infoEngine
}

// handleInfo serves the static pages: /info/about, /info/privacy and
// /info/engines. The page is a plain string literal set of templates in this
// file; there is nothing user supplied to render, and no template file to keep
// in step with the router.
func (srv *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	page := strings.ToLower(strings.TrimSpace(r.PathValue("page")))
	title, ok := infoPages[page]
	if !ok {
		srv.renderError(w, r, "Page not found", http.StatusNotFound)
		return
	}

	data := srv.infoPageData(r, page, title)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := infoTemplates.ExecuteTemplate(w, "info_"+page, data); err != nil {
		// The header is already out; log loudly rather than fail silently.
		srv.log.Error("render info page", "page", page, "error", err)
	}
}

// infoPageData collects the facts the pages show. Everything comes from the
// live configuration and the engine registry, so no number is hard-coded.
func (srv *Server) infoPageData(r *http.Request, page, title string) *infoPageData {
	theme := string(srv.preferences(r).Normalized().Theme)
	if theme == "" {
		theme = string(prefs.ThemeAuto)
	}

	data := &infoPageData{
		Page:          page,
		Title:         title,
		InstanceName:  instanceName(srv),
		Theme:         theme,
		Version:       version.Version,
		GoVersion:     version.String(),
		Formats:       strings.Join(srv.cfg.Search.Formats, ", "),
		CategoryCount: len(srv.cfg.Categories()),
		ImageProxy:    srv.cfg.Server.ImageProxy,
		Limiter:       srv.cfg.Server.Limiter,
		Debug:         srv.cfg.General.Debug,
	}

	engines := srv.searcher.Engines()
	data.EngineCount = len(engines)
	if page != "engines" {
		return data
	}

	rows := make([]infoEngine, 0, len(engines))
	for _, e := range engines {
		info := e.Info()
		rows = append(rows, infoEngine{
			Name:       info.Name,
			Shortcut:   info.Shortcut,
			Categories: strings.Join(info.Categories, ", "),
			Paging:     info.Paging,
			TimeRange:  info.TimeRange,
		})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Name < rows[j].Name })
	data.Engines = rows
	return data
}

// infoTemplates is parsed once at start-up from the source below. It is a
// separate template set from srv.tmpl on purpose: these pages share only a
// header and a footer with the rest of the site, and keeping them here leaves
// the embedded templates/*.html set, and server.go, untouched.
var infoTemplates = template.Must(template.New("info").Parse(infoTemplateSource))

// infoTemplateSource holds the head, the foot and one block per page.
const infoTemplateSource = `{{define "info_head"}}<!doctype html>
<html lang="en" data-theme="{{.Theme}}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — {{.InstanceName}}</title>
  <link rel="manifest" href="/manifest.json">
  <link rel="stylesheet" href="/static/style.css">
  <link rel="stylesheet" href="/client.css">
</head>
<body>
<header class="top">
  <div class="searchbar">
    <a class="brand" href="/">{{.InstanceName}}</a>
    <span class="crumb">{{.Title}}</span>
  </div>
  <nav class="tabs" aria-label="Instance pages">
    <a href="/info/about" class="{{if eq .Page "about"}}active{{end}}">About</a>
    <a href="/info/privacy" class="{{if eq .Page "privacy"}}active{{end}}">Privacy</a>
    <a href="/info/engines" class="{{if eq .Page "engines"}}active{{end}}">Engines</a>
  </nav>
</header>
{{end}}

{{define "info_foot"}}
<footer class="bottom">
  <span>metasucherengine {{.Version}} · AGPL-3.0-or-later</span>
  <span>·</span>
  <a href="/">search</a>
  <a href="/preferences">preferences</a>
  <a href="/about">about</a>
  <a href="/config">config</a>
</footer>
</body>
</html>
{{end}}

{{define "info_privacy"}}{{template "info_head" .}}
<main class="single about">
  <h1>Privacy</h1>
  <p class="muted">
    What this metasucherengine instance does with a request, described from its own code
    rather than from a policy template. What the process cannot control — a
    reverse proxy, the engine operators — is listed at the end.
  </p>

  <h2>Your query</h2>
  <ul class="plain">
    <li>The query text is sent to the engines that serve the requested category,
        and to no other service. They see the query from this server's address,
        not from yours.</li>
    <li>Nothing is written to a database or a file: results, per-engine counters
        and answers exist in memory while the request is served, and the
        counters reset when the process restarts.</li>
    <li>The query text is not written to the request log. The log records the
        method, path, status, duration and client address; a search has the path
        <code>/search</code> and keeps the query in the URL parameters, which are
        never logged.
        {{if .Debug}}This instance runs with <code>general.debug</code>, so every
        request is logged that way — still without the query string.{{else}}Without
        <code>general.debug</code>, only requests that fail (status 400 and
        above) are logged at all.{{end}}</li>
  </ul>

  <h2>Cookies and storage</h2>
  <ul class="plain">
    <li>Exactly one cookie is used: <code>metasucherengine_prefs</code>. It carries the
        theme, safesearch level, language, form method and default category, is
        signed with the instance's secret key, is <code>HttpOnly</code> and
        <code>SameSite=Lax</code>, and expires after a year.</li>
    <li>It is only written when you submit the
        <a href="/preferences">preferences</a> form, and
        <a href="/clear_cookies">/clear_cookies</a> deletes it. A visitor who
        never saves preferences receives no cookie at all.</li>
    <li>There is no account, no session, no analytics, no advertising and no
        third-party asset. No page of this instance loads a script.</li>
  </ul>

  <h2>Result links and images</h2>
  <ul class="plain">
    <li>Result URLs are cleaned before they are shown: redirect wrappers are
        unwrapped and tracking parameters are removed, so following a link does
        not hand the engine a campaign tag.</li>
    <li>Outbound result links carry
        <code>rel="noopener noreferrer nofollow"</code>, and every response sets
        <code>Referrer-Policy: no-referrer</code>, so the site you click through
        to is not told the query you typed.</li>
    <li>Images: {{if .ImageProxy}}the image proxy is enabled, so pictures are
        fetched by this server and the hosting site sees its address instead of
        yours.{{else}}the image proxy is disabled, so pictures are loaded
        directly from the sites that host them and those sites see your
        address.{{end}}</li>
  </ul>

  <h2>Rate limiting and counters</h2>
  <ul class="plain">
    <li>{{if .Limiter}}The limiter keeps one token bucket per client address in
        memory. The table is bounded and evicted least-recently-used first, idle
        entries are swept away, and nothing about it is persisted.{{else}}The
        limiter is switched off on this instance.{{end}}</li>
    <li><a href="/stats">/stats</a> and <a href="/metrics">/metrics</a> publish
        per-engine counters. They count engines, never queries or addresses.</li>
    <li>When the image proxy is on, its cache holds a bounded number of pictures
        in memory only.</li>
  </ul>

  <h2>Outside this process</h2>
  <p class="muted">
    A reverse proxy or the host itself may keep access logs that this process
    does not see or control; that is the operator's configuration. Engine
    operators log the requests they receive, as any search engine does.
  </p>
</main>
{{template "info_foot" .}}{{end}}

{{define "info_about"}}{{template "info_head" .}}
<main class="single about">
  <h1>About {{.InstanceName}}</h1>
  <p class="muted">
    This instance runs metasucherengine, a metasearch engine written in Go: one query
    goes to several engines at once, their answers are merged, de-duplicated and
    re-ranked, and the result is served as HTML, JSON, CSV or RSS.
  </p>

  <dl class="facts">
    <dt>Build</dt><dd>{{.GoVersion}}</dd>
    <dt>Engines</dt><dd>{{.EngineCount}}</dd>
    <dt>Categories</dt><dd>{{.CategoryCount}}</dd>
    <dt>Output formats</dt><dd>{{.Formats}}</dd>
    <dt>Image proxy</dt><dd>{{if .ImageProxy}}enabled{{else}}disabled{{end}}</dd>
    <dt>Limiter</dt><dd>{{if .Limiter}}enabled{{else}}disabled{{end}}</dd>
    <dt>Licence</dt><dd>AGPL-3.0-or-later</dd>
  </dl>

  <h2>How a query is answered</h2>
  <ol class="plain">
    <li>The form or the URL yields the query text, category, language, safesearch
        level and page number; <code>!bang</code> tokens select a category, an
        engine or a time range.</li>
    <li>Every engine that serves the category runs in parallel, at most 16 at a
        time, each under its own timeout.</li>
    <li>Hits are merged by normalised URL, scored by engine weight and ranking
        position, then ordered.</li>
    <li>An engine that fails is reported as unresponsive; it never turns the page
        into an error.</li>
  </ol>

  <h2>Endpoints</h2>
  <ul class="plain">
    <li><a href="/search?q=metasucherengine">/search</a>, with <code>format=json</code>,
        <code>format=csv</code> or <code>format=rss</code> for machines.</li>
    <li><a href="/config">/config</a>, <a href="/stats">/stats</a>,
        <a href="/bangs">/bangs</a>, <a href="/opensearch.xml">/opensearch.xml</a>.</li>
    <li><a href="/manifest.json">/manifest.json</a>,
        <a href="/logo/192">/logo/192</a>, <a href="/rss.xsl">/rss.xsl</a>,
        <a href="/client.css">/client.css</a>.</li>
    <li><a href="/about">/about</a> carries the runtime facts of this process.</li>
  </ul>

  <h2>Licence and origin</h2>
  <p class="muted">
    An independent Go implementation inspired by
    <a href="https://github.com/searxng/searxng" rel="noopener noreferrer">SearXNG</a>
    (AGPL-3.0-or-later). Engine request and parse knowledge was ported from it;
    the Go implementation is original. This instance is distributed under the
    same licence.
  </p>
</main>
{{template "info_foot" .}}{{end}}

{{define "info_engines"}}{{template "info_head" .}}
<main class="single about">
  <h1>Engines</h1>
  <p class="muted">
    Every engine compiled into this build is listed below. A query only reaches
    the engines its category selects; <code>!shortcut</code> or
    <code>!engine name</code> narrows it further.
  </p>
  <p class="muted">Engines: {{.EngineCount}} · Categories: {{.CategoryCount}}</p>

  <table class="engines-table">
    <thead>
      <tr>
        <th>Engine</th><th>Shortcut</th><th>Categories</th>
        <th>Paging</th><th>Time range</th>
      </tr>
    </thead>
    <tbody>
      {{range .Engines}}
      <tr>
        <td>{{.Name}}</td>
        <td>{{if .Shortcut}}!{{.Shortcut}}{{else}}—{{end}}</td>
        <td>{{.Categories}}</td>
        <td>{{if .Paging}}yes{{else}}no{{end}}</td>
        <td>{{if .TimeRange}}yes{{else}}no{{end}}</td>
      </tr>
      {{end}}
    </tbody>
  </table>

  <p class="muted">
    Machine-readable: <a href="/config">/config</a> and
    <a href="/engine_descriptions.json">/engine_descriptions.json</a>. Failures
    and breaker state: <a href="/stats/errors">/stats/errors</a>.
  </p>
</main>
{{template "info_foot" .}}{{end}}
`
