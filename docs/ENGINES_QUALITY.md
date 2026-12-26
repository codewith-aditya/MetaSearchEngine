# Engine quality audit

Measured, not assumed: every engine enabled by `settings.yml` was asked the same six
queries through a single local instance, and the table below is what came back on
**2026-12-26** (UTC) from this machine. Nothing in `settings.yml`, `internal/` or
`go.mod` was changed to produce it; the harness lived outside the repository and is
gone. This document is data plus a recommendation, not a code change; the
catalogue it measures — keys, shortcuts, defaults — is `docs/ENGINES.md`.

## 1. Method

### 1.1 Instance under test

| item | value |
|---|---|
| build | `go build -o /tmp/…/metasucherengine-audit.exe ./cmd/metasucherengine` |
| toolchain | `go1.27.0 windows/amd64` |
| binary sha256 | `33dbcd061a1779a3ec7c125e6144ed13ef6dce040b97d20a8c71c96107438861` |
| settings | byte-identical copy of the repository `settings.yml` (sha256 `88ef0a5339fdd8c0ed4205c03ebaa4b5e7a345c9a915eed31016bfd806efb81c`) |
| listen | `127.0.0.1:8895` (`-p 8895`; the copy still says 8888, the flag overrides it) |
| engines | 52, the set `GET /config` reports — nothing enabled, nothing disabled by hand |
| outgoing | as shipped: `impersonate: chrome`, `request_timeout: 4.0`, `max_request_timeout: 8.0`, no proxy, HTTP/2 on |
| other | limiter off, traits refresh off (`traits.enabled: false`), plugins at their defaults, safe search 0 |

### 1.2 The six probes

`GET /search?q=<query>&engines=<name>&format=json&language=en` — one request per
engine and query, 312 requests in total, no retries, no page 2.

| # | query |
|---|---|
| 1 | `golang generics` |
| 2 | `climate change` |
| 3 | `rust ownership` |
| 4 | `python asyncio` |
| 5 | `bitcoin halving` |
| 6 | `ubuntu 24.04` |

Engines were run four at a time, with a 250 ms gap between the probes of one
engine. Engines that share an upstream (google + google images, bing + bing images +
bing news, the six MediaWiki projects) were never run concurrently, so a 429 in the
table is not an artefact of the harness hitting one backend from two engines at once.

### 1.3 What each column means

- **answered** — probes that came back with `len(results) > 0`. A probe that
  errored, timed out or returned an empty list does not count.
- **p50 latency** — wall clock around the HTTP call, in ms, median of the six
  probes. `all / answered` shows the median over all six and over the answered ones
  only: an engine that the circuit breaker answers locally in 2 ms has a
  deceptively good number in the first figure.
- **p50 relevance** — median of the per-probe relevance proxy, defined below.
- **upstream verdict** — the reason metasucherengine itself reported for a probe, taken from
  `unresponsive_engines` (`timeout`, `access denied`, `too many requests`,
  `suspended`, `engine error`).
- **status** — the HTTP status of the request to metasucherengine. All 312 were `200`: an
  engine failure is reported inside the document, so 200 says nothing about the
  engine and the verdict column is the one to read.

### 1.4 The relevance proxy

For one probe, take the first ten results (or all of them, if fewer came back),
lower-case the titles, split the query on whitespace, keep the tokens longer than
two characters, and count how many of those titles contain **at least one** token:

```
relevance = |{title ∈ top10 : ∃ token ∈ query, len(token) > 2, token ⊆ lower(title)}| / min(10, n)
```

Example: *rust ownership* against wikipedia returns `Rust (programming language)`,
`Rust syntax`, … — `rust` is a token, so the probe scores 0.5 rather than 1.0, even
though those are the right articles. It is a crude, cheap, mechanical signal. It
cannot tell a good result from a bad one, it favours engines that echo the query in
their titles (package registries, forums) and it punishes canonical titles
(Wikipedia), source-host titles (Google Images) and identifier titles
(`owner/repo`, gem names). Read it as a lower bound on topicality, never as a
quality score.

## 2. Headline

- Answered probes: 6/6 → 22 engines, 5/6 → 7 engines, 4/6 → 4 engines, 3/6 → 5 engines, 2/6 → 3 engines, 1/6 → 3 engines, 0/6 → 8 engines.
- 8 engines answered **no** probe at all: `brave`, `openverse`, `doi`, `zenodo`, `deezer`, `radio browser`, `currency`, `timezone`.
- Three of those are intent-gated by design (`doi`, `currency`, `timezone` return
  `(nil, nil)` and make no request), one is a station-name index the probes do not
  name (`radio browser`), and four are genuinely broken on this network
  (`brave`, `openverse`, `deezer`, `zenodo`).
- 44 of 52 engines produced at least one result. The median engine answered 5 of 6
  probes in 0.52 s; the median relevance, over the engines that returned anything,
  was 0.82; a typical answered probe carried 10 results.
- No probe failed at the metasucherengine level: all 312 responses were HTTP 200, and every
  upstream problem shows up as a verdict inside the document (`timeout` ×8,
  `suspended` ×9, `access denied` ×5, `too many requests` ×3, `engine error` ×3).

### 2.1 Top ten

Ranked by probes answered, then relevance, then speed — vertical engines included,
which flatters small precise indexes over general ones (see §2.3).

| # | engine | answered | p50 ms | p50 relevance | output per probe |
|---|---|---|---|---|---|
| 1 | `stackexchange` | 6/6 | 322 | 1.0 | 4–10 results over 6 probes |
| 2 | `mwmbl` | 6/6 | 335 | 1.0 | 8–54 results over 6 probes |
| 3 | `stackoverflow` | 6/6 | 344 | 1.0 | 4–10 results over 6 probes |
| 4 | `bing news` | 6/6 | 416 | 1.0 | 1–10 results over 6 probes |
| 5 | `dockerhub` | 6/6 | 417 | 1.0 | 20 results on every probe |
| 6 | `bing` | 6/6 | 490 | 1.0 | 10 results on every probe |
| 7 | `rightdao` | 6/6 | 639 | 1.0 | 10–12 results over 6 probes |
| 8 | `duckduckgo` | 6/6 | 794 | 1.0 | 10 results on every probe |
| 9 | `dailymotion` | 6/6 | 866 | 1.0 | 20 results on every probe |
| 10 | `arxiv` | 6/6 | 915 | 1.0 | 10 results on every probe |

### 2.2 Bottom ten

Ranked the other way: fewest probes answered, then relevance, then slowest.

