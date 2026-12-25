# B11–B12 · recorded targets

Owner, 25 December 2026: choose best targets and record them. Cloud synthetic rehearsal is enough. These are planning targets, not measured results.

## B11

| Item | Recorded target | Status |
|---|---|---|
| Public API | Keep the existing signed-in `/api/v1`. No new unauthenticated financial API. | Policy recorded. Contract freeze stays with F77–F79. |
| Capacity | 100 companies, 500 branches, 500 registered users, 100 concurrent users (`docs/TECHNICAL_BASELINE.md`). | Approved earlier. Not remeasured here. |
| Response time | No new p95 number. Measure on the approved capacity fixture before sign-off. | F83 mixed load measured on this host. See `docs/B11_F81_F85.md`. |
| Audit retention | 8 years (`docs/B05_OWNER_DECISIONS.md`). | Already decided. |
| Import ceiling | 3000 rows and 500 documents (`backend/internal/csvimport`). | Already in code. |
| Export | Keep bounded exports and the 12 list-date choices. | F61, `TestF80ListDatesLoad` and `TestF80JournalExport`. |
| Two API instances | No second process until a measured need. | `TestF82TwoInstances` on two test processes. No second production process. |

## B12

| Item | Recorded target | Status |
|---|---|---|
| Rehearsal | Cloud synthetic rehearsal is enough for this build. | Real staging and HTTPS later. |
| F28 | Stays PENDING. | Unverified F28 holds production. |
| Production | Stays on hold. | No launch. |
| F94 | Not scored. Baseline missing. | `docs/B12_F94_RESCORE.md`. |
| F95 | Pack prepared. | Owner HOLD or accept not recorded. |
| RTO / RPO | At most 2 hours / at most 15 minutes. | Targets only. Not claimed as met. |
