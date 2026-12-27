# Compatibility with a SearXNG client

What a client written against SearXNG's HTTP API gets when it is pointed at
this instance. "Identical" means the same request has the same semantics; every
other row names the difference. The comparison is against `searxng/searxng`
master, commit `34c1913` (2026-12-26): `searx/` references are upstream, every
other `file:line` reference is to this repository.

## 1. Query parameters

| SearXNG parameter | Supported | Notes |
|---|---|---|
| `q` | yes | Same token syntax. Tokens this instance cannot resolve stay in the search text (`internal/query/query.go:112-114`). If the tokens consume the whole query: 400 `the query has no search terms` (`internal/web/server.go:442-444`). Empty `q` returns the home page with 200 and HTML whatever `format` says (`internal/web/server.go:160-164`); SearXNG answers 400 `No query` for every non-HTML format (`searx/webapp.py:658-666`). |
| `categories` | yes | Comma-separated, same slugs. An unknown slug is a 400 here (`internal/web/server.go:321-324`) and is dropped silently upstream (`searx/webadapter.py:117-121`). A multi-category query is interleaved strict round-robin here (`internal/search/search.go:505-548`); upstream sorts by score and then pulls same-category results together inside a 20-position window (`searx/results.py:203-245`). |
| `category` | yes (extension) | Upstream has no such parameter, so `?category=it` there is ignored and the default category is searched; here it selects the category (`internal/web/server.go:310-313`). |
| `category_<name>` | no | Upstream's category checkboxes (`searx/webadapter.py:121-133`) are not read; only `category` and `categories`. |
| `engines` | yes | Comma-separated engine display names from `/config`, matched exactly and case-sensitively (`internal/search/search.go:173-176`). An unknown or disabled name is a 400 by default; upstream drops it (`searx/webadapter.py:183-188`). `strict_engines=0` restores the lenient behaviour (`internal/web/server.go:338-363`). |
| `language` | yes | `auto`, `all`, `en`, `de-DE`. Not validated: the value is forwarded to the engines as it came (`internal/web/server.go:365-384`), while an invalid code is a 400 upstream (`searx/webadapter.py:68-70`). Precedence is reversed: `language=` beats a `:lang` token here (`internal/web/server.go:367-370`), a `:lang` token beats `language=` there (`searx/webadapter.py:60-63`). |
| `pageno` | yes, capped | Non-numeric or below 1: 400 (`internal/web/server.go:404-411`), same upstream (`searx/webadapter.py:48-52`). Above `search.max_page` (default 10) this instance answers 400 (`internal/web/server.go:412-415`); upstream only skips the engines whose own `max_page` is exceeded and returns 200 with fewer results (`searx/search/processors/abstract.py:263-264`). |
| `time_range` | yes | `day`, `week`, `month`, `year`; anything else 400 (`internal/web/server.go:396-402`), same list upstream (`searx/webadapter.py:95-101`). Forwarded only to engines that declare support. |
| `safesearch` | yes | `0`, `1`, `2`. An out-of-range or non-numeric value is ignored and the instance or cookie default is used (`internal/web/server.go:386-394`); upstream returns 400 (`searx/webadapter.py:75-92`). |
| `format` | yes | `html`, `json`, `csv`, `rss`, case-insensitive. A format missing from `search.formats` is a 403 (`internal/web/server.go:182-186`, `internal/config/config.go:593-600`), as upstream (`searx/webapp.py:653-655`). An unknown format such as `?format=xml` is a 403 here but silently becomes HTML upstream (`searx/webapp.py:649-651`). An omitted `format` is negotiated from `Accept` here (`internal/web/server.go:417-420`, `:493-503`) and is always HTML upstream (`searx/webapp.py:649`). |
| `timeout_limit`, `<!N>` | no | Not read. The per-engine timeout, then `outgoing.request_timeout`, then `outgoing.max_request_timeout` decide (`internal/search/search.go:405-416`); upstream honours both the parameter and the `<!N>` token (`searx/webadapter.py:105-114`, `searx/query.py:43-70`). |
| `engine_data[...]` | no | Upstream passes per-engine overrides through the form (`searx/webadapter.py:212-218`). |
| `theme`, `locale`, `image_proxy`, `autocomplete`, ... | no | Upstream accepts its preferences as URL parameters (`searx/preferences.py:509-528`); here preferences come from `POST /preferences` only. |

