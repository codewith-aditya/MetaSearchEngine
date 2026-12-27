<p align="center">
  <img src="docs/assets/logo.svg" alt="MetaSearchEngine logo" width="150" height="150">
</p>

<h1 align="center">MetaSearchEngine</h1>

<p align="center">
  <b>A metasearch engine in Go.</b><br>
  One binary, one YAML file — no Python runtime, no JavaScript build step, no database.
</p>

<p align="center">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.27-00ADD8?logo=go&amp;logoColor=white">
  <img alt="Tests" src="https://img.shields.io/badge/tests-2%2C728%20passing-2ea043">
  <img alt="Engines" src="https://img.shields.io/badge/engines-193%20configured%20%C2%B7%20169%20enabled-4f46e5">
  <img alt="Languages" src="https://img.shields.io/badge/languages-61%20UI%20%C2%B7%20110%20search-7c3aed">
  <img alt="Licence" src="https://img.shields.io/badge/licence-AGPL--3.0-blueviolet">
  <img alt="Crafted by Tantra AI Labs" src="https://img.shields.io/badge/crafted%20by-Tantra%20AI%20Labs-ff6b35">
</p>

<p align="center"><sub>Crafted by <b>Tantra AI Labs</b></sub></p>

---

```
$ ./metasucherengine -c settings.yml
level=INFO msg="metasucherengine starting" addr=127.0.0.1:8888 engines=70 categories="general, images, videos, news, …"

$ curl -s 'http://127.0.0.1:8888/search?q=raft+consensus&format=json' | jq '.results[0]'
{
  "url": "https://raft.github.io/",
  "title": "Raft Consensus Algorithm",
  "content": "Raft is a consensus algorithm designed as an alternative to Paxos…",
  "engines": ["bing", "duckduckgo", "rightdao"],
  "score": 3.0
}
```

