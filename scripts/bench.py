#!/usr/bin/env python3
"""Benchmark harness: MetaSearchEngine vs a SearXNG instance.

Both instances are hit with the same queries over the same network, one request
at a time, so the only difference is the software. For every request the harness
records wall-clock latency, the number of results the software returned, how many
engines answered, how many failed, and the payload size.

Usage:
    bench.py --meta http://127.0.0.1:8888 --searx http://127.0.0.1:8899 \
             --out docs/bench-results.md

SearXNG needs its JSON format enabled (search.formats includes json, which the
default settings do). Passage timing is deliberately excluded: both instances
reach the same third-party engines, so it would measure the network, not the
software. What is measured is the software's own overhead on top of that.
"""

from __future__ import annotations

import argparse
import json
import statistics
import time
import urllib.error
import urllib.parse
import urllib.request

# The query set: short, long, technical, commercial, non-English, and one that
# leans on the long tail. Deliberately small: every query costs real traffic on
# third-party engines, and 8 queries over 3 rounds is already 48 requests.
QUERIES = [
    "json",
    "golang scheduler",
    "rust async runtime",
    "best laptop 2025",
    "how to configure nginx reverse proxy",
    "как приготовить борщ",
    "arxiv transformer attention",
    "python list comprehension vs map",
]

CATEGORIES = ["general"]


def fetch_json(url: str, timeout: float) -> tuple[dict | None, float, int, str]:
    """One request. Returns (payload, seconds, bytes, error)."""
    started = time.perf_counter()
    try:
        with urllib.request.urlopen(url, timeout=timeout) as resp:
            body = resp.read()
    except urllib.error.HTTPError as exc:
        return None, time.perf_counter() - started, 0, f"HTTP {exc.code}"
    except Exception as exc:  # noqa: BLE001 - any failure is a measurement
        return None, time.perf_counter() - started, 0, type(exc).__name__
    elapsed = time.perf_counter() - started
    try:
        payload = json.loads(body.decode("utf-8", "replace"))
    except Exception:
        return None, elapsed, len(body), "not json"
    return payload, elapsed, len(body), ""


def summarise(samples: list[dict]) -> dict:
    lat = sorted(s["seconds"] for s in samples if s["error"] == "")
    ok = [s for s in samples if s["error"] == ""]
    if not lat:
        return {"requests": len(samples), "ok": 0, "errors": len(samples)}
    return {
        "requests": len(samples),
        "ok": len(ok),
        "errors": len(samples) - len(ok),
        "median_s": round(statistics.median(lat), 2),
        "p95_s": round(lat[min(len(lat) - 1, int(round(0.95 * (len(lat) - 1))))], 2),
        "min_s": round(lat[0], 2),
        "max_s": round(lat[-1], 2),
        "mean_results": round(statistics.mean(s["results"] for s in ok), 1) if ok else 0,
        "mean_engines": round(statistics.mean(s["engines"] for s in ok), 1) if ok else 0,
        "mean_errors": round(statistics.mean(s["engine_errors"] for s in ok), 1) if ok else 0,
        "mean_bytes": int(statistics.mean(s["bytes"] for s in ok)) if ok else 0,
    }


def bench_instance(name: str, base: str, rounds: int, timeout: float) -> dict:
    samples = []
    for round_no in range(rounds):
        for query in QUERIES:
            for category in CATEGORIES:
                params = urllib.parse.urlencode(
                    {"q": query, "category": category, "format": "json"}
                )
                url = f"{base}/search?{params}"
                payload, seconds, size, error = fetch_json(url, timeout)
                row = {
                    "instance": name,
                    "round": round_no,
                    "query": query,
                    "seconds": seconds,
                    "bytes": size,
                    "error": error,
                    "results": 0,
                    "engines": 0,
                    "engine_errors": 0,
                }
                if payload is not None:
                    results = payload.get("results") or []
                    row["results"] = len(results)
                    # Count the engines that actually put a result in the answer.
                    # SearXNG's JSON has no timings list, so counting that field
                    # would report zero engines for it and make the comparison
                    # meaningless; the engines field on a result is the one signal
                    # both APIs share.
                    row["engines"] = len(
                        {name for res in results for name in (res.get("engines") or [])}
                    )
                    row["engine_errors"] = len(payload.get("unresponsive_engines") or [])
                samples.append(row)
                status = error or f"{row['results']} results"
                print(f"  {name:<6} {round_no} {query[:38]:<38} {seconds:5.2f}s {status}")
    return {"name": name, "base": base, "samples": samples, "summary": summarise(samples)}