| # | engine | answered | p50 ms | p50 relevance | what I saw |
|---|---|---|---|---|---|
| 1 | `zenodo` | 0/6 | 2002 | — | **suspended; timeout** — 0/6: three probes hit the 4 s engine timeout, the breaker then answered locally; a direct call takes 4.08 s, so the default `request_timeout: 4.0` is the binding constraint |
| 2 | `deezer` | 0/6 | 576 | — | 0/6 and no error: `api.deezer.com/search` now answers `{"data":[],"total":288}` for every query (verified with `q=jazz`), so the engine silently returns nothing |
| 3 | `radio browser` | 0/6 | 387 | — | 0/6 but the API is healthy: `name=` only matches station names, and none of the six probes names a station (direct probe with `name=jazz` returns stations) |
| 4 | `brave` | 0/6 | 366 | — | **suspended; too many requests** — *too many requests* on three probes, then the circuit breaker answered *suspended* locally in ~2 ms; a direct curl of the same URL returns 200, so the block is aimed at this client |
| 5 | `openverse` | 0/6 | 47 | — | **access denied; suspended** — *access denied* on three probes then *suspended*; a direct curl of the same URL answers 200 in 1.9 s, so the rejection is client specific |
| 6 | `timezone` | 0/6 | 4 | — | 0/6 **by design**: no place/time intent in the six probes (3.7 ms median, no request) |
| 7 | `currency` | 0/6 | 2 | — | 0/6 **by design**: `Request` returns `(nil, nil)` when the query holds no currency pair (2.3 ms median, no request) |
| 8 | `doi` | 0/6 | 2 | — | 0/6 **by design**: `Request` returns `(nil, nil)` when the query holds no DOI, so no request is made (1.6 ms median) |
| 9 | `gutenberg` | 1/6 | 1245 | 0.2 | book catalogue; only *climate change* matched (11 hits); 1.2–1.9 s per probe |
| 10 | `openstreetmap` | 1/6 | 586 | 1.0 | 1/6: Nominatim is a geocoder, and only *climate change* names a place; the answer (3 places) was correct |

### 2.3 The general web indexes, side by side

The six probes are general web queries, so the general indexes are the only engines
where the comparison is apples-to-apples.

| engine | answered | p50 ms | p50 relevance | verdict |
|---|---|---|---|---|
| `mwmbl` | 6/6 | 335 | 1.0 | none |
| `bing` | 6/6 | 490 | 1.0 | none |
| `rightdao` | 6/6 | 639 | 1.0 | none |
| `duckduckgo` | 6/6 | 794 | 1.0 | none |
| `google` | 5/6 | 489 | 1.0 | access denied |
| `seznam` | 6/6 | 1211 | 1.0 | none |
| `wikipedia` | 6/6 | 892 | 0.5 | none |
| `brave` | 0/6 | 366 | — | suspended; too many requests |

## 3. Every engine, code facts

Where each engine goes and how the answer is parsed, read from
`internal/engine/impl/<key>.go`. *fixture bytes* is the size of the saved capture in
`internal/engine/impl/testdata/` and *unit tests* is `go test ./internal/engine/impl`
(`Live` tests are network tests and skip by default) as it stood at measurement
time: 292 passing, 0 failing, 26 skipped. An engine added to the tree after that
run is not in this table.

