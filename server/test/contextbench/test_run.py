"""Offline checks for the live benchmark's scoring rules."""

import contextlib
import io
import unittest

import run


def pair():
    def make(side, name):
        prompt = 200 if side == "before" else 100
        req = {"prompt": prompt, "output": 5}
        if side == "after":
            req["estimate"] = prompt
        actions = ["dataset_ask"] * {"agent": 1, "followup": 2, "local_sum": 1}.get(name, 0)
        reads = int(name in run.REQUIRE_READBACK and side == "after")
        actions += ["context_read_message"] * reads
        summaries = int(name in run.REQUIRE_COMPACTION)
        calls = [{"prompt": 25, "output": 6, "summary": True}] * summaries + [req]
        return {
            "case": name, "correct": name != "local_sum", "status": "completed",
            "answer": "3", "expected": 3, "firstAnswer": "8", "firstExpected": 8,
            "requests": calls, "window": 512, "completion": 5 + summaries * 6, "cached": 0, "ms": 50,
            "actions": actions, "readbacks": reads, "requeries": 0, "applied": summaries, "summaryCalls": summaries,
        }

    return {"rounds": 1, "runs": [
        {"round": 1, "side": side, "cases": [make(side, n) for n in run.CASES + run.DIAGNOSTICS]}
        for side in run.SIDES
    ]}


class ReportTest(unittest.TestCase):
    def test_incomplete_pairs_or_tampered_scores_are_rejected(self):
        data = pair()
        data["rounds"] = 2
        with self.assertRaises(ValueError):
            run.validate(data)
        for key, value in [("firstAnswer", "9"), ("requeries", 1), ("completion", 3),
                           ("expected", 7), ("requests", [])]:
            data = pair()
            data["runs"][1]["cases"][run.CASES.index("followup")][key] = value
            with self.subTest(key=key), self.assertRaises(ValueError):
                run.validate(data)

    def test_summary_cost_and_output_space_count_even_when_discarded(self):
        score = {"window": 512, "requests": [
            {"prompt": 500, "output": 13, "summary": True},
            {"prompt": 200, "output": 9},
        ]}
        self.assertEqual(run.overflow(score), 1)
        self.assertEqual(run.total(score), 700)

    def test_tool_and_summary_claims_need_matching_records(self):
        for name, key, value in [("recall", "actions", []), ("large", "failedTools", ["context_read_message"]),
                                 ("compact", "summaryCalls", 0), ("agent", "actions", []),
                                 ("followup", "failedTools", ["dataset_ask"]), ("history", "applied", 1)]:
            data = pair()
            data["runs"][1]["cases"][run.CASES.index(name)][key] = value
            with self.subTest(name=name, key=key), self.assertRaises(ValueError):
                run.validate(data)

    def test_primary_checks_are_independent_of_diagnostics(self):
        with contextlib.redirect_stdout(io.StringIO()):
            self.assertEqual(run.report(pair()), [])
            for key, value in [("readbacks", 0), ("applied", 0), ("correct", False)]:
                data = pair()
                score = data["runs"][1]["cases"][run.CASES.index("recall")]
                score[key] = value
                if key == "readbacks":
                    score["actions"] = []
                with self.subTest(key=key):
                    self.assertTrue(run.report(data))
            data = pair()
            data["runs"][1]["cases"][0]["requests"][0]["estimate"] = 120
            self.assertTrue(run.report(data))


if __name__ == "__main__":
    unittest.main()
