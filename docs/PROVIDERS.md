# Providers, terms, and what happens when an engine blocks you

`settings.yml` carries 193 engine entries against 171 compiled adapters: 169
enabled, 24 disabled (`docs/ENGINES.md:3-6`). This document is about the step
before a search, the outgoing request to somebody else's server: what this code
does and what the providers do back to it. It is not legal advice, and the
licence carries no indemnity. **Enabling an engine is the operator's decision and
the operator's responsibility**; nothing in the binary reads a provider's terms,
and a green test says the parser works, not that you may call the endpoint.

## 1. Three kinds of engine

How an adapter gets its results decides how it breaks and who you owe something
to. Counted from `internal/engine/impl` and the `engine:` keys in `settings.yml`.

| Kind | Entries | Recognise it by | Fails when |
|---|---|---|---|
| Documented API, credential | 7 | constructor reads `api_key` / `app_id` / `base_url` and refuses the entry without it | key revoked, quota, plan change |
| Documented API, keyless | 128 | `encoding/json` or `encoding/xml`, no HTML helper | undocumented quota, empty `200` (`deezer`), per-IP budget (`marginalia`) |
| HTML search page | 59 | `engine.ParseHTML` / `engine.Find*` (`internal/engine/helpers.go:16-45`) | any markup change, bot wall, A/B test |
| Delegating adapter | 11 | reuses another parser: 9 `stackexchange` entries, `sepiasearch`, `hubble` | whatever the delegate breaks on |

The rows overlap: 12 adapters call an API and also parse a page for part of the
answer (`bilibili`, `hackernews`, `stackoverflow`, `zenodo`), so
135 + 59 - 12 + 11 = 193. Examples: `braveapi.go` (credential), `wikipedia.go`
and `crossref.go` (keyless JSON), `arxiv.go:98` (keyless Atom), `google.go`
(HTML).

An API breaks with an error you can read. A scraped page breaks silently, when a
`div` class is renamed on a Tuesday, and nothing was ever promised to you.

## 2. Provider terms, in plain language

- **Keyless does not mean permitted.** Anonymous endpoints still have an owner and
  terms. Some ask to be identified: `crates.go:20-34` names this project in its
  User-Agent, `crossref.go:100-104` sends `mailto:` if you set one,
  `wikidata.go:40-43` follows Wikimedia's robot policy.
- **A quota is the operator talking to you.** `core.go:26` records ten anonymous
  requests then HTTP 429; `github.go:19-23` records ten searches per minute per IP,
  arriving as 403. Back off, get a key, or drop the engine.
- **Scraping a search page is a different act from calling an API.** The page is
  built for a browser, and many operators prohibit automated clients in their
  terms. What follows is a wall (section 3) or a block (section 5). This project
  does not fetch an engine's `robots.txt`; it serves its own
  (`internal/web/server.go:116`), which disallows `/search`.
- **Requests look like a browser on purpose.** `outgoing.impersonate: chrome`
  (`settings.yml:82`) swaps the TLS ClientHello for a uTLS preset
  (`internal/netx/tls.go:1-24`): a wall is less likely to fire, but no challenge is
  answered, and it is a disguise. If that is unacceptable to a provider, disable
  that engine.

What this project does not do, and where that is visible:

| Not done | Where |
|---|---|
| Solving a CAPTCHA or proof-of-work | `classify` reports `CAPTCHA` and stops (`internal/search/search.go:689-712`); the ALTCHA and Anubis engines ship disabled |
| Bypassing a paywall or a login | no adapter logs in or submits a form; the cookies and tokens it sets are the provider's own anonymous ones (`google.go:103`, `yioop.go:55-57`, the vimeo JWT warm-up) |
| Retrying through a block | one request per engine per query (`runEngine`, `internal/search/search.go:405-472`) |
| Ignoring a 403/429 | both become `netx.ErrBlocked` (`internal/netx/client.go:112`, `244-255`) and count as a failure for the breaker |
| Hiding a failure | the engine lands in `unresponsive_engines`; all 312 audit responses were `200` while engines failed inside the document (`docs/ENGINES_QUALITY.md:44-58`) |

## 3. The 24 disabled engines

They are off because enabling them adds an entry to `unresponsive_engines` and
nothing else (`settings.yml:149-151`).

