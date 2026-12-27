# Ranking

How MetaSearchEngine decides what the first result is. Two layers do the work:

1. **Merge score** (`internal/search/merge.go`) — how strongly the engines agree
   a page exists and how highly each of them ranked it.
2. **Relevance pass** (`internal/search/relevance.go`) — whether the page is
   actually an answer to *this* query.

Both layers are pure functions of the merged result, the configured engine
weights and the query. No network call, no model, no randomness: two identical
queries produce the same order, and the tests pin every number.

---

## 1. Merge score

```
weight = Π (engine.weight × engine.authority)   for every engine that returned the page
weight *= 1 + log2(len(positions))
score   = Σ weight / position                   (positions are 1-based)
```

`engine.weight` is the operator's knob (`settings.yml`); `engine.authority` is the
built-in tier. Agreement is logarithmic on purpose — see §3.

## 2. Relevance pass

The merge score is multiplied by three independent signals:

| Signal | Multiplier | Applies when |
|---|---|---|
| Query coverage | `0.7 + 0.5 × matched/total` → 0.7 … 1.2 | always; ×1.15 more when ≥70 % of the terms are in the title |
| No coverage at all | 0.35 | the page mentions none of the query terms |
| Host intent (dictionary) | 0.55 | host is a word-lookup site and the query has no definition intent |
| Host intent (archive) | 0.6 | host is a snapshot/mirror and the query does not ask for one |
| Freshness | 1.25 recent / 1.05 near / 0.85 stale / 0.92 undated | the query names a year (1990–2100) |

Query terms are the words of the query minus common stopwords (`best`, `for`,
`the`, …), with plurals and the four suffixes `-s`, `-es`, `-ed`, `-ing` folded so
`laptops` matches `laptop`. Matching looks at title, then URL, then snippet.

### Worked example

Query `best laptop 2025`, four results after merging:

| Result | Engines (positions) | Merge | Relevance | Final |
|---|---|---|---|---|
| laptopmag.com "best laptops 2025" | google (1) | 1.45 | coverage 1.2, fresh 1.25 | **2.18** |
| merriam-webster.com "Laptop Definition" | mwmbl, rightdao, fynd (1,1,1) | 0.5·0.6·0.55·2.585 = 0.43 | coverage 0.95, dictionary 0.55, undated 0.92 | 0.20 |
| news site, 2019 article | bing (2) | 1.35/2 = 0.68 | coverage 1.2, stale 0.85 | 0.69 |
| irrelevant page, no query words | google (6) | 1.45/6 = 0.24 | coverage 0.35 | 0.08 |

Three engines agreeing loses to one Google first place. That is the intended
behaviour: four small indexes agreeing on a dictionary page is not relevance.

## 3. Why agreement is damped

SearXNG multiplies by `len(positions)`. With 100 engines on, that turns consensus
into a vote: whichever page the largest number of *small* indexes happen to
return wins, regardless of their quality. `1 + log2(n)` keeps consensus as a
signal while bounding its power:

| Engines agreeing | SearXNG | Here |
|---|---|---|
| 1 | ×1 | ×1 |
| 2 | ×2 | ×2 |
| 3 | ×3 | ×2.58 |
| 4 | ×4 | ×3 |
| 8 | ×8 | ×4 |

## 4. Diversity

After ordering, a result from a host that already occupies
`search.results_per_domain` (default 2) slots inside the first
`search.results_per_page` (default 100) positions is demoted to just after that
window. Nothing is dropped — a site with ten good pages still has all ten, they
just do not fill page one.

## 5. Tuning

| Want | Do |
|---|---|
| Trust an engine more or less | `weight: 1.3` on its `settings.yml` entry (multiplies its authority tier) |
| Change a tier permanently | edit `authorityWeights` in `internal/search/relevance.go`; the tiers are documented and tested |
| More results from one site | raise `search.results_per_domain`, or `0` to disable |
| More results per response | raise `search.results_per_page` |
| Disable relevance entirely | not configurable by design — a build with the pass removed ranks like SearXNG, which is documented in §3 as the behaviour we deliberately left |

## 6. Known limits

- **No synonyms.** `golang` does not match `Go`. The coverage signal only folds
  inflections, so a page that answers the query without using its words is
  penalised 0.35 and has to win on engine position and authority instead.
- **No semantic reranker.** A cross-encoder over the top 50 would beat every rule
  here, and would cost a model, latency and memory. The rules exist to make that
  optional rather than load-bearing.
- **Authority tiers are hand-set.** They come from the per-engine measurements in
  [ENGINES_QUALITY.md](ENGINES_QUALITY.md) and are not learned. An engine that
  improves upstream keeps its tier until someone re-measures.
- **Host intent is a curated list.** Dictionary and archive hosts are enumerated;
  a new junk host needs an entry. The alternative (a classifier) is a dependency.

## 7. Evaluating a change

```bash
# depth, latency, and what the top of the page looks like
curl -s 'http://127.0.0.1:8888/search?q=best+laptop+2025&format=json' \
  | python -c 'import json,sys; d=json.load(sys.stdin); [print(round(r["score"],3), r["url"]) for r in d["results"][:10]]'
```

Watch three numbers in the top ten: unique hosts, how many results only one
engine returned, and whether the page answers the question. The tests in
`internal/search/relevance_test.go` pin the arithmetic; only this run tells you
whether the arithmetic is ranking the right thing.
