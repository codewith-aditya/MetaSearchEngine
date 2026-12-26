<!--
Thanks for the pull request. The sections below are the review checklist we
actually use; deleting a section that applies to your change costs a review
round. Keep it to one concern per PR: one engine, or one bug, or one helper —
see CONTRIBUTING.md.
-->

## What this changes

<!-- One paragraph: what was wrong or missing, and what the change does. -->

## Kind of change

- [ ] New engine port (`internal/engine/impl/<key>.go`)
- [ ] Parser fix in an existing engine
- [ ] Bug fix in a shared package (`search`, `netx`, `web`, `config`, `prefs`, `limiter`, `i18n`, `plugin`, …)
- [ ] Documentation only
- [ ] Build, CI or packaging

## Engine ports: the six steps

Skip this block if the PR touches no engine. Tick only what you actually did —
an unticked box is a question, an invented tick is a rejection.

1. [ ] **File location** — new file `internal/engine/impl/<key>.go`, `package impl`, no other file needed an import (`cmd/metasucherengine/engines.go` blank-imports the package).
2. [ ] **Registration** — `init()` + `engine.Register("<key>", …)` with an `engine.NewBase(cfg, engine.Info{…})`; the key is unique (`grep 'engine.Register("' internal/engine/impl/*.go`) and the shortcut does not collide with another engine.
3. [ ] **Request / Response** — `Request` builds the call through `netx` only (no direct `net/http`, no `Accept-Encoding` header), returns `(nil, nil)` to opt out; `Response` parses through the `engine` helpers, returns an error for a bot wall/CAPTCHA instead of an empty list.
4. [ ] **Fixture test** — `internal/engine/impl/<key>_test.go` + `testdata/<key>_results.*`, asserting **at least three** results with non-empty title, URL and snippet, plus one exact URL/title from the fixture. The fixture's provenance is stated in a comment.
5. [ ] **Full run** — `gofmt -l` clean, `go vet ./...`, `go build ./...`, `go test ./... -count=1` all green (paste the output below).
6. [ ] **Settings entry** — pasted below for the maintainer to add; this PR does not edit `settings.yml`.

```yaml
# settings entry for the new engine
  - name:
    engine:
    shortcut:
    categories: []
    paging: false
    # weight: 1.0
    # timeout: 4
    # disabled: true
```

Upstream reference (SearXNG module and version/date of the page you ported):
<!-- searx/engines/<name>.py as of YYYY-MM-DD -->

## Tests

```
$ gofmt -l $(go list -f '{{.Dir}}' ./...)

$ go vet ./...
$ go build ./...
$ go test ./... -count=1
```

<!-- Paste the real output, including the run summary. A skipped suite
(`ok … [no test files]` / `-short` / "all cached") is not a test run. -->

## Shared files

- [ ] No shared file was edited to make this change fit. (`engine.go`, `helpers.go`, `netx`, `models`, `config`, `search`, `web`, `settings.yml`, `go.mod`/`go.sum`, other engines.)
- [ ] If a shared change *is* required, it is described here as a request, with the reason:

<!-- none -->

## UI changes

<!-- Screenshots or a short description for template, CSS or route changes;
     include the dark theme and a narrow viewport if the change is visual. -->

## Licence and sign-off

- [ ] New files start with `// SPDX-License-Identifier: AGPL-3.0-or-later` (or the change is a file that already carries its licence).
- [ ] I contribute this under AGPL-3.0-or-later and every commit carries a DCO `Signed-off-by:` line (`git commit -s`).
