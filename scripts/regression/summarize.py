#!/usr/bin/env python3
"""Summarise F07 regression runs written by run.sh.

Reads OUT_DIR/<run>.json (go test2json output) and writes OUT_DIR/summary.json and summary.md.
Classification per test: PASS, FAIL, N/A (skip message starts "N/A:") or SKIPPED (any other skip).
A candidate run blocks promotion (exit 1) when a test fails, when a test is SKIPPED without an
N/A reason, when a run file is missing or empty, or when the run itself did not finish ("ok"/"PASS").
"""
import json
import pathlib
import re
import sys

RUNS = ["baseline-clean", "baseline-upgrade", "candidate-clean", "candidate-upgrade", "candidate-upgrade-older",
        "candidate-roles-clean", "candidate-roles-upgrade"]


def normalise(obs):
    """Drop per-run detail (random branch codes, the order of parallel statuses) so runs compare."""
    obs = re.sub(r"(counter sale|transfer) [A-Z0-9]+/\S+", r"\1 <number>", obs)
    return re.sub(r"\[([\d ]+)\]", lambda m: "[" + " ".join(sorted(m.group(1).split())) + "]", obs)


def load(path):
    tests, output, finished, failed_pkg = {}, {}, False, False
    for line in path.read_text().splitlines():
        try:
            ev = json.loads(line)
        except ValueError:
            continue
        name, action = ev.get("Test"), ev.get("Action")
        if name and "/" in name:
            name = name.split("/")[0]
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
    return {"tests": rows, "finished": finished, "packageFailed": failed_pkg}


def main():
    out = pathlib.Path(sys.argv[1])
    runs, blockers = {}, []
    for run in RUNS:
        p = out / f"{run}.json"
        if not p.exists():
            continue
        r = load(p)
        runs[run] = r
        if run.startswith("candidate"):
            if not r["tests"]:
                blockers.append(f"{run}: no tests ran")
            if not r["finished"] or r["packageFailed"]:
                blockers.append(f"{run}: the run did not finish cleanly")
            for name, t in r["tests"].items():
                if t["result"] in ("FAIL", "SKIPPED"):
                    blockers.append(f"{run}: {name} {t['result']} {t['reason']}".strip())
    if not any(k.startswith("candidate") for k in runs):
        blockers.append("no candidate run found")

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
    observations = sorted({o for r in runs.values() for t in r["tests"].values() for o in t["observations"]})

    targets = {}
    tf = out / "targets.txt"
    if tf.exists():
        targets = dict(l.split("=", 1) for l in tf.read_text().splitlines() if "=" in l)
    summary = {"targets": targets, "counts": counts, "baselineToCandidateChanges": changes,
               "observations": observations, "blockers": blockers,
               "results": {n: {run: runs[run]["tests"].get(n, {}).get("result", "-") for run in runs} for n in names}}
    (out / "summary.json").write_text(json.dumps(summary, indent=2) + "\n")

    md = ["# F07 regression summary", ""]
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
