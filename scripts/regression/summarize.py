#!/usr/bin/env python3
"""Summarise F07 regression runs written by run.sh.

Reads OUT_DIR/<run>.json (go test2json output) and writes OUT_DIR/summary.json and summary.md.
Classification per test: PASS, FAIL, N/A (skip message starts "N/A:") or SKIPPED (any other skip).

Usage: summarize.py OUT_DIR                 full mode: all seven runs are required (CI)
       summarize.py OUT_DIR --runs a,b      explicit subset: only the named runs are required
       summarize.py OUT_DIR --main41        the separate B03 comparison against PR #41 merged main:
                                            main41-clean, main41-upgrade, candidate-clean and
                                            candidate-upgrade-main41 are required, and any result
                                            that differs between main and the candidate is listed
                                            and blocks promotion
       summarize.py OUT_DIR --main42        the same comparison against PR #42 merged main (7a8b44a,
                                            the pre-B04 main): main42-clean, main42-upgrade,
                                            candidate-clean and candidate-upgrade-main42

Promotion is blocked (exit 1), in baseline and candidate runs alike, when a required run file is
missing or empty, the run did not finish cleanly, a test in required-tests.txt is missing, a test or
any subtest fails, a test or subtest is skipped, or a test is N/A where N/A is not justified. The only
justified N/A is TestUpgradeKeepsPreviousReleaseData on a clean-install run, which has no earlier
release's data to keep.
"""
import argparse
import json
import pathlib
import re
import sys

RUNS = ["baseline-clean", "baseline-upgrade", "candidate-clean", "candidate-upgrade", "candidate-upgrade-older",
        "candidate-roles-clean", "candidate-roles-upgrade"]
MAIN41_RUNS = ["main41-clean", "main41-upgrade", "candidate-clean", "candidate-upgrade-main41"]
MAIN41_PAIRS = [("main41-clean", "candidate-clean"), ("main41-upgrade", "candidate-upgrade-main41")]
MAIN42_RUNS = ["main42-clean", "main42-upgrade", "candidate-clean", "candidate-upgrade-main42"]
MAIN42_PAIRS = [("main42-clean", "candidate-clean"), ("main42-upgrade", "candidate-upgrade-main42")]


CLEAN_ONLY_NA = {"TestUpgradeKeepsPreviousReleaseData"}
REQUIRED = [l.strip() for l in (pathlib.Path(__file__).resolve().parent / "required-tests.txt").read_text().splitlines()
            if l.strip() and not l.startswith("#")]


def normalise(obs):
    """Drop per-run detail (random branch codes, the order of parallel statuses) so runs compare."""
    obs = re.sub(r"(counter sale|transfer) [A-Z0-9]+/\S+", r"\1 <number>", obs)
    return re.sub(r"\[([\d ]+)\]", lambda m: "[" + " ".join(sorted(m.group(1).split())) + "]", obs)