| engine | key (shortcut) | categories | endpoint | parser | fixture bytes | unit tests |
|---|---|---|---|---|---|---|
| `google` | `google` (go) | general, web | `https://www.google.com/search?` | XPath `//div[contains(@class,"zMzFAb") and .//a[contains(@class,"fuLhoc")]]`, URLs rebuilt from the breadcrumb | — | 2 unit, all pass |
| `bing` | `bing` (bi) | general, web | `https://www.bing.com/search?` | XPath `//ol[@id="b_results"]/li[contains(@class,"b_algo")]` | — | **no test file** |
| `duckduckgo` | `duckduckgo` (ddg) | general, web | `https://html.duckduckgo.com/html/` | XPath `//div[contains(@class,"result") and not(..."result--ad") and .//a[contains(@class,"result__a")]]` | — | **no test file** |
| `brave` | `brave` (br) | general, web | `https://search.brave.com/search?` | XPath `//div[<class "snippet"> and @data-type="web"]`, link from `cite[<class "snippet-url">]` | 349 848 | 7 unit, all pass |
| `wikipedia` | `wikipedia` (wp) | general, science | `https://<lang>.wikipedia.org/w/api.php` | JSON `query.pages[]` → `title`, `extract`, `fullurl` | — | **no test file** |
| `wikisource` | `wikisource` (ws) | general, files | `https://<lang>.wikisource.org/w/api.php` | JSON `query.pages[]` → `title`, `extract`, `fullurl`; `error.code` → engine error | 9 369 | 7 unit + 1 live (skipped) |
| `wikiquote` | `wikiquote` (wq) | general | `https://<lang>.wikiquote.org/w/api.php` | JSON `query.pages[]` → `title`, `extract`, `fullurl`; `error.code` → engine error | 7 946 | 7 unit + 1 live (skipped) |
| `wikiversity` | `wikiversity` (wv) | general | `https://<lang>.wikiversity.org/w/api.php` | JSON `query.pages[]` → `title`, `extract`, `fullurl`; `error.code` → engine error | 7 565 | 7 unit + 1 live (skipped) |
| `gutenberg` | `gutenberg` (pg) | files, general | `https://www.gutenberg.org/ebooks/search/` | XPath `//li[contains(concat(" ", normalize-space(@class), " "), " booklink ")]` | 18 927 | 5 unit + 1 live (skipped) |
| `rightdao` | `rightdao` (rd) | general, web | `https://rightdao.com/search?` | XPath `//div[@class="item"]` | 20 919 | 4 unit, all pass |
| `seznam` | `seznam` (szn) | general, web | `https://search.seznam.cz/search?` | XPath `//a[@data-e-a="heading"]` | 211 964 | 3 unit, all pass |
| `mwmbl` | `mwmbl` (mwm) | general, web | `https://api.mwmbl.org/search/` | JSON `{[].value, .url, .title}` (bolded-title fragments) | 9 881 | 4 unit, all pass |
| `bing images` | `bing_images` (bii) | images | `https://www.bing.com/images/async?` | HTML → `m` JSON blob → `murl`, `turl`, `purl`, `t` | 131 797 | 4 unit, all pass |
| `google images` | `google_images` (goi) | images | `https://www.google.com/search?tbm=isch` | XPath `//a[contains(@href, "/imgres?")]` | 21 119 | 4 unit, all pass |
| `wikimedia commons` | `wikimedia_commons` (wc) | images, files | `https://commons.wikimedia.org/w/api.php` | JSON `query.pages[]` → `title`, `imageinfo[].url` | 45 573 | 5 unit + 1 live (skipped) |
| `openverse` | `openverse` (opv) | images | `https://api.openverse.org/v1/images/` | JSON `results[]` → `title`, `url`, `thumbnail`, `foreign_landing_url` | 24 793 | 4 unit, all pass |
| `bing news` | `bing_news` (bin) | news | `https://www.bing.com/news/search?` | XPath `//div[contains(concat(" ", normalize-space(@class), " "), " newsitem ")]` | 10 964 | 4 unit, all pass |
| `hackernews` | `hackernews` (hn) | it, news | `https://hn.algolia.com/api/v1/search` | JSON `hits[]` → `title`/`story_title`, `url`, `objectID` | 26 385 | 2 unit + 1 live (skipped) |
| `wikinews` | `wikinews` (wk) | news | `https://<lang>.wikinews.org/w/api.php` | JSON `query.pages[]` → `title`, `extract`, `fullurl`; `error.code` → engine error | 11 623 | 8 unit + 1 live (skipped) |
| `github` | `github` (gh) | it, repos | `https://api.github.com/search/repositories` | JSON `items[]` → `full_name`, `html_url`, `description` | 63 093 | 4 unit, all pass |
| `gitlab` | `gitlab` (gl) | it, repos | `https://gitlab.com/api/v4/projects` | JSON `[]` → `path_with_namespace`, `web_url`, `description` | 21 638 | 2 unit + 1 live (skipped) |
| `stackoverflow` | `stackoverflow` (so) | it | `https://api.stackexchange.com/2.3/search/advanced` | JSON `items[]` → `title`, `link`, `excerpt` (body_markdown when present) | 7 305 | 6 unit, all pass |
| `stackexchange` | `stackexchange` (se) | it | `https://api.stackexchange.com/2.3/search/advanced?site=<site>` | same parser as stackoverflow (shared `search/advanced` payload) | 7 114 | 4 unit, all pass |
| `npm` | `npm` (npm) | it, repos | `https://registry.npmjs.org/-/v1/search` | JSON `objects[]` → `package.name`, `package.description`, `score.final` | 19 084 | 3 unit, all pass |
| `crates` | `crates` (crt) | it, repos | `https://crates.io/api/v1/crates` | JSON `crates[]` → `name`, `description`, `downloads` | 19 096 | 4 unit, all pass |
| `dockerhub` | `dockerhub` (dh) | it, repos | `https://hub.docker.com/v2/search/repositories/` | JSON `results[]` → `repo_name`, `short_description`, `star_count` | 3 951 | 4 unit, all pass |
| `rubygems` | `rubygems` (rg) | it, repos | `https://rubygems.org/api/v1/search.json` | JSON `[]` → `name`, `info`, `version`, `downloads` | 26 038 | 4 unit, all pass |
| `packagist` | `packagist` (pk) | it, repos | `https://packagist.org/search.json` | JSON `results[]` → `name`, `description`, `downloads` | 4 193 | 4 unit, all pass |
| `nuget` | `nuget` (ng) | it, repos | `https://azuresearch-usnc.nuget.org/query` | JSON `data[]` → `id`, `version`, `description` | 205 515 | 4 unit, all pass |
| `arxiv` | `arxiv` (arx) | science, scientific publications | `https://export.arxiv.org/api/query` | Atom XML `entry[]` → `title`, `summary`, `id`, `link` | 25 424 | 4 unit + 1 live (skipped) |
| `crossref` | `crossref` (cr) | science, scientific publications | `https://api.crossref.org/works` | JSON `message.items[]` → `title`, `URL`, `author`, `published` | 23 900 | 4 unit + 1 live (skipped) |
| `pubmed` | `pubmed` (pm) | science | `https://www.ebi.ac.uk/europepmc/webservices/rest/search` | JSON `resultList.result[]` → `title`, `doi`/`pmid`, `journalTitle` | 7 105 | 7 unit, all pass |
| `europepmc` | `europepmc` (epmc) | science, scientific publications | `https://www.ebi.ac.uk/europepmc/webservices/rest/search` | JSON `resultList.result[]` → `title`, `doi`/`pmid`, `journalTitle` | 10 030 | 6 unit + 1 live (skipped) |
| `doi` | `doi` (doi) | science, scientific publications | `https://api.crossref.org/works/<doi>` | JSON `message` → `title`, `URL`, `author` (Crossref) or `values[]` (Handle) | 10 353 | 8 unit + 1 live (skipped) |
| `openalex` | `openalex` (oa) | science, scientific publications | `https://api.openalex.org/works` | JSON `results[]` → `display_name`, `doi`, `publication_year` | 241 985 | 3 unit + 1 live (skipped) |
| `zenodo` | `zenodo` (zen) | science | `https://zenodo.org/api/records` | JSON `hits.hits[]` → `metadata.title`, `links.self_html`, `metadata.description` | 60 174 | 7 unit + 1 live (skipped) |
| `lemmy` | `lemmy` (ly) | social media | `https://lemmy.world/api/v3/search` | JSON `posts[]`/`comments[]` → `post.name`, `post.url`, `creator.name` | 97 150 | 4 unit + 1 live (skipped) |
| `dailymotion` | `dailymotion` (dm) | videos | `https://api.dailymotion.com/videos` | JSON `list[]` → `title`, `url`, `duration`, `thumbnail_360_url` | 14 716 | 5 unit + 1 live (skipped) |
| `vimeo` | `vimeo` (vm) | videos | `https://api.vimeo.com/search` | JSON `data[]` → `name`, `link`, `description`, `duration` | 417 111 | 5 unit + 1 live (skipped) |
| `odysee` | `odysee` (od) | videos | `https://lighthouse.odysee.tv/search` | JSON `[]` → `name`, `claimId`, `channel`, `description` | 20 600 | 5 unit + 1 live (skipped) |
| `itunes` | `itunes` (it) | music | `https://itunes.apple.com/search` | JSON `results[]` → `trackName`, `artistName`, `collectionViewUrl` | 39 113 | 4 unit, all pass |
| `deezer` | `deezer` (dz) | music | `https://api.deezer.com/search` | JSON `data[]` → `title`, `link`, `artist.name`, `album.title` | 51 994 | 4 unit, all pass |
| `itchio` | `itchio` (itch) | general | `https://itch.io/search` | XPath `//div[contains(@class,"game_cell")]` → title, `game_link`, `game_text` | 120 282 | 5 unit, all pass |
| `podcasts` | `podcasts` (pod) | music | `https://itunes.apple.com/search?media=podcast` | JSON `results[]` → `collectionName`, `trackName`, `collectionViewUrl` | 32 227 | 4 unit, all pass |
| `mediaccc` | `mediaccc` (ccc) | videos | `https://api.media.ccc.de/public/events/search` | JSON `events[]` → `title`, `subtitle`, `url`, `conference.title` | 159 768 | 6 unit, all pass |
| `huggingface` | `huggingface` (hf) | it | `https://huggingface.co/api/models` | JSON `[]` → `id`, `likes`, `downloads`, `pipeline_tag` | 7 760 | 4 unit, all pass |
| `internet archive` | `internet_archive` (ia) | general, files | `https://archive.org/advancedsearch.php` | JSON `response.docs[]` → `identifier`, `title`, `description` | 5 104 | 4 unit, all pass |
| `openstreetmap` | `openstreetmap` (osm) | map | `https://nominatim.openstreetmap.org/search?` | JSON `[]` (Nominatim) → `display_name`, `lat`, `lon`, `type` | 5 882 | 4 unit + 1 live (skipped) |
| `photon` | `photon` (ph) | map | `https://photon.komoot.io/api/?` | JSON `features[]` → `properties.name`, `properties.city`, `geometry.coordinates` | 3 755 | 4 unit + 1 live (skipped) |
| `radio browser` | `radio_browser` (rb) | music | `https://de1.api.radio-browser.info/json/stations/search` | JSON `[]` → `name`, `url_resolved`, `tags`, `country` | 25 988 | 5 unit + 1 live (skipped) |
| `currency` | `currency` (cur) | general | `https://api.frankfurter.app/latest` | JSON `rates{}` → `base`, `date`, `rates` | 71 | 6 unit, all pass |
| `timezone` | `timezone` (tz) | general | `https://wttr.in/<city>?format=j1` | JSON `current_condition[]`, `nearest_area[]` (format=j1) | 39 477 | 7 unit, all pass |

