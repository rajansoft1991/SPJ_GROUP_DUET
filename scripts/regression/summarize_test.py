#!/usr/bin/env python3
"""Tests for summarize.py with synthetic go test2json input. Run: python3 scripts/regression/summarize_test.py"""
import json
import pathlib
import subprocess
import sys
import tempfile
import unittest

HERE = pathlib.Path(__file__).resolve().parent
SUMMARIZE = HERE / "summarize.py"
RUNS = ["baseline-clean", "baseline-upgrade", "candidate-clean", "candidate-upgrade", "candidate-upgrade-older",
        "candidate-roles-clean", "candidate-roles-upgrade"]
REQUIRED = [l.strip() for l in (HERE / "required-tests.txt").read_text().splitlines()
            if l.strip() and not l.startswith("#")] if (HERE / "required-tests.txt").exists() else ["TestPR01_A", "TestPR35_B"]
UPGRADE_ONLY = "TestUpgradeKeepsPreviousReleaseData"


def events(results):
    """results: {test: action or (action, message)}; a test with "/" is a child of its parent."""
    out = []
    for name, r in results.items():
        action, msg = (r, "") if isinstance(r, str) else r
        out.append({"Action": "run", "Test": name})
        if msg:
            out.append({"Action": "output", "Test": name, "Output": f"    x_test.go:1: {msg}\n"})
        out.append({"Action": action, "Test": name})
    out.append({"Action": "pass"})
    return "\n".join(json.dumps(e) for e in out) + "\n"


def good(run):
    r = {t: "pass" for t in REQUIRED}
    if run.endswith("-clean"):
        r[UPGRADE_ONLY] = ("skip", "N/A: runs only on a database made by the previous release (upgrade mode)")
    else:
        r[UPGRADE_ONLY] = "pass"
    return r


