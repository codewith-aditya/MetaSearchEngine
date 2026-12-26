# AGENTS.md

Instructions for AI coding agents (and humans who like checklists) working in
this repository. Read this file before touching code.

---

## Read order

1. `ARCHITECTURE.md` — contracts: `engine.Engine`, `netx`, `search`, `web`.
2. `PORTING.md` — what is ported, partial or missing (do not re-implement what
   exists; do not claim what is missing).
3. `docs/CONFIGURATION.md` — every settings key.
4. `CONTRIBUTING.md` — the engine recipe and review rules.

---

## Commands

```bash
go build ./...                       # compile
go vet ./...                         # static checks
gofmt -l .                           # must print nothing
go test ./...                        # 816 tests, offline
go test ./internal/engine/impl -run 'TestNpm' -count=1 -v   # one engine
go build -o metasucherengine ./cmd/metasucherengine
./metasucherengine -c settings.yml   # 127.0.0.1:8888
```

Optional: `SERXNG_LIVE_TESTS=1 go test ./...` runs the network-dependent tests.
CI adds `go test -race`, which requires CGO and a C compiler.

---

## Layout

```
cmd/metasucherengine     flags, logging, graceful shutdown, engine diagnostics
internal/models          SearchQuery, Result, Response, categories
internal/config          settings.yml -> typed config, engine entries, env
internal/netx            HTTP pool, proxies, uTLS impersonation, error classes
internal/query           bang / language / time-range parsing
internal/engine          Engine contract, registry, Base, XPath helpers
internal/engine/impl     one self-registering file per engine (+ testdata)
internal/engine/traits   language/region tables + runtime overlay
internal/search          fan-out, merge, score, order, stats, suspension glue
internal/suspension      circuit breaker per engine
internal/plugin          answer plugins (calculator, units, hash, ...)
internal/plugins         URL post-processing (trackers, redirects)
internal/web             routes, formats, templates, middleware
internal/i18n            20 locales, plural rules, number/date formats
internal/prefs           signed preference cookie
internal/bangs           external bang table
internal/suggest         suggestion fan-out, cache, singleflight
internal/scheduler       traits refresh loop
internal/limiter         token bucket, bot gate, link tokens
internal/imgproxy        SSRF-hardened image fetcher
internal/version         build identity (ldflags target)
```

---

## Hard rules

1. **Never edit a shared file to make one engine fit.** Shared files are
   `internal/engine/engine.go`, `internal/engine/helpers.go`, everything in
   `internal/models`, `internal/search`, `internal/config`, `internal/web`
   (except adding a route line for a new handler), `settings.yml`, `go.mod`,
   `go.sum`. If a helper is missing, report it; do not fork the contract.
2. **No new dependencies** without a written reason in the PR. The project has
   three (`htmlquery`/`xpath`, `uTLS`, `yaml.v3`) and wants to keep it that way.
3. **Every engine needs a fixture and a test.** Save one real response under
   `internal/engine/impl/testdata/<key>.html|json` and assert at least three
   results with non-empty title and absolute URL. A parser without a fixture is
   not mergeable.
4. **Do not invent success.** If an endpoint blocks you, say so in the PR and in
   the code comment; a disabled engine with a reason beats a parser that returns
   nothing.
5. **No secrets in the tree.** Proxy credentials, API keys and tokens go through
   `env:NAME` references only. Never log a full proxy URL; `netx.DisplayProxy`
   exists for that.
6. **Licence and DCO.** AGPL-3.0-or-later; new files start with
   `// SPDX-License-Identifier: AGPL-3.0-or-later`. Commits are signed off
   (`git commit -s`).
7. **One engine (or one locale, or one plugin) per pull request.**
8. **Do not commit generated binaries, screenshots from other projects, or
   testdata larger than ~250 KB.** Trim captures; say what you trimmed.

---

## Adding an engine (short version)

1. `internal/engine/impl/<key>.go`, package `impl`.
2. `init()` → `engine.Register("<key>", factory)` with `engine.NewBase`.
3. Implement `Request` (build URL/form/cookies) and `Response` (parse).
4. Fixture + test as in rule 3.
5. Add the `settings.yml` entry; the `engine:` value must equal the key.
6. Run the four commands above.

Long version: `CONTRIBUTING.md` and `ARCHITECTURE.md` §16.

## Adding a locale

One map of 78 keys in `internal/i18n/catalog*.go` plus one registration line.
The parity tests fail until the key set and format verbs match English.

## Adding a route

Handler in its own file under `internal/web/`; one `mux.HandleFunc` line in
`internal/web/server.go`; a test through `srv.Handler()`. Do not touch
`renderNamed`'s signature.

---

## Definition of done

- `go build ./...`, `go vet ./...`, `gofmt -l .` clean, `go test ./...` green.
- New behaviour has a test that would fail if the behaviour were removed.
- Docs updated where they would otherwise lie: `README.md` (features/limits),
  `docs/API.md` (routes), `docs/CONFIGURATION.md` (keys), `docs/ENGINES.md`
  (catalogue), `PORTING.md` (module status).
- No accidental secrets, binaries or oversized fixtures in the diff.

---

## Style

- Errors: wrap with context (`fmt.Errorf("engine %q: %w", name, err)`), no
  panics outside `init`.
- Concurrency: one goroutine per unit of work, bounded by a semaphore; document
  ownership of any map with a mutex.
- Comments explain **why**, not what; no commented-out code.
- Tests are table-driven where it helps, and never depend on the network unless
  they are gated by `SERXNG_LIVE_TESTS=1`.
