"""Offline invariants for artifact scoring and the pre-request window guard."""

import contextlib
import io
import unittest

import artifacts


def paired():
    def case(side, name):
        after = side == "after"
        board = name.startswith("board_")
        create = name == "html_create"
        compact = name == "html_compact"
        turns = 2 if name.endswith("_chain") else 1
        blocked = compact and not after
        writes = 0 if blocked else turns
        reads = int(not create and not blocked)
        actions = ["dashboard_read" if board else "document_read"] * reads
        actions += ["dashboard_update" if board else "document_write" if create else "document_edit"] * writes
        requests = [{"prompt": 100 if after else 200, "estimate": 101 if after else 205, "output": 30}
                    for _ in range(writes)]
        if compact and after:
            requests.insert(0, {"prompt": 64, "output": 8, "summary": True})
        return {
            "case": name, "window": 16384 if compact else 65536, "windowRejected": blocked,
            "correct": not blocked, "draftChecks": [not blocked] * turns, "actions": actions,
            "statuses": ["failed" if blocked else "completed"] * turns,
            "conflicts": 0, "errors": ["context_window_exceeded"] if blocked else [],
            "steps": [1, 2] if turns == 2 else [len(requests)],
            "reads": reads, "writes": writes, "partialReads": reads if after else 0,
            "patches": writes if after and board else 0, "applied": int(after and compact),
            "guardedWrites": writes if board or after and not create else 0,
            "requests": requests, "ms": 10,
        }

    return {"rounds": 1, "runs": [{"side": side, "round": 1,
                                    "cases": [case(side, name) for name in artifacts.CASES]}
                                   for side in artifacts.SIDES]}


class ArtifactTest(unittest.TestCase):
    def test_window_guard_is_a_failure_with_no_inference_cost(self):
        data = paired()
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(artifacts.report(data), [])
        s = data["runs"][0]["cases"][artifacts.CASES.index("html_compact")]
        for key, value in [("windowRejected", False), ("correct", True),
                           ("errors", ["upstream_unavailable"])]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                old = s[key]
                try:
                    s[key] = value
                    artifacts.validate(data)
                finally:
                    s[key] = old

    def test_every_draft_and_call_must_match(self):
        for field, value in [("draftChecks", [False, True]), ("steps", [1, 1]),
                             ("steps", [0, 2]), ("steps", [2, 2]), ("windowRejected", True),
                             ("failedTools", ["dashboard_update"]), ("statuses", ["completed"]),
                             ("reads", 2), ("patches", 3), ("guardedWrites", 3), ("applied", 1)]:
            data = paired()
            data["runs"][1]["cases"][artifacts.CASES.index("board_chain")][field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                artifacts.validate(data)

    def test_repeated_save_fails_even_when_the_body_is_correct(self):
        data = paired()
        s = data["runs"][1]["cases"][artifacts.CASES.index("html_create")]
        s["actions"].append("document_write")
        s["writes"] += 1
        s["requests"].append({"prompt": 100, "output": 30})
        s["steps"][0] += 1
        with self.assertRaises(ValueError):
            artifacts.validate(data)
        s["correct"] = False
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertIn("html_create draft or context window", artifacts.report(data))

    def test_check_requires_the_optimized_paths(self):
        with contextlib.redirect_stdout(io.StringIO()):
            data = paired()
            del data["runs"][1]["cases"][0]["requests"][0]["estimate"]
            self.assertIn("missing estimates or p95 error above 10%", artifacts.report(data))
            for name, field in [("html_compact", "applied"), ("html_tail", "partialReads"),
                                ("board_find", "patches"), ("html_chain", "guardedWrites")]:
                data = paired()
                data["runs"][1]["cases"][artifacts.CASES.index(name)][field] = 0
                with self.subTest(field=field):
                    self.assertTrue(artifacts.report(data))
