# Architecture

This document describes how **MetaSearchEngine** (binary `metasucherengine`) is put
together: the layers, the contracts between them, the ranking maths, the failure
model and where each idea came from. It is written to be enough to add an engine,
a locale or a plugin without reading the whole tree.

---

## 1. Goals and non-goals

**Goals**

1. A metasearch engine that is **one binary** and **one YAML file** — deployable
   with `scp`, runnable without a database, a Python environment or a JS build.
2. **Small, auditable surface**: standard library first, three dependencies, no
   reflection or `eval` on user input.
3. **Honest failure**: a broken engine degrades to an entry in
   `unresponsive_engines`, never to a failed search; anything unimplemented is
   documented instead of faked.
4. **Compatibility**: the JSON shape and query language match SearXNG, so clients
   can move over without changes.

**Non-goals**

- Owning an index or a crawler. There is no corpus; without engines there are no
  results.
- Rendering arbitrary web pages (it is a server, not a browser).
- Being a 1:1 port of SearXNG. See [PORTING.md](PORTING.md) for the map.

---

## 2. Layers

```
┌──────────────────────────────────────────────────────────────────────────────┐
│  internal/web          HTTP · templates · formats · middleware                │
│  /search /preferences /metrics /stats /stats/errors /engine_descriptions.json │
│  /autocompleter /bangs /image /limiter_token /manifest.json /logo /info …     │
└───────────────────────────────┬──────────────────────────────────────────────┘
                                │ models.SearchQuery
┌───────────────────────────────▼──────────────────────────────────────────────┐
│  internal/query         bangs · language · time range · unknown tokens        │
└───────────────────────────────┬──────────────────────────────────────────────┘
                                │ resolved query
┌───────────────────────────────▼──────────────────────────────────────────────┐
│  internal/search        select · fan-out · merge · score · order · stats      │
│  internal/suspension    circuit breaker per engine                            │
│  internal/plugin        answers before the engines run                        │
│  internal/plugins       URL post-processing (trackers, redirects)             │
└───────┬───────────────────────────────────────┬──────────────────────────────┘
        │ engine.Engine                         │ netx.Request / netx.Response
┌───────▼──────────────────┐        ┌───────────▼──────────────────────────────┐
│  internal/engine/impl    │        │  internal/netx                            │
│  83 adapters, one file   │        │  pool · cookies · UA · proxies · uTLS     │
│  internal/engine/traits  │        │  internal/imgproxy (SSRF-hardened fetch)  │
└──────────────────────────┘        └──────────────────────────────────────────┘
        │                                        │
        └──────────── models.Result ─────────────┘
                                │
┌───────────────────────────────▼──────────────────────────────────────────────┐
│  internal/i18n · internal/prefs · internal/bangs · internal/suggest · config  │
│  internal/scheduler · internal/limiter · internal/models · internal/version   │
└──────────────────────────────────────────────────────────────────────────────┘
```

Rule of thumb: **dependencies point downwards only**. `engine` never imports
`search`; `netx` never imports `config`… it receives it. That is what keeps the
engine package testable in isolation.

---

## 3. Request lifecycle

1. `web.handleSearch` reads the form/query string and the preferences cookie.
2. `query.Parse` resolves tokens:
   `!images` (category), `!brave` (engine), `:de` (language), `!week` (time
   range), `!!wikipedia` (external bang → 302 redirect), unknown bangs stay in
   the text.
3. `web.buildSearchQuery` validates category/engine/page/safesearch/time range,
   resolves language precedence (**URL → bang → cookie → settings**), attaches
   the client address (through the trusted-proxy resolver) and the User-Agent.
4. `search.Searcher.Search`:
   - runs the answer plugins (`internal/plugin`) — calculator, units, hash,
     self-info, DOI rewrite, time zone;
   - selects engines (explicit or by category);
   - fans out, bounded at 16 concurrent engines;
   - checks the circuit breaker per engine; a suspended engine reports
     `[name, "suspended"]` and is not called;
   - for each engine: `Request` → proxy pick → `netx.Do` → `Response`;
   - merges results (see §6), applies URL plugins, merges infoboxes;
   - records timings, failure reasons and breaker transitions.
5. The web layer serialises HTML, JSON, CSV or RSS from the same
   `models.Response`.

