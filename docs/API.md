# metasucherengine HTTP API

One binary serves the HTML UI and four machine formats from the same routes.
There is no authentication, no API key and no separate API version to pin.

```
http://127.0.0.1:8888
```

The bind address and port come from `settings.yml` (`server.bind_address`,
`server.port`) and can be overridden with `-b ADDR`, `-p PORT`,
`METASUCHERENGINE_BIND_ADDRESS` or `METASUCHERENGINE_PORT`:

```sh
./metasucherengine -c settings.yml                      # 127.0.0.1:8888 (settings default)
./metasucherengine -c settings.yml -b 0.0.0.0 -p 9000   # all interfaces, port 9000
```

In the container image the entry point already passes
`-c /etc/metasucherengine/settings.yml`; append flags to override:

```sh
docker run --rm -p 8888:8888 metasucherengine:latest -b 0.0.0.0
```

## Routes

| Method | Route | Purpose |
|---|---|---|
| `GET` | `/` | home page with the category cards |
| `GET`, `POST` | `/search` | search; `format=html\|json\|csv\|rss` |
| `GET` | `/config` | instance and engine metadata (JSON) |
| `GET` | `/stats` | runtime counters (JSON) |
| `GET`, `POST` | `/preferences` | UI/search preferences (signed cookie) |
| `GET` | `/clear_cookies` | expire the preferences cookie, redirect to `/preferences` |
| `GET` | `/about` | instance description, engine coverage, licence |
| `GET` | `/autocompleter` | query completions, bare JSON array |
| `GET` | `/metrics` | Prometheus exposition |
| `GET` | `/stats/errors` | engine failures, HTML or `?format=json` |
| `GET` | `/engine_descriptions.json` | engine metadata |
| `GET` | `/bangs` | external `!!` bang table |
| `GET` | `/image?url=…` | image proxy (404 unless enabled) |
| `GET` | `/healthz` | liveness; `{"status":"ok"}` |
| `GET` | `/opensearch.xml` | OpenSearch description |
| `GET` | `/robots.txt` | `/search` disallowed |
| `GET` | `/static/*` | embedded CSS |
| `GET` | `/favicon.ico` | embedded SVG icon |

Paths are matched exactly: `/search/` (trailing slash) is a **404**. Unknown
paths render the error page with status 404.

## `/search` parameters

All parameters are read from the query string (`GET`) or the form body (`POST`,
`application/x-www-form-urlencoded`). `POST` is the default the HTML form uses
(`server.method: POST`); both methods accept both.

| Parameter | Type | Default | Meaning |
|---|---|---|---|
| `q` | string | — | The query, including bang/language/time-range tokens (see below). Required; empty means "render the home page" (status 200, HTML). |
| `category` | string | `general` | One category, or several separated by commas: `category=it,news`. Unknown category → 400. |
| `categories` | string | — | Comma-separated category list for a multi-category search, e.g. `categories=general,science`. Takes precedence over `category`; results are interleaved across the requested categories. Unknown category → 400. |
| `engines` | string | — | Comma-separated engine **display names** as written in `settings.yml` (`name:`), e.g. `engines=wikipedia,bing`. Case-sensitive, and only engines compiled into this build are accepted. Empty means "every engine serving the requested categories". Unknown name → 400. |
| `language` | string | `search.default_lang` (`auto`) | `en`, `en-US`, `de`, `auto`, …. `auto` keeps the instance default and derives a locale from `Accept-Language` for engines that want one. |
| `pageno` | integer ≥ 1 | `1` | Results page. Only used by engines whose `Info.Paging` is true. Must not exceed `search.max_page` (10 in the shipped `settings.yml`), otherwise 400. |
| `time_range` | enum | *(none)* | `day`, `week`, `month`, `year`. Anything else → 400. Forwarded only to engines with time-range support. |
| `safesearch` | `0`/`1`/`2` | `search.safe_search` (0) | 0 off, 1 moderate, 2 strict. An out-of-range value is **silently ignored** (the instance default is used), not an error. |
| `format` | enum | negotiated | `html`, `json`, `csv`, `rss` (case-insensitive). Omitted → content negotiation on `Accept`: `application/json` → json, `text/csv` → csv, `application/rss+xml` or `application/atom+xml` → rss, anything else → html. A format that is not listed in `search.formats` → 403. |
| `include_domains` | list | — | Keep only results whose host is one of these domains, or a subdomain of one. Comma- or space-separated; a bare domain, `www.example.com` and `https://example.com/page` are all accepted. A list that matches nothing returns an empty `results` array, not an error. |
| `exclude_domains` | list | — | Drop results on these hosts and their subdomains. Wins over `include_domains` when a host appears in both. Same syntax. |
| `explain` | bool | off | `1`/`true` attaches `score_breakdown` to every result and a `query_understanding` block to the response; `0`/`false`/absent keeps the payload clean. |
| `strict_engines` | bool | on | `1` (default) makes an unknown name in `engines` a 400. `strict_engines=0` ignores unknown names instead, which is SearXNG's lenient behaviour and keeps a shared client working against a smaller instance. |