Parameters without a SearXNG equivalent: `strict_engines` (default on,
`internal/web/server.go:338-345`), `explain` (adds `score_breakdown` and
`query_understanding`, `:422`), `include_domains` and `exclude_domains` (hard
filter before the cap, `:423-424`, `internal/search/relevance.go:460`).

## 2. Bangs and tokens in `q`

| SearXNG token | Supported | Notes |
|---|---|---|
| `!shortcut`, `!engine name` | yes | Shortcut first, then display name (`internal/query/query.go:95-102`). |
| `!category` | yes | `_` and space forms resolve (`internal/models/models.go:64-68`). A hyphen is not folded, so upstream's `!social-media` (`searx/query.py:185`) stays literal text here. |
| `!unique-prefix` | yes (extension) | An unambiguous category prefix resolves (`internal/query/query.go:107-110`), so `!img` works; upstream has no prefix matching (`searx/query.py:193-215`). |
| `:lang` | yes, codes only | `^[a-z]{2,3}(-[A-Za-z]{2,4})?$` (`internal/query/query.go:47`). Language and country names that upstream resolves (`searx/query.py:88-104`) stay literal text here. Only the last `:lang` wins (`internal/query/query.go:116-125`). |
| `!day`, `!week`, `!month`, `!year` | yes (extension) | `internal/query/query.go:49-55`, `:90-93`. Current SearXNG has no time-range bang (`searx/query.py:254-260`). |
| `!!bang` | yes | 302 to the external target before parsing (`internal/web/server.go:166-174`); the table is browsable at `/bangs`. An unknown `!!name` is collected in `Parsed.Unsupported` (`internal/query/query.go:81-84`) but no route serialises it, so it leaves the search text; upstream keeps it as literal text (`searx/query.py:151-169`). |
| `!!` alone (feeling lucky) | no | Upstream redirects to the first result (`searx/query.py:240-247`); here the token is stripped and the search runs. |

## 3. JSON response fields

Top level:

| Field | Here | SearXNG | Notes |
|---|---|---|---|
| `query` | yes | yes | The text after the tokens were stripped, on both sides. |
| `number_of_results` | yes | no | Merged total **before** the per-page cap (`internal/search/search.go:380`). SearXNG's JSON has no such key (`searx/webutils.py:161-173`); it comes from the original searx, where it was the engine-reported count and was zeroed whenever that was unreliable. A client that reads 0 as "unknown" never sees that here. |
| `results_returned` | yes | no | `len(results)` after the cap (`internal/search/search.go:382`). `omitempty`, so it is absent when the response has no results. |
| `results`, `answers`, `corrections`, `infoboxes`, `suggestions` | yes | yes | Always arrays, never `null` (`internal/search/search.go:247-257`). |
| `timings` | yes | no | `{engine, total, load}` in seconds, sorted by engine name (`internal/search/search.go:322-325`, `:394-396`). Upstream reports timings in a `Server-Timing` header instead (`searx/webapp.py:553-571`). |
| `unresponsive_engines` | yes | yes | `[[engine, reason], ...]`. Reasons are slugs here (`timeout`, `suspended`, `CAPTCHA`, `engine error`, ...; `internal/search/search.go:689`), translated sentences there (`searx/webutils.py:69-81`), and the list is in completion order rather than sorted. |
| `query_understanding` | only with `explain=1` | no | What was stripped and which filters were applied (`internal/models/models.go:237-249`). |

Per result:

