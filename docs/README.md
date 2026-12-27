# Documentation

Short index of what lives where. Every document here is written to be read on
its own; nothing is a placeholder.

| Document | Read it when you want to… |
|---|---|
| [`../README.md`](../README.md) | see what the project is, quickly |
| [`../SETUP.md`](../SETUP.md) | get a working instance in two minutes |
| [`../ARCHITECTURE.md`](../ARCHITECTURE.md) | understand the layers, contracts, ranking maths, failure model |
| [`../CONTRIBUTING.md`](../CONTRIBUTING.md) | add an engine, a locale or a plugin |
| [`../AGENTS.md`](../AGENTS.md) | work in this repo with an AI coding agent |
| [`../SECURITY.md`](../SECURITY.md) | report a vulnerability, read the threat model |
| [`../PORTING.md`](../PORTING.md) | know what is ported, partial or missing vs SearXNG |
| [`API.md`](API.md) | call the HTTP API: routes, parameters, formats, errors |
| [`MCP.md`](MCP.md) | let an agent call this instance as a tool: the two tools, stdio and HTTP transports, guard rails |
| [`CONFIGURATION.md`](CONFIGURATION.md) | set a key: defaults, meanings, recipes |
| [`DEPLOYMENT.md`](DEPLOYMENT.md) | run it on a server: systemd, Docker, nginx, monitoring |
| [`ENGINES.md`](ENGINES.md) | look up an engine: key, shortcut, categories, weight, state |
| [`PROVIDERS.md`](PROVIDERS.md) | decide whether you may enable an engine: API vs scraping, terms, the 24 disabled entries, key handling, what a block looks like |
| [`COMPATIBILITY.md`](COMPATIBILITY.md) | point a SearXNG client at this instance: parameter-by-parameter differences and the response fields |
| [`LANGUAGES.md`](LANGUAGES.md) | the three language layers: 61 UI locales, 110 search codes, and how the choice reaches each engine |
| [`BENCHMARK.md`](BENCHMARK.md) | head-to-head against SearXNG on one machine: fan-out, same-engine latency, footprint |
| [`RANKING.md`](RANKING.md) | how a page reaches the top: merge score, authority tiers, damped agreement, relevance pass, diversity |
| [`ENGINES_QUALITY.md`](ENGINES_QUALITY.md) | see measured latency/relevance per engine and why weights are what they are |

## Conventions used in these documents

- **Measured, not remembered.** Numbers (latency, result counts, sizes) come from
  a run on this machine, with the date and method stated.
- **Gaps are named.** Anywhere a feature is missing, the document says so and
  points at `PORTING.md` rather than implying parity.
- **Commands are copy-pasteable** and use `metasucherengine` for the binary.