### Query language

Tokens are stripped from `q` before the query is sent to the engines; the
remaining words are the search text.

| Token | Meaning |
|---|---|
| `!general`, `!images`, `!it`, `!social_media` | category |
| `!brave`, `!ddg`, `!go` | engine shortcut, or engine display name |
| `:de`, `:en-US`, `:zh-CN` | language |
| `!day`, `!week`, `!month`, `!year` | time range |
| `!!wikipedia` | external bang — reported as unsupported, not silently dropped |
| anything else | search text |

A token is only consumed when the running instance knows it: a category needs at
least one compiled engine serving it, an engine token needs a shortcut or name
of a loaded engine. Unresolvable tokens stay in the search text (so nothing is
lost), which also means `?q=!images` on a build without an images engine is a
normal search for the literal string `!images` rather than an error. If the
tokens consume the whole query the request fails with 400
`the query has no search terms`.

## Observability

`GET /metrics` — Prometheus text exposition: `metasucherengine_build_info`,
`metasucherengine_uptime_seconds`, `metasucherengine_queries_total`, `metasucherengine_engine_*`,
`metasucherengine_limiter_*`, `metasucherengine_suggest_*`. Deterministic order, escaped labels;
404 when `general.enable_metrics` is false.

`GET /stats/errors` — per-engine failures, most first, with reason counts and
the circuit-breaker state (`?format=json` for machines).

`GET /engine_descriptions.json` — every compiled engine: key, shortcut,
categories, paging, flags, weight, timeout.

`GET /bangs` — external bang table, `name → URL template with {query}`.

## Answers

Some queries are answered locally before the engines run. They appear in the
`answers` array of the JSON response and above the results in HTML:

```bash
curl -s 'http://127.0.0.1:8888/search?q=15%25+of+240&format=json' | jq '.answers'
# [{"answer": "36", "engine": "calculator"}]

curl -s 'http://127.0.0.1:8888/search?q=10+km+to+miles&format=json' | jq '.answers'
# [{"answer": "10 km = 6.213711922 mi", "engine": "units"}]

curl -s 'http://127.0.0.1:8888/search?q=sha256+of+hello&format=json' | jq -r '.answers[0].answer'
# SHA256("hello") = 2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824
```

Enabled plugins are listed by `/config`, and `/stats` reports the pipeline
state. A plugin that does not apply returns nothing rather than an error.

## JSON response

`GET /search?q=golang+scheduler&format=json` — real capture from a live
instance, trimmed to two results (the run returned ten; `number_of_results`
edited to match the trim):

