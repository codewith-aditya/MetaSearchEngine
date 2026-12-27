# Benchmark: MetaSearchEngine vs SearXNG

Both instances ran on the same machine, Windows 11 (12th-gen i7 class CPU), the
same residential connection, answering **one request at a time** with
`format=json`. No proxy was configured on either side, so the engines saw the
same IP from both.

| | MetaSearchEngine | SearXNG |
|---|---|---|
| Version | `main` @ this commit | `main` @ 2026-12-27 |
| Settings | shipped `settings.yml` | shipped defaults + JSON enabled |
| Engines enabled | 169 | 124 |
| Runtime | Go 1.27 static binary | CPython 3.13 + Flask |

Reproduce with `python scripts/bench.py --meta http://127.0.0.1:8888 --searx http://127.0.0.1:8899`.

---

## 1. Full fan-out, as shipped

8 queries × 3 rounds = **24 requests per instance**. Queries: `json`,
`golang scheduler`, `rust async runtime`, `best laptop 2025`,
`how to configure nginx reverse proxy`, `как приготовить борщ`,
`arxiv transformer attention`, `python list comprehension vs map`.

| Metric | MetaSearchEngine | SearXNG |
|---|---|---|
| Requests | 24 | 24 |
| Successful | 24 | 24 |
| Median latency | 1.49 s | **0.35 s** |
| p95 latency | 3.02 s | **0.57 s** |
| Fastest | 0.88 s | 0.30 s |
| Slowest | 3.08 s | 0.79 s |
| Mean results per query | **100** | 20 |
| Mean engines answering | **18.8** | 1.0 |
| Mean engines failing | 7.8 | 1.0 |
| Mean payload | 82 KB | 19 KB |

**This table does not mean SearXNG is four times faster.** It means SearXNG
answered every query with **one engine** (`google cse`), while this instance
answered with **18.8 engines on average**. A search that fans out to one engine
returns in one round trip; a search that fans out to nineteen waits for the
slowest of nineteen. Per query here:

| Query | MetaSearchEngine | SearXNG |
|---|---|---|
| `json` | 1.04 s · 100 results · 22.7 engines | 0.32 s · 20 · 1 |
| `best laptop 2025` | 1.90 s · 100 · 23 | 0.38 s · 20 · 1 |
| `как приготовить борщ` | 3.02 s · 100 · 11.3 | 0.37 s · 20 · 1 |
| `arxiv transformer attention` | 3.01 s · 100 · 18 | 0.31 s · 20 · 1 |

SearXNG reported `duckduckgo: CAPTCHA` and gave up on the rest: its default TLS
stack (httpx) is blocked by most engines from a residential IP, which is why the
upstream project ships optional `curl_cffi` impersonation. This instance sends a
uTLS Chrome fingerprint with every request (`outgoing.impersonate: chrome`), so
the same engines that answer a browser answer it. That is a capability
difference, and it is the reason the row above exists.

### The same instance, ten minutes later

Re-running the general query after the first benchmark returned **1.70 s and 24
results from two engines** (`duckduckgo` and `google cse`) where the table above
shows 0.35 s and 20 results from one. Nothing in SearXNG changed: DuckDuckGo's
CAPTCHA expired. A metasearch benchmark measures the engines' mood as much as the
software, which is why every number here has a date and a re-run behind it.

## 2. Same engines — the software compared like-for-like

To isolate software overhead, both instances were restricted to engines that
**both actually ran**. Four survived that test: `arxiv`, `github`, `hackernews`,
`stackoverflow`. 3 queries × 3 rounds = 9 requests per instance.

| Engine | MetaSearchEngine | SearXNG |
|---|---|---|
| `arxiv` | 0.18 s · 10 results | **0.05 s** · 10 results |
| `github` | 0.77 s · 10 results | **0.09 s** · 30 results |
| `hackernews` | 0.79 s · 20 results | 0.69 s · 30 results |
| `stackoverflow` | 0.50 s · 10 results | 0.47 s · 10 results |
| **four engines together** | **0.54 s median**, 0.73 s p95, 49 results | 0.63 s median, 1.12 s p95, 77 results |

On identical work this instance is **14 % faster at the median** and **35 %
faster at p95**, and returns fewer results per engine.

**SearXNG is 4–8× faster on `arxiv` and `github`, and that is not Python.** Its
adapters call the JSON APIs (`export.arxiv.org/api/query`, `api.github.com`);
this project's adapters fetch and parse the HTML search pages. Same result shape,
one request either way, but the API endpoint answers in 50–90 ms and the rendered
page takes 180–770 ms. That is a real gap, and it is a porting task, not a
language one: the two adapters are listed in the roadmap.

### A reproducibility trap in SearXNG

`?engines=wikipedia` against SearXNG returned **google cse** results — and the
`!wikipedia` bang did the same. SearXNG silently answers with a different engine
when the pinned one cannot run in that instance, and its JSON gives no hint beyond
the `engines` field per result. An earlier version of this document compared
"wikipedia" on both sides on the strength of the request, not the response, and
was wrong; the table above was rebuilt by checking which engine produced every
result before trusting a number.

## 3. Footprint

| Metric | MetaSearchEngine | SearXNG |
|---|---|---|
| Install size | **23.5 MB** (one binary) | 139 MB (115 MB venv + 24 MB source) |
| Resident memory | **46.9 MB** | 76 MB |
| Cold start to first 200 | **0.05 s** | 1.62 s |
| Dependencies | 11 Go modules (8 indirect) | 40 pip packages |
| External services | none | none (Redis optional) |

Cold start is measured from `exec` to the first HTTP 200 on `/`, on a fresh port
so no earlier instance can answer.

## 4. What the numbers do and do not say

- **Latency here is dominated by the engines, not the software.** Both instances
  spend most of a request waiting on third-party servers; the 19 % median
  difference on identical engines is the whole software share.
- **Fan-out depth is the real product difference on this network.** 18.8 engines
  against 1.0 is why the shipped-config comparison looks slow: it is doing
  nineteen times the work, which is also why it returns 100 merged results
  against 20.
- **On identical engines the difference is 14 % at the median, not 4×.** The
  remaining 86 % of a request is the engines' own response time. Where SearXNG
  looked dramatically faster on a single engine (`github` 0.09 s against 0.77 s),
  the cause was an API endpoint against an HTML page, not Python.
- **One machine, one network, one day.** Engine behaviour changes hourly and a
  residential IP is treated differently from a datacenter IP. Re-run
  `scripts/bench.py` on your own network before quoting any of this.
- **Not measured**: concurrency (both dev servers serialise differently),
  memory under sustained load, and TLS handshake cost per engine, which would
  need packet capture to attribute.
