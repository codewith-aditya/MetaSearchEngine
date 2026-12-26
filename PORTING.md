# SearXNG → metasucherengine porting map

The goal is architectural parity with
[SearXNG](https://github.com/searxng/searxng) (AGPL-3.0-or-later, same licence as
this repository): every module has a home here, every gap is written down, and
nothing is claimed as done that is not tested.

Status legend: **ported** (behaviour + tests), **partial** (works, narrower than
upstream), **missing** (not implemented).

## Modules

| SearXNG module | What it does | metasucherengine path | Status | Gap |
|---|---|---|---|---|
| `searx/engines/*.py` | 361 engine adapters | `internal/engine/impl` | partial | 83 engines; 70 enabled (see docs/ENGINES_QUALITY.md for measured quality) |
| `searx/enginelib/traits.py`, `searx/data/engine_traits.json` | per-engine language/region tables | `internal/engine/traits` | **ported** | 8 engines, 41 locales, 1036 of 1424 upstream rows; google/bing/ddg/brave/wikipedia wired |
| `searx/network/*` (curl_cffi) | browser TLS/HTTP impersonation + per-engine proxies | `internal/netx` | **ported** | uTLS presets with matching UA; proxy pool (round_robin/random/least_used, health, budget, `env:` credentials, socks5h) with per-engine overrides; HTTP/2 layer is still Go's |
| `searx/search/processors/*` | online/offline processors | `internal/search` | partial | online only; no offline/answerer processors |
| `searx/results.py` | merge, scoring, infobox merge, category order | `internal/search/merge.go`, `infobox.go` | **ported** | ID/name merge, attribute union, deterministic order, display types; weight tie-break and image-first ordering not ported |
| `searx/plugins/*` (12) | answer + query plugins | `internal/plugin`, `internal/plugins` | partial | 10 of 12: `ahmia_filter`, `hostnames`, `oa_doi_rewrite`, `time_zone`, `unit_converter` parity added; `infinite_scroll` (needs JS) and `self_info` counters remain |
| `searx/limiter.py` + Redis | bot detection, link tokens, per-IP buckets | `internal/limiter` | **ported** | address-bound HMAC link tokens + bucket + bot gate + API key; state is in-process, not Redis |
| `searx/preferences.py` | cookie preferences | `internal/prefs` | ported | smaller surface (no per-engine toggles) |
| `searx/locales.py` + babel | 90+ UI translations | `internal/i18n` | partial | 20 locales, 78 keys, plural rules (incl. Slavic) and locale number/date formatting; far short of 90 locales |
| `searx/autocomplete.py` | 10+ suggestion backends | `internal/suggest` | partial | 5 backends |
| `searx/bang.py`, `external_bang.py` | `!cat`, `!engine`, `!!external` | `internal/query`, `internal/bangs` | ported | — |
| `searx/metrics.py` | per-engine counters | `internal/search/stats.go` + `/metrics` | ported | — |
| `searx/webutils.py` (image proxy) | privacy image proxy | `internal/imgproxy` | ported | — |
| `searx/webapp.py` routes | 21 routes | `internal/web` | **ported** | `/manifest.json`, `/logo/{size}`, `/rss.xsl`, `/client.css`, `/info/{page}`, `/limiter_token` added; `/client<token>.css` is `/client.css` (no per-client token in the path) |
| `searx/templates/*` (Jinja) | UI | `internal/web/templates` | partial | i18n + media grid (image/video cards) + responsive stats table; single theme, no infinite scroll |
| `searx/static/themes/*` | themes | `internal/web/static/style.css` | partial | single responsive theme |
| `searx/answerers/*` (legacy) | instant answers | `internal/plugin` | ported | calculator/units/hash/self_info/tor |
| `searx/version.py` | version string | `internal/version` | ported | — |
| `searx/settings.yml` | configuration | `settings.yml` + `internal/config` | partial | subset of keys; engine-specific options pass through |
| `searx/scheduler.py` | periodic trait refresh | `internal/scheduler` + traits overlay | **ported** | consumes upstream engine_traits.json; overlay wins per lookup; does not probe engines itself |

## What upstream does that this codebase deliberately does differently

- **State**: upstream needs Redis/Valkey for the limiter and metrics; here every
  counter is in-process (bounded, LRU where growth is possible).
- **Suspension**: upstream counts failures per engine with ban windows; here a
  circuit breaker with exponential backoff and half-open retry.
- **CSS/theming**: upstream ships SCSS themes and a generated per-client
  stylesheet; here one embedded stylesheet plus `data-theme` from the
  preferences cookie.
- **Compression/caching**: upstream relies on the reverse proxy; here gzip and
  weak ETags are in-process.

## Order of work

1. **Impersonation** (biggest quality jump: real result links, fewer bot walls).
2. **Engine traits** (correct locales, no wrong-host requests).
3. **Missing routes + i18n** (UI completeness).
4. **Link tokens**, remaining plugins, infobox merge.
5. **Engine catalogue**: 50 → 80+ (API-key-free engines first).

Each item lands with tests, docs (`ARCHITECTURE.md`, `docs/API.md`) and a green
`go test ./...`; anything unverified is written down as unverified.