```json
{
  "query": "golang scheduler",
  "number_of_results": 2,
  "results_returned": 2,
  "results": [
    {
      "url": "https://en.wikipedia.org/wiki/Go_(programming_language)",
      "title": "Go (programming language)",
      "content": "Go (often referred to as Golang) is a high-level, general-purpose programming language that is statically typed and compiled. Originally designed in 2007 by Robert Griesemer, Rob Pike, and Ken Thompson, Go was publicly announced in November 2009, and is developed by Google and community contributors. Go has a simple syntax similar to C++, as well as garbage collection, structural typing, CSP-style…",
      "engine": "wikipedia",
      "engines": [
        "wikipedia"
      ],
      "positions": [
        1
      ],
      "score": 1,
      "category": "general",
      "pretty_url": "en.wikipedia.org/wiki/Go_(programming_language)",
      "parsed_url": [
        "https",
        "en.wikipedia.org",
        "/wiki/Go_(programming_language)",
        "",
        ""
      ],
      "thumbnail_src": "https://thumb.wikimedia.org/wikipedia/commons/thumb/0/05/Go_Logo_Blue.svg/330px-Go_Logo_Blue.svg.png?utm_source=en.wikipedia.org&utm_campaign=api&utm_content=thumbnail",
      "img_src": "https://thumb.wikimedia.org/wikipedia/commons/thumb/0/05/Go_Logo_Blue.svg/330px-Go_Logo_Blue.svg.png?utm_source=en.wikipedia.org&utm_campaign=api&utm_content=thumbnail"
    },
    {
      "url": "https://en.wikipedia.org/wiki/List_of_application_servers",
      "title": "List of application servers",
      "content": "This list compares the features and functionality of application servers, grouped by the hosting environment that is offered by that particular application server.",
      "engine": "wikipedia",
      "engines": [
        "wikipedia"
      ],
      "positions": [
        2
      ],
      "score": 0.5,
      "category": "general",
      "pretty_url": "en.wikipedia.org/wiki/List_of_application_servers",
      "parsed_url": [
        "https",
        "en.wikipedia.org",
        "/wiki/List_of_application_servers",
        "",
        ""
      ]
    }
  ],
  "answers": [],
  "corrections": [],
  "infoboxes": [],
  "suggestions": [],
  "timings": [
    {
      "engine": "wikipedia",
      "total": 0.8032,
      "load": 0.8013
    }
  ],
  "unresponsive_engines": []
}
```

Top level:

| Key | Type | Notes |
|---|---|---|
| `query` | string | The search text after the tokens were stripped. |
| `number_of_results` | int | How many results the engines produced for this page **before** the per-page cap. |
| `results_returned` | int | Number of entries actually in `results` (`= len(results)`). Lower than `number_of_results` when `search.results_per_page` trimmed the tail. |
| `results` | array | See below. |
| `answers` | array | `{answer, url?, engine?}` — direct answers. |
| `corrections` | array | Strings; spelling corrections. |
| `infoboxes` | array | `{infobox, id?, content?, engine?, attributes?:[{label,value}], urls?:[{title,url}]}`. |
| `suggestions` | array | Strings; related queries. |
| `timings` | array | `{engine, total, load}` in **seconds**. |
| `unresponsive_engines` | array of pairs | `[["stackoverflow","timeout"], …]`. A failing engine never fails the query. |
| `query_understanding` | object | Only with `explain=1`: `{query, terms, language, categories, engines, time_range, years, include_domains, exclude_domains, pageno, safesearch}` — exactly what the ranking was given. |
| `score_breakdown` | object (per result) | Only with `explain=1`: `{weight_product, authority, agreement, merge_score, relevance, host_intent, freshness, final}`. `final` is the published `score`; the rest multiply up to it. |

Per result:

| Key | Type | Notes |
|---|---|---|
| `url` | string | Always absolute, redirect wrappers unwrapped, tracking parameters removed. |
| `title` | string | |
| `content` | string | Snippet; omitted when empty. |
| `engine` | string | Engine that produced (or the first one that produced) the hit. |
| `engines` | array | Every engine that returned the same page; omitted when empty. |
| `positions` | array of int | 1-based rank per engine contribution. |
| `score` | number | Ranking score: the merge term `Σ engine.weight × authority × (1 + log2(len(positions))) / position`, multiplied by the relevance pass (query coverage, host intent, freshness). See [RANKING.md](RANKING.md). Comparable within one response, not across queries. |
| `category` | string | |
| `pretty_url`, `parsed_url` | string, `[scheme, host, path, query, fragment]` | Presentation helpers; omitted when the URL has no host. |
| `thumbnail_src`, `img_src`, `iframe_src`, `audio_src` | string | Present for image, video and audio engines; omitted otherwise. |
| `publishedDate` | RFC 3339 string | Omitted when unknown. |
| `metadata` | object | Engine specific extras (`author`, `length`, …); omitted when empty. |

An `infoboxes` entry and a merged multi-engine result, as produced by a real
multi-engine query (`q=golang goroutine scheduler`) — note `engines`,
`positions` and the higher `score` when three engines agree:

