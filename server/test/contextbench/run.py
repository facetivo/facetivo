#!/usr/bin/env python3
"""Run the same Facetivo executor fixture at two git commits against vLLM."""

import argparse
from collections import Counter
import datetime
import hashlib
import json
import math
import os
from pathlib import Path
import statistics
import subprocess
import sys
import tempfile
import urllib.request


HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
FIXTURE = HERE / "testdata" / "context_live_test.go"
BASELINE = "af35278e148909ce05d2c518ef83171ad48e2ea1"
CASES = ("agent", "followup", "table", "large", "history", "compare",
         "monitor", "near", "compact", "recall", "correction")
DIAGNOSTICS = ("local_sum",)
SIDES = ("before", "after")
SEEDED_TABLES = {"table", "large", "history", "compare", "recall"}
REQUIRE_READBACK = {"large", "history", "recall"}
REQUIRE_COMPACTION = {"recall", "compact", "correction"}


def output(command, cwd=ROOT):
    return subprocess.check_output(command, cwd=cwd, text=True).strip()


def model_info():
    endpoint = os.environ.get("FACETIVO_BENCH_URL", "").rstrip("/")
    model = os.environ.get("FACETIVO_BENCH_MODEL", "")
    if not endpoint or not model or not os.environ.get("TURN_TEST_DATABASE_URL"):
        raise SystemExit("Set FACETIVO_BENCH_URL, FACETIVO_BENCH_MODEL and TURN_TEST_DATABASE_URL.")
    request = urllib.request.Request(endpoint + "/models")
    if key := os.environ.get("FACETIVO_BENCH_KEY"):
        request.add_header("Authorization", "Bearer " + key)
    with urllib.request.urlopen(request, timeout=15) as response:
        models = json.load(response)["data"]
    for item in models:
        if item["id"] == model:
            return {"model": model, "maxModelLen": item.get("max_model_len")}
    raise SystemExit("FACETIVO_BENCH_MODEL is not served at the specified endpoint.")


def compile_fixture(path, tree, fixtures):
    """Build without editing or switching the caller's checkout."""
    path.mkdir()
    with tempfile.TemporaryFile() as archive:
        subprocess.run(["git", "archive", "--prefix=server/", tree], cwd=ROOT, stdout=archive, check=True)
        archive.seek(0)
        subprocess.run(["tar", "-xf", "-"], stdin=archive, cwd=path, check=True)
    dest = path / "server/internal/business/conversations"
    overlay = path / "overlay.json"
    overlay.write_text(json.dumps({"Replace": {str(dest / f.name): str(f) for f in fixtures}}))
    subprocess.run(["go", "test", "-c", "-overlay=" + str(overlay), "-o", str(path / "bench"),
                    "./internal/business/conversations"], cwd=path / "server", check=True)