| Field | Here | SearXNG | Notes |
|---|---|---|---|
| `url`, `title`, `engine` | yes | yes | |
| `content`, `engines`, `positions`, `category`, `template` | yes | yes | `omitempty` here, always present upstream: `content` disappears when empty, and `template` is only set for engines that ask for a special card. |
| `score` | yes | yes | Same field, different arithmetic - see section 4. |
| `pretty_url` | yes | no | Upstream builds the pretty form in the template (`searx/webapp.py:369`); here it is part of the payload (`internal/models/models.go:154-165`). |
| `parsed_url` | yes | yes | `[scheme, host, path, query, fragment]` on both sides; omitted here when the URL has no host. |
| `thumbnail_src`, `img_src`, `iframe_src`, `audio_src`, `publishedDate` | yes | yes | `omitempty` here, typed fields upstream. |
| `metadata` | yes | yes | An object of string values here (`internal/models/models.go:150`); a single string field upstream. Upstream's `author`, `length`, `views`, `priority`, `pubdate` have no counterpart and otherwise travel inside `metadata`. |
| `score_breakdown` | only with `explain=1` | no | The components of `score` (`internal/models/models.go:223-232`). |

CSV and RSS keep the route and parameters but not the columns: `format=csv`
writes `title,url,content,engines` (`internal/web/server.go:534-543`) against
upstream's `title,url,content,host,engine,score,type` plus answer, suggestion and
correction rows (`searx/webutils.py:112-132`); `format=rss` is a plain RSS 2.0
feed (`internal/web/server.go:566-587`) without `pubDate`, `atom:link` and
`opensearch:Query` (`searx/templates/simple/opensearch_response_rss.xml`).

## 4. Differences that will surprise you

- **`number_of_results` is a real count, and it can exceed `len(results)`.**
  It is the merged total before `search.results_per_page` trimmed the payload
  (`internal/search/search.go:380-382`). Clients that treat it as
  `len(results)` will render the wrong "showing N of M"; use
  `results_returned` for the array length.
- **`score` is a relevance-adjusted ranking score, not `calculate_score`.**
  The merge score (`internal/search/merge.go:133-152`) is multiplied by query
  coverage, host intent and freshness (`internal/search/relevance.go:373-381`),
  and each engine carries an authority tier. The number is comparable inside
  one response, not across queries and not with SearXNG.
- **A disabled or unknown engine name is a 400, not a silent skip.** Upstream
  filters the list against the loaded engines and carries on
  (`searx/webadapter.py:183-188`); here the request fails
  (`internal/web/server.go:347-363`), and `strict_engines=0` is the escape hatch.
- **`pageno` above `search.max_page` is a 400.** Upstream returns 200 with an
  empty page because only the engines are skipped.
- **Error bodies are HTML pages, whatever `format` says.** A 400 or 403 comes
  back as `text/html` (`internal/web/server.go:177-186`, `:625-628`), while
  upstream answers `{"error": ...}` for `format=json`
  (`searx/webapp.py:575-577`). Check the status code before parsing the body.
- **`Accept` picks the format.** A client that sends `Accept: application/json`
  and no `format` gets JSON here and HTML from SearXNG.
- **The HTML UI is zero JavaScript.** No template emits a `<script>` element,
  `static/` holds only `style.css` and the CSP has no `script-src` exception
  (`internal/web/server.go:634-647`), so there is no infinite scroll and no
  suggestion dropdown: every interaction is a link or a form submission.
- **`search.results_per_page` and `search.results_per_domain` have no upstream
  key.** They trim the payload (`internal/search/search.go:379-381`) and demote
  repeats of one host inside the first window
  (`internal/search/relevance.go:388`), so the same query can return fewer
  results than SearXNG, in a different order.
- **Preferences are one signed cookie** named `metasucherengine_prefs`
  (`internal/prefs/prefs.go:28`), not the per-setting cookies upstream writes.
  A SearXNG cookie jar is ignored rather than rejected.
- **`unresponsive_engines` reasons are identifiers, not sentences.** Print them
  as-is only if slugs are acceptable; `suspended` means the circuit breaker
  sidelined the engine, not that it returned an error.

## 5. Migrating a client

1. Keep sending `format=json` explicitly. Accept-based negotiation is a
   convenience here, not a contract, and SearXNG ignores the header entirely.