```json
{
  "infoboxes": [
    {
      "infobox": "wikipedia",
      "id": "Go (programming language)",
      "content": "Go (often referred to as Golang) is a high-level, general-purpose programming language …",
      "engine": "wikipedia",
      "urls": [
        {
          "title": "Go (programming language)",
          "url": "https://en.wikipedia.org/wiki/Go_(programming_language)"
        }
      ]
    }
  ]
}
```

```json
{
  "url": "https://www.ardanlabs.com/blog/2018/08/scheduling-in-go-part2.html",
  "title": "Scheduling In Go : Part II - Go Scheduler | Ardan Labs",
  "content": "…",
  "engine": "duckduckgo",
  "engines": ["duckduckgo"],
  "positions": [2],
  "score": 8.333333333333334,
  "category": "general"
}
```

### Why is this result first? (`explain=1`)

```bash
curl -s 'http://127.0.0.1:8888/search?q=best+laptop+2025&format=json&explain=1' | jq '.results[0] | {url, score, score_breakdown}'
```

```json
{
  "url": "https://www.laptopmag.com/reviews/best-laptop",
  "score": 8.959,
  "score_breakdown": {
    "weight_product": 1.15,
    "authority": 0.715,
    "agreement": 3.322,
    "merge_score": 7.056,
    "relevance": 1.38,
    "host_intent": 1,
    "freshness": 0.92,
    "final": 8.959
  }
}
```

Read it as: three engines returned this page (`agreement: 3.322`), two of them are
in the trusted tier and one is a long-tail index (`authority: 0.715`), the page
carries both ranking terms with 2025 in the title (`relevance: 1.38`), and it has
no publication date, so freshness can neither help nor hurt much (`0.92`). A
result that is only first because one large engine said so shows `agreement: 1`
and a high `authority` instead.

The arithmetic is the ranking's own: `final = merge_score × relevance ×
host_intent × freshness`, and `merge_score = weight_product × authority ×
agreement ÷ position`. A result that wins on three engines agreeing shows
`agreement: 2.58` and says so. Section [RANKING.md](RANKING.md) explains what each
number is for.

## CSV

`?format=csv` returns `text/csv` with a `Content-Disposition: attachment;
filename="results.csv"` header and one row per result:

```csv
title,url,content,engines
Go (programming language),https://en.wikipedia.org/wiki/Go_(programming_language),"Go (often referred to as Golang) is a high-level, general-purpose programming language that is statically typed and compiled. …",wikipedia
List of application servers,https://en.wikipedia.org/wiki/List_of_application_servers,"This list compares the features and functionality of application servers, grouped by the hosting environment that is offered by that particular application server.",wikipedia
```

Columns are always exactly `title,url,content,engines`; `engines` is a
comma-joined list, quoted by the CSV writer whenever the field contains a comma.
`answers`, `infoboxes` and timings are not part of the CSV output.

## RSS

`?format=rss` returns `application/rss+xml` with an RSS 2.0 document:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0">
  <channel>
    <title>metasucherengine — golang scheduler</title>
    <link>http://127.0.0.1:8888/search?q=golang+scheduler</link>
    <description>Metasearch results for golang scheduler</description>
    <item>
      <title>Go (programming language)</title>
      <link>https://en.wikipedia.org/wiki/Go_(programming_language)</link>
      <description>Go (often referred to as Golang) is a high-level, general-purpose programming language …</description>
      <guid>https://en.wikipedia.org/wiki/Go_(programming_language)</guid>
    </item>
  </channel>
</rss>
```

## HTML

`?format=html` (or no `format` and a browser `Accept` header) renders the UI.
The page is `text/html; charset=utf-8` and needs no JavaScript.

## Image proxy

`GET /image?url=<encoded>` proxies an image when `server.image_proxy: true`
(404 otherwise), so the visitor's browser never talks to the image host.
Rejects non-http(s) schemes, credentials in the URL, ports other than 80/443,
and any address in a private/loopback/link-local range — re-checked at dial
time, so a rebinding DNS answer does not help. Redirects are re-validated per
hop, only `image/*` is returned, caps are 5 MB and 5 s, and no Referer or cookie
is forwarded. Errors: 400, 403, 413, 415, 502 (JSON when `Accept:
application/json`).

## Rate limiting

With `server.limiter` enabled, a client that exceeds `limiter_burst` requests
(or the per-window cap) receives:

