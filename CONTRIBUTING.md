# Contributing to MetaSearchEngine

MetaSearchEngine is an independent Go implementation of a metasearch engine, licensed
[AGPL-3.0-or-later](LICENSE). Pull requests, engine ports, parser fixes and
documentation corrections are all welcome; the project has no CLA and no
bounty programme.

Read these first, they are short and they save a review round:

| Document | Why |
|---|---|
| [`ARCHITECTURE.md`](ARCHITECTURE.md) | the contracts: `engine.Engine`, `netx`, `search`, `web` |
| [`PORTING.md`](PORTING.md) | what is ported, what is partial, what is missing |
| [`docs/ENGINES.md`](docs/ENGINES.md) | the engine catalogue (keys, shortcuts, categories) |
| [`SECURITY.md`](SECURITY.md) | how to report a vulnerability (never a public issue) |
| [`AGENTS.md`](AGENTS.md) | working here with an AI coding agent (commands, hard rules) |

## Ground rules

1. **One engine per pull request.** A parser repair in an existing engine is its
   own PR as well; mixed PRs cannot be reviewed against a fixture.
2. **No new dependencies.** `go.mod` and `go.sum` are not part of an engine
   change. If a port genuinely needs a library, open an issue and argue for it
   before writing code — an engine PR that touches `go.mod` is refused.
3. **Engines own no I/O.** No `net/http`, no `os.Open`, no environment reads
   inside `internal/engine/impl`. Every byte comes from the `*netx.Response`
   handed to `Response`, so the transport layer (proxies, impersonation,
   timeouts, error classes) stays in one place.
4. **Tests stay offline and deterministic.** `go test ./...` must pass with the
   network unplugged. Live checks are opt-in behind `METASUCHERENGINE_LIVE_TESTS=1`
   (see `TestArxivLive`, `TestCrossrefLive`).
5. **Never edit a shared file to make one engine fit.** Details below; this is
   the rule that keeps the engine directory from bending the core.
6. **Every commit is signed off** (DCO). `git commit -s`, no exception.

## Porting an engine from SearXNG: the 6-step checklist

Work through the steps in order. A PR that stops at step 4 is a draft, not a
reviewable engine.

### 1. Locate the upstream module and the file you create