Three enabled engines carry **no test file at all**: `bing`, `duckduckgo` and
`wikipedia` — the three biggest general indexes in the set, and the ones least
likely to survive a markup change unnoticed. `ARCHITECTURE.md` §10 asks every
engine for a fixture test; these three are the exception, and it is worth saying so
next to their quality numbers because a silent parse regression on them looks
exactly like a slow day upstream.

## 4. Every engine, live results

| engine | answered | p50 ms all / answered | p50 relevance | upstream verdict | notes |
|---|---|---|---|---|---|
| `google` | 5/6 | 489 / 483 | 1.0 | access denied | strongest general relevance; one of six probes came back *access denied* and the next probes were fine, so the block is intermittent rather than a hard wall |
| `bing` | 6/6 | 490 / 490 | 1.0 | none | 10 results on every probe; the *golang generics* probe returned generic Go pages (0.1) — Bing drops the qualifier for that query |
| `duckduckgo` | 6/6 | 794 / 794 | 1.0 | none | 10 results and relevance 1.0 on every probe through the html endpoint; the most consistent general index measured |
| `brave` | 0/6 | 366 / — | — | suspended; too many requests | *too many requests* on three probes, then the circuit breaker answered *suspended* locally in ~2 ms; a direct curl of the same URL returns 200, so the block is aimed at this client |
| `wikipedia` | 6/6 | 892 / 892 | 0.5 | none | 10 results, ~0.6–1.6 s; relevance 0.5 is a proxy artefact: `Rust (programming language)` is a good answer to *rust ownership* and carries no query token |
| `wikisource` | 3/6 | 651 / 826 | 0.0 | none | books-only corpus; answered the encyclopaedic probes and nothing else; one probe hit a MediaWiki `error` document |
| `wikiquote` | 3/6 | 538 / 541 | 0.0 | engine error | quote corpus; 0.0 relevance on the technical probes; one probe returned a MediaWiki `error` document (surfaced as *engine error*) |
| `wikiversity` | 3/6 | 662 / 729 | 0.17 | engine error | course corpus; two probes returned unrelated lectures; one MediaWiki `error` document |
| `gutenberg` | 1/6 | 1245 / 1404 | 0.2 | none | book catalogue; only *climate change* matched (11 hits); 1.2–1.9 s per probe |
| `rightdao` | 6/6 | 639 / 639 | 1.0 | none | 10–12 results on every probe, 1.0 relevance on five of six; the strongest non-mainstream general index measured |
| `seznam` | 6/6 | 1211 / 1211 | 1.0 | none | 10 results on every probe, high relevance; slowest of the general indexes at 1.2 s median |
| `mwmbl` | 6/6 | 335 / 335 | 1.0 | none | 8–54 results, 0.24–1.6 s, relevance 0.9–1.0; small community index, cheap and precise on these probes |
| `bing images` | 6/6 | 499 / 499 | 0.95 | none | ~30 images per probe with real titles; relevance 0.9–1.0 |
| `google images` | 5/6 | 352 / 342 | 0.0 | access denied | 17–19 images per probe, but titles are source hostnames (`go.dev`, `ubuntu.com`) so the title-token proxy cannot score it; one probe *access denied* |
| `wikimedia commons` | 4/6 | 1068 / 1185 | 0.8 | engine error | file titles, not page titles; one probe hit a MediaWiki `error` document (*engine error*), the rest answered |
| `openverse` | 0/6 | 47 / — | — | access denied; suspended | *access denied* on three probes then *suspended*; a direct curl of the same URL answers 200 in 1.9 s, so the rejection is client specific |
| `bing news` | 6/6 | 416 / 416 | 1.0 | none | 10 news hits per probe, fast, relevance 1.0 |
| `hackernews` | 5/6 | 1335 / 890 | 1.0 | timeout | five probes answered; one 4 s timeout; titles are story titles, relevance 1.0 |
| `wikinews` | 1/6 | 450 / 551 | 1.0 | none | small corpus; only *climate change* matched (10 hits), the other five probes were empty |
| `github` | 6/6 | 731 / 731 | 0.3 | none | 10 repos per probe; titles are `owner/name`, which the token proxy scores low by construction — 0.2–0.3 is expected, not a defect |
| `gitlab` | 6/6 | 765 / 765 | 0.2 | none | 10 projects per probe; same title artefact as github |
| `stackoverflow` | 6/6 | 344 / 344 | 1.0 | none | 10 questions per probe in 0.34 s, relevance 1.0 — the cheapest high-quality engine measured |
| `stackexchange` | 6/6 | 322 / 322 | 1.0 | none | same payload as stackoverflow (settings point `site` at stackoverflow), so the numbers track it |
| `npm` | 6/6 | 395 / 395 | 0.7 | none | 20 packages per probe in ~0.4 s; relevance 0.7 comes from package names matching the query |
| `crates` | 6/6 | 847 / 847 | 0.0 | none | 20 packages per probe, relevance 0.0: crates.io itself returns unrelated crates for these queries (`dockgen`, `packbin` for *golang generics*, verified with a direct API call) — the parser is faithful, upstream ranking is not |
| `dockerhub` | 6/6 | 417 / 417 | 1.0 | none | 20 repos per probe, relevance 1.0 (image names like `golang`, `ubuntu`) |
| `rubygems` | 4/6 | 1148 / 1064 | 0.0 | none | 4/6 answered with 2–3 hits; titles are gem names |
| `packagist` | 4/6 | 355 / 345 | 0.5 | none | 4/6 answered, 0–1 hits per probe |
| `nuget` | 3/6 | 338 / 307 | 0.1 | none | 3/6 answered, 20 packages when it answers; relevance 0.1 (package ids) |
| `arxiv` | 6/6 | 915 / 915 | 1.0 | none | 10 papers per probe, 0.7–1.0 relevance, ~0.9 s |
| `crossref` | 6/6 | 2027 / 2027 | 0.85 | none | 10 works per probe, 0.7–0.9 relevance; slowest science API at 2.0 s median (settings already give it `timeout: 8.0`) |
| `pubmed` | 5/6 | 453 / 442 | 0.6 | none | 5/6 answered; biomedical index, so off-domain probes return fuzzy medical matches |
| `europepmc` | 5/6 | 420 / 410 | 0.6 | none | same EBI endpoint as pubmed; 5/6, 10–25 hits |
| `doi` | 0/6 | 2 / — | — | none | 0/6 **by design**: `Request` returns `(nil, nil)` when the query holds no DOI, so no request is made (1.6 ms median) |
| `openalex` | 6/6 | 1376 / 1376 | 1.0 | none | 10 works per probe, 1.0 relevance, 1.4 s median; the *ubuntu 24.04* probe returned the same article three times |
| `zenodo` | 0/6 | 2002 / — | — | suspended; timeout | 0/6: three probes hit the 4 s engine timeout, the breaker then answered locally; a direct call takes 4.08 s, so the default `request_timeout: 4.0` is the binding constraint |
| `lemmy` | 5/6 | 1381 / 666 | 0.7 | timeout | 5/6; 2–20 posts, one 4 s timeout, 1.4 s median |
| `dailymotion` | 6/6 | 866 / 866 | 1.0 | none | 20 videos per probe, 0.6–1.0 relevance |
| `vimeo` | 2/6 | 3771 / 3034 | 0.72 | timeout | 2/6: four 4 s timeouts; `api.vimeo.com` answers 401 without the anonymous JWT the engine warms up, so a cold instance loses the first probes |
| `odysee` | 3/6 | 503 / 524 | 0.6 | none | 3/6; 0–1 hits on the probes it answered |
| `itunes` | 4/6 | 642 / 652 | 0.88 | none | 4/6; music matching is fuzzy (`Ubuntu 2.0` for *ubuntu 24.04*), so relevance is 0.88 with weak hits |
| `deezer` | 0/6 | 576 / — | — | none | 0/6 and no error: `api.deezer.com/search` now answers `{"data":[],"total":288}` for every query (verified with `q=jazz`), so the engine silently returns nothing |
| `itchio` | 6/6 | 422 / 422 | 0.9 | none | 29–54 results per probe from a ~120 kB HTML page, 0.6–1.0 relevance |
| `podcasts` | 6/6 | 436 / 436 | 0.35 | none | 19–20 podcasts per probe; titles are show names, relevance 0.1–0.35 |
| `mediaccc` | 5/6 | 1261 / 1332 | 0.4 | none | 5/6; German conference talks, 0.4 relevance on these English probes |
| `huggingface` | 2/6 | 264 / 264 | 1.0 | none | 2/6: only the ML-flavoured probes match model ids |
| `internet archive` | 6/6 | 1230 / 1230 | 0.3 | none | 20 items per probe, 1.2 s; the *golang generics* hits include the same item twice, relevance 0.3 |
| `openstreetmap` | 1/6 | 586 / 956 | 1.0 | none | 1/6: Nominatim is a geocoder, and only *climate change* names a place; the answer (3 places) was correct |
| `photon` | 2/6 | 276 / 320 | 0.83 | none | 2/6: geocoder, same caveat as openstreetmap; 0.28 s |
| `radio browser` | 0/6 | 387 / — | — | none | 0/6 but the API is healthy: `name=` only matches station names, and none of the six probes names a station (direct probe with `name=jazz` returns stations) |
| `currency` | 0/6 | 2 / — | — | none | 0/6 **by design**: `Request` returns `(nil, nil)` when the query holds no currency pair (2.3 ms median, no request) |
| `timezone` | 0/6 | 4 / — | — | none | 0/6 **by design**: no place/time intent in the six probes (3.7 ms median, no request) |