2. Read the status code first and treat anything but 200 as an error; the body
   of an error is HTML. Handle `unresponsive_engines` as `[engine, slug]` pairs
   instead of matching the wording of upstream's translated messages.
3. Fetch `GET /config` once at start-up. Use `max_page` (10 by default) as the
   pagination ceiling and `results_per_page` (100) as the page size, since
   there is no `per_page` request parameter. Stop paginating at `max_page` or
   when `results_returned` is 0, not when `results_returned < results_per_page`:
   the cap, not the engine, decided that number.
4. Take engine names from `/config` (`engines[].name`), not from a hard-coded
   SearXNG list. Keep `strict_engines=0` while migrating a client that sends a
   broad engine list and cannot handle a 400.
5. Use the two counts as intended: `results_returned` is the array length,
   `number_of_results` the pre-cap total. When `number_of_results >
   results_returned`, the rest of the merged list was cut locally and is not
   reachable by paging - there is no offset parameter.
6. Do not cache or compare `score` across queries or instances. If the old
   client relied on SearXNG's preference cookies, send `language`, `safesearch`
   and `time_range` as request parameters, or have the user save them once
   through `POST /preferences`.

## 6. Not at parity

- **`/config` is not a drop-in replacement.** The payload is a subset with
  different shapes (`internal/web/server.go:208-246`): missing `locales`,
  `default_locale`, `default_theme`, `brand`, `doi_resolvers` and
  `public_instance`; `plugins` is an array of names, not `[{name, enabled}]`;
  `limiter` is a boolean, not an object; `autocomplete` is an array, not a
  backend name; it adds `formats`, `max_page`, `results_per_page` and
  `autocomplete_min`. Engines lack `enabled`, `language_support`, `languages`,
  `regions`, `safesearch` and `timeout` (`searx/webapp.py:1274-1332`).
- **`/autocompleter` exists but speaks one dialect.** It answers a bare JSON
  array with `application/json` (`internal/web/autocomplete.go:26-71`); the
  OpenSearch suggestions envelope `[query, [suggestions], [], [], {...}]` with
  `application/x-suggestions+json` that Firefox and Chromium's URL bar expects
  (`searx/webapp.py:866-877`) is not implemented. When autocomplete is disabled
  the answer is `404` with `{"error": ...}`, where upstream answers `200` with
  `[]` (`searx/webapp.py:831-862`, `searx/autocomplete.py:415-422`). Five
  backends are available.
- **`POST /preferences` accepts a different form.** Read fields are `theme`,
  `safesearch`, `language`, `method`, `category`, `per_page` and `next`
  (`internal/prefs/prefs.go:233-288`, `internal/web/preferences.go:43-76`).
  SearXNG's `categories`, `locale`, `autocomplete`, `image_proxy`,
  `results_on_new_tab`, `doi_resolver`, `simple_style`, `center_alignment`,
  `query_in_title`, `search_on_category_select`, `hotkeys`, `url_formatting`,
  `engine_<name>__<category>` and `plugin_<id>` are ignored. `per_page` is
  stored but unused (`internal/prefs/prefs.go:75-76`); invalid values are a 400.
- **`/opensearch.xml` is narrower.** It exposes `ShortName`, `Description`,
  `InputEncoding` and two GET templates, one for JSON
  (`internal/web/server.go:270-284`). Upstream adds `LongName`, `Image`,
  `rel="results"`, `rel="self"`, a suggestions URL (`if autocomplete`),
  `<Query role="example">`, `<moz:SearchForm>` and a POST template
  (`searx/templates/simple/opensearch.xml`).
- **No `<!N>` timeout token, no `timeout_limit`, no `engine_data[...]`, no
  `!!` feeling-lucky redirect, no `category_<name>` checkboxes**, as listed in
  the tables above.
- **Routes that exist here and not upstream**: `/stats`, `/stats/errors`,
  `/metrics`, `/bangs`, `/engine_descriptions.json`, `/healthz`,
  `/limiter_token`, `/rss.xsl`, `/client.css`, `/manifest.json`, `/logo/{size}`,
  `/info/{page}` (`internal/web/server.go:107-133`).