- Upstream source: `searx/engines/<name>.py` in
  [SearXNG](https://github.com/searxng/searxng). Port the *knowledge* — the
  endpoint, the query/form parameters, the headers, the cookies, the XPath or
  JSON paths, the redirect unwrapping — never the Python code.
- Create exactly one Go file: `internal/engine/impl/<key>.go`, package `impl`,
  first line `// SPDX-License-Identifier: AGPL-3.0-or-later`.
- `<key>` is the registry key: lowercase, snake_case, matching the upstream
  module name where one exists (`duckduckgo_images`, `wikimedia_commons`). It
  must not already exist — `engine.Register` panics on a duplicate:
  `grep -n 'engine.Register("' internal/engine/impl/*.go`.
- **No other file needs an import.** `cmd/metasucherengine/engines.go` already blank
  imports `internal/engine/impl`, so `init()` alone makes the engine visible.

### 2. Register it with `engine.Register`

```go
type myengine struct{ *engine.Base }

func init() {
	engine.Register("myengine", func(cfg config.EngineConfig) (engine.Engine, error) {
		return &myengine{Base: engine.NewBase(cfg, engine.Info{
			Name:       "myengine",
			Key:        "myengine",
			Shortcut:   "mye",             // `!mye`, must be unique
			Categories: engine.JoinCategories("general"),
			Paging:     true,
			MaxPage:    10,
			TimeRange:  true,
			Language:   true,
			SafeSearch: false,
			Weight:     1.0,
		})}, nil
	})
}
```

The `Info` defaults are what the engine does when the settings entry stays
silent; `engine.NewBase` then lets the entry override `shortcut`, `categories`,
`paging`, `max_page`, `weight` and `timeout`. Be honest here: claiming
`Paging: true` for an endpoint that ignores `pageno` produces silently repeated
page 1 results, and claiming `Language: true` sends a parameter the engine
discards.

### 3. Implement `Request` and `Response`

`Request` builds the call and never performs it:

```go
func (m *myengine) Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error) {
	if q.PageNo > 1 && !m.Info().Paging {
		return nil, nil // opt out; the searcher reports nothing for this engine
	}
	req := netx.NewRequest(http.MethodGet, m.baseURL()+"/search")
	req.Form = url.Values{"q": {q.Query}}
	req.SetHeader("Accept-Language", q.Language)
	req.AddCookie("lb", "en")
	return req, nil
}
```

- `netx.Request` is a plain struct: `Form` is a `url.Values`, `Body` is
  `[]byte`, plus `SetHeader`/`AddCookie` helpers.
- **Never set `Accept-Encoding`.** `net/http` negotiates it and decompresses
  transparently; a manual header hands compressed bytes to the parser.
- Return `(nil, nil)` to skip a query (unsupported paging, client-side limit).
  Return an error only for a genuine problem — its label is what shows up in
  `/stats/errors`.
- Engine-specific settings come from `m.Config().ExtraStr("base_url", "https://…")`,
  `.ExtraInt`, `.ExtraBool`, `.ExtraList`, `.ExtraMap`.

`Response` parses the already-read body:

```go
func (m *myengine) Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error) {
	doc := engine.ParseHTML(resp.Body)
	out := &engine.Results{}
	for _, node := range engine.Find(doc, "//li[@class='result']") {
		out.Add(m.Info().Name, models.Result{
			Title:   engine.FindText(node, ".//h2/a"),
			URL:     engine.AbsURL(resp.URL, engine.FindAttr(node, ".//h2/a/@href")),
			Content: engine.FindText(node, ".//p[@class='snippet']"),
		})
	}
	return out, nil
}
```

- Never assume a 200: `netx` turns 403/429 into an error before `Response` is
  called, so a body you receive is a body that answered.
- `out.Add` drops results with an empty URL and fills in the engine name, which
  is why a skipped node must not be papered over with `#`.
- Return an **error** for a CAPTCHA or bot wall, not an empty result list. The
  reasoning is written up in `internal/engine/impl/mojeek.go`; an empty list
  looks like "no matches" forever, an error label is visible in `/stats/errors`.

### 4. Add a fixture test with at least three results

- `internal/engine/impl/<key>_test.go` plus `testdata/<key>_results.html`
  (or `.json`). Fixtures live in the package, read as
  `os.ReadFile("testdata/" + name)`.
- Build the engine **through the registry**, so `init()` is covered:
  `engine.New(config.EngineConfig{Name: "myengine", Engine: "myengine"})`.
- Assert at least **three** results with a non-empty `Title`, a non-empty
  `URL` starting with `http`, and a non-empty `Content` for at least one, plus
  one exact URL and title from the fixture so a selector regression fails
  loudly instead of quietly returning two results instead of five.
- Cover the negative cases while you are there: paging opt-out returns
  `(nil, nil)`, a blocked body returns an error, the time-range parameter
  renders the value the engine expects.
- Capturing a fixture: save the response body as the engine sent it, strip
  cookies and personal tokens, and say in a comment how it was obtained. If the
  engine answers non-browser clients with a wall, save the wall too and mark the
  synthetic result fixture as synthetic — a comment claiming "live capture" for
  a hand-written file is worse than no fixture.
- Run it alone: `go test ./internal/engine/impl -run 'TestMyengineResponse' -count=1`.

### 5. Run the full suite

```sh
gofmt -l $(go list -f '{{.Dir}}' ./...)   # must print nothing
go vet ./...
go build ./...
go test ./... -count=1
```

All four clean, with no skipped test hidden behind `-short`. Add `-race` if you
touched anything concurrent. CI (`.github/workflows/ci.yml`) runs the same
checklist with `-race`, so a green local run is the minimum, not the goal.

### 6. Put the settings entry in the PR description

`settings.yml` is a shared file and is **not** part of an engine PR. Paste the
entry into the PR description instead, and the maintainer adds it after review:

```yaml
  - name: myengine
    engine: myengine
    shortcut: mye
    categories: [general, web]
    paging: true
    # weight: 0.8
    # timeout: 5
    disabled: true   # default for a new engine until a live check has been reported
```

Why this way: the settings file is one shared artefact with a documented shape
(see `settings.yml` and `ARCHITECTURE.md` section 9), and an engine PR that
edits it collides with every other engine PR in review. The description is also
where the reviewer sees which categories and which default state you propose.

## Never bend a shared file to make one engine fit

An engine PR that changes a shared file is rejected, even when the change looks
obviously right, because the same argument then exists for every other engine.
The shared surface is:

- `internal/engine/engine.go`, `internal/engine/helpers.go`
- `internal/netx/*` (transport, cookies, user agents, proxies, TLS)
- `internal/models/*`, `internal/config/*`, `internal/search/*`
- `internal/web/*` (routes, templates, embedded CSS)
- `settings.yml`, `go.mod`, `go.sum`
- every other engine's file and its fixtures

When a port needs something the core does not offer — a new XML helper, an extra
header hook, a second paging convention — write it as a short section in the PR
description ("needs a shared change: …") and leave the core untouched. A
maintainer turns that into a separate PR, which lands first; your engine PR then
rebases onto it. This is not bureaucracy: the helper is reviewed once against
every engine, and your parser does not inherit a half-designed API.

## Licence header

This repository is AGPL-3.0-or-later, the same licence as SearXNG. Every new
source file starts with:

```go
// SPDX-License-Identifier: AGPL-3.0-or-later
```

(see `internal/engine/traits/traits.go` for the exact form). Two consequences
worth knowing before you paste code:

- By submitting a pull request you license your contribution under
  AGPL-3.0-or-later. No copyright assignment is asked for.
- `NOTICE` explains why the whole project carries that licence: engine request
  construction and selectors are derived from SearXNG's AGPL engine modules, so
  a permissive shell around them would be misleading. Cite the upstream module
  in a comment when a parser is a port, and do not copy Python code or Python
  identifiers wholesale.

## Sign-off (DCO)

Every commit needs a Developer Certificate of Origin sign-off line:

```
Signed-off-by: Your Name <you@example.com>
```

Add it with `git commit -s` (or `git commit --amend -s` before pushing). The
name and address must match the commit author, and they are the only thing the
DCO asks for. There is no CLA to sign, and no copyright transfer.

## Adding a UI string (locale key)

User-visible text lives in `internal/i18n/catalog.go`; the negotiation logic is
in `internal/i18n/i18n.go`.

1. Pick a key `<group>.<name>` — lowercase, dot separated, grouped by the part
   of the UI that uses it (`common.*`, `index.*`, `results.*`, `sidebar.*`,
   `preferences.*`, `about.*`, `footer.*`, …; the file header lists the groups).
2. Add it to `englishCatalogue` **and** to all five other catalogues (`de`,
   `fr`, `es`, `hi`, `zh`). The key sets must match exactly:
   `TestCatalogueMatchesEnglish` fails otherwise, as does
   `TestCatalogueHasNoEmptyTranslations` for a placeholder entry.
3. Keep the `fmt` verbs identical across locales — same verbs, same order, same
   count. `TestCatalogueFormatVerbsMatchEnglish` compares the ordered verb
   sequence, so a translation must not drop, add or reorder a placeholder.
4. Use it in a template as `{{.T "results.my_key"}}`; for text with arguments
   `{{.T "results.n_results" 12}}`. `T` is a method on `pageData`, not a
   package function — outside templates call `i18n.T(locale, key, args...)`.
5. Run `go test ./internal/i18n ./internal/web -count=1`.

Adding a whole locale is more than a key: `localeNames`, the `catalogues` map,
and a new `<language>Catalogue` variable, all in `internal/i18n/catalog.go`, plus
the status line in `PORTING.md` (maintainer edit). A partial catalogue, or one
that is a machine translation of strings nobody verified, is declined — the
package's own policy note says so, and the tests keep it honest.

## What CI does with your PR

`.github/workflows/ci.yml` runs `gofmt` (fails if any file is not clean),
`go vet ./...`, `go build ./...`, `go test ./... -race -count=1`, then builds the
Docker image and smoke tests `metasucherengine -version`. Releases are cut by
`.github/workflows/release.yml` on a `v*` tag; nothing is published from a PR.

## Issues

- **An engine stopped working / returns nothing** — use the *Engine broken*
  template. It asks for the version, the engine name, the query, the
  `/stats/errors?format=json` document and a raw `curl` capture, because those
  four answers decide whether the cause is our parser, the engine's markup, or a
  bot wall.
- **A bug in the instance** — the *Bug report* template (version, OS, steps).
- **A missing SearXNG behaviour** — the *Feature request* template, which asks
  which SearXNG module the behaviour maps to so it can be checked against
  `PORTING.md` before anyone writes code.
- **A vulnerability** — do not open an issue; follow [`SECURITY.md`](SECURITY.md).
