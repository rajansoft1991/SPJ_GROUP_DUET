# F94 · Rescore and remaining risks

Recorded 25 December 2026 on main `28e64e9434b853dd97df15a2717172f3f0f139a0` (merge of #87, after #85 F46–F93 and #86 LIST-02). Local draft only. No score is invented. No point is awarded for completing an ID. No review is recorded; Rajan did not ask for one.

## Baseline search

F94 asks to rescore all 11 categories with the original baseline and the same weights.

Searched and not found:

- this repository, including git history of `docs/NEXT_BATCHES.md` (the 11-category sentence first appears in `ee49e68` and names no categories, scores or weights)
- `docs/TECHNICAL_BASELINE.md` (F04 runtime baseline, not an 11-category scorecard)
- `docs/SPJ ERP remaining work.pdf` and `docs/SPJ Group ERP — Multi-Company RBAC Architecture.pdf`
- GitHub issues, pull requests and code search for `11 categories`, `same weights`, `rescore` and `T01`

Result: **the original 11 category names, baseline scores and weights are not available.** F94 does not invent them. A later numeric rescore needs that source from Rajan. Until then each category result is **not scored**.

## Main evidence used

| Item | Evidence |
|---|---|
| Revision | `28e64e9434b853dd97df15a2717172f3f0f139a0` |
| CI | [CI run 51771858348](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51771858348) success. Required Backend and Frontend success. |
| INFRA-01 | [run 51771858417](https://github.com/rajansoft1991/SPJ_GROUP_DUET/actions/runs/51771858417) still in progress at this record. Lint succeeded. Scenarios job still running. Not claimed green. |
| Deploy | `SPJ_DEPLOY_ENABLED` off. Deploy jobs skipped. Production stays on hold. |
| Scope flags | `ACCESS_SCOPE` and `OPERATIONAL_SCOPE` default `off` (`backend/internal/config/config.go`). |
| Routes | `docs/API_ROUTES.md` still lists 499 `/api/v1` rows. F76 recount was on the #85 candidate. LIST-02 and LIST-03 did not add a new recount. |
| Migrations on main | `00071` G7 locations, `00072` financial years, `00073` reopen closing, `00074` bank ownership, `00075` common expenses, `00076` location RLS. |

#85 merge CI on `2007dbc` was cancelled by the later #86 then #87 merges. This record uses the later tip `28e64e9`.

## Old findings

| Concern | Current disposition | Evidence | Limit |
|---|---|---|---|
| D1 and D4 | Foundation proofs remain on B07. Not re-run on this tip. | F44, F45 in `docs/handoffs/B07.md` | Historical PASS is not a new run. |
| D2 and D3 | Foundation proofs remain on B07. F72 safe policy recorded. | F42, F43, F72 | Same. |
| G1 | Enforce path built. Default still off, so a Type/Category grant still opens the whole Company. | `docs/F24_ACCESS_ENFORCEMENT.md`, `docs/B08_F55_ROLLOUT.md`, ARCHITECTURE E1, E12 | Activation is an owner decision. |
| G2, G3 and G5 | Readiness and mapped-entry checks exist. Default operational rule off, so empty mapping still has no effect. | F48, F51, ARCHITECTURE E4, E14 | Same. |
| G4 | Reporting uses its own permissions. Mapping does not limit reports. | F50, F74 | Not every report rechecked one by one (E10). |
| G6 | Business / Modules navigation remains. Grants nothing. | F52, F53, `docs/NAVIGATION_COVERAGE.md` | G6 business configuration set is still future. |
| G6a and G6b | Built on #85. Company Common allocation and bank owner/operators. | F67–F69, `00074`, `00075`, ARCHITECTURE E15, E16 | Branch profitability after allocation still partial. |
| G7 | Locations company-owned. RLS on locations. | `00071`, `00076`, F47, ARCHITECTURE E11 | F65 conversion reversal still unbuilt. E17 remains. |
| F02 | VERIFIED record on main. Not DONE until Rajan's merge decision on that record. | `docs/CONTINUITY.md` F02 section | One GitHub identity. |
| F28 | PENDING. No PASS. No FAIL. | `docs/F28_BROWSER_INGRESS.md` | Holds production. |
| F30–F35 and INFRA-01 | F30–F35 closed earlier. INFRA-01 on this tip not yet green. | CI above | Do not treat a running INFRA job as proof. |
| Historical PR audit | Missing or cancelled runs stay missing. | #85 post-merge CI cancelled | Not rewritten as success. |
| T01–T64 | Register missing. F56 deferred. | `docs/B09_F56_REGISTER.md` | Rows not invented. |

## T01–T64 disposition

The approved redacted register is not in the repository or on GitHub. Each ID below keeps its routing checkpoint from `docs/NEXT_BATCHES.md`. Disposition is **source row missing**. Related foundation work is named only as the checkpoint, not as proof of the original Excel text.

| IDs | Checkpoint | Disposition |
|---|---|---|
| T01 | R01 | source row missing |
| T02 | R11 | source row missing |
| T03 | F49 | source row missing |
| T04, T19 | F57 | source row missing |
| T05, T06, T07, T08 | F54 | source row missing |
| T09, T10, T11, T22, T23, T34 | F60 | source row missing |
| T12, T13, T52 | F92 | source row missing |
| T14 | R12 | source row missing |
| T15 | F42 | source row missing |
| T16, T61 | F43 | source row missing |
| T17, T18 | F44 | source row missing |
| T20 | F58 | source row missing |
| T21, T37, T38 | F59 | source row missing |
| T24 | F56 | source row missing; F56 deferred |
| T25, T26, T27, T30, T31, T32 | F61 | source row missing; F61 date contract is built from `docs/NEXT_BATCHES.md`, not from the Excel rows |
| T28, T29, T33, T35 | F80 | source row missing |
| T36 | F81 | source row missing |
| T39, T44, T45, T46, T47, T55 | F63 | source row missing; group classifications wait on MASTER-07 |
| T40, T54 | F62 | source row missing |
| T41, T42, T43, T48, T49, T50, T51 | F64 | source row missing; group party recorded, not built |
| T53 | F47 | source row missing |
| T56 | F65 | source row missing; F65 blocked on MASTER-07 |
| T57 | F53 | source row missing |
| T58, T59, T60 | F70 | source row missing |
| T62 | F41 | source row missing |
| T63 | F72 | source row missing |
| T64 | F40 | source row missing |

All 64 IDs are listed. None is classified proved, partial, missing, decision or later product work from the original row, because the row is unavailable.

## Pending product work, separate from defects

Pending product work, not scored as defects:

- F56 T01–T64 revalidation, deferred until the register exists
- F63 group ledger classifications, F64 group party, F65 reversible mapping: MASTER-07 keep
- F78 full module contracts; 21 foundation contracts remain
- Industry-specific modules (ARCHITECTURE E9)
- Operational views 01, 02, 03, 06, 08, 09, 10
- MASTER-07 group definitions for company customers, suppliers, items, accounts and BOMs
- Real staging, HTTPS, F28, F33 device matrix, production offsite store
- Scope-flag activation (`ACCESS_SCOPE`, `OPERATIONAL_SCOPE`)

Open limitations that stay visible:

- E1, E4, E5, E10, E12, E14, E17
- F02 not DONE
- F28 PENDING
- F83 measured on this cloud host only; TLS, backup overlap and branch-switch writes were not in that run
- RTO 2 hours and RPO 15 minutes remain targets
- INFRA-01 on `28e64e9` not yet complete at this record

No new regression was found in this documentation pass. This pass did not re-run the full test matrix.

## Residual risks

| Risk | Owner | Review date | Next action |
|---|---|---|---|
| 11-category baseline missing, so F94 cannot rescore | Rajan | 25 December 2026 | Supply the original categories, scores and weights, or accept F94 without numeric scores. |
| T01–T64 register missing | Rajan | 25 December 2026 | Keep F56 deferred. Do not invent rows. |
| Scope flags default off | Rajan | 25 December 2026 | Separate activation decision after F22 dry run. |
| F28 PENDING | Rajan | 25 December 2026 | Owner-approved HTTPS staging with synthetic data. |
| Production on hold | Rajan | 25 December 2026 | No launch from this record. |
| INFRA-01 on current main still running | CURSOR | 25 December 2026 | Recheck run 51771858417. Failed or pending main checks block further merges. |
| MASTER-07 keep | Rajan | 25 December 2026 | F63–F65 stay unbuilt. |

F94 is **not scored**. Remaining risks are recorded. F95 pack is in `docs/B12_F95_DECISION_PACK.md`. Owner HOLD or accept is not recorded here.
