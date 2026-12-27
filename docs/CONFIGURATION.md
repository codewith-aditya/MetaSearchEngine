# Configuration

Everything lives in one YAML file, `settings.yml`. Defaults are applied for keys
you omit, so a minimal file is valid. The binary reads the file given with `-c`
(or `METASUCHERENGINE_SETTINGS_PATH`), relative to the working directory.

```bash
./metasucherengine -c settings.yml          # -p 9000, -b 0.0.0.0, -d, -version also exist
./metasucherengine -c settings.yml -check-engines          # probe every enabled engine once
./metasucherengine -c settings.yml -check-engines -check-engines-json   # same, as JSON
./metasucherengine -c settings.yml -check-engines -query golang -check-timeout 4s
```

`-check-engines` builds the same searcher the server would (engine set, per-engine
timeouts, proxies, impersonation), sends one query to each enabled engine, prints
`ok` / `empty` / `error` with the result count and elapsed time, and exits 1 if any
engine errored. It never opens a listening socket.

A key this binary does not know is ignored; an **engine** entry whose `engine:`
type is not compiled in is skipped with a warning at start-up (never fatal), so a
long SearXNG-style list is safe to keep.

---

## Minimal file

```yaml
server:
  port: 8888
  bind_address: "127.0.0.1"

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

---

## `general`

| Key | Default | Meaning |
|---|---|---|
| `instance_name` | `metasucherengine` | shown in the UI, manifest and RSS |
| `debug` | `false` | debug logs; request lines are logged when `true` or status ≥400 |
| `enable_metrics` | `true` | `/metrics` returns 404 when `false` |
| `public_instance` | `false` | informational flag for operators |

## `brand`

| Key | Default | Meaning |
|---|---|---|
| `new_style` | `true` | page style toggle (front-end only) |

## `search`

| Key | Default | Meaning |
|---|---|---|
| `safe_search` | `0` | 0 off, 1 moderate, 2 strict (engines that support it) |
| `autocomplete` | `""` | backend(s): `duckduckgo`, `google`, `brave`, `bing`, `wikipedia`; space/comma separated. Empty disables `/autocompleter` |
| `autocomplete_min` | `3` | shortest query that triggers suggestions |
| `default_lang` | `"auto"` | fallback language when the request has none |
| `max_page` | `10` | highest accepted `pageno` |
| `results_per_page` | `100` | how many merged results one response carries (HTML and JSON). Engines still fan out fully; the cap only bounds the payload |
| `results_per_domain` | `2` | how often one host may appear inside those first `results_per_page` positions; `0` disables the cap. Ranking is described in [RANKING.md](RANKING.md) |
| `formats` | `html, json, csv, rss` | allowed `format=` values |
| `languages` | — | restrict the language picker |
| `ban_time_on_fail` | `5` | seconds an engine is suspended after repeated failures |
| `max_ban_time_on_fail` | `120` | backoff ceiling for the breaker |

## `mcp`

The Model Context Protocol server. stdio needs no configuration; the HTTP transport
is opt-in because it runs searches and fetches pages on request.

| Key | Default | Meaning |
|---|---|---|
| `http` | `false` | serve `POST /mcp` on the HTTP server |
| `auth_token` | `""` | bearer token `/mcp` requires. Empty means loopback clients only |
| `allowed_hosts` | `[]` | `Host` header allowlist; a leading dot matches subdomains. Empty means any Host (only safe behind a proxy) |
| `max_results` | `10` | cap for the `search` tool (ceiling 50) |
| `read_page_max_chars` | `20000` | cap for `read_page` (ceiling 40000) |

`metasucherengine -mcp` starts the stdio transport and exits when stdin closes. See
[MCP.md](MCP.md) for the tools, the refusals and the safety rules.

## `server`

| Key | Default | Meaning |
|---|---|---|
| `port` | `8888` | listen port (`METASUCHERENGINE_PORT`) |
| `bind_address` | `127.0.0.1` | listen address (`METASUCHERENGINE_BIND_ADDRESS`) |
| `base_url` | `false` | public URL for absolute links/feeds (`METASUCHERENGINE_BASE_URL`) |
| `secret_key` | placeholder | signs the preference cookie **and** link tokens (`METASUCHERENGINE_SECRET_KEY`). Set it in production; a derived key is used otherwise |
| `limiter` | `false` | enable the per-client gate |
| `limiter_burst` | `30` | tokens per client |
| `limiter_rate` | `60` | sustained requests per minute |
| `limiter_bot_check` | `true` | reject non-browser **document** requests |
| `trusted_proxies` | `[]` | CIDRs whose `X-Forwarded-For` is believed |
| `api_key` | `""` | key that bypasses the limiter (`X-API-Key` / Bearer) |
| `method` | `POST` | preferred search form method |
| `cors` | `false` | send `Access-Control-Allow-Origin: *` |
| `image_proxy` | `false` | enable `/image?url=…` |

## `outgoing`

| Key | Default | Meaning |
|---|---|---|
| `request_timeout` | `4.0` | per-engine seconds |
| `max_request_timeout` | `8.0` | ceiling for one query |
| `pool_connections` / `pool_maxsize` | `100` / `20` | connection pool |
| `useragent_suffix` | `""` | appended to the browser identity |
| `verify` | `true` | TLS verification (never disable in production) |
| `enable_http2` | `true` | HTTP/2 towards engines |
| `impersonate` | `chrome` | TLS fingerprint: `chrome`, `firefox`, `safari`, `edge`, `random`, `""` |
| `using_tor_proxy` | `false` | force everything through `socks5h://127.0.0.1:9050` |
| `proxies.all` / `.https` / `.http` | — | proxy URL or `env:NAME` |
| `proxy_file` | — | newline-separated list, `#` comments allowed |
| `proxy_strategy` | `round_robin` | `round_robin`, `random`, `least_used` |
| `proxy_cooldown` | `120` | seconds a failing proxy is parked |
| `proxy_max_failures` | `3` | failures before parking |
| `proxy_budget_gb` | `0` | traffic cap (0 = unlimited); consumed bytes on `/stats` |