## 5. Per-probe detail

Each cell is `results · relevance` for that probe, in the order of §1.2.

| engine | golang generics | climate change | rust ownership | python asyncio | bitcoin halving | ubuntu 24.04 |
|---|---|---|---|---|---|---|
| `google` | 0 · — | 8 · 1.00 | 10 · 1.00 | 10 · 1.00 | 9 · 1.00 | 10 · 1.00 |
| `bing` | 10 · 0.10 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 |
| `duckduckgo` | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 |
| `brave` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `wikipedia` | 10 · 0.00 | 10 · 0.80 | 10 · 0.50 | 9 · 0.00 | 10 · 0.50 | 10 · 0.90 |
| `wikisource` | 0 · — | 10 · 1.00 | 10 · 0.00 | 0 · — | 0 · — | 1 · 0.00 |
| `wikiquote` | 0 · — | 10 · 0.90 | 10 · 0.00 | 0 · — | 0 · — | 1 · 0.00 |
| `wikiversity` | 0 · — | 10 · 1.00 | 6 · 0.17 | 0 · — | 0 · — | 10 · 0.00 |
| `gutenberg` | 0 · — | 11 · 0.20 | 0 · — | 0 · — | 0 · — | 0 · — |
| `rightdao` | 10 · 0.60 | 12 · 1.00 | 12 · 1.00 | 12 · 1.00 | 12 · 1.00 | 10 · 1.00 |
| `seznam` | 10 · 0.90 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 8 · 1.00 | 7 · 1.00 |
| `mwmbl` | 8 · 1.00 | 24 · 1.00 | 16 · 1.00 | 54 · 1.00 | 45 · 0.90 | 46 · 1.00 |
| `bing images` | 31 · 0.90 | 34 · 0.90 | 31 · 0.90 | 31 · 1.00 | 33 · 1.00 | 30 · 1.00 |
| `google images` | 17 · 0.00 | 0 · — | 18 · 0.20 | 18 · 0.00 | 19 · 0.00 | 19 · 0.50 |
| `wikimedia commons` | 0 · — | 10 · 0.80 | 10 · 0.80 | 0 · — | 9 · 0.67 | 10 · 1.00 |
| `openverse` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `bing news` | 4 · 1.00 | 10 · 1.00 | 1 · 1.00 | 5 · 1.00 | 8 · 1.00 | 10 · 1.00 |
| `hackernews` | 0 · — | 20 · 1.00 | 16 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 |
| `wikinews` | 0 · — | 10 · 1.00 | 0 · — | 0 · — | 0 · — | 0 · — |
| `github` | 10 · 0.20 | 10 · 0.70 | 10 · 0.50 | 10 · 0.10 | 10 · 0.40 | 10 · 0.20 |
| `gitlab` | 8 · 0.50 | 20 · 0.20 | 6 · 0.67 | 20 · 0.00 | 2 · 0.00 | 20 · 0.20 |
| `stackoverflow` | 10 · 1.00 | 10 · 0.10 | 10 · 1.00 | 10 · 1.00 | 4 · 0.50 | 10 · 1.00 |
| `stackexchange` | 10 · 1.00 | 10 · 0.10 | 10 · 1.00 | 10 · 1.00 | 4 · 0.50 | 10 · 1.00 |
| `npm` | 20 · 0.20 | 20 · 0.90 | 20 · 0.50 | 20 · 0.90 | 20 · 0.90 | 20 · 0.10 |
| `crates` | 20 · 0.00 | 20 · 0.00 | 20 · 0.10 | 20 · 0.40 | 20 · 0.00 | 20 · 0.00 |
| `dockerhub` | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 |
| `rubygems` | 3 · 0.00 | 4 · 0.00 | 4 · 0.00 | 0 · — | 0 · — | 2 · 0.00 |
| `packagist` | 0 · — | 2 · 0.00 | 1 · 0.00 | 1 · 1.00 | 0 · — | 1 · 1.00 |
| `nuget` | 0 · — | 1 · 0.00 | 20 · 0.10 | 0 · — | 0 · — | 20 · 1.00 |
| `arxiv` | 10 · 0.70 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 |
| `crossref` | 10 · 0.90 | 10 · 0.80 | 10 · 1.00 | 10 · 0.70 | 10 · 1.00 | 10 · 0.70 |
| `pubmed` | 0 · — | 10 · 1.00 | 10 · 0.80 | 10 · 0.00 | 10 · 0.60 | 10 · 0.00 |
| `europepmc` | 0 · — | 25 · 1.00 | 25 · 0.80 | 25 · 0.00 | 25 · 0.60 | 25 · 0.00 |
| `doi` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `openalex` | 10 · 0.90 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 | 10 · 1.00 |
| `zenodo` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `lemmy` | 2 · 1.00 | 0 · — | 19 · 0.20 | 18 · 0.70 | 17 · 0.90 | 20 · 0.70 |
| `dailymotion` | 20 · 0.60 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 | 20 · 1.00 |
| `vimeo` | 0 · — | 0 · — | 0 · — | 9 · 0.44 | 0 · — | 20 · 1.00 |
| `odysee` | 0 · — | 20 · 0.60 | 0 · — | 0 · — | 3 · 0.67 | 1 · 0.00 |
| `itunes` | 0 · — | 26 · 1.00 | 4 · 0.75 | 0 · — | 25 · 1.00 | 8 · 0.25 |
| `deezer` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `itchio` | 54 · 0.60 | 54 · 1.00 | 54 · 0.80 | 54 · 1.00 | 54 · 0.80 | 29 · 1.00 |
| `podcasts` | 19 · 0.10 | 20 · 0.80 | 20 · 0.20 | 20 · 0.50 | 20 · 0.60 | 20 · 0.20 |
| `mediaccc` | 0 · — | 25 · 1.00 | 25 · 0.40 | 4 · 1.00 | 25 · 0.10 | 8 · 0.00 |
| `huggingface` | 0 · — | 20 · 1.00 | 0 · — | 0 · — | 0 · — | 4 · 1.00 |
| `internet archive` | 20 · 0.30 | 20 · 0.00 | 20 · 0.10 | 20 · 0.30 | 20 · 0.60 | 20 · 0.30 |
| `openstreetmap` | 0 · — | 3 · 1.00 | 0 · — | 0 · — | 0 · — | 0 · — |
| `photon` | 0 · — | 10 · 1.00 | 0 · — | 0 · — | 0 · — | 6 · 0.67 |
| `radio browser` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `currency` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |
| `timezone` | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — | 0 · — |

