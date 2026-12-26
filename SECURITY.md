# Security policy

MetaSearchEngine is a metasearch front end: it accepts query strings from strangers and
makes outbound HTTP requests on their behalf. That shape is the whole threat
model, and the four places where it can go wrong are written out below. If you
think you have found a way to make one of them happen, please tell us privately
before it is a blog post.

## Reporting a vulnerability

**Use GitHub's private security advisories, not a public issue.**

1. Open the repository on GitHub, go to the **Security** tab.
2. Choose **Advisories** → **Report a vulnerability** (this creates a private
   draft advisory that only the maintainers can see).
3. If advisories are unavailable to you, open a normal issue that contains
   *nothing but* the sentence "security report — I need a private channel" and
   wait for a maintainer to reach out. Do not describe the bug there.

Please include:

- the output of `metasucherengine -version` (it prints version, Go version, OS and arch),
  plus the tag or commit you built from;
- how the instance is configured for the affected path: `server.limiter`,
  `server.image_proxy`, `server.trusted_proxies`, whether `server.secret_key` is
  set, and whether proxies are configured (say *that* they are, never paste
  credentials);
- a minimal reproduction — ideally a `curl` command against a local instance —
  and what you expected instead;
- the impact you believe it has, and whether you want to be credited.

## What to expect

This is a volunteer project. Our commitment is **best effort, in good faith**:

- no bounty, no paid triage, no SLA;
- we aim to acknowledge a report within about a week and to say within two weeks
  whether we consider it a vulnerability, but we will not pretend to guarantee
  either date;
- a confirmed issue gets a fix on `main`, a patch tag, and a published advisory
  that credits you unless you ask otherwise;
- we prefer coordinated disclosure and will ask for 90 days by default; if a fix
  ships sooner we will publish as soon as it is out.

If you need a guaranteed response time or a bounty, this is not the project for
it — please still report, but plan around best effort.

## Supported versions

| Version | Supported | Notes |
|---|---|---|
| `0.1.x` (current: `0.1.0`) | yes | fixes land on `main` and in the next `0.1.x` tag |
| anything older | no | there is nothing older than `0.1.0` yet |
| `main` between tags | best effort | development branch, may be mid-change |

Only builds from this repository are supported. If you run a fork or a patched
build, you are the maintainer of that build: AGPL-3.0-or-later section 13 also
means you must offer its source to the users of your instance. A bug introduced
by a local patch is not a metasucherengine vulnerability, though we are happy to hear
about it in a normal issue.

There are no backports to unmaintained tags; take the newest `0.1.x`.

## Threat model

The interesting attack surface is small on purpose: no database, no user
accounts, no uploads, no server-side template rendering of user text, one
embedded stylesheet, and a single YAML file read at start-up. What remains is
the outbound direction — the server acting on a stranger's input — and the
limiter that keeps it from being used as a free proxy for someone else.

### 1. SSRF through the image proxy

`GET /image?url=` (`internal/imgproxy`) fetches a remote image so a reader does
not hand a third-party host their address. The `url` parameter is hostile input.
The checks, in the order they happen:

- scheme must be `http` or `https`; credentials in the URL are refused; the port
  must be 80 or 443;
- every address the host resolves to must be public unicast, with an explicit
  list for the IPv4 ranges `net.IP`'s predicates miss;
- the dialer re-checks the address of the socket it is about to open, so a name
  that answers differently the second time (DNS rebinding) still cannot reach a
  private address;
- redirects are validated hop by hop, up to five, because `302 →
  http://127.0.0.1/` is the cheapest way around a check that only inspects the
  URL the client typed;
- the response must be one of the allowed image media types (declared type, not
  the file extension), and the body is capped at 5 MiB with a 5 s budget;
- an optional `AllowedHosts` list narrows it further.

**In scope:** any input that makes the server connect to a loopback, private,
link-local, unique-local or otherwise non-public address, or to a port other
than 80/443; a redirect, `Location`, HTML meta refresh or DNS answer that lands
in a blocked range; relaying a non-image type; bypassing the byte cap or the
timeout; a panic or unbounded allocation from a malformed body or header.

**Out of scope:** the proxy existing as a way to fetch *public* images (that is
its job), the content of the images themselves (bytes are relayed, never
decoded), and any behaviour when `server.image_proxy` is left `false`, which is
the shipped default and does not expose the route.

### 2. Limiter bypass

`internal/limiter` is a per-client token bucket (burst + refill rate), a hard
per-window cap, optional browser-likeness heuristics, and an optional
`X-API-Key` / `Authorization: Bearer` exemption. `X-Forwarded-For` is believed
**only** for addresses inside `server.trusted_proxies`; with the default empty
list the header is ignored and the socket address is used. Client state is
LRU-bounded on purpose, so a flood of addresses cannot grow memory without
bound.

