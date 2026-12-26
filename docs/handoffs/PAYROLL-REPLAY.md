# Payroll run replay

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-payroll-replay-9bfb` from `cursor-pos-session-replay-9bfb` at `9bb0dd4`. Not pushed. |
| Rule | Creating a payroll run again for a branch and month that already has a live run returns that run. A second live run is not written. A cancelled run can still be made again. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestPayrollRunReplay` passed locally on 26 December 2026. The second create returned 200 with the same run id and wrote one live run. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