```http
HTTP/1.1 429 Too Many Requests
Retry-After: 2
X-RateLimit-Limit: 30
X-RateLimit-Remaining: 0
X-RateLimit-Reset: 1798309272
X-RateLimit-Reason: rate
```

The body follows the requested format: JSON
(`{"error":"too many requests","reason":"rate","retry_after":2}`) for API
clients, an HTML page for browsers.

Clients are identified by socket address. `X-Forwarded-For` is honoured only
when the peer is inside `server.trusted_proxies`. Exempt paths:
`/healthz`, `/robots.txt`, `/opensearch.xml`, `/favicon.ico`, `/about`,
`/preferences`, `/clear_cookies`, `/static/*`.

Automation that holds `server.api_key` bypasses the limiter entirely:

```bash
curl -H "X-API-Key: $METASUCHERENGINE_API_KEY" 'http://127.0.0.1:8888/search?q=golang&format=json'
```

## Status codes

| Status | When |
|---|---|
| `200` | Search succeeded, possibly with `unresponsive_engines` entries. Also: empty `q` (home page), and any `/`, `/config`, `/stats`, `/healthz`, `/opensearch.xml`, `/robots.txt`, `/static/*`, `/favicon.ico` success. |
| `400` | Bad parameter: unknown category (`unknown category "x"`), unknown engine (`unknown engine "x"`), invalid `time_range` (`invalid time range "decade"`), `pageno` not a positive integer, `pageno` above `search.max_page` (`pageno is limited to 10 on this instance`), or no search terms left after token stripping (`the query has no search terms`). |
| `403` | Requested format is not enabled on the instance: `Format "xml" is not enabled on this instance`. Controlled by `search.formats` in `settings.yml`. |
| `404` | Unknown path, and `/search/` with a trailing slash. |

Two behaviours worth coding against:

* **Error bodies are HTML, whatever `format` says.** `?format=json&pageno=99`
  answers `400` with `Content-Type: text/html; charset=utf-8` and the error
  page. Check the status code first and only then parse JSON.
* Every response carries `X-Content-Type-Options: nosniff`,
  `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: no-referrer` and a
  `Content-Security-Policy` that forbids inline styles and remote scripts.
  `Access-Control-Allow-Origin: *` only when `server.cors: true`.

## `/autocompleter`

```bash
curl 'http://127.0.0.1:8888/autocompleter?q=golang+gen&language=en'
```

```json
["golang generics", "golang generic struct", "golang generic interface"]
```

| Parameter | Default | Meaning |
|---|---|---|
| `q` | — | partial query; shorter than `search.autocomplete_min` returns `[]` |
| `language` | stored preference | language code passed to the backend; empty lets the backend decide |

Behaviour:

- `200` with a JSON array, including `[]` when nothing is available — a failed
  backend never breaks the search box.
- `404` when no backend is configured (`search.autocomplete` empty, or none of
  the configured engines has a suggestion endpoint).
- Responses carry `Cache-Control: private, max-age=10`; the server keeps its own
  30-second cache and collapses identical concurrent requests into one upstream
  round trip.
- Backends: `duckduckgo`, `google`, `brave`, `bing`, `wikipedia`. Configure one
  or several: `autocomplete: "duckduckgo google"`.

## Preferences

`GET /preferences` renders the form, `POST /preferences` stores it. Nothing is
kept server-side: the choices live in one cookie, `metasucherengine_prefs`, which is
`HttpOnly`, `SameSite=Lax`, `Secure` when the request is https, valid for one
year, and signed with HMAC-SHA256 (16-byte tag) using `server.secret_key`.
Editing the cookie invalidates it, and an invalid cookie is ignored rather than
trusted.

| Form field | Values | Effect |
|---|---|---|
| `theme` | `auto`, `light`, `dark` | rendered as `<html data-theme="…">` |
| `safesearch` | `0`, `1`, `2` | default level when the URL does not say otherwise |
| `language` | `en`, `de-DE`, … or empty | default language, below a `:lang` bang but above `search.default_lang` |
| `category` | a category slug | tab a bare `/` lands on |
| `method` | `GET`, `POST` | search form method |
| `next` | a local path | where to redirect after saving; non-local values fall back to `/` |

Precedence everywhere: explicit URL parameter → bang in the query → stored
preference → `settings.yml` default.