def load(path):
    tests, output, finished, failed_pkg, children = {}, {}, False, False, {}
    for line in path.read_text().splitlines():
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        name, action = ev.get("Test"), ev.get("Action")
        full = name
        if name and "/" in name:
            name = name.split("/")[0]
            if action in ("pass", "fail", "skip"):
                children[full] = action
        if action == "output" and name:
            output.setdefault(name, []).append(ev.get("Output", ""))
        elif action in ("pass", "fail", "skip"):
            if name:
                if ev.get("Test", "").count("/") == 0:
                    tests[name] = action
            else:
                finished = True
                failed_pkg = action == "fail"
    rows = {}
    for name, action in tests.items():
        text = "".join(output.get(name, []))
        obs = [normalise(re.sub(r"^\s*\S+\.go:\d+: ", "", l).strip()) for l in text.splitlines() if "OBSERVATION" in l]
        if action == "pass":
            cls, reason = "PASS", ""
        elif action == "fail":
            cls = "FAIL"
            reason = " ".join(l.strip() for l in text.splitlines() if ".go:" in l)[:300]
        else:
            msgs = [re.sub(r"^\s*\S+\.go:\d+: ", "", l).strip() for l in text.splitlines() if ".go:" in l]
            reason = msgs[-1] if msgs else "no reason given"
            cls = "N/A" if reason.startswith("N/A:") else "SKIPPED"
        rows[name] = {"result": cls, "reason": reason, "observations": obs}
    bad_children = {c: a for c, a in children.items() if a != "pass"}
    return {"tests": rows, "finished": finished, "packageFailed": failed_pkg, "badChildren": bad_children}


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("out")
    ap.add_argument("--runs", help="explicit subset of runs to require, comma separated (default: all seven)")
    ap.add_argument("--main41", action="store_true", help="the separate comparison against PR #41 merged main")
    ap.add_argument("--main42", action="store_true", help="the separate comparison against PR #42 merged main (pre-B04)")
    a = ap.parse_args()
    out = pathlib.Path(a.out)
    wanted = RUNS
    mode = "full (all seven runs required)"
    if sum(map(bool, (a.main41, a.main42, a.runs))) > 1:
        print("--main41, --main42 and --runs cannot be combined", file=sys.stderr)
        return 2
    if a.main41:
        wanted, mode = MAIN41_RUNS, "PR #41 main comparison: " + ", ".join(MAIN41_RUNS)
    if a.main42:
        wanted, mode = MAIN42_RUNS, "PR #42 main (pre-B04) comparison: " + ", ".join(MAIN42_RUNS)
    if a.runs:
        wanted = [r.strip() for r in a.runs.split(",") if r.strip()]
        unknown = [r for r in wanted if r not in RUNS + MAIN41_RUNS + MAIN42_RUNS]
        if unknown or not wanted:
            print(f"unknown run names: {', '.join(unknown) or '(none given)'}", file=sys.stderr)
            return 2
        mode = "subset: " + ", ".join(wanted)
    runs, blockers = {}, []
    for run in wanted:
        p = out / f"{run}.json"
        if not p.exists():
            blockers.append(f"{run}: the run file is missing")
            continue
        r = load(p)
        runs[run] = r
        if not r["tests"]:
            blockers.append(f"{run}: no tests ran")
        if not r["finished"] or r["packageFailed"]:
            blockers.append(f"{run}: the run did not finish cleanly")
        for name in REQUIRED:
            if name not in r["tests"]:
                blockers.append(f"{run}: required test {name} did not report")
        for name, t in r["tests"].items():
            if t["result"] in ("FAIL", "SKIPPED"):
                blockers.append(f"{run}: {name} {t['result']} {t['reason']}".strip())
            elif t["result"] == "N/A" and not (name in CLEAN_ONLY_NA and run.endswith("-clean")):
                blockers.append(f"{run}: {name} N/A is not justified here ({t['reason']})")
        for child, action in sorted(r["badChildren"].items()):
            blockers.append(f"{run}: subtest {child} {action.upper()}")

    names = sorted({n for r in runs.values() for n in r["tests"]})
    counts = {run: {} for run in runs}
    for run, r in runs.items():
        for t in r["tests"].values():
            counts[run][t["result"]] = counts[run].get(t["result"], 0) + 1
    changes = []
    for n in names:
        b = runs.get("baseline-clean", {}).get("tests", {}).get(n, {}).get("result")
        c = runs.get("candidate-clean", {}).get("tests", {}).get(n, {}).get("result")
        if b and c and b != c:
            changes.append({"test": n, "baseline": b, "candidate": c})
    def compare(pairs, blocking, label):
        found = []
        for left, right in pairs:
            if left not in runs or right not in runs:
                continue
            for n in sorted(set(runs[left]["tests"]) | set(runs[right]["tests"])):
                m = runs[left]["tests"].get(n, {}).get("result", "missing")
                c = runs[right]["tests"].get(n, {}).get("result", "missing")
                if m != c:
                    found.append({"test": n, "main": left, "candidate": right, "mainResult": m, "candidateResult": c})
                    if blocking:
                        blockers.append(f"{right}: {n} is {c}, {label} ({left}) is {m}")
        return found
    main41 = compare(MAIN41_PAIRS, a.main41, "PR #41 main")
    main42 = compare(MAIN42_PAIRS, a.main42, "PR #42 main")
    observations = sorted({o for r in runs.values() for t in r["tests"].values() for o in t["observations"]})

    targets = {}
    tf = out / "targets.txt"
    if tf.exists():
        targets = dict(l.split("=", 1) for l in tf.read_text().splitlines() if "=" in l)
    summary = {"mode": mode, "targets": targets, "counts": counts, "baselineToCandidateChanges": changes,
               "main41ToCandidateChanges": main41, "main42ToCandidateChanges": main42,
               "observations": observations, "blockers": blockers,
               "results": {n: {run: runs[run]["tests"].get(n, {}).get("result", "-") for run in runs} for n in names}}
    (out / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")

    md = ["# F07 regression summary", "", f"- mode: {mode}"]
    for k, v in targets.items():
        md.append(f"- {k}: `{v}`")
    md += ["", "| Test | " + " | ".join(runs) + " |", "|---|" + "---|" * len(runs)]
    for n in names:
        md.append(f"| {n} | " + " | ".join(runs[r]["tests"].get(n, {}).get("result", "-") for r in runs) + " |")
    md += ["", "## Counts", ""]
    for run, c in counts.items():
        md.append(f"- {run}: " + ", ".join(f"{k} {v}" for k, v in sorted(c.items())))
    md += ["", "## Baseline to candidate changes", ""]
    md += [f"- {c['test']}: {c['baseline']} -> {c['candidate']}" for c in changes] or ["- none"]
    if a.main41:
        md += ["", "## PR #41 main to candidate changes", ""]
        md += [f"- {c['test']}: {c['main']} {c['mainResult']} -> {c['candidate']} {c['candidateResult']}" for c in main41] or ["- none"]
    if a.main42:
        md += ["", "## PR #42 main (pre-B04) to candidate changes", ""]
        md += [f"- {c['test']}: {c['main']} {c['mainResult']} -> {c['candidate']} {c['candidateResult']}" for c in main42] or ["- none"]
    md += ["", "## Not-applicable reasons", ""]
    na = sorted({f"{n}: {t['reason']}" for r in runs.values() for n, t in r["tests"].items() if t["result"] == "N/A"})
    md += [f"- {x}" for x in na] or ["- none"]
    md += ["", "## Observations", ""] + ([f"- {o}" for o in observations] or ["- none"])
    md += ["", "## Promotion blockers", ""] + ([f"- {b}" for b in blockers] or ["- none"])
    (out / "summary.md").write_text("\n".join(md) + "\n")
    print("\n".join(md))
    return 1 if blockers else 0


if __name__ == "__main__":
    sys.exit(main())