A query that no engine answers still returns a valid response: `200` with
`results: []` and `unresponsive_engines` populated.

---

## 4. Packages

| Package | Responsibility | Size (prod LOC) |
|---|---|---|
| `cmd/metasucherengine` | flags, logging, graceful shutdown | ~150 |
| `internal/web` | routes, middleware, templates glue, formats | ~3,900 |
| `internal/search` | orchestration, merge, score, infobox, stats | ~1,400 |
| `internal/engine` | contract, registry, XPath helpers, autocomplete | ~2,100 |
| `internal/engine/impl` | 168 adapters + shared helpers (193 configured entries) | ~25,000 |
| `internal/engine/traits` | language/region tables + runtime overlay | ~1,900 |
| `internal/plugin` | 10 answer plugins, expression parser | ~2,600 |
| `internal/plugins` | URL post-processing | ~180 |
| `internal/netx` | HTTP pool, proxies, uTLS impersonation | ~1,200 |
| `internal/limiter` | token bucket, bot gate, link tokens | ~900 |
| `internal/imgproxy` | SSRF-hardened image fetcher | ~600 |
| `internal/i18n` | 61 catalogues, plurals, formats, 110 search locales | ~9,600 |
| `internal/config` | settings load/validate, env overrides | ~600 |
| `internal/suspension` | circuit breaker | ~260 |
| `internal/scheduler` | traits refresh loop | ~310 |
| `internal/suggest` | suggestion fan-out, cache, singleflight | ~380 |
| `internal/prefs` | signed preference cookie | ~290 |
| `internal/bangs` | external bang table | ~250 |
| `internal/models` | shared types | ~230 |
| `internal/version` | build identity | ~20 |

Totals are approximate and move; `go list ./...` is the source of truth.

---

## 5. Core contracts

### 5.1 Engine

```go
type Engine interface {
    Info() Info
    Request(ctx context.Context, q *models.SearchQuery) (*netx.Request, error)
    Response(ctx context.Context, resp *netx.Response, q *models.SearchQuery) (*engine.Results, error)
}
```

