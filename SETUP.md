# Setup

Get a working instance in about two minutes, on your machine, no Docker, no
database.

---

## 1. Prerequisites

| Need | Version | Check |
|---|---|---|
| Go | 1.27 or newer | `go version` |
| Git | any | `git --version` |
| C compiler | **not needed** | the build is `CGO_ENABLED=0` |

Optional, only if you want to work on the docs/assets: Chrome or Edge (for
screenshots) and `ffmpeg` (for the GIFs).

---

## 2. Get the code

```bash
git clone https://github.com/codewith-aditya/MetaSearchEngine.git metasucherengine
cd metasucherengine
```

---

## 3. Build

```bash
# the binary is what you run; the module is `metasucherengine`
go build -o metasucherengine ./cmd/metasucherengine

# or, if you have make
make build
```

Cross-compile for a server:

```bash
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 \
  go build -trimpath -ldflags="-s -w" -o metasucherengine ./cmd/metasucherengine
```

---

## 4. Run

```bash
./metasucherengine -c settings.yml
# level=INFO msg="metasucherengine starting" addr=127.0.0.1:8888 engines=70 …
```

Open <http://127.0.0.1:8888> — or use the API:

```bash
curl -s 'http://127.0.0.1:8888/healthz'
curl -s 'http://127.0.0.1:8888/search?q=golang+generics&format=json' | head -40
curl -s 'http://127.0.0.1:8888/search?q=2%2B2&format=json' | jq '.answers'
```

Flags: `-c` settings path · `-p` port · `-b` bind address · `-d` debug logs ·
`-version`.

---

## 5. Verify your setup

```bash
go build ./...          # compiles
go vet ./...            # no static findings
gofmt -l .              # prints nothing
go test ./...           # 816 tests, offline
```

All four must be clean before you send a patch. The same commands run in CI
(plus `-race`, which needs CGO and a C compiler).

---

## 6. First configuration

The shipped `settings.yml` binds `127.0.0.1:8888`, enables 70 engines and leaves
the limiter off — correct for local use.

Minimal file if you want to start from scratch:

```yaml
server:
  port: 8888
  bind_address: "127.0.0.1"

search:
  safe_search: 0
  autocomplete: "duckduckgo"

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

Everything else: [docs/CONFIGURATION.md](docs/CONFIGURATION.md).

---

## 7. Optional: Docker

```bash
docker build -t metasucherengine .
docker run --rm -p 8888:8888 -e METASUCHERENGINE_BIND_ADDRESS=0.0.0.0 metasucherengine
```

The image runs as uid 1000 with a `/healthz` healthcheck. Production notes:
[docs/DEPLOYMENT.md](docs/DEPLOYMENT.md).

---

## 8. Common first-run issues

| Symptom | Cause and fix |
|---|---|
| `listen tcp 127.0.0.1:8888: bind: address already in use` | another instance is running; use `-p 8899`, or stop it |
| `level=WARN server.secret_key is not set` | harmless locally; set `server.secret_key` (or `METASUCHERENGINE_SECRET_KEY`) for stable cookies and link tokens |
| many engines `unresponsive` | your network/IP is blocked by those engines; check `/stats/errors`. A proxy plus `outgoing.impersonate: chrome` helps |
| `403` on `/metrics` or `/image` | those features are disabled by config (`general.enable_metrics`, `server.image_proxy`) |
| tests fail only in one package | run `go test ./<pkg> -run TestName -v`; fixtures are in `internal/engine/impl/testdata` |

---

## 9. Next steps

| If you want to… | Read |
|---|---|
| understand the design | [ARCHITECTURE.md](ARCHITECTURE.md) |
| add an engine | [CONTRIBUTING.md](CONTRIBUTING.md) §engine |
| configure proxies, plugins, traits | [docs/CONFIGURATION.md](docs/CONFIGURATION.md) |
| deploy on a server | [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) |
| know what is missing vs SearXNG | [PORTING.md](PORTING.md) |
| work on this repo with an AI agent | [AGENTS.md](AGENTS.md) |