class Summarize(unittest.TestCase):
    def run_with(self, changes=None, missing=(), args=()):
        d = pathlib.Path(tempfile.mkdtemp())
        for run in RUNS:
            if run in missing:
                continue
            r = good(run)
            r.update((changes or {}).get(run, {}))
            (d / f"{run}.json").write_text(events(r))
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), *args], capture_output=True, text=True)
        return p.returncode, json.loads((d / "summary.json").read_text()) if (d / "summary.json").exists() else {}, p

    def test_all_present_passes(self):
        code, s, p = self.run_with()
        self.assertEqual(code, 0, s.get("blockers") or p.stderr)

    def test_missing_run_blocks(self):
        code, s, _ = self.run_with(missing=["candidate-roles-upgrade"])
        self.assertEqual(code, 1)
        self.assertTrue(any("candidate-roles-upgrade" in b for b in s["blockers"]), s["blockers"])

    def test_missing_baseline_run_blocks(self):
        code, _, _ = self.run_with(missing=["baseline-upgrade"])
        self.assertEqual(code, 1)

    def test_baseline_skip_blocks(self):
        code, s, _ = self.run_with({"baseline-clean": {REQUIRED[0]: ("skip", "no database")}})
        self.assertEqual(code, 1, s.get("blockers"))

    def test_child_skip_under_passing_parent_blocks(self):
        parent = REQUIRED[0]
        code, s, _ = self.run_with({"candidate-clean": {parent + "/step": ("skip", "server not ready"), parent: "pass"}})
        self.assertEqual(code, 1, s.get("blockers"))

    def test_missing_required_test_blocks(self):
        code, s, _ = self.run_with()
        self.assertEqual(code, 0)
        d = pathlib.Path(tempfile.mkdtemp())
        for run in RUNS:
            r = good(run)
            r.pop(REQUIRED[-1])
            (d / f"{run}.json").write_text(events(r))
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d)], capture_output=True, text=True)
        self.assertEqual(p.returncode, 1)

    def test_na_outside_clean_install_blocks(self):
        code, _, _ = self.run_with({"candidate-upgrade": {UPGRADE_ONLY: ("skip", "N/A: not needed")}})
        self.assertEqual(code, 1)

    def test_na_on_other_test_blocks(self):
        code, _, _ = self.run_with({"candidate-clean": {REQUIRED[0]: ("skip", "N/A: not here")}})
        self.assertEqual(code, 1)

    def test_candidate_failure_blocks(self):
        code, _, _ = self.run_with({"candidate-clean": {REQUIRED[0]: ("fail", "boom")}})
        self.assertEqual(code, 1)

    def test_explicit_subset(self):
        d = pathlib.Path(tempfile.mkdtemp())
        (d / "candidate-clean.json").write_text(events(good("candidate-clean")))
        full = subprocess.run([sys.executable, str(SUMMARIZE), str(d)], capture_output=True, text=True)
        self.assertEqual(full.returncode, 1, "full mode must need all seven runs")
        sub = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--runs", "candidate-clean"],
                             capture_output=True, text=True)
        self.assertEqual(sub.returncode, 0, sub.stdout[-500:])
        self.assertIn("subset", json.loads((d / "summary.json").read_text())["mode"])
        bad = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--runs", "nonsense"], capture_output=True, text=True)
        self.assertNotEqual(bad.returncode, 0)

    @staticmethod
    def main41_dir(changes=None, missing=()):
        d = pathlib.Path(tempfile.mkdtemp())
        for run in ["main41-clean", "main41-upgrade", "candidate-clean", "candidate-upgrade-main41"]:
            if run in missing:
                continue
            r = good(run)
            r.update((changes or {}).get(run, {}))
            (d / f"{run}.json").write_text(events(r))
        return d

    def test_main41_comparison(self):
        d = self.main41_dir()
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main41"], capture_output=True, text=True)
        self.assertEqual(p.returncode, 0, p.stdout[-500:])
        s = json.loads((d / "summary.json").read_text())
        self.assertEqual(s["main41ToCandidateChanges"], [])
        self.assertIn("PR #41 main", s["mode"])
        full = subprocess.run([sys.executable, str(SUMMARIZE), str(d)], capture_output=True, text=True)
        self.assertEqual(full.returncode, 1, "the comparison never stands in for the seven historical runs")

    def test_main41_missing_run_blocks(self):
        d = self.main41_dir(missing=["candidate-upgrade-main41"])
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main41"], capture_output=True, text=True)
        self.assertEqual(p.returncode, 1)

    def test_main41_difference_is_listed_and_blocks(self):
        extra = "TestOnlyOnMain"
        d = self.main41_dir({"main41-upgrade": {extra: "pass"}, "candidate-upgrade-main41": {extra: ("skip", "N/A: gone")}})
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main41"], capture_output=True, text=True)
        self.assertEqual(p.returncode, 1)
        s = json.loads((d / "summary.json").read_text())
        self.assertEqual([c["test"] for c in s["main41ToCandidateChanges"]], [extra])
        self.assertTrue(any("PR #41 main" in b for b in s["blockers"]), s["blockers"])

    def test_main41_with_runs_refused(self):
        d = self.main41_dir()
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main41", "--runs", "candidate-clean"],
                           capture_output=True, text=True)
        self.assertEqual(p.returncode, 2)

    def test_main42_comparison_and_difference(self):
        runs = ["main42-clean", "main42-upgrade", "candidate-clean", "candidate-upgrade-main42"]
        d = pathlib.Path(tempfile.mkdtemp())
        for run in runs:
            (d / f"{run}.json").write_text(events(good(run)))
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main42"], capture_output=True, text=True)
        self.assertEqual(p.returncode, 0, p.stdout[-500:])
        s = json.loads((d / "summary.json").read_text())
        self.assertEqual(s["main42ToCandidateChanges"], [])
        self.assertIn("PR #42 main", s["mode"])
        r = good("candidate-upgrade-main42")
        r["TestOnlyOnMain42"] = ("skip", "N/A: gone")
        m = good("main42-upgrade")
        m["TestOnlyOnMain42"] = "pass"
        (d / "candidate-upgrade-main42.json").write_text(events(r))
        (d / "main42-upgrade.json").write_text(events(m))
        p = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main42"], capture_output=True, text=True)
        self.assertEqual(p.returncode, 1)
        s = json.loads((d / "summary.json").read_text())
        self.assertEqual([c["test"] for c in s["main42ToCandidateChanges"]], ["TestOnlyOnMain42"])
        both = subprocess.run([sys.executable, str(SUMMARIZE), str(d), "--main41", "--main42"], capture_output=True, text=True)
        self.assertEqual(both.returncode, 2)


if __name__ == "__main__":
    unittest.main(verbosity=2)
