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

## 2. Same engines — the software compared like-for-like

To isolate software overhead, both instances were restricted to the five engines
that answered **both**: `wikipedia`, `hackernews`, `stackoverflow`, `github`,
`arxiv`. 3 queries × 3 rounds = 9 requests per instance.

| Metric | MetaSearchEngine | SearXNG |
|---|---|---|
| Median latency | **0.57 s** | 0.70 s |
| p95 latency | **0.66 s** | 1.06 s |
| Mean results per query | 59 | **80** |
| Mean engines answering | 5.0 | 4.0 |

On identical work this instance is **19 % faster at the median** and **38 %
faster at p95**, with one more engine answering. SearXNG returned more results
per query here because it pages each engine deeper (20 hits per engine against
10–20 here), which is a configuration choice, not a speed difference.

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
- **One machine, one network, one day.** Engine behaviour changes hourly and a
  residential IP is treated differently from a datacenter IP. Re-run
  `scripts/bench.py` on your own network before quoting any of this.
- **Not measured**: concurrency (both dev servers serialise differently),
  memory under sustained load, and TLS handshake cost per engine, which would
  need packet capture to attribute.