**In scope:** getting searches without paying for them — spoofing a trusted
address, a refill or window arithmetic error that grants more than the
configured rate, an eviction pattern that resets a live bucket, a forged or
confused API-key comparison, or a route that is reachable but never consults the
gate (say a format or endpoint added later).

**Not a vulnerability:** distributing requests across many real addresses (that
is what a rate limit is for), the deliberate API-key exemption, or the cost of a
single expensive query.

**Deployment mistake we will still document:** a `trusted_proxies` entry that
contains a range you do not control is equivalent to publishing "set any
`X-Forwarded-For` you like". If the code makes that mistake easy to miss, that
is worth a report; if a deployment makes it, that is a deployment bug.

### 3. Token forgery

Two independent token formats exist, deliberately with different keys' worth of
consequences:

- **Preferences cookie** (`internal/prefs`): a versioned JSON payload plus a
  truncated HMAC-SHA256, `payload.signature`, verified with `hmac.Equal` (no
  early-exit comparison). A forged cookie must not be able to escalate beyond
  UI preferences — if it can reach anything else, that is a bug.
- **Limiter link tokens** (`internal/limiter/tokens.go`):
  `base64url(payload) "." base64url(hmacSHA256(payload))`, where the payload
  carries an expiry and is bound to the client address; TTL is 24 h by default
  and input longer than `MaxTokenLength` (512) is rejected before any parsing.

**In scope:** accepting a token whose signature does not match, a token minted
for another address, an expired token, or an unsigned/empty token; any path
where a token's payload is trusted before the MAC is verified; a timing side
channel in the comparison; using the preferences secret where the limiter secret
is meant (or the reverse); deriving one secret from the other.

**Known and documented, not a vulnerability by itself:** with
`server.secret_key` unset (or left at the shipped placeholder
`change-me-in-production`, which is treated as unset), both secrets are derived
from the host name and the settings path — stable across restarts, but not
secret from anyone who can guess them. The server warns about this at start-up.
Reports about the derivation being predictable in a specific deployment are
welcome, but the fix for it is "set the key", and that is documented in
`settings.yml`, `ARCHITECTURE.md` and the start-up warning.

### 4. Proxy credential leaks

Outbound proxies carry credentials, and those credentials are the one secret
that can turn an SSRF or a log scrape into real money. Therefore:

- `settings.yml` may hold `env:NAME` instead of a literal URL, so credentials
  live in the environment;
- proxy entries carry a redacted `Display` form and the full `Raw` URL is never
  logged; `DisplayProxy` masks the password, and `/stats`, `/metrics` and error
  messages use the redacted form;
- a SOCKS proxy is normalised so the hostname is resolved by the proxy
  (`socks5h`), which keeps DNS from leaking around the tunnel.

**In scope:** any code path that prints or returns a proxy password — a log
line, an error string surfaced in `unresponsive_engines` and thus in the HTML,
JSON, CSV or RSS output, `/stats`, `/metrics`, `/config`, the about page, a
start-up diagnostic; credentials written into the preferences cookie or the
limiter token; a proxy URL leaked through a `Referer`-style header we generate.

### Also worth reporting

Any of the following, if you can demonstrate it: header or CRLF injection into a
response we generate; a template escaping bypass in the HTML output
(`html/template` should make this impossible, which is exactly why a counter-
example matters); unbounded memory growth from a hostile engine response or a
gzip bomb; a `path` or `file` parameter that reads outside `settings.yml`
(such parameters do not exist — tell us if one appears); a panic reachable from
an unauthenticated request.

## Out of scope

- Search-engine policy: bot walls, CAPTCHAs, 403/429 answers, rate limits or
  terms of service on the engines we query. Those are reported as broken engines
  through the *Engine broken* issue template, not as vulnerabilities.
- Missing HTTP security headers on a deployment that puts its own reverse proxy
  in front, or TLS configuration: metasucherengine speaks plain HTTP and expects TLS to be
  terminated in front of it. Running it bare on a public address is a deployment
  error; the `server.bind_address` default of `127.0.0.1` assumes a proxy.
- Denial of service by raw traffic volume, or by a client that ignores
  `Retry-After`; the limiter is a fairness mechanism, not a DDoS shield.
- Findings that require the attacker to already control the host, the settings
  file, the environment, or a privileged position on the network.
- SearXNG parity gaps, engine coverage, and interface differences from upstream
  (those are ordinary issues).
- Automated scanner output with no reproduction, and reports for libraries we do
  not depend on.

## What we will do

For a confirmed report: reproduce it, add a test that fails before the fix, fix
it in `main` with the smallest change that closes the hole, cut a patch tag,
publish the advisory, and add the case to this file if the threat model was
wrong. We would rather publish an unflattering advisory than quietly ship a fix.