## 6. Recommended weights

`internal/search/merge.go` multiplies the configured weight into every result's
score, so the numbers below change ranking order, not availability. They are a
proposal: `settings.yml` is untouched, and pasting the snippet is the maintainer's
call.

### 6.1 How the numbers were derived

`weight = clamp(a × l × r, 0.5, 1.5)`, rounded to 0.05, where:

| factor | value | rule |
|---|---|---|
| `a` (answered) | 1.00 / 0.92 / 0.84 / 0.75 / 0.66 / 0.58 / 0.50 | 6 / 5 / 4 / 3 / 2 / 1 / 0 probes answered |
| `l` (latency, p50 over all six) | 1.15 / 1.05 / 0.95 / 0.85 / 0.75 | ≤400 ms / ≤800 ms / ≤1500 ms / ≤2500 ms / slower |
| `r` (relevance, general web indexes only) | 1.10 / 1.00 / 0.90 / 0.80 | ≥0.85 / ≥0.60 / ≥0.30 / below, or nothing answered |

`r` is applied to the seven general indexes (`google`, `bing`, `duckduckgo`,
`brave`, `rightdao`, `seznam`, `mwmbl`) and to nothing else: for a package
registry or a geocoder the six web probes are the wrong yardstick, and their
weights therefore come from availability and latency alone. Seven engines are
overridden outright — the three intent-gated ones, the two geocoders,
`radio browser` and `wikipedia` — and each reason is spelled out below.

### 6.2 The snippet

Only engines that differ from the current `weight` (which defaults to 1.0) are
listed; everything else stays at 1.0.