def per_query(samples: list[dict]) -> dict[str, dict]:
    out: dict[str, dict] = {}
    for query in QUERIES:
        rows = [s for s in samples if s["query"] == query and s["error"] == ""]
        if not rows:
            out[query] = {"median_s": 0, "results": 0, "engines": 0}
            continue
        out[query] = {
            "median_s": round(statistics.median(r["seconds"] for r in rows), 2),
            "results": round(statistics.mean(r["results"] for r in rows), 1),
            "engines": round(statistics.mean(r["engines"] for r in rows), 1),
        }
    return out


def to_markdown(result: dict, meta: dict, searx: dict | None) -> str:
    lines = []
    lines.append("# Benchmark: MetaSearchEngine vs SearXNG\n")
    lines.append(
        "Both instances ran on the same machine, over the same network, answering "
        "one request at a time with `format=json`.\n"
    )
    lines.append(
        f"Queries: {len(QUERIES)} × {len(CATEGORIES)} category × {result['rounds']} rounds "
        f"= {result['rounds'] * len(QUERIES) * len(CATEGORIES)} requests per instance.\n"
    )
    lines.append("## Summary\n")
    lines.append(
        "| Metric | MetaSearchEngine | SearXNG |\n|---|---|---|\n"
    )

    def row(label: str, key: str, suffix: str = "") -> str:
        m = meta["summary"].get(key)
        s = searx["summary"].get(key) if searx else None
        return f"| {label} | {m}{suffix} | {s if s is not None else '—'}{suffix} |\n"

    lines.append(row("Requests", "requests"))
    lines.append(row("Successful", "ok"))
    lines.append(row("Failed", "errors"))
    lines.append(row("Median latency", "median_s", " s"))
    lines.append(row("p95 latency", "p95_s", " s"))
    lines.append(row("Fastest", "min_s", " s"))
    lines.append(row("Slowest", "max_s", " s"))
    lines.append(row("Mean results per query", "mean_results"))
    lines.append(row("Mean engines answering", "mean_engines"))
    lines.append(row("Mean engines failing", "mean_errors"))
    lines.append(row("Mean payload", "mean_bytes", " bytes"))

    lines.append("\n## Per query (median latency · results · engines)\n")
    lines.append("| Query | MetaSearchEngine | SearXNG |\n|---|---|---|\n")
    mq = per_query(meta["samples"])
    sq = per_query(searx["samples"]) if searx else {}
    for query in QUERIES:
        m = mq[query]
        s = sq.get(query, {"median_s": 0, "results": 0, "engines": 0})
        lines.append(
            f"| `{query}` | {m['median_s']} s · {m['results']} · {m['engines']} "
            f"| {s['median_s']} s · {s['results']} · {s['engines']} |\n"
        )

    lines.append("\n## Method\n")
    lines.append(
        "- Wall clock is measured around one HTTP request, so it includes queueing "
        "and the engines' own response time.\n"
        "- Both instances use their shipped `settings.yml`: 169 engines enabled here, "
        "124 there. The software is not the only variable — a bigger fan-out costs "
        "more engine traffic — so the engine count is reported next to every number.\n"
        "- Category: general. Format: JSON.\n"
        "- One request at a time (no concurrency), because concurrency would measure "
        "the load generator as much as the software.\n"
    )
    return "".join(lines)


def main() -> None:
    parser = argparse.ArgumentParser()
    parser.add_argument("--meta", default="http://127.0.0.1:8888")
    parser.add_argument("--searx", default="", help="SearXNG base URL, if one is running")
    parser.add_argument("--rounds", type=int, default=3)
    parser.add_argument("--timeout", type=float, default=60.0)
    parser.add_argument("--out", default="")
    parser.add_argument("--json-out", default="")
    args = parser.parse_args()

    print(f"MetaSearchEngine at {args.meta}")
    meta = bench_instance("meta", args.meta, args.rounds, args.timeout)

    searx = None
    if args.searx:
        print(f"SearXNG at {args.searx}")
        searx = bench_instance("searx", args.searx, args.rounds, args.timeout)

    payload = {
        "rounds": args.rounds,
        "queries": QUERIES,
        "categories": CATEGORIES,
        "meta": meta,
        "searx": searx,
    }
    if args.json_out:
        with open(args.json_out, "w", encoding="utf-8") as fh:
            json.dump(payload, fh, indent=2, ensure_ascii=False)

    table = to_markdown(payload, meta, searx)
    if args.out:
        with open(args.out, "w", encoding="utf-8") as fh:
            fh.write(table)
    print()
    print(table)


if __name__ == "__main__":
    main()
