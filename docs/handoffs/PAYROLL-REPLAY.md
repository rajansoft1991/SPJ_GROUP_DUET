# Payroll run replay

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-payroll-replay-9bfb` from `cursor-pos-session-replay-9bfb`. Stacked on the POS session-replay PR. |
| Rule | Creating a payroll run again for a branch and month that already has a live run returns that run. A second live run is not written. A cancelled run can still be made again. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestPayrollRunReplay` passed locally on 26 December 2026. The second create returned 200 with the same run id and wrote one live run. |
| Previous pushed full SHA | none |
| Next | Stacked on the POS session-replay PR. Merge this PR only after that PR is merged and this PR CI is green. |