```yaml
engines:
  # ---- promoted: answered every probe, and did it fast ----
  - name: mwmbl
    weight: 1.25          # 6/6, 0.34 s, 1.0 relevance — the fastest general index measured
  - name: bing
    weight: 1.15          # 6/6, ten hits per probe, 1.0 on five of six, 0.49 s
  - name: duckduckgo
    weight: 1.15          # 6/6, 1.0 relevance on every probe, 0.79 s — the most consistent general index
  - name: npm
    weight: 1.15          # 6/6, 0.40 s, 20 packages per probe
  - name: rightdao
    weight: 1.15          # 6/6, 1.0 on five probes, 0.64 s — the strongest non-mainstream index measured
  - name: stackexchange
    weight: 1.15          # 6/6, 0.32 s, 1.0 relevance
  - name: stackoverflow
    weight: 1.15          # 6/6, 0.34 s, 1.0 relevance — cheapest high-quality engine measured
  - name: bing images
    weight: 1.05          # 6/6, ~30 images per probe, 0.50 s
  - name: bing news
    weight: 1.05          # 6/6, 0.42 s, 1.0 relevance
  - name: dockerhub
    weight: 1.05          # 6/6, 0.42 s, 1.0 relevance
  - name: github
    weight: 1.05          # 6/6 in 0.73 s (relevance 0.2 is the `owner/repo` title artefact, not a defect)
  - name: gitlab
    weight: 1.05          # 6/6 in 0.77 s, same title artefact as github
  - name: google
    weight: 1.05          # 5/6 (one probe *access denied*), 1.0 relevance, 0.49 s — good answers, one hole in six
  - name: google images
    weight: 1.05          # 5/6, 17–19 images, 0.35 s (titles are hostnames, so relevance is not measurable here)
  - name: itchio
    weight: 1.05          # 6/6, 0.42 s, 29–54 hits from one ~120 kB page
  - name: podcasts
    weight: 1.05          # 6/6, 0.44 s (show-name titles score low on the proxy, which is expected)
  - name: seznam
    weight: 1.05          # 6/6 and 1.0 relevance, but 1.21 s median — correctness bought with latency
  # ---- demoted: missed probes, timed out, or answered slowly ----
  - name: vimeo
    weight: 0.50          # 2/6 — four 4 s timeouts against a 401-without-JWT API, 3.8 s median
  - name: gutenberg
    weight: 0.55          # 1/6 — a book catalogue only *climate change* matched, 1.24 s per probe
  - name: wikinews
    weight: 0.60          # 1/6 — corpus too small for general probes, and it still costs 0.45 s
  - name: huggingface
    weight: 0.75          # 2/6 — only the ML-flavoured probes match model ids; 0.26 s
  - name: odysee
    weight: 0.80          # 3/6, 0.50 s, 0–1 hits on the probes it answered
  - name: rubygems
    weight: 0.80          # 4/6, 1.15 s, only 2–3 hits per answered probe
  - name: wikimedia commons
    weight: 0.80          # 4/6 (one MediaWiki error), file names as titles, 1.07 s
  - name: wikiquote
    weight: 0.80          # 3/6, quotes-only corpus, 0.0 relevance twice, one MediaWiki error
  - name: wikisource
    weight: 0.80          # 3/6, books-only corpus, 0.0 relevance on the technical probes
  - name: wikiversity
    weight: 0.80          # 3/6, course corpus, 0.17 relevance, one MediaWiki error
  - name: crossref
    weight: 0.85          # 6/6 but 2.03 s median — the slowest engine that never failed
  - name: hackernews
    weight: 0.85          # 5/6 — one 4 s timeout, 1.34 s median
  - name: lemmy
    weight: 0.85          # 5/6 — one 4 s timeout, 1.38 s median
  - name: mediaccc
    weight: 0.85          # 5/6, 1.26 s, German-language conference talks
  - name: nuget
    weight: 0.85          # 3/6, 0.34 s — answers fast when it answers at all
  - name: itunes
    weight: 0.90          # 4/6, 0.64 s, fuzzy matches (`Ubuntu 2.0` for *ubuntu 24.04*)
  - name: arxiv
    weight: 0.95          # 6/6, 0.91 s, 0.7–1.0 relevance
  - name: crates
    weight: 0.95          # 6/6 but 0.85 s, and upstream ranking returns unrelated crates for these queries
  - name: dailymotion
    weight: 0.95          # 6/6, 0.87 s, 0.6–1.0 relevance
  - name: europepmc
    weight: 0.95          # 5/6, 0.42 s
  - name: internet archive
    weight: 0.95          # 6/6, 1.23 s, and one probe returned the same item twice
  - name: openalex
    weight: 0.95          # 6/6 at 1.0 relevance, but 1.38 s and one probe returned the same article three times
  - name: packagist
    weight: 0.95          # 4/6 but cheap (0.35 s), so the holes cost little
  - name: pubmed
    weight: 0.95          # 5/6, 0.45 s
```

### 6.3 What changes and why

| engine | now | proposed | one-line justification |
|---|---|---|---|
| `google` | 1.0 | 1.05 | 5/6 (one probe *access denied*), 1.0 relevance, 0.49 s — good answers, one hole in six |
| `bing` | 1.0 | 1.15 | 6/6, ten hits per probe, 1.0 on five of six, 0.49 s |
| `duckduckgo` | 1.0 | 1.15 | 6/6, 1.0 relevance on every probe, 0.79 s — the most consistent general index |
| `wikisource` | 1.0 | 0.80 | 3/6, books-only corpus, 0.0 relevance on the technical probes |
| `wikiquote` | 1.0 | 0.80 | 3/6, quotes-only corpus, 0.0 relevance twice, one MediaWiki error |
| `wikiversity` | 1.0 | 0.80 | 3/6, course corpus, 0.17 relevance, one MediaWiki error |
| `gutenberg` | 1.0 | 0.55 | 1/6 — a book catalogue only *climate change* matched, 1.24 s per probe |
| `rightdao` | 1.0 | 1.15 | 6/6, 1.0 on five probes, 0.64 s — the strongest non-mainstream index measured |
| `seznam` | 1.0 | 1.05 | 6/6 and 1.0 relevance, but 1.21 s median — correctness bought with latency |
| `mwmbl` | 1.0 | 1.25 | 6/6, 0.34 s, 1.0 relevance — the fastest general index measured |
| `bing images` | 1.0 | 1.05 | 6/6, ~30 images per probe, 0.50 s |
| `google images` | 1.0 | 1.05 | 5/6, 17–19 images, 0.35 s (titles are hostnames, so relevance is not measurable here) |
| `wikimedia commons` | 1.0 | 0.80 | 4/6 (one MediaWiki error), file names as titles, 1.07 s |
| `bing news` | 1.0 | 1.05 | 6/6, 0.42 s, 1.0 relevance |
| `hackernews` | 1.0 | 0.85 | 5/6 — one 4 s timeout, 1.34 s median |
| `wikinews` | 1.0 | 0.60 | 1/6 — corpus too small for general probes, and it still costs 0.45 s |
| `github` | 1.0 | 1.05 | 6/6 in 0.73 s (relevance 0.2 is the `owner/repo` title artefact, not a defect) |
| `gitlab` | 1.0 | 1.05 | 6/6 in 0.77 s, same title artefact as github |
| `stackoverflow` | 1.0 | 1.15 | 6/6, 0.34 s, 1.0 relevance — cheapest high-quality engine measured |
| `stackexchange` | 1.0 | 1.15 | 6/6, 0.32 s, 1.0 relevance |
| `npm` | 1.0 | 1.15 | 6/6, 0.40 s, 20 packages per probe |
| `crates` | 1.0 | 0.95 | 6/6 but 0.85 s, and upstream ranking returns unrelated crates for these queries |
| `dockerhub` | 1.0 | 1.05 | 6/6, 0.42 s, 1.0 relevance |
| `rubygems` | 1.0 | 0.80 | 4/6, 1.15 s, only 2–3 hits per answered probe |
| `packagist` | 1.0 | 0.95 | 4/6 but cheap (0.35 s), so the holes cost little |
| `nuget` | 1.0 | 0.85 | 3/6, 0.34 s — answers fast when it answers at all |
| `arxiv` | 1.0 | 0.95 | 6/6, 0.91 s, 0.7–1.0 relevance |
| `crossref` | 1.0 | 0.85 | 6/6 but 2.03 s median — the slowest engine that never failed |
| `pubmed` | 1.0 | 0.95 | 5/6, 0.45 s |
| `europepmc` | 1.0 | 0.95 | 5/6, 0.42 s |
| `openalex` | 1.0 | 0.95 | 6/6 at 1.0 relevance, but 1.38 s and one probe returned the same article three times |
| `lemmy` | 1.0 | 0.85 | 5/6 — one 4 s timeout, 1.38 s median |
| `dailymotion` | 1.0 | 0.95 | 6/6, 0.87 s, 0.6–1.0 relevance |
| `vimeo` | 1.0 | 0.50 | 2/6 — four 4 s timeouts against a 401-without-JWT API, 3.8 s median |
| `odysee` | 1.0 | 0.80 | 3/6, 0.50 s, 0–1 hits on the probes it answered |
| `itunes` | 1.0 | 0.90 | 4/6, 0.64 s, fuzzy matches (`Ubuntu 2.0` for *ubuntu 24.04*) |
| `itchio` | 1.0 | 1.05 | 6/6, 0.42 s, 29–54 hits from one ~120 kB page |
| `podcasts` | 1.0 | 1.05 | 6/6, 0.44 s (show-name titles score low on the proxy, which is expected) |
| `mediaccc` | 1.0 | 0.85 | 5/6, 1.26 s, German-language conference talks |
| `huggingface` | 1.0 | 0.75 | 2/6 — only the ML-flavoured probes match model ids; 0.26 s |
| `internet archive` | 1.0 | 0.95 | 6/6, 1.23 s, and one probe returned the same item twice |