```bash
# store "dark + strict + German", then use it
curl -i -c jar.txt -X POST http://127.0.0.1:8888/preferences   -d theme=dark -d safesearch=2 -d language=de -d category=general -d method=GET
curl -b jar.txt 'http://127.0.0.1:8888/search?q=golang' | grep -o 'data-theme="[a-z]*"'

# forget everything
curl -i -b jar.txt -c jar.txt http://127.0.0.1:8888/clear_cookies
```

Invalid values are rejected with `400` and an explanation instead of being
silently dropped. A missing or forged cookie is not an error: the request is
served with the instance defaults.

## Other endpoints

`GET /config` — metadata for clients and dashboards:

```json
{
  "categories": [
    "general",
    "images",
    "news",
    "map",
    "music",
    "it",
    "science",
    "social media"
  ],
  "default_lang": "auto",
  "engines": [
    {
      "name": "wikipedia",
      "shortcut": "wp",
      "categories": [
        "general",
        "science"
      ],
      "paging": true,
      "time_range_support": false,
      "weight": 1
    }
  ],
  "formats": [
    "html",
    "json",
    "csv",
    "rss"
  ],
  "instance_name": "metasucherengine",
  "max_page": 10,
  "results_per_page": 100,
  "safe_search": 0,
  "version": "0.1.0"
}
```

(The run had more engines and a shorter category list; `engines` is trimmed to
one entry here. Keys are serialised alphabetically because the payload is a map.)

`categories` and `engines` list only what **this build** loaded, which is why it
is the authoritative source for the values `engines=` and `category=` accept.

`GET /stats` — per-engine counters since start-up:

```json
{
  "engines": {
    "wikipedia": {
      "requests": 2,
      "results": 20,
      "errors": 0,
      "avg_load_ms": 669.2833
    }
  },
  "queries": 2,
  "uptime_seconds": 14,
  "version": "0.1.0"
}
```

`GET /healthz` — `{"status":"ok"}`, always 200 while the process is up; this is
what the image healthcheck polls.

`GET /opensearch.xml` — OpenSearch description pointing at `/search?q=…` and
`/search?q=…&format=json`, so the instance can be added to a browser's search
bar.

## curl cookbook

```sh
# JSON, default engines for the general category
curl -s 'http://127.0.0.1:8888/search?q=golang&format=json'

# one engine, second page
curl -s 'http://127.0.0.1:8888/search?q=golang&format=json&engines=wikipedia&pageno=2'

# category + language + recency
curl -s 'http://127.0.0.1:8888/search?q=scheduler&format=json&category=it&language=en&time_range=month'

# POST, the way the HTML form submits
curl -s -X POST 'http://127.0.0.1:8888/search' \
     -d 'q=golang scheduler' -d 'format=json' -d 'safesearch=1'

# content negotiation instead of ?format=
curl -s -H 'Accept: application/json' 'http://127.0.0.1:8888/search?q=golang'

# CSV download and an RSS feed
curl -s -OJ 'http://127.0.0.1:8888/search?q=golang&format=csv'
curl -s 'http://127.0.0.1:8888/search?q=golang&format=rss'

# bang syntax: images category, English, past week
curl -s 'http://127.0.0.1:8888/search?q=golang+!images+:en+!week&format=json'

# metadata and counters
curl -s 'http://127.0.0.1:8888/config'
curl -s 'http://127.0.0.1:8888/stats'
curl -s 'http://127.0.0.1:8888/healthz'
```

## Limits

* One response carries at most `search.results_per_page` results (100 by
  default). `number_of_results` still reports the full merged count, so a client
  can render "showing 100 of 334" instead of silently losing the rest.
* Result pages stop at `search.max_page`; deeper pages are rejected with 400, not
  clamped silently.
* Per-engine timeouts (`outgoing.request_timeout`) and a whole-query budget
  (`outgoing.max_request_timeout`) apply; slow engines simply land in
  `unresponsive_engines`.
* The per-client limiter is **off by default** (`server.limiter: false`). When it
  is enabled, a client over its budget gets 429 and `/limiter_token` starts
  issuing address-bound tokens; `/preferences` and `/autocompleter` exist either
  way. See `ARCHITECTURE.md` section 12 for what is deliberately missing.