def run_suite(path, test, prefix, cases):
    run = subprocess.run([str(path / "bench"), "-test.v", "-test.timeout=60m",
                          f"-test.run=^{test}$"], cwd=path / "server",
                         text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    if run.returncode:
        # Don't copy connection URLs or application logs to the benchmark report.
        for line in run.stdout.splitlines():
            if "FAIL:" in line or "_live_test.go:" in line:
                print(line[:250], file=sys.stderr)
        raise SystemExit("Fixture failed. The run is incomplete.")
    scores = [json.loads(line.split(" ", 1)[1]) for line in run.stdout.splitlines()
              if line.startswith(prefix + " ")]
    if sorted(x["case"] for x in scores) != sorted(cases):
        raise SystemExit("Missing or duplicated fixture scores.")
    return scores


def measure(args, *, test="TestContextLive", prefix="CONTEXT_SCORE",
            cases=CASES + DIAGNOSTICS, fixtures=(FIXTURE,), max_output=1024):
    if args.rounds < 1:
        raise SystemExit("Use at least one round.")
    if args.out.exists():
        raise SystemExit(f"Output already exists at {args.out}. Choose a fresh path.")
    # The report is checked in alongside the measured code. Identify the exact
    # server trees so adding the report to the commit leaves both IDs stable.
    trees = {side: output(["git", "rev-parse", "--verify", "--end-of-options", ref + ":server"])
             for side, ref in zip(SIDES, (args.before, args.after))}
    record = {
        "schema": 1, "startedUTC": datetime.datetime.now(datetime.timezone.utc).isoformat(),
        "serverTrees": trees, "go": output(["go", "version"], ROOT / "server"),
        "fixtureSHA256": hashlib.sha256(b"".join(f.read_bytes() for f in fixtures)).hexdigest(),
        **model_info(), "seed": 42, "temperature": 0, "thinking": False,
        "maxSteps": 14, "maxOutput": max_output, "rounds": args.rounds, "runs": [],
    }
    with tempfile.TemporaryDirectory(prefix="facetivo-context-") as tmp:
        folders = {side: Path(tmp).resolve() / side for side in SIDES}
        for side in SIDES:
            compile_fixture(folders[side], trees[side], fixtures)
        for index in range(args.rounds):
            for side in (SIDES if index % 2 == 0 else reversed(SIDES)):
                print(f"Round {index + 1}/{args.rounds} {side} server {trees[side][:10]}", flush=True)
                scores = run_suite(folders[side], test, prefix, cases)
                record["runs"].append({"side": side, "round": index + 1, "cases": scores})
                # Checkpoint each pass so an interrupted benchmark is recognizable.
                args.out.write_text(json.dumps(record, ensure_ascii=False, separators=(",", ":")) + "\n")
                print("  " + " ".join(f"{s['case']}={total(s)}{'!' if not s['correct'] else ''}"
                                      for s in scores), flush=True)
    return record


def total(score):
    return sum(r["prompt"] for r in score["requests"])


def overflow(score):
    return sum(r["prompt"] + r["output"] > score["window"] for r in score["requests"])


def percentile(sequence, p):
    return sorted(sequence)[math.ceil(len(sequence) * p) - 1]


def saving(a, b):
    return (1 - b / a) * 100 if a else 0


def validate(data):
    pairs = sorted((r["round"], r["side"]) for r in data["runs"])
    target = sorted((n + 1, side) for n in range(data["rounds"]) for side in SIDES)
    if not target or target != pairs:
        raise ValueError("Incomplete paired benchmark")
    fixtures = {}
    for run in data["runs"]:
        if sorted(s["case"] for s in run["cases"]) != sorted(CASES + DIAGNOSTICS):
            raise ValueError("Missing or duplicated cases")
        for score in run["cases"]:
            name = score["case"]
            signature = (score["window"], score["expected"], score.get("firstExpected"))
            if fixtures.setdefault(name, signature) != signature:
                raise ValueError(f"Inconsistent fixture for {name}")
            req = score["requests"]
            if not req or any(r["prompt"] <= 0 or r["output"] < 0 for r in req):
                raise ValueError(f"Missing model usage for {name}")
            if sum(r["output"] for r in req) != score["completion"]:
                raise ValueError(f"Inconsistent completion count for {name}")
            summaries = sum(bool(r.get("summary")) for r in req)
            if summaries != score["summaryCalls"] or not 0 <= score["applied"] <= summaries:
                raise ValueError(f"Inconsistent summary count for {name}")
            attempts = Counter(score["actions"])
            failed = Counter(score.get("failedTools", []))
            successful = attempts - failed
            if failed - attempts or score["readbacks"] != successful["context_read_message"]:
                raise ValueError(f"Inconsistent tool outcomes for {name}")
            if name in SEEDED_TABLES and score["requeries"] != attempts["dataset_ask"]:
                raise ValueError(f"Inconsistent repeat query count for {name}")
            queries = {"agent": 1, "local_sum": 1, "followup": 2}.get(name, 0)
            if score["correct"] and (score["answer"] != str(score["expected"])
                                     or score["status"] != "completed" or score["requeries"]
                                     or successful["dataset_ask"] < queries
                                     or (name == "followup" and
                                         score["firstAnswer"] != str(score["firstExpected"]))):
                raise ValueError(f"Invalid success for {name}")


def report(data):
    validate(data)
    scores = {side: [s for run in data["runs"] if run["side"] == side for s in run["cases"]]
              for side in SIDES}
    print("| 用例 | 正确次数 前 → 后 | 输入中位数 前 → 后 | 输入降幅 | 耗时中位数 ms 前 → 后 | 越窗请求 前 → 后 |")
    print("| --- | ---: | ---: | ---: | ---: | ---: |")
    failures = []
    for name in CASES + DIAGNOSTICS:
        groups = [[s for s in scores[side] if s["case"] == name] for side in SIDES]
        ok = [sum(s["correct"] for s in g) for g in groups]
        tokens = [statistics.median(map(total, g)) for g in groups]
        ms = [statistics.median(s["ms"] for s in g) for g in groups]
        over = [sum(map(overflow, g)) for g in groups]
        print(f"| `{name}` | {ok[0]} → {ok[1]} | {tokens[0]:,} → {tokens[1]:,} | "
              f"{saving(*tokens):.1f}% | {ms[0]:,} → {ms[1]:,} | {over[0]} → {over[1]} |")
        if name in CASES:
            if ok[1] < ok[0] or ok[1] != len(groups[1]):
                failures.append(name + " accuracy")
            if over[1]:
                failures.append(name + " overflow")
            if name in REQUIRE_COMPACTION and any(s["applied"] < 1 for s in groups[1]):
                failures.append(name + " compaction missing")
            if name in REQUIRE_READBACK and any(s["readbacks"] < 1 for s in groups[1]):
                failures.append(name + " message read missing")
    inputs, all_inputs = [], []
    for side in SIDES:
        all_inputs.append(sum(map(total, scores[side])))
        main = [s for s in scores[side] if s["case"] in CASES]
        inputs.append(sum(map(total, main)))
        calls = [r for s in main for r in s["requests"]]
        errors = [abs(r["estimate"] / r["prompt"] - 1) * 100 for r in calls if r.get("estimate")]
        print(f"{side} main | {sum(s['correct'] for s in main)}/{len(main)} correct | "
              f"{len(calls)} requests | {inputs[-1]:,} input | {sum(r['output'] for r in calls):,} output | "
              f"{sum(s['cached'] for s in main):,} cached | {sum(map(overflow, main))} overflow | "
              f"{sum(s['requeries'] for s in main)} reruns | {sum(s['ms'] for s in main):,} ms")
        print(f"{side} tools | {sum(len(s.get('failedTools', [])) for s in main)} failures | "
              f"{sum(s.get('repeatedSchemas', 0) for s in main)} redundant reader disclosures | "
              f"{sum(s['readbacks'] for s in main)} readbacks | "
              f"{sum(s.get('summaryCalls', 0) for s in main)} summaries | "
              f"{sum(s['applied'] for s in main)} applied | "
              f"{max(r['prompt'] for r in calls):,} peak input")
        if errors:
            print(f"{side} estimate | n={len(errors)} | median={statistics.median(errors):.2f}% | "
                  f"p95={percentile(errors, .95):.2f}% | max={max(errors):.2f}%")
        if side == "after" and (len(errors) != sum(not r.get("summary") for r in calls)
                                or not errors or percentile(errors, .95) > 10):
            failures.append("missing estimates or p95 error above 10%")
        # Compare each projected input against using the previous actual
        # count on identical live steps. Seeded histories have no prior usage.
        pairs = [(a, b) for s in main if s["case"] in ("agent", "followup")
                 for a, b in zip(s["requests"], s["requests"][1:])
                 if not a.get("summary") and not b.get("summary")]
        if pairs:
            previous = [abs(a["prompt"] / b["prompt"] - 1) * 100 for a, b in pairs]
            print(f"{side} previous-input proxy | n={len(previous)} | p95={percentile(previous, .95):.2f}%")
            if all("estimate" in b for _, b in pairs):
                projected = [abs(b["estimate"] / b["prompt"] - 1) * 100 for _, b in pairs]
                print(f"{side} same steps projected | n={len(projected)} | p95={percentile(projected, .95):.2f}%")
    print(f"Main input reduction {saving(*inputs):.2f}%")
    for name, subset in (("Autonomous", {"agent", "followup"}),
                         ("Without large, compare and recall", set(CASES) - {"large", "compare", "recall"})):
        values = [sum(total(s) for s in scores[k] if s["case"] in subset) for k in SIDES]
        print(f"{name} | {values[0]:,} → {values[1]:,} input | {saving(*values):.2f}% reduction")
    for side in SIDES:
        print(f"{side} including diagnostics | {sum(s['correct'] for s in scores[side])}/{len(scores[side])} correct | "
              f"{sum(len(s['requests']) for s in scores[side])} requests")
    print(f"All cases including diagnostics | {all_inputs[0]:,} → {all_inputs[1]:,} input | "
          f"{saving(*all_inputs):.2f}% reduction")
    if inputs[1] >= inputs[0]:
        failures.append("no input reduction")
    return failures


def arguments(description, baseline, filename):
    parser = argparse.ArgumentParser(description=description)
    parser.add_argument("--before", default=baseline)
    parser.add_argument("--after", default="HEAD")
    parser.add_argument("--rounds", type=int, default=5)
    parser.add_argument("--out", type=Path, default=Path(filename))
    parser.add_argument("--report", type=Path, help="Read an existing result offline")
    parser.add_argument("--check", action="store_true", help="Fail on a regression in the primary suite")
    return parser.parse_args()


def main():
    args = arguments(__doc__, BASELINE, "context-bench.json")
    data = json.loads(args.report.read_text()) if args.report else measure(args)
    failures = report(data)
    if failures:
        print("Review " + ", ".join(failures), file=sys.stderr)
        if args.check:
            sys.exit(1)


if __name__ == "__main__":
    main()