Unchanged at 1.0 on purpose: `wikipedia`, `doi`, `openstreetmap`, `photon`, `radio browser`, `currency`, `timezone`.

The intent-gated engines (`doi`, `currency`, `timezone`) keep 1.0: their 0/6 is an
artefact of the probes, not of their behaviour — each one returns `(nil, nil)` and
makes no request when the query does not carry its intent, and when it does fire
its answer is authoritative (`doi` is the only engine that resolves an identifier).
The same logic keeps `radio browser` (station names), `openstreetmap` and `photon`
(place names) at 1.0, and keeps `wikipedia` at 1.0 despite 0.5 relevance: canonical
article titles are the right answers and the proxy cannot see them.

## 7. Engines that should ship disabled

These four answered nothing and, unlike the intent-gated engines, that is not the
queries' fault. `settings.yml` already ships eleven engines disabled for exactly the
failure modes below; these four belong in the same list.

| engine | evidence | what I would do |
|---|---|---|
| `brave` | 0/6 — *too many requests* ×3, then the breaker served *suspended* locally in ~2 ms. A direct `curl` of `https://search.brave.com/search?q=climate+change` answers 200 in 1.6 s, so the refusal is aimed at this client, and it burns ~0.4 s per probe before the breaker trips | `disabled: true`, with the note that it works through a residential proxy (as `startpage` already documents) |
| `openverse` | 0/6 — *access denied* ×3 then *suspended*; a direct `curl` of the same endpoint answers 200 in 1.9 s, so the API is up and the engine's client is being rejected | `disabled: true` |
| `deezer` | 0/6 with **no error at all**: `api.deezer.com/search` answers `{"data":[],"total":288}` for every query, including `q=jazz` (verified directly). The engine will never return a result and never report why | `disabled: true`; the API looks gated, not the parser |
| `zenodo` | 0/6 — three 4 s timeouts, then *suspended*; a direct call takes 4.08 s against `request_timeout: 4.0`. The endpoint is healthy but slower than the budget | `disabled: true`, or enable it only together with `timeout: 10.0` |

Two more deserve a settings note rather than a disable:

| engine | evidence | what I would do |
|---|---|---|
| `vimeo` | 2/6, four 4 s timeouts; `api.vimeo.com/search` answers 401 without the anonymous JWT the engine warms up, so a cold instance loses its first probes | `timeout: 8.0` (and pin `jwt:` if the instance searches videos often) |
| `crossref`, `mediaccc` | answered 6/6 and 5/6 but at 2.0 s and 1.3 s median — both already carry `timeout: 8.0`, which is the right call | leave as is |

`hackernews` and `lemmy` each lost one probe to a 4 s timeout (1.3–1.4 s median).
They are worth keeping enabled and watching: the 0.85 above prices the timeout
risk, not their relevance.

## 8. Limits of this audit

- **One machine, one network, one day.** A single desktop instance on one home
  connection (`windows/amd64`, no proxy, egress geo unmeasured), sampled once on
  2026-12-26. Every rejection above is a statement about *this* client on *this*
  network at *this* hour; `brave` and `openverse` in particular are bot gates
  that move.
- **One run per query.** No repeats, no confidence interval. A single 4 s timeout
  moves an engine's answered-rate by a sixth, and there is no retry to smooth it.
- **Six general probes.** They say nothing about `pubmed` answering a medical
  question, `npm` answering a package name, or `openstreetmap` answering a street.
  Engines whose domain the probes miss are scored on availability and latency only,
  and the intent-gated ones are excluded from the rubric entirely — but the notes
  columns exist because the rubric cannot carry that nuance.
- **The relevance proxy is crude**, as §1.4 says: it measures title token overlap,
  not usefulness. It systematically under-rates canonical titles (`wikipedia`),
  source hosts (`google images`), identifiers (`github`, `rubygems`) and non-English
  corpora (`mediaccc`), and it cannot see whether a snippet answers the question.
- **Latency is what the client waited**, which includes metasucherengine's own parse and merge
  for one engine, minus any cache (there is none for search). It is not the
  upstream's time: a 4 s figure is usually the configured timeout, not the server.
- **Four engines in flight.** Contention is real, if small: probes were 250 ms apart
  inside an engine and engines sharing a backend were serialised, but a shared
  uplink and a shared DNS resolver are still shared.
- **Page 1 only.** Paging, time-range filters and the image/video/news handlers were
  exercised only as far as those probes reach them.
- **Titles and counts only.** No snippet quality, no freshness, no duplicate analysis
  beyond what the notes mention (`openalex` repeats, `internet archive` replicas).
- **The corpus moves.** `deezer`'s empty array and `zenodo`'s 4 s may both look
  different next month; re-run before acting on a single line.

## 9. Reproduction

```sh
# build and run a copy of settings on a port nothing else uses
go build -o /tmp/metasucherengine-audit/metasucherengine-audit.exe ./cmd/metasucherengine
cp settings.yml /tmp/metasucherengine-audit/settings.yml
/tmp/metasucherengine-audit/metasucherengine-audit.exe -c /tmp/metasucherengine-audit/settings.yml -p 8895 -b 127.0.0.1

# the probes, one engine at a time
curl -s 'http://127.0.0.1:8895/search?q=rust%20ownership&engines=bing&format=json&language=en'
curl -s 'http://127.0.0.1:8895/config'      # the engine list this audit covers
```

The measuring script (Python 3, `urllib` only) lived in the OS temp directory,
wrote `results.jsonl` outside the repository, and was deleted when the audit
finished; the process was stopped and the temp directory removed. No repository
file other than this document was created or modified.