| Engine | `settings.yml` | Group | Why it ships off |
|---|---|---|---|
| `qwant` | 190 | walled | 403 from api.qwant.com, DataDome `error_code 50` |
| `yahoo` | 197 | walled | Akamai challenge that rejects Go's TLS fingerprint: 500 or connection reset |
| `mojeek` | 205 | walled | ALTCHA proof-of-work with a 16-byte key prefix |
| `startpage` | 213 | walled | Anubis proof-of-work on a bare connection; verified through a residential proxy with impersonation, 10 results |
| `pypi` | 393 | walled | Fastly JS "Client Challenge" for every client |
| `dblp` | 463 | walled | Anubis proof-of-work for scripted clients |
| `reddit` | 542 | walled | 403 from reddit.com/search.json to non-browser clients |
| `yandex` | 925 | walled | CAPTCHA wall, 302 `/showcaptchafast` |
| `baidu` | 911 | network | connect timeout; parser tested on an archived capture |
| `sogou` | 918 | network | connect timeout; parser tested on an archived capture |
| `1337x` | 933 | network | host unreachable; parser tested on an archived capture |
| `deezer` | 605 | network | `{"data":[],"total":N}` with HTTP 200 for every query: a silent hole the breaker cannot see |
| `semantic scholar` | 478 | network | keyless API answers 429 almost always from a shared egress |
| `openaire` | 511 | network | 4-10 s warm, up to 60 s cold; too slow for the default fan-out |
| `marginalia` | 706 | network | per-IP budget, then a silent hang for about ten minutes |
| `duckduckgo images` | 299 | yours | a per-query `vqd` token, which a single-request engine cannot mint |
| `brave api` | 835 | yours | `api_key` (Brave Search subscription token) |
| `exa` | 842 | yours | `api_key` |
| `wolfram alpha api` | 849 | yours | `app_id` |
| `youtube api` | 856 | yours | `api_key` with YouTube Data API v3 enabled |
| `searxng instance` | 863 | yours | `base_url` of an instance you may query |
| `torznab` | 870 | yours | `base_url` of an indexer plus its `api_key` |
| `elasticsearch` | 878 | yours | `base_url` and `index`; `api_key` optional |
| `wikidata` | 236 | none | no reason recorded; the adapter follows Wikimedia's robot policy and has no code-level gate, so read it as a default the maintainer chose |

`walled` is the provider's decision, `network` is about the machine that wrote the
catalogue (and may be false on yours), `yours` is work you must do first, and
`none` is the one entry whose reason was never written down.
`docs/ENGINES_QUALITY.md:505-528` proposes four more, judged on one network.

## 4. Keys and secrets

Seven entries need an operator-supplied value, and all seven already ship
`disabled: true`. **No enabled entry needs a credential**, which is why the
default instance works out of the box.

- A missing key is not fatal: the constructor errors (`braveapi.go:77-80` is the
  pattern; `exaapi.go:83`, `youtube_api.go:75`, `wolframalpha_api.go:80`,
  `torznab.go:80`, `searxng.go:71`, `elasticsearch.go:97`), the searcher logs
  `skipping engine` and carries on (`internal/search/search.go:89-92`).
- `env:NAME` is resolved for **proxy values only**, by `netx.ExpandProxy`
  (`internal/netx/proxy.go:195`): `outgoing.proxies`, every line of `proxy_file`,
  and a per-engine `proxies:` override. That is the supported way to keep proxy
  credentials out of the tree.
- Engine options are passed through verbatim (`config.EngineConfig.ExtraStr`,
  `internal/config/config.go:179`). An `env:` reference in `api_key`, `app_id`,
  `jwt` or `vqd` is **not** expanded: the provider would receive the literal
  string `env:SOMETHING`. Treat `settings.yml` itself as a secret - `chmod 600`,
  out of version control, keys rotated.
- Two options buy goodwill rather than access: `mailto:` on `crossref` and
  `user_agent:` on `crates` (section 2). Set them.

## 5. Blocked, rate-limited, or quietly empty

**Verdicts.** A failed engine is labelled in `unresponsive_engines`, on `/stats`
and `/stats/errors`, as one of `timeout`, `access denied` (403),
`too many requests` (429), `suspended` (the breaker answered locally), `CAPTCHA`,
`token required`, `engine error`, `unexpected crash` - mapped by `classify`
(`internal/search/search.go:689-712`). A `200` says nothing; the verdict does.

