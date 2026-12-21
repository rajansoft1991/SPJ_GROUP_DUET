# Group 04 · R21-C evidence

Review only, on `cursor-g04` `b4667aab86a49bc55da91ed129b0271d9b52ae44`. No grant, default, flag or policy was changed. Synthetic PostgreSQL 17 only. Main was not merged into this branch.

## Expected and observed

| Case | Expected from the current code and F24 notes | Observed |
|---|---|---|
| `ACCESS_SCOPE` off and enforce | `TestF24AccessSweep` passes in both | Passed on this head |
| Four flag settings | `TestF24CR1Types` passes in all four | Passed on this head |
| Unmapped, single mapping, both mappings, admin-only head office | `TestF23ScopeModes` matches its off and enforce cells | Passed on this head |
| Own-only, approval ceilings, wrong administration | Covered inside `TestF24CR1Types` and F24 case 8 | Those tests passed. No separate live matrix was added |
| Transfer destination versus receive | Options list every active branch as a receiver. Receive needs create or approve at the destination | Code read of `docviews.go` and `canReceive`. No separate receive call was made |
| BOM rate without the cost right | A BOM reader should not see cost if the cost right is the boundary | A synthetic company viewer with only BOM and production-order view read BOM line rate `2350.00` and production line rate `2350.00`. The same viewer was refused the item list with 403 |
| Production `materialCost` and `totalCost` | Hidden without the cost right, if that is the boundary | The draft order returned `materialCost` `0.00` and `totalCost` `0.00`, and item rate `2050.00`. A completed order was not made, so a non-zero material cost was not observed |
| Profile versus landing | `auth/service.go` returns `defaultCompanyId`. `frontend/src/lib/session.tsx` `homeFor` prefers the last company in this browser, then that default, then a single company | Code read only |

## Other review notes

- MFA for privileged users stays on unless `MFA_FOR_ADMINS=false`. This probe set that local test override. No live setting was read.
- Recovery, navigation, unsaved forms and audit volume were not re-run in this checkpoint. The earlier review in `docs/G04_ACCESS_REVIEW.md` still stands, including unsaved form loss when refresh fails.
- Demo manufacturing seed on this branch looks for branch `NSK`. SPJE has `NSKP`, so the seed created no BOM. The probe created its own BOM and draft order.
- BOM and production cost visibility is an application disclosure. It is not approved for a code change here.

## Not done

No policy change. No browser pass of navigation. No audit-volume measurement. F28 stays pending.