| | |
|---|---|
| **Language** | Go 1.27, standard library first |
| **Binary** | single static executable, templates and CSS embedded |
| **Engines** | 193 configured · 169 enabled by default · 171 adapters |
| **Languages** | 61 UI locales with plurals and formats · 110 search languages |
| **Tests** | 2,728 cases (1,346 test functions), `go vet` clean, `gofmt` clean |
| **Licence** | AGPL-3.0-or-later (see [Why not MIT](#licence)) |

---

## What it is — and what it is not

| | |
|---|---|
| ✅ **A metasearch engine** | asks other engines, merges, de-duplicates, ranks, serves |
| ✅ **An MCP server** | `metasucherengine -mcp` gives an agent two tools, `search` and `read_page`; HTTP transport optional — [docs/MCP.md](docs/MCP.md) |
| ✅ **A search API** | `format=json\|csv\|rss`, `explain=1` for score breakdowns, `include_domains`/`exclude_domains` filters, documented in [docs/API.md](docs/API.md) |
| ✅ **A privacy front end** | no accounts, no profiling, no ads, tracking parameters stripped |
| ❌ **Not a search index** | it owns no crawl and no corpus; without the internet it returns nothing |
| ❌ **Not a browser** | it is a server; your browser talks to it over HTTP |
| ❌ **Not a SearXNG fork** | no Python code is used; engine request/parse knowledge was ported |

---

## Quick start

Go 1.27 or newer, and nothing else: no CGO, no database, no Redis, no Node.

```bash
git clone https://github.com/codewith-aditya/MetaSearchEngine.git
cd MetaSearchEngine
go build -o metasucherengine ./cmd/metasucherengine   # or: make build
./metasucherengine -c settings.yml                    # binds 127.0.0.1:8888
```

The directory is the repository (`MetaSearchEngine`); the binary is the Go module
(`metasucherengine`), which is the name the Makefile, the Dockerfile and
`.gitignore` all use. Nothing depends on where the checkout lives.

Open it — the URL is the same everywhere, this is only the shortcut:

```bash
xdg-open http://127.0.0.1:8888      # Linux
open http://127.0.0.1:8888          # macOS
start http://127.0.0.1:8888         # Windows (cmd or PowerShell)
```

Check that it is alive before blaming a query:

```bash
curl -s http://127.0.0.1:8888/healthz    # {"status":"ok"}
./metasucherengine -version              # metasucherengine 0.1.0 (go1.27.0 linux/amd64)
```

If searches come back thin, find out which engine is blocking you before changing
anything else — this probes every enabled engine once, with the same settings,
timeouts and proxies the server uses, and exits non-zero if any of them errored:

```bash
./metasucherengine -c settings.yml -check-engines                  # one line per engine
./metasucherengine -c settings.yml -check-engines -check-engines-json | jq '.[] | select(.status != "ok")'
```

One run from a residential connection, with everything enabled:
**116 ok, 19 empty, 34 error** of 169 — the errors being 403/429 walls and
timeouts. The report is the honest list of what your network can reach, and the
fastest way to tell "the engine is down" from "this instance is broken".

The first query worth trying needs no engine at all — the calculator plugin
answers it locally:

```bash
curl -s 'http://127.0.0.1:8888/search?q=2%2B2&format=json' | jq '.answers'
# [{"answer": "4", "engine": "calculator"}]
```

Docker, if you would rather not build:

```bash
docker build -t metasucherengine .
docker run --rm -p 8888:8888 -e METASUCHERENGINE_BIND_ADDRESS=0.0.0.0 metasucherengine
```

Three settings are worth changing on day one, all in `settings.yml`:
`general.instance_name`, `server.bind_address` (set `0.0.0.0` behind a reverse
proxy) and `search.results_per_page`. Every other key has a documented default in
[docs/CONFIGURATION.md](docs/CONFIGURATION.md).

More: **[SETUP.md](SETUP.md)** (two-minute local setup) ·
[docs/CONFIGURATION.md](docs/CONFIGURATION.md) ·
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) ·
[docs/API.md](docs/API.md) ·
[docs/RANKING.md](docs/RANKING.md) · [docs/LANGUAGES.md](docs/LANGUAGES.md) ·
[docs/MCP.md](docs/MCP.md) ·
[docs/](docs/README.md) (index)

---

## How it works

```
 your browser ──▶  web  ──▶ query  ──▶ search ──┬──▶ engine/impl/*  ──▶ netx ──▶ the internet
                                              │      (171 adapters)     │
                                              │                        └── proxies · TLS impersonation
                                              └──▶ plugins (answers, trackers)
                                                        │
                     HTML · JSON · CSV · RSS ◀──────────┘   merge · dedupe · rank
```

1. **Parse** the query language: `!images`, `!brave`, `!social_media`, `:de`, `!week`,
   `!!wikipedia` (external bang → redirect).
2. **Select** engines: explicit (`!engine`, `?engines=`) or by category.
3. **Fan out** in parallel (up to 64 at once, one wave per category), each
   engine with its own timeout,
   circuit breaker and optional proxy.
4. **Merge**: duplicates collapse by normalised URL; the richer title/snippet
   wins; engines and positions accumulate.
5. **Rank**: SearXNG's formula with engine authority tiers and damped agreement
   (`weight = Π engine.weight × authority`, `× (1 + log2(len(positions)))`,
   `score = Σ weight / position`), then a relevance pass for query coverage, host
   intent and freshness. Order and formula in [docs/RANKING.md](docs/RANKING.md).
6. **Clean** URLs: unwrap redirectors, strip `utm_*`/`fbclid`/…, normalise.
7. **Serve** the same answer as HTML (with filters), JSON, CSV or RSS.

Full design, contracts and diagrams: **[ARCHITECTURE.md](ARCHITECTURE.md)**.
Measured against SearXNG on one machine: **[docs/BENCHMARK.md](docs/BENCHMARK.md)**.

---

## Live demo

<p align="center">
  <img src="docs/assets/screenshots/demo-terminal.gif" alt="Terminal recording: version, start-up log, a query returning JSON, metrics, graceful shutdown" width="900">
</p>
<p align="center"><sub><b>Terminal</b> — real process output, captured as it happened (timings keep their rhythm).
Start-up log → <code>2+2</code> answer → JSON search → Prometheus counters → clean shutdown.</sub></p>

<p align="center">
  <img src="docs/assets/screenshots/demo-ui.gif" alt="Screen recording of the search UI loading real results" width="900">
</p>
<p align="center"><sub><b>UI</b> — a real screen recording (<code>ffmpeg gdigrab</code>) of the app window loading
live results. No mockups, no post-production.</sub></p>

## Screenshots

All captured from a live instance (`metasucherengine -c settings.yml`) with
Chrome headless at 1600 px, then trimmed. No mockups.

<table>
  <tr>
    <td width="50%"><img src="docs/assets/screenshots/home.png" alt="Home page with category tabs"></td>
    <td width="50%"><img src="docs/assets/screenshots/search-general.png" alt="General search results with engine badges and timings"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Home</b> — search box, category tabs, no JavaScript</sub></td>
    <td align="center"><sub><b>Results</b> — merged hits, engine badges, timings, filters</sub></td>
  </tr>
  <tr>
    <td width="50%"><img src="docs/assets/screenshots/search-images.png" alt="Image results as a card grid"></td>
    <td width="50%"><img src="docs/assets/screenshots/stats-errors.png" alt="Per-engine failures and circuit breaker state"></td>
  </tr>
  <tr>
    <td align="center"><sub><b>Images</b> — card grid rendered server-side</sub></td>
    <td align="center"><sub><b>/stats/errors</b> — which engine failed and why</sub></td>
  </tr>
</table>

<p align="center">
  <img src="docs/assets/screenshots/cli.png" alt="CLI: version, flags and start-up log" width="1000">
</p>
<p align="center"><sub><b>CLI</b> — one binary: version, flags, structured start-up log</sub></p>

<p align="center">
  <img src="docs/assets/screenshots/api.png" alt="JSON API, instant answer and Prometheus metrics from the terminal" width="1000">
</p>
<p align="center"><sub><b>API</b> — JSON search, an instant answer, and Prometheus metrics</sub></p>

## Features

### Search

- 193 engine entries across 13 categories (general, it, repos, science, images,
  news, videos, music, files, social media, map, scientific publications, web).
- Query language: category bangs, engine bangs, language, time range, **53
  external bangs** (`!!wikipedia go`) with a `/bangs` catalogue.
- Weighted merge with per-engine weights, position-aware scoring and
  category interleaving for multi-category queries.
- Paging, safe search, language and time-range plumbing per engine capabilities.

### Answers (before any engine is asked)

| Plugin | Example |
|---|---|
| `calculator` | `2+2`, `15% of 240`, `sqrt(144)` — own parser, no `eval` |
| `units` | `10 km to miles`, `100 c to f`, `30 mpg to l/100km` (non-linear), `1 kWh to J` |
| `hash` | `sha256 of hello`, `base64 encode x`, `url decode` |
| `self_info` | `what is my ip`, `my user agent` (address via the limiter's resolver) |
| `oa_doi_rewrite` | a DOI in the query → canonical resolver link |
| `time_zone` | `time in tokyo` (wttr.in, 2 s cap, declined when not a time question) |
| `hostnames` | rewrite result hosts (e.g. YouTube → youtube-nocookie) |
| `tor_check` | notice when the request arrives via a Tor exit node |
| `ahmia_filter` | drops blocklisted onion services (only with `using_tor_proxy`) |

### Languages

- **61 UI locales** with the same key set, per-locale plurals, number separators
  and date patterns; right-to-left for Arabic, Persian, Hebrew and Divehi.
- **110 search languages** (43 languages plus 67 regions), ported from SearXNG's
  table, with native names in the picker.
- **Every engine gets the language**: 26 adapters send a real parameter, and all
  the rest receive an `Accept-Language` header, because most have no language
  field at all. `?language=de` also switches the interface to German.

See **[docs/LANGUAGES.md](docs/LANGUAGES.md)** for what is and is not translated.

### Ranking

- **Merge score**: SearXNG's `calculate_score` with engine authority tiers and
  damped agreement, so three small indexes cannot outvote one Google first place.
- **Relevance pass**: query coverage (with plural/inflection folding), host intent
  (a dictionary page is not an answer to "best laptop 2025"), and freshness for
  queries that name a year. Pure Go, no model, no network call.
- **Diversity**: at most `results_per_domain` (2) results from one host inside the
  first `results_per_page` positions; the rest are demoted, never dropped.
- **Capping**: one response carries at most `results_per_page` (100) results,
  while `number_of_results` keeps reporting the full depth.

Full description and worked examples: **[docs/RANKING.md](docs/RANKING.md)**.

### Operations

- **Single binary**: templates, CSS and default settings behaviour embedded.
- **Observability**: `/metrics` (Prometheus text, 22 families), `/stats`,
  `/stats/errors` (per-engine failures + breaker state),
  `/engine_descriptions.json`.
- **Resilience**: per-engine timeouts, circuit breaker with exponential backoff,
  graceful shutdown, panic recovery, gzip and weak ETags.
- **Limiter**: per-client token bucket + window cap, trusted-proxy aware
  `X-Forwarded-For`, bot heuristics for documents only, API keys and
  address-bound link tokens (`/limiter_token`).
- **Proxies**: rotating pool (`round_robin`/`random`/`least_used`), per-engine
  overrides, `socks5h` (no DNS leak), health cooldown, traffic budget,
  credentials only through `env:` references.
- **TLS impersonation**: uTLS Chrome/Firefox/Safari/Edge fingerprints with a
  matching User-Agent, so engines see a browser handshake.
- **Privacy**: no query text in logs (path only), one signed cookie, tracker
  stripping, optional SSRF-hardened image proxy, `Referrer-Policy: no-referrer`.

### UI

- Server-rendered HTML, **zero JavaScript**, strict CSP (no inline styles).
- Category tabs, time-range/safesearch/language filters, engine badges, timings.
- Image results as a card grid, videos with poster + duration badge.
- Preferences (theme, safesearch, language, default category, form method) in a
  single HMAC-signed cookie; `/clear_cookies` forgets it.
- 61 UI locales negotiated from `Accept-Language`, the stored preference or
  `?language=`, plus 110 search languages and RTL for Arabic, Persian, Hebrew
  and Divehi.
- Pages: `/`, `/about`, `/info/{privacy,about,engines}`, `/preferences`,
  `/stats`, `/stats/errors`, PWA manifest, SVG logo, RSS stylesheet.

---

## Engines at a glance

| Category | Enabled | Examples |
|---|---|---|
| it | 41 | github, gitlab, stackoverflow, npm, crates, maven, hex, pypi, nuget, dockerhub, packagist, rubygems, luarocks, metacpan, gopkg, aur, flathub, snapcraft, debian, alpine, arch, clojars, huggingface, hackernews, lobsters, devto, discourse ×5 … |
| general | 38 | google, bing, duckduckgo, brave, rightdao, seznam, mwmbl, wiby, 360search, naver, yahoo japan, encyclosearch, yioop, rawweb, fynd, reloado, authentic, wikipedia, wiktionary, wikibooks, wikivoyage, wikispecies, wikimini, archwiki, nixos wiki, minecraft wiki, open library, standard ebooks, itchio … |
| science | 24 | arxiv, crossref, pubmed, europepmc, openalex, zenodo, doaj, hal, datacite, core, ideas, figshare, osf, plos, ntrs, dryad, inspire, wikispecies, physics.stackexchange, math.stackexchange, spaceflight news … |
| images | 21 | bing images, google images, openverse, wikimedia commons, flickr, deviantart, nasa, cleveland, wellcome, v&a, smk, hubble, science museum, wallhaven, artstation, pixiv, openclipart, stocksnap, pxhere, yandex images |
| repos | 21 | the it adapters that serve repositories |
| scientific publications | 16 | arxiv, crossref, doaj, hal, datacite, core, ideas, figshare, osf, plos, ntrs, dryad, inspire … |
| videos | 15 | youtube, invidious, piped, peertube, sepiasearch, odysee, dailymotion, vimeo, media.ccc.de, bilibili, acfun, bitchute, rutube, bing videos, wikicommons videos |
| files | 14 | wikisource, gutenberg, standard ebooks, open library, internet archive, 1337x, btdig, pirate bay, knaben, rutor, torrents.csv, dmhy … |
| news | 12 | bing news, hackernews, wikinews, gdelt, lobsters, bbc, the conversation, techcrunch, phys.org, 9to5mac, spaceflight news, chinaso |
| music | 10 | itunes, genius, podcasts, radio browser, musicbrainz, audius, libre.fm, internet archive audio, mixcloud, wikicommons audio |
| social media | 6 | lemmy, lemmy.ml, lemmy.world, beehaw, tildes, discourse |
| map | 3 | openstreetmap, photon, open-meteo geocoding |
| answers | 2 | currency, timezone |

Full table with shortcuts and weights: [docs/ENGINES.md](docs/ENGINES.md).
What is still missing vs SearXNG: [docs/ENGINE_COVERAGE.md](docs/ENGINE_COVERAGE.md).
Measured quality and latency per engine: [docs/ENGINES_QUALITY.md](docs/ENGINES_QUALITY.md).

Twenty-four engines ship disabled on purpose: their operator gates scripted
clients (ALTCHA, Anubis, DataDome, Fastly, Akamai) or the API refuses the shared
egress. Every entry in `settings.yml` says what it hit.

---

## API in ten seconds

```bash
# JSON
curl -s 'http://127.0.0.1:8888/search?q=golang+generics&format=json' | jq '.results[0].title'

# plain text formats
curl -s 'http://127.0.0.1:8888/search?q=rust&format=csv'
curl -s 'http://127.0.0.1:8888/search?q=rust&format=rss'

# answers, no engine involved
curl -s 'http://127.0.0.1:8888/search?q=sha256+of+hello&format=json' | jq -r '.answers[0].answer'

# suggestions
curl -s 'http://127.0.0.1:8888/autocompleter?q=golang+gen'

# metrics
curl -s 'http://127.0.0.1:8888/metrics' | grep '^metasucherengine_queries_total'
```

Full reference: [docs/API.md](docs/API.md).

---

## Comparison with SearXNG

| | SearXNG | MetaSearchEngine |
|---|---|---|
| Language / runtime | Python 3, Flask, uwsgi | Go, one static binary |
| Engines | 361 configured (124 enabled) | 193 configured (169 enabled) |
| Locales | 60 UI locales, 110 search codes | 61 UI locales, 110 search codes |
| Plugins | 12 | 10 |
| Browser impersonation | curl_cffi | uTLS (Chrome/Firefox/Safari/Edge) |
| Proxies | per engine + Tor | pool with health, per engine + Tor |
| State | Redis optional | in-process, bounded |
| Metrics | plugin | built in (`/metrics`, breaker, `/stats/errors`) |
| Deployment | Python env + WSGI + optional Redis | copy one binary, edit one YAML |

**Be honest about the trade:** SearXNG has far more engines and locales. This
project wins on deployment, observability and a much smaller surface to audit.
See [PORTING.md](PORTING.md) for the module-by-module map of what is ported,
partial or missing.

---

## Configuration

Minimal `settings.yml`:

```yaml
server:
  port: 8888
  bind_address: "127.0.0.1"

search:
  safe_search: 0
  autocomplete: "duckduckgo"

engines:
  - name: google
    engine: google
    shortcut: go
    categories: [general]
  - name: wikipedia
    engine: wikipedia
    shortcut: wp
    categories: [general, science]
```

Production knobs you will actually touch: `server.limiter`,
`server.trusted_proxies`, `outgoing.request_timeout`, `outgoing.impersonate`,
`outgoing.proxies`, `traits.enabled`. Every key is documented in
[docs/CONFIGURATION.md](docs/CONFIGURATION.md).

---

## Security

- SSRF-hardened image proxy: private/loopback/link-local ranges refused, checks
  re-applied at dial time (DNS rebinding), redirects re-validated per hop.
- Limiter: token bucket, bot heuristics for documents only, constant-time API
  key, address-bound HMAC link tokens.
- Credentials never in `settings.yml`: `env:NAME` references; passwords masked
  in logs, errors and `/stats`.
- Strict CSP, `X-Content-Type-Options`, `X-Frame-Options`,
  `Referrer-Policy: no-referrer`, `rel="noopener noreferrer nofollow"` on results.

Reporting and threat model: [SECURITY.md](SECURITY.md).

---

## Performance

Measured on one machine, one network, 27 Dec 2026 (`?q=json`, page 1, all enabled
engines of the category):

| Category | Results | Engines contributing | Wall clock |
|---|---|---|---|
| general | 430 | 25 | 3.0 s |
| it | 1,674 | 36 | 3.1 s |
| science | 182 | 16 | 3.1 s |
| images | 118 | 7 | 3.4 s |
| files | 146 | 10 | 2.8 s |
| news | 107 | 8 | 4.1 s |
| music | 103 | 8 | 3.5 s |
| videos | 240 | 14 | 2.5 s |

"Results" is what the engines returned before the per-page cap
(`search.results_per_page`, 100 by default): the JSON carries the top 100 merged
hits plus `number_of_results`, and the HTML page says "showing 100 of 430" so the
depth stays visible without shipping a 1,674-entry payload.

Per-engine latency and per-engine relevance are in
[ENGINES_QUALITY.md](docs/ENGINES_QUALITY.md). The fan-out runs up to 64 engines
concurrently, so a category is answered in one wave; the default per-engine
budget is 3 s and a whole query is capped by `outgoing.max_request_timeout`.

Engines that keep failing are suspended by the circuit breaker, so a dead engine
costs one probe per backoff window instead of seconds on every query.


---

## Limitations

- **Google and Brave cloak organic links** for non-JavaScript clients. Their
  targets are rebuilt from the visible breadcrumb: domain-accurate, path usually
  accurate, and unresolvable results are dropped rather than shown as dead links.
- **Twenty-four engines are disabled by default** because their operators wall
  scripted clients. A residential proxy plus `impersonate: chrome` brings some of
  them back (verified: startpage, brave, seznam).
- **The 60 non-English catalogues are machine-drafted.** Every locale carries the
  same 79 keys and the tests enforce the key set, but only English was written by
  hand: treat the rest as a baseline for a native speaker to improve.
- **CLDR's `zero`/`two` plural categories and Indic digit grouping are not
  implemented.** Arabic, Welsh and Irish use their general plural form, and Hindi,
  Bengali, Tamil, Telugu and Malayalam group digits by three like English.
- **No infinite scroll** (upstream's plugin is browser-side), no per-client CSS
  token path, no Redis-backed multi-worker state.
- **Not a 1:1 port.** [PORTING.md](PORTING.md) lists status per upstream module.

---

## Roadmap

1. Release `v0.1.0`: tag, changelog, signed binaries, `ghcr.io` image. The
   pipeline is written (`.github/workflows/release.yml`); the tag is not pushed.
2. **Port the API-backed adapters.** `arxiv` and `github` scrape rendered pages
   where SearXNG calls `export.arxiv.org` and `api.github.com`: 0.18 s against
   0.05 s, 0.77 s against 0.09 s, 10 results against 30. The other candidates are
   listed in [docs/BENCHMARK.md](docs/BENCHMARK.md).
3. **Cut the latency tail.** Four engines (`360 search`, `reloado`, `wikimini`,
   `yioop`) burn their full 3 s timeout on every query, which is most of the p95.
   Shorter timeouts, earlier breaker, or a soft deadline that answers with what
   arrived.
4. **Adapter tests for the three biggest engines.** `bing`, `duckduckgo` and
   `wikipedia` have no adapter test yet — only their sub-engines (images, news,
   videos) do. A known gap, not a hidden one.
5. **Native review of the 60 machine-drafted catalogues.** The key set, the fmt
   verbs and the plural tables are tested; the wording is not reviewed by anyone
   who speaks the language.
6. Engine catalogue: 171 adapters → 200+, key-free sources first.
7. Investigate why brave/openverse answer `curl` but not the Go client
   (header-level, not network-level).

---

## Contributing

Engine adapters are one file each, locale keys are one table each, and the
recipe is written down: [CONTRIBUTING.md](CONTRIBUTING.md).

Working with an AI coding agent? Point it at [AGENTS.md](AGENTS.md) — it lists the
commands, the hard rules and the definition of done. Please read
[SECURITY.md](SECURITY.md) before reporting a vulnerability.

```bash
make build test lint        # or: go build ./... && go test ./... && go vet ./...
```

---

## Licence {#licence}

**AGPL-3.0-or-later** — see [LICENSE](LICENSE) and [NOTICE](NOTICE).

**Why not MIT:** the engine adapters are derived from SearXNG's engine modules
(the request shapes and parsers), and SearXNG is AGPL-3.0. A derivative work
cannot be relicensed as MIT. You can run, modify and self-host this freely,
including commercially; if you expose a modified version as a network service,
AGPL requires you to offer its source. If you need a permissively licensed
engine, the honest route is a fork with every adapter rewritten from the
operators' own documentation — that is a different, much larger project.

The name **MetaSearchEngine** is a generic project name; the binary is `metasucherengine`
and the Go module path is `metasucherengine`. This project is not affiliated with
SearXNG or any search engine it queries.

---

## Crafted by

**[Tantra AI Labs](https://github.com/)** — design, architecture and implementation.

<p align="left">
  <img src="docs/assets/logo.svg" alt="" width="40" height="40">
  <sub>Logo: gradient tile with the <a href="https://lucide.dev/icons/radar">Lucide "radar"</a> glyph (ISC).</sub>
</p>

## Credits

- [SearXNG](https://github.com/searxng/searxng) — the architecture this follows
  and the source of the ported engine knowledge (AGPL-3.0-or-later).
- [antchfx/htmlquery](https://github.com/antchfx/htmlquery) — XPath over
  `x/net/html`, which let the engine parsers be ported almost verbatim.
- [refraction-networking/uTLS](https://github.com/refraction-networking/utls) —
  browser TLS fingerprints.
- Every engine operator whose public endpoints make this possible — and who can
  change them at any time.
