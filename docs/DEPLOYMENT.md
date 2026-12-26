# Deployment

One binary, one YAML file, no database, no runtime dependencies. This guide
covers the three deployment shapes that make sense: plain systemd, Docker, and
behind a reverse proxy.

---

## Build

```bash
go build -trimpath -ldflags="-s -w" -o metasucherengine ./cmd/metasucherengine
# cross-compile
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o metasucherengine ./cmd/metasucherengine
```

No CGO, no external files needed at runtime: templates, CSS and default
behaviour are embedded. You need `settings.yml` next to the binary (or pass `-c`).

---

## systemd (recommended for a VPS)

```ini
# /etc/systemd/system/metasucherengine.service
[Unit]
Description=MetaSearchEngine
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=metasucherengine
Group=metasucherengine
WorkingDirectory=/opt/metasucherengine
ExecStart=/opt/metasucherengine/metasucherengine -c /etc/metasucherengine/settings.yml
Environment=METASUCHERENGINE_SECRET_KEY=change-me
EnvironmentFile=-/etc/metasucherengine/proxy.env
Restart=on-failure
RestartSec=3
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths=/opt/metasucherengine
AmbientCapabilities=
CapabilityBoundingSet=
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
```

```bash
sudo useradd --system --home /opt/metasucherengine --shell /usr/sbin/nologin metasucherengine
sudo install -d -o metasucherengine -g metasucherengine /opt/metasucherengine /etc/metasucherengine
sudo systemctl daemon-reload && sudo systemctl enable --now metasucherengine
curl -s http://127.0.0.1:8888/healthz
```

The unit is hardened on purpose: no home, read-only filesystem except the
working directory, no new privileges, no capabilities.

---

## Docker

```bash
docker build -t metasucherengine .
docker run -d --name search \
  -p 127.0.0.1:8888:8888 \
  -e METASUCHERENGINE_BIND_ADDRESS=0.0.0.0 \
  -e METASUCHERENGINE_SECRET_KEY=change-me \
  -v "$PWD/settings.yml:/etc/metasucherengine/settings.yml:ro" \
  metasucherengine
```

The image is multi-stage (build from `golang:*-alpine`, runtime `alpine`), runs
as uid 1000, and has a `HEALTHCHECK` against `/healthz`. The shipped settings
bind `127.0.0.1`, so set `METASUCHERENGINE_BIND_ADDRESS=0.0.0.0` inside a
container or nothing outside the namespace can reach it.

Compose sketch:

```yaml
services:
  search:
    image: metasucherengine
    restart: unless-stopped
    environment:
      METASUCHERENGINE_BIND_ADDRESS: 0.0.0.0
      METASUCHERENGINE_SECRET_KEY: ${SEARCH_SECRET}
      METASUCHERENGINE_PROXY_URL: ${PROXY_URL}
    volumes:
      - ./settings.yml:/etc/metasucherengine/settings.yml:ro
    ports:
      - "127.0.0.1:8888:8888"
```

---

## Behind nginx

```nginx
server {
    listen 443 ssl http2;
    server_name search.example.org;

    ssl_certificate     /etc/letsencrypt/live/search.example.org/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/search.example.org/privkey.pem;

    # do not let a slow client hold a search open
    proxy_read_timeout 30s;
    client_max_body_size 16k;

    location / {
        proxy_pass         http://127.0.0.1:8888;
        proxy_http_version 1.1;
        proxy_set_header   Host              $host;
        proxy_set_header   X-Forwarded-For   $proxy_add_x_forwarded_for;
        proxy_set_header   X-Forwarded-Proto $scheme;
        proxy_set_header   Connection        "";
    }
}
```

Then in `settings.yml`:

```yaml
server:
  base_url: "https://search.example.org"
  limiter: true
  trusted_proxies: ["127.0.0.1/32"]
```

`trusted_proxies` matters: without it every request looks like it comes from the
proxy and the limiter throttles everyone as one client.

### Caddy

```caddy
search.example.org {
    reverse_proxy 127.0.0.1:8888
}
```

Caddy sets `X-Forwarded-For`/`X-Forwarded-Proto` for you; still list the proxy
address in `trusted_proxies`.

---

## TLS

Terminate TLS at the reverse proxy (recommended). The binary itself does not
implement ACME or serve TLS, so do not expose port 8888 directly to the
internet. If you must test over HTTPS without a proxy, put it behind something
like `stunnel`, and keep `server.base_url` set so links and feeds are absolute.

---

## Monitoring

| Endpoint | Use |
|---|---|
| `GET /healthz` | liveness (`{"status":"ok"}`), fast, exempt from the limiter |
| `GET /metrics` | Prometheus scrape (22 families). Exempt from the limiter |
| `GET /stats` | JSON counters, breaker, proxy pool, traits |
| `GET /stats/errors` | which engines fail and why |

Prometheus scrape config:

```yaml
scrape_configs:
  - job_name: metasucherengine
    static_configs:
      - targets: ["127.0.0.1:8888"]
```

Alert on the useful ones:

```promql
# an engine stuck suspended for more than 15 minutes
metasucherengine_engine_suspended == 1
# no successful query in 10 minutes on a busy instance
rate(metasucherengine_queries_total[10m]) == 0
# limiter is rejecting a lot
rate(metasucherengine_limiter_blocked_total[5m]) > 1
```

---

## Upgrades

1. Build or pull the new binary.
2. Keep `settings.yml` — engine names and keys are stable; unknown keys are
   ignored, so an older file keeps working.
3. Replace the binary, `systemctl restart metasucherengine`.
4. Check `/healthz`, then `/stats/errors` for new failures.

There is **no state to migrate**: counters and breaker state are in memory and
reset on restart, the preferences cookie is signed with `server.secret_key`
(keep it stable or every visitor is logged out).

---

## Capacity

- One binary uses tens of MB at idle; the limiter and proxy state are bounded by
  configuration, not by traffic history.
- A query costs one goroutine per engine (max 16 in flight) and one HTTP round
  trip per engine. The engine budget is the real limit, not CPU.
- Running several instances behind a load balancer is safe, but each has its own
  in-memory counters and limiter buckets — for a shared limiter you would need a
  shared store, which this project deliberately does not require.

---

## Troubleshooting

| Symptom | Check |
|---|---|
| `429` from your own instance | `server.limiter` is on and you are behind a proxy without `trusted_proxies`; or the bot gate rejects a tool UA on a document request (API clients should use `format=json`) |
| many engines `unresponsive` | `/stats/errors`; often datacenter IP reputation. A proxy plus `impersonate: chrome` helps |
| everything `timeout` after enabling proxies | proxy dead: `/stats` shows `cooling_down`; check `proxy_bytes` growing and `last_error` |
| `listen: address already in use` | another instance is running; `netstat -ano | findstr :8888` (Windows) or `ss -ltnp` |
| `/metrics` returns 404 | `general.enable_metrics: false` |
| `/image` returns 404 | `server.image_proxy: false` (default) |
| browser has no search suggestions | `search.autocomplete` empty, or the query is shorter than `autocomplete_min` |
| preferences do not stick | `server.secret_key` changed, or cookies blocked; `/clear_cookies` then save again |

Logs are structured (`slog`); set `general.debug: true` (or `-d`) to see one line
per request and per engine failure.