**Credentials never belong in this file.** Use `env:NAME`:

```bash
export METASUCHERENGINE_PROXY_URL='http://user:pass@gw.example.com:443'
```

```yaml
outgoing:
  proxies:
    all: "env:METASUCHERENGINE_PROXY_URL"
  proxy_strategy: least_used
  proxy_budget_gb: 5000
```

## `plugins` and `plugin_timeout`

```yaml
plugins:
  calculator: true
  units: true
  hash: true
  self_info: true
  oa_doi_rewrite: true
  hostnames: false
  time_zone: false
  tor_check: false
  ahmia_filter: false
plugin_timeout: 1.5          # seconds for the whole pipeline
```

`ahmia_filter` only does anything together with `outgoing.using_tor_proxy`.

## `traits`

Optional runtime refresh of engine language/region tables (upstream
`engine_traits.json`). Off by default so an offline instance starts
deterministically.

```yaml
traits:
  enabled: false
  url: "https://raw.githubusercontent.com/searxng/searxng/master/searx/data/engine_traits.json"
  interval: 86400            # seconds
```

## `categories_as_tabs`

Order of the tabs. A category with no enabled engine is not rendered.

```yaml
categories_as_tabs: [general, images, videos, news, map, music, it, science, files, social media]
```

## `engines`

Common keys:

| Key | Meaning |
|---|---|
| `name` | display name; also what `?engines=` matches |
| `engine` | implementation key (`google`, `bing`, `arxiv`, …) |
| `shortcut` | bang token (`!go`) |
| `categories` | one or more category slugs |
| `disabled` | `true` hides it from the default fan-out |
| `weight` | score multiplier (default 1.0; measured values in `docs/ENGINES.md`) |
| `timeout` | per-engine seconds, overrides `outgoing.request_timeout` |
| `paging` | enable pages 2..N when the engine supports it |
| `max_page` | page ceiling |
| `language` | pin the language subdomain (wikipedia family) |
| `send_accept_language_header` | `false` stops the search language being sent to this engine as `Accept-Language` (default: send it) |
| `proxies` | per-engine override (`all`/`https`/`http`), `env:` allowed |
| any other key | passed to the adapter untouched (`base_url`, `api_key`, `site`, `jwt`, `vqd`, …) |

Examples:

```yaml
engines:
  - name: google
    engine: google
    shortcut: go
    categories: [general]
    timeout: 6.0

  - name: wikipedia
    engine: wikipedia
    shortcut: wp
    categories: [general, science]
    language: en                 # pin the wiki instead of the query language

  - name: startpage
    engine: startpage
    shortcut: sp
    categories: [general]
    # Needs a residential-looking address: enable together with a proxy.
    proxies:
      https: "env:METASUCHERENGINE_PROXY_URL"

  - name: dblp
    engine: dblp
    shortcut: dblp
    categories: [science]
    disabled: true               # Anubis proof-of-work wall
```

---

## Environment variables

| Variable | Effect |
|---|---|
| `METASUCHERENGINE_SETTINGS_PATH` | default settings path (same as `-c`) |
| `METASUCHERENGINE_PORT` | overrides `server.port` |
| `METASUCHERENGINE_BIND_ADDRESS` | overrides `server.bind_address` |
| `METASUCHERENGINE_BASE_URL` | overrides `server.base_url` |
| `METASUCHERENGINE_SECRET_KEY` | overrides `server.secret_key` |
| `METASUCHERENGINE_DEBUG` | enables debug logging |

Proxy URLs referenced as `env:NAME` are resolved at start-up; a missing variable
expands to empty and that proxy is skipped.

---

## Recipes

### Public instance (behind a reverse proxy)

```yaml
server:
  bind_address: "127.0.0.1"
  base_url: "https://search.example.org"
  secret_key: "long-random-value"
  limiter: true
  limiter_burst: 30
  limiter_rate: 60
  trusted_proxies: ["127.0.0.1/32", "10.0.0.0/8"]
  api_key: "env:METASUCHERENGINE_API_KEY"
```

### Everything through Tor

```yaml
outgoing:
  using_tor_proxy: true
plugins:
  tor_check: true
```

Expect more engines to be blocked: many sites refuse Tor exit nodes. Keep only
the engines that tolerate it.

### Proxy pool with a traffic budget

```yaml
outgoing:
  proxies:
    all: "env:METASUCHERENGINE_PROXY_URL"
  proxy_strategy: random
  proxy_max_failures: 3
  proxy_cooldown: 120
  proxy_budget_gb: 5000
```

### Query a single engine only

No config change needed:

```bash
curl -s 'http://127.0.0.1:8888/search?q=golang&engines=arxiv&format=json'
# or in the UI: !arxiv golang
```

### Turn an engine off after a bad day

Set `disabled: true` on its entry and reload. `/stats/errors` and
`/stats` show which engine is failing and why.