- `Request` returns `(nil, nil)` to opt out of a query (unsupported paging,
  beyond `MaxPage`, query not matching the engine's shape).
- `Response` receives a fully read body; `netx` has already turned 403/429 into
  an error, so parsers only handle content.
- Engines **never** do their own HTTP. That is what makes proxies, impersonation,
  timeouts, byte accounting and the breaker possible in one place.

`Info` carries the metadata the rest of the system needs:

```go
engine.Info{
    Name: "brave", Key: "brave", Shortcut: "br",
    Categories: engine.JoinCategories("general"),
    Paging: true, MaxPage: 10,
    TimeRange: true, Language: true, SafeSearch: false,
    Weight: 1.0, Timeout: 4 * time.Second,
}
```

### 5.2 Autocomplete

`engine.Autocomplete` adds a second request/response pair. Engines embed
`*engine.Base`, so implementing it means overriding two methods.
`internal/suggest` fans out, de-duplicates, caches for 30 s and collapses
identical concurrent requests (`singleflight` semantics, implemented locally).

### 5.3 netx

`netx.Request` is transport-neutral:

```go
req := netx.NewRequest(http.MethodGet, url)
req.SetHeader("Accept", "*/*")
req.AddCookie("CONSENT", "YES+")
req.Proxy = proxyURL              // per-request, from the pool
req.ProxyReport = report          // bytes + error, for health and budget
resp, err := client.Do(ctx, req)  // resp.Body is fully read and capped at 8 MiB
```

`netx.Client` owns one `http.Transport` (pooling, cookies, timeouts), rotates a
pool of real browser user agents, and leaves `Accept-Encoding` to `net/http` so
gzip is decompressed transparently.

---

## 6. Ranking, merging and ordering

### 6.1 Deduplication

Key = scheme forced to `https`, `www.` stripped, fragment dropped, tracking
parameters removed (`utm_*`, `fbclid`, `gclid`, `msclkid`, …), trailing slash
trimmed. Two engines returning the same page therefore become one result.

### 6.2 Merge

On collision: longer snippet wins, longer title wins, `https` is preferred over
`http`, the engine list and the position list both accumulate.

### 6.3 Score

SearXNG's `calculate_score`, with two changes: engines carry an authority tier
and agreement is damped so a handful of small indexes cannot outvote a large one.

```
weight = Π (engine.weight × engine.authority) for every engine that returned it
weight *= 1 + log2(len(positions))
score   = Σ weight / position        (positions are 1-based)
```

Then the relevance pass multiplies the merge score (`internal/search/relevance.go`):

| Signal | Effect | Why |
|---|---|---|
| Authority tier | ×0.5 … ×1.45 per engine, 1.0 when unlisted | `google` and `bing` earn their top ranks; `mwmbl`, `rawweb`, `rightdao`, `fynd` are long-tail indexes |
| Agreement | ×1 … ×3 (logarithmic) | Three engines agreeing is worth 2.58, not 3: consensus is a signal, not a vote |
| Query coverage | ×0.35 … ×1.2, ×1.15 title bonus | A page that mentions none of the query words is usually not the answer; plurals and simple inflections count as a match |
| Host intent | ×0.55 dictionary, ×0.6 archive | A word-lookup page for "laptop" outranking a laptop review is the failure this exists to fix; a query that asks for a definition or a snapshot keeps full weight |
| Freshness | ×1.25 recent, ×0.85 stale, ×0.92 undated | A query naming a year wants pages from that year; undated results (most engines) are only nudged |

Consequences, all intentional:

- A page found by three engines at positions 1, 2 and 5 scores
  `2.585 × (1 + 1/2 + 1/5) = 4.39`, still beating a single engine's best hit.
- Engine `weight` is a multiplier, not a tie-break: a `0.5` engine halves the
  contribution of every hit it returns, on top of its authority tier.
- The relevance pass can only reorder: it never adds or removes a result.

### 6.4 Ordering

Sorted by score (URL as deterministic tie-break), then a diversity pass demotes
repeats of one host beyond `search.results_per_domain` (2) out of the first
`search.results_per_page` positions, then the page is capped to
`search.results_per_page`. For multi-category queries the list is interleaved
round-robin by category so no tab monopolises page one.

### 6.5 Infoboxes

Merged by ID (or case-insensitive name when one side has no ID), attributes
unioned by label with the longer value winning, URLs de-duplicated, engines
collected, then ordered deterministically (engine → ID).

---

## 7. Concurrency, limits and failure behaviour

- **Fan-out**: one goroutine per engine, semaphore of 16, buffered outcome
  channel; the query budget comes from `outgoing.max_request_timeout`.
- **Per-engine budget**: engine `timeout` (default 4 s), overridable per engine.
- **Circuit breaker** (`internal/suspension`): 3 consecutive failures → skip for
  `ban_time_on_fail`, doubling to `max_ban_time_on_fail`. A success closes the
  circuit; a suspended engine reports `suspended` instead of being retried.
- **Client cancellation is not a failure**: only engine-caused errors count.
- **Panics**: handlers recover; a plugin panic is contained and logged; the
  process does not die because of one bad response.

### The limiter

`internal/limiter` protects a public instance:

- per-client token bucket (`limiter_burst`, `limiter_rate`) plus a per-window cap;
- bounded memory: LRU eviction at `MaxClients`, idle sweep every two minutes;
- client identity: socket address by default; `X-Forwarded-For` only from
  `trusted_proxies`, walked right-to-left (the leftmost value is attacker
  controlled);
- bot heuristics for **document requests only** — hard signals decide alone (no
  UA, tool UA, non-`Mozilla/` UA), soft signals must accumulate because privacy
  tools strip headers legitimately;
- escape hatches: constant-time API key, and address-bound HMAC link tokens
  (`/limiter_token`, 24 h) for clients that need to keep working;
- responses: `429` + `Retry-After` + `X-RateLimit-*`, JSON for API clients, HTML
  for browsers.

---

## 8. Proxies and impersonation

### 8.1 Proxy pool

`netx.ProxyPool` holds N proxies with per-entry health:

- strategies `round_robin`, `random`, `least_used`;
- a proxy failing `proxy_max_failures` times is out of rotation for
  `proxy_cooldown` seconds;
- optional `proxy_budget_gb` stops routing when the traffic cap is spent
  (`/stats` reports `proxy_bytes`);
- credentials never live in YAML: `env:NAME` references, and `DisplayProxy`
  masks passwords in logs, `/stats` and errors;
- `socks5h://` is normalised to Go's `socks5` — the hostname goes to the proxy,
  so DNS does not leak;
- per-engine `proxies:` override the shared pool (e.g. one engine over Tor).

Transport detail: the chosen proxy travels in the **request context**, so one
connection pool and one TLS dialer serve every proxy.

### 8.2 TLS impersonation

`netx.NewImpersonatingClient(opts, profile)` dials TLS through uTLS with a
browser preset (`chrome`, `firefox`, `safari`, `edge`, `random`) and pins the
matching User-Agent, because a Chrome hello announcing itself as Firefox is a
contradiction servers notice.

Known limits: the HTTP/2 layer is still Go's, so JA3/JA4 match the browser while
the h2 settings do not; a proxy tunnel's own TLS is not impersonated.

---

## 9. Plugins

Two different things share the name:

**Answer plugins** (`internal/plugin`) run *before* the engines and can answer
without a request:

| Plugin | Notes |
|---|---|
| `calculator` | closed recursive-descent parser, no `eval`, 256-char bound, rejects a bare number |
| `units` | dimension-checked table; temperature is affine, fuel economy is inverse |
| `hash` | digests and encodings, 1000-char payload bound, control chars neutralised |
| `self_info` | uses the limiter's resolved address; declines what it cannot know |
| `oa_doi_rewrite` | DOI → canonical resolver link |
| `time_zone` | wttr.in, 2 s cap, declines non-time questions |
| `hostnames` | result-host rewriting (YouTube → nocookie, …) |
| `tor_check` | hourly cached exit list, falls back to the stale list |
| `ahmia_filter` | onion blocklist; only active with `using_tor_proxy` |

Design rules: a plugin **declines** rather than guesses; the pipeline is bounded
twice (total `plugin_timeout`, and each plugin gets at most half the remaining
budget); panics are contained; unknown names in settings are reported at start-up.

**URL plugins** (`internal/plugins`) run after merging: redirect unwrapping,
tracker stripping, scheme normalisation, hostname rewriting.

---

## 10. Web layer

| Route | Purpose |
|---|---|
| `GET /` | home, category cards (or the empty state) |
| `GET/POST /search` | search; `format=html\|json\|csv\|rss` |
| `GET /preferences`, `POST /preferences` | UI/search preferences (signed cookie) |
| `GET /clear_cookies` | forget preferences |
| `GET /about`, `GET /info/{privacy,about,engines}` | instance description, privacy, catalogue |
| `GET /autocompleter` | suggestions as a bare JSON array |
| `GET /bangs` | external bang table |
| `GET /config` | instance + engine metadata |
| `GET /stats`, `GET /stats/errors` | counters, per-engine failures + breaker |
| `GET /metrics` | Prometheus exposition (404 when disabled) |
| `GET /engine_descriptions.json` | engine catalogue for clients |
| `GET /image` | image proxy (404 unless enabled) |
| `GET /limiter_token` | address-bound limiter passphrase |
| `GET /healthz`, `/robots.txt`, `/opensearch.xml`, `/favicon.ico` | operational |
| `GET /manifest.json`, `/logo/{size}`, `/rss.xsl`, `/client.css` | PWA, branding, feeds, themes |
| `GET /static/*` | embedded CSS |

Middleware order (outermost first): `recover` → `securityHeaders` → `limit` →
`logRequests` → `compress` → `cacheHeaders` → router.

- Templates and CSS are embedded (`//go:embed`), so deployment is one file.
- CSP forbids inline style and script; results carry
  `rel="noopener noreferrer nofollow"`; `Referrer-Policy: no-referrer`.
- gzip above 1 KiB with correct `Vary`; weak ETag + 304 for HTML/JSON.
- Localisation: `<html lang>`, `Content-Language`, `Vary: Accept-Language`
  (the ETag is body-derived, so a shared cache must see the header).

---

## 11. Internationalisation

`internal/i18n`: 79 keys × 61 locales, negotiated from `Accept-Language`, the
stored preference or `?language=`, with:

- plural rules (`one/other`, Slavic `one/few/many`, single-form languages);
- locale number and date formatting;
- a guard test that every locale has the same key set and the same format verbs.

Adding a locale is one map plus one registration line — see
[CONTRIBUTING.md](CONTRIBUTING.md).

---

## 12. Engine traits

`internal/engine/traits` holds per-engine language/region tables (8 engines,
~1,000 rows) plus a runtime overlay:

- `Language`/`Region` consult the overlay first, then the static table — a
  refresh can add a resolution, never remove one;
- `internal/scheduler` refreshes the overlay from upstream's
  `engine_traits.json` at `traits.interval`, installs only non-empty results,
  survives refresher panics, and never overlaps runs;
- `/stats` exposes `traits: {enabled, engines, last_run, last_error}`.

---

## 13. Security model

| Asset | Control |
|---|---|
| Instance as an SSRF proxy | `/image` only fetches http/https, refuses private/loopback/link-local/unique-local/unspecified ranges, re-checks at dial time, re-validates redirects per hop, caps 5 MiB / 5 s, returns `image/*` only |
| Abuse as a scraping proxy | limiter (bucket + window + bot gate), API key, link tokens, breaker on repeated failures |
| Credentials (proxy, API keys) | `env:` references only; masked in logs, `/stats` and errors |
| Preferences cookie | HMAC-SHA256 signed, `HttpOnly`, `SameSite=Lax`, `Secure` on https, versioned, 4 KiB parse cap, forged cookies ignored |
| Query privacy | tags are never logged (path/status/duration only); tracker parameters stripped from results |
| XSS | `html/template` auto-escaping, strict CSP, no inline style/script, results opened with `noopener noreferrer nofollow` |
| Panics | recovered per request and per plugin; a bad engine response cannot kill the process |

See [SECURITY.md](SECURITY.md) for reporting and the full threat model.

---

## 14. Observability

- `/metrics` — 22 Prometheus families: build info, uptime, queries, per-engine
  requests/results/errors/load/reasons/suspended, limiter counters, suggestion
  cache, proxy bytes.
- `/stats` — JSON counters, breaker snapshot, proxy pool, traits refresh.
- `/stats/errors` — human view of failures joined with breaker state.
- Logs — structured (`slog`), one line per request when debug or ≥400.

---

## 15. Testing strategy

- **Unit**: query parsing, scoring/merge, limiter buckets and tokens, plugin
  parsers (adversarial inputs), i18n parity, config validation, proxy pool.
- **Fixtures**: one real captured response per engine in
  `internal/engine/impl/testdata`, asserted for ≥3 results with absolute URLs.
- **HTTP**: `httptest` servers exercise real request/response cycles, formats,
  middleware, preferences, limits, image-proxy refusals.
- **Opt-in live tests**: `METASUCHERENGINE_LIVE_TESTS=1` for network-dependent checks.
- **Gates**: `gofmt -l` empty, `go vet ./...`, `go test ./...`; CI adds `-race`
  (needs CGO, unavailable on the development box).

Current: 816 tests across 18 test packages.

---

## 16. Extension recipes

### Add an engine (one file)

1. Create `internal/engine/impl/<key>.go`, package `impl`.
2. `init()` + `engine.Register("<key>", factory)` with `engine.NewBase`.
3. `Request` builds the URL/form/cookies; `Response` parses with XPath helpers
   or `encoding/json`.
4. Save one real response as `testdata/<key>.html|json`; assert ≥3 results.
5. Add a `settings.yml` entry whose `engine:` matches the key.
6. `gofmt -l` empty, `go build ./...`, `go test ./...`.

Full checklist: [CONTRIBUTING.md](CONTRIBUTING.md).

### Add a locale

One map of 79 keys + one registration line; the parity test fails until the key
set and format verbs match English.

### Add an answer plugin

One file implementing `Name()` and `Answer()`, registered in `registerPorted`
(or the `available` map), with a test that proves the parser **declines** on
hostile input.

---

## 17. Where this comes from

SearXNG (AGPL-3.0-or-later) defined the model: engine `request`/`response`
split, weighted merge, category tabs, bang syntax, formats. This project
re-implements that model in Go and ports engine request/parse knowledge; it
contains no Python code.

[PORTING.md](PORTING.md) tracks, module by module, what is **ported**,
**partial** or **missing** — including the parts that are deliberately different
(in-process state instead of Redis, circuit breaker instead of ban counters,
one embedded stylesheet instead of SCSS themes).
