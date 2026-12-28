#!/usr/bin/env python3
"""Compare edits to stored dashboard and document drafts in the live executor."""

from collections import Counter
import json
import statistics
import sys

from run import FIXTURE, SIDES, arguments, measure, overflow, percentile, saving, total

BASELINE = "0eb4a745a93743afe61ca82ba3f4017739844818"
CASES = ("html_create", "html_tail", "html_chain", "html_compact", "html_concurrent",
         "board_panel", "board_find", "board_chain")
FIXTURES = (FIXTURE, FIXTURE.with_name("artifact_live_test.go"))


def validate(data):
    expected = sorted((index + 1, side) for index in range(data["rounds"]) for side in SIDES)
    if not expected or sorted((r["round"], r["side"]) for r in data["runs"]) != expected:
        raise ValueError("Incomplete paired benchmark")
    for run in data["runs"]:
        if sorted(s["case"] for s in run["cases"]) != sorted(CASES):
            raise ValueError("Missing or duplicated cases")
        for s in run["cases"]:
            name = s["case"]
            turns = 2 if name.endswith("_chain") else 1
            req = s["requests"]
            if s["window"] != (16384 if name == "html_compact" else 65536):
                raise ValueError(f"Inconsistent window for {name}")
            blocked = (s["statuses"] == ["failed"] and s.get("windowRejected") and s.get("errors") == ["context_window_exceeded"]
                       and not s["actions"] and not s["correct"])
            if (not req and not blocked) or any(r["prompt"] <= 0 or r["output"] < 0 for r in req):
                raise ValueError(f"Missing model usage for {name}")
            if s.get("windowRejected") and (s["correct"] or "context_window_exceeded" not in s.get("errors", [])):
                raise ValueError(f"Inconsistent context rejection for {name}")
            if not 0 <= s["applied"] <= sum(bool(r.get("summary")) for r in req):
                raise ValueError(f"Inconsistent compaction for {name}")
            if (any(len(s[k]) != turns for k in ("statuses", "draftChecks", "steps"))
                    or s["steps"][-1] != len(req) or s["steps"] != sorted(s["steps"])
                    or any(status == "completed" and step <= previous
                           for status, step, previous in zip(s["statuses"], s["steps"], [0] + s["steps"]))):
                raise ValueError(f"Inconsistent turns for {name}")
            actions = Counter(s["actions"])
            failed = Counter(s.get("failedTools", []))
            ok = actions - failed
            reads = ok["dashboard_read"] + ok["document_read"]
            writes = sum(ok[key] for key in ("document_write", "document_edit", "document_insert",
                                             "dashboard_create", "dashboard_update"))
            if (failed - actions or not 0 <= s["conflicts"] <= sum(failed.values()) or s["reads"] != reads or s["writes"] != writes
                    or not 0 <= s["guardedWrites"] <= writes or not 0 <= s["partialReads"] <= reads
                    or not 0 <= s["patches"] <= ok["dashboard_update"]):
                raise ValueError(f"Inconsistent tool actions for {name}")
            passed = (s["statuses"] == ["completed"] * turns and s["draftChecks"] == [True] * turns
                      and writes == turns)
            if passed != s["correct"]:
                raise ValueError(f"Inconsistent saved draft score for {name}")


def report(data):
    validate(data)
    failures = []
    scores = {side: [s for run in data["runs"] if run["side"] == side for s in run["cases"]]
              for side in SIDES}
    print("| 场景 | 通过 | 输入中位数 | 降幅 | 耗时中位数 ms |")
    print("| --- | ---: | ---: | ---: | ---: |")
    for name in CASES:
        groups = [[s for s in scores[side] if s["case"] == name] for side in SIDES]
        ok = [sum(s["correct"] for s in group) for group in groups]
        tokens = [statistics.median(map(total, group)) for group in groups]
        ms = [statistics.median(s["ms"] for s in group) for group in groups]
        change = f"{saving(*tokens):.1f}%" if tokens[0] else "—"
        counts = [f"{n:,}" if n else "未发出" for n in tokens]
        print(f"| `{name}` | {ok[0]} → {ok[1]} | {counts[0]} → {counts[1]} | "
              f"{change} | {ms[0]:,} → {ms[1]:,} |")
        for s in groups[1]:
            if not s["correct"] or overflow(s):
                failures.append(f"{name} draft or context window")
            if name == "html_compact" and not s["applied"]:
                failures.append("missing compaction")
            if name != "html_create" and s["guardedWrites"] != s["writes"]:
                failures.append(f"{name} missing revision")
            if name.startswith("board_") and s["patches"] != s["writes"]:
                failures.append(f"{name} missing panel patch")
            if name in ("board_panel", "board_find", "html_tail", "html_compact") and not s["partialReads"]:
                failures.append(f"{name} missing partial read")
    inputs = []
    for side in SIDES:
        group = scores[side]
        req = [r for s in group for r in s["requests"]]
        inputs.append(sum(map(total, group)))
        print(f"{side} | {sum(s['correct'] for s in group)}/{len(group)} correct | "
              f"{len(req)} calls | {inputs[-1]:,} input | {sum(r['output'] for r in req):,} output | "
              f"{sum(map(overflow, group))} overflow | "
              f"{sum(bool(s.get('windowRejected')) for s in group)} rejected by guard | "
              f"{sum(s['applied'] for s in group)} compactions | {sum(s['ms'] for s in group):,} ms | "
              f"{sum(s['partialReads'] for s in group)}/{sum(s['reads'] for s in group)} partial reads | "
              f"{sum(s['patches'] for s in group)} patches | "
              f"{sum(len(s.get('failedTools', [])) for s in group)} failed tools | "
              f"{sum(s['conflicts'] for s in group)} conflicts")
        main = [r for r in req if not r.get("summary")]
        errors = [abs(r["estimate"] / r["prompt"] - 1) * 100 for r in main if r.get("estimate", 0) > 0]
        if errors:
            print(f"{side} estimate | n={len(errors)} | median={statistics.median(errors):.2f}% | "
                  f"p95={percentile(errors, .95):.2f}% | max={max(errors):.2f}%")
        if side == "after" and (not errors or len(errors) != len(main) or percentile(errors, .95) > 10):
            failures.append("missing estimates or p95 error above 10%")
    print(f"Total input reduction {saving(*inputs):.2f}%")
    shared = [name for name in CASES if all(s["correct"] for group in scores.values()
                                             for s in group if s["case"] == name)]
    compared = [sum(total(s) for s in scores[side] if s["case"] in shared) for side in SIDES]
    print(f"Always successful ({len(shared)} cases) | {compared[0]:,} → {compared[1]:,} input | "
          f"{saving(*compared):.2f}% reduction")
    if inputs[0] <= inputs[1]:
        failures.append("no input reduction")
    return sorted(set(failures))


if __name__ == "__main__":
    args = arguments(__doc__, BASELINE, "artifact-bench.json")
    data = json.loads(args.report.read_text()) if args.report else measure(
        args, test="TestArtifactLive", prefix="ARTIFACT_SCORE", cases=CASES, fixtures=FIXTURES, max_output=3072)
    failures = report(data)
    if failures:
        print("Review " + ", ".join(failures), file=sys.stderr)
        if args.check:
            sys.exit(1)
