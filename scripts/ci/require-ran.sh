#!/usr/bin/env bash
# Fails when a mandatory test log shows a skipped test, or lacks a PASS line for each named test.
#   require-ran.sh LOG [TestName ...]
# With no names, the log must hold at least one "--- PASS" line and no "--- SKIP" or "--- FAIL" line.
set -euo pipefail
log="$1"; shift
if grep -E -- '--- (SKIP|FAIL)' "$log"; then echo "A mandatory database test was skipped or failed (see above)"; exit 1; fi
if [ "$#" -eq 0 ]; then
  grep -q -- '--- PASS' "$log" || { echo "No test ran in $log"; exit 1; }
  echo "$(grep -c -- '--- PASS' "$log") tests passed in $log, none skipped"
  exit 0
fi
for name in "$@"; do
  grep -q -- "--- PASS: $name " "$log" || { echo "$name did not pass in $log"; exit 1; }
done
echo "All named tests passed in $log, none skipped"