**Circuit breaker.** Three consecutive failures suspend an engine for
`ban_time_on_fail` (default 5 s); each further suspension doubles up to
`max_ban_time_on_fail` (120 s), with one half-open trial request
(`internal/suspension/suspension.go:3-9`, `127-160`). While suspended it costs
about 2 ms and reports `suspended` (`docs/ENGINES_QUALITY.md:121`).

**One request, one budget.** Up to 64 engines run at once
(`maxConcurrent`, `internal/search/search.go:31`). The per-engine timeout is the
query timeout, else the entry's `timeout:`, else `outgoing.request_timeout` - 3.0 s
in `settings.yml:72` against the built-in 4.0 s default - with
`max_request_timeout` as the ceiling for the query. Bodies are capped at 8 MiB
(`internal/netx/client.go:25`). A slow engine is a settings problem: `crossref`
and `openaire` carry `timeout:` for exactly that reason.

**Proxies and impersonation** are the two levers that move a wall, and neither
promises anything. Proxies are chosen per request (`round_robin`, `random`,
`least_used`) and one that fails three times is parked for 120 s; a 403/429 from
an engine does **not** count as a proxy failure, because the block is the engine's
policy towards that IP, not a broken tunnel (`ProxyReport` in
`internal/search/search.go`). `socks5h://` resolves DNS at the proxy.
`using_tor_proxy: true` sends everything through Tor and costs more engines than
it saves (`docs/CONFIGURATION.md`, the Tor recipe). Impersonation sets the TLS
fingerprint only - HTTP/2 framing and the CONNECT hop stay Go's
(`internal/netx/tls.go:15-21`) - which is why some walls still see the client.

**When an engine starts returning nothing**, in this order:

1. Read `/stats` and `/stats/errors`. A verdict means it fails loudly and the
   breaker will handle it; `metasucherengine_engine_*` keeps the history
   (`internal/web/metrics.go:95-142`).
2. `suspended` means the engine is fine and was failing a minute ago: fix the
   cause, do not raise the threshold.
3. `timeout` means give the entry its own `timeout:` before blaming the provider.
4. **No** verdict plus zero results means the endpoint answers a valid `200` with
   nothing in it - the `deezer` case. No code path can see that; only a direct
   `curl` of the URL in the adapter's header comment tells you whether the API is
   gated or the parser is stale.
5. Then take one of three actions: `disabled: true` with a reason, a proxy or key
   if the provider sells one, or a new endpoint if the old one moved.

The inbound limiter (`server.limiter`, off in `settings.yml:52`) protects your
instance from its clients, not the providers, who only see the outgoing pool.

## 6. Adding an engine safely

One adapter, one fixture, no shared file. The long version is `CONTRIBUTING.md`
sections 1-6; what matters to a provider:

1. **Pick the kind first.** A documented API is cheaper to maintain and easier to
   defend than a scraped page. If you must scrape, say so in the file header.
2. **One file**, `internal/engine/impl/<key>.go`, package `impl`,
   `// SPDX-License-Identifier: AGPL-3.0-or-later`, registering itself in `init()`
   with `engine.Register("<key>", ...)`. Nothing else needs an import.
3. **A fixture plus a test**: `testdata/<key>_results.html|json`, built through
   the registry, at least three results with a non-empty title and an absolute
   URL, one exact title and URL, and a comment saying how the fixture was
   obtained. 169 test files and 177 fixtures exist today; a parser without one is
   not mergeable.
4. **Expect `disabled: true`.** If the provider walls scripted clients, ship the
   parser disabled with a comment naming the wall (`settings.yml:149-151`). Do not
   invent success, and do not let a blocked engine look like a working one.
5. **Do not touch shared files** (`internal/engine/engine.go`, `helpers.go`,
   `internal/search`, `internal/config`, `settings.yml`, `go.mod`). The settings
   entry belongs in the pull request description, not the diff.
6. **Gate before you ship**: `gofmt -l`, `go vet ./...`, `go build ./...`,
   `go test ./... -count=1`; network tests sit behind `SERXNG_LIVE_TESTS=1`.

The decision to enable it afterwards is yours, and so is the traffic it sends.
See `docs/ENGINES.md` (catalogue), `docs/ENGINES_QUALITY.md` (measured latency and
relevance), `docs/CONFIGURATION.md` (the keys above), and `SECURITY.md` (why an
engine block is not a vulnerability).
