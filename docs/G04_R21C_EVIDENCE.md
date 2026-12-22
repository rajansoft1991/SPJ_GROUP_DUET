# Group 04 · R21-C evidence

Review only. No grant, default, flag or policy was changed. F28 stays pending.

The matrix below uses GitHub CI run `50858179537`, job `156972635942`. That job checked out `refs/remotes/pull/51/merge` at `70a6938`, the merge of `7d9c046d254568c7d3e73a43c99cb97d393746e6` into `f2dafdc551f8d645a9bc3904adc99505e2e15cde`. It is not a run on current main `d90b096cd6a618b9bd9cd28fad1dc67111f6a28c`. A cell marked unverified was not executed in that job.

`TestF23ScopeModes` does not set `ACCESS_SCOPE`. The workflow does not set it either, so those cases ran with the code default, off. `TestF24AccessSweep` sets `OPERATIONAL_SCOPE=off` and runs `ACCESS_SCOPE` off and enforce. `TestF24CR1Types` runs all four combinations.

## Four modes

| Case | ACCESS off, OPERATIONAL off | ACCESS off, OPERATIONAL enforce | ACCESS enforce, OPERATIONAL off | ACCESS enforce, OPERATIONAL enforce |
|---|---|---|---|---|
| Unmapped branch | Expected `201 RETAIL_GOODS` with no type, and `201 BULK_GOODS` when that type is chosen. Observed the same. `f23_scope_db_test.go` `TestF23ScopeModes/1`. Job `156972635942`. | Expected `422 branch_not_ready` for both. Observed the same. `TestF23ScopeModes/3`. | Unverified. F23 did not set `ACCESS_SCOPE=enforce`. | Unverified. |
| Single mapping, BULK only | Expected `201 RETAIL_GOODS` with no type, and `201 RETAIL_GOODS` when RETAIL is chosen. Observed the same. `TestF23ScopeModes/1`. | Expected `201 BULK_GOODS` with no type, and `422 type_not_at_branch` for RETAIL. Observed the same. `TestF23ScopeModes/3`. | Unverified. | Unverified. |
| Both mappings | Expected `201 RETAIL_GOODS` with no type, and `201 BULK_GOODS` when BULK is chosen. Observed the same. `TestF23ScopeModes/1`. | Expected `422 validation` with no type, and `201 BULK_GOODS` when BULK is chosen. Observed the same. `TestF23ScopeModes/3`. | Unverified. | Unverified. |
| Admin-only head office, no type | Expected `201 RETAIL_GOODS`. Observed the same. `TestF23ScopeModes/1`. | Expected `422 branch_not_ready`. Observed the same. `TestF23ScopeModes/3`. | Unverified. | Unverified. |
| Own-only | Expected the own user sees the BTWO invoice and does not see another user's MIXD invoice. `TestF24CR1Types` case 4 passed. Job `156972635942`. | Same case 4 passed. | Same case 4 passed. | Same case 4 passed. |
| Wrong role | `ACCESS_SCOPE` default off, `OPERATIONAL_SCOPE` off. Case 1: reader invoice list and sales report `200`; reader write observed HTTP `403` (job log, request `4w51376YEa-000271`); type-only grant observed HTTP `201` (request `4w51376YEa-000273`). Case 13: report-only `reader` and `onereader` entry and approval each observed HTTP `403` (requests `000333` to `000337`). The passing assertions also required `403 forbidden` for those report-only calls. `f23_scope_db_test.go` lines 287-291 and 691-699. Job `156972635942`. | `ACCESS_SCOPE` default off, `OPERATIONAL_SCOPE` enforce. Case 4: reader list and report `200`; reader write observed HTTP `403` (request `000290`). Case 5: type-only grant observed HTTP `403` (request `000292`); the passing assertion also required code `access_review`. Case 11: report-only entry and approval each observed HTTP `403` (requests `000315` to `000319`). Lines 375-387 and 613-622. | F23 reader, type-only and report-only cases under `ACCESS_SCOPE=enforce` are unverified. Separately, `TestF24AccessSweep/enforce` case 8 passed with `OPERATIONAL_SCOPE=off`: a company administrator of CA cannot administer CB. That is not the F23 reader result. | F23 reader, type-only and report-only cases under both flags enforced are unverified. Separately, `TestF24CR1Types` case 2 passed in this mode: a RET grant's WHO writes and approvals were refused. That is not the F23 reader result. |
| Approval ceiling | Expected RET `5000` above limit `1000` returns `403` `approval_limit` and stays draft; WHO `5000` and RET `900` return `200`. `TestF24CR1Types` case 3 passed. | Case 3 passed. | Case 3 passed. | Case 3 passed. |

`TestF24AccessSweep` passed for `ACCESS_SCOPE` off and enforce, both with `OPERATIONAL_SCOPE=off`. Its cases are not evidence for operational enforce.

## Profile, landing and access

These are three different things.

- Profile: `backend/internal/auth/service.go` `Profile` returns the stored `users.default_company_id` as `defaultCompanyId`. It does not choose the landing page.
- Landing: `frontend/src/lib/session.tsx` `homeFor` sends a required password change to `/change-password`, then required MFA setup to `/setup-two-step`, then a safe `next` path. Otherwise it uses the last company stored in this browser if that company is in `me.companies`, then the stored default if that company is in `me.companies`, then the only company, otherwise `/select-company`.
- Access: a company on the profile or the landing path is not a grant. The server checks the grant. No `homeFor` test was found.

This distinction was read on `cursor-g04` `7d9c046` and again on main `d90b096`. `session.tsx` and `auth/service.go` did not differ between those two trees.

## Other IDs

| ID | Evidence | Gap |
|---|---|---|
| Transfer destination and receive | On main `d90b096`, `docviews.go` `options` lists every active company branch in `toBranches`. `docs.go` `canReceive` allows create or approve at the destination. The later main change in `docviews.go` is list date and branch parsing, not that destination list. | No receive call was made in this review. |
| BOM rate | On main `d90b096`, `boms.go` still returns `rate` as the company average cost or purchase price, with no `seesCost` check. The earlier synthetic viewer on `7d9c046` read BOM line rate `2350.00`. | That probe was not repeated on `d90b096`. |
| Production cost | `orders.go` returns `materialCost` and `totalCost` from the stored columns. The earlier draft returned `0.00`. | A draft zero does not show whether a completed cost is hidden. A completed order was not observed. |
| MFA and approver | Job `156972635942` passed `TestF25SignInAndRecovery` cases 1 and 2, and `TestF24CR1Types` approval cases in all four modes. | F25 does not set the four scope flags. Approver coverage outside those tests is unverified. |
| Recovery | The same job passed `TestF25SignInAndRecovery` cases 2, 3 and 6, and all six `TestF26Revocation` cases. | No browser recovery pass. |
| Navigation | `frontend/src/lib/menu.ts` remains the menu source. | No navigation test and no browser pass. Unverified. |
| Unsaved work | `frontend/src/lib/unsaved.ts` asks before leaving a dirty form. | Session expiry dropping the draft was not re-run. |
| Audit failure and volume | Job `156972635942` passed `TestF27AuditAndIncidents`, including case 4, audit store failure. | Audit read volume was not measured. |
| Row policy | Company tables use `company_isolation`. `units_of_measure` uses `group_isolation` in migration `00039`. | No new row-policy probe was run on `d90b096`. Group versus company coverage beyond those policies is unverified. |

## Not done

No flag was flipped. No grant was changed. F28 stays pending. Current main was read and was not merged into this branch.
