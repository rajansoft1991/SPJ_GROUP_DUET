# Cursor correction through PR #116

Current developer: CURSOR since 2026-12-26. One draft PR to main.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: remaining Cursor gaps through PR #116, in exactly one draft PR. |
| Branch | `cursor-correction-through-116-9bfb`. The remote already has branch `cursor`, so a `cursor/...` name cannot be pushed. Started from main `7aa50cd4010734eada822760cc4e4c6dfdf88cb5` (PR #108). Main then moved to `eff6085af07244ca2ace3db44eb4f376ed4fc8d1` when #109 merged; that merge was brought in normally. |
| Integrated drafts | #109–#115 are on main, including Master, Employee, Party, Account and Leave Type Identity. #116 stays open as a reference and is superseded by this consolidation. Do not close, merge or rewrite it. |
| Main integrated | `a1b921914d68fca024bbf9fe900f777fc92ccc8d` after #115. Conflicts kept this branch's request-key checks and kept main's identity requirement on leave types. Voucher preflight still needs a company id, or group code plus company code. Historical FY document dates stay. |
| Not included | Local post-#116 identity batch `cursor-identity-batch-9bfb` stays a separate unpushed draft. |
| Main at start | Application checks on `7aa50cd` succeeded. Infra was still running. Deploy jobs were skipped. |
| Duet | No open Duet PR at start. Duet keeps Cheque Bounce, Refund, Ageing, Party Ledger, Product and Packing UX, list/report screens, company Location review, product settings, report UI and app logout. |
| Reserved migration | `00083` `group_request_keys`. `00084` adds `gst_credit_opening.gstin` and keeps existing state rows. A down step refuses to run while any GSTIN-specific opening credit exists. Existing migrations on main stay unchanged, including `00081`. Main currently ends at `00082`. |
| Duet #118 | Draft PR #118 is not merged and its branch was not touched. It also adds `00083`, `00084` and `00085`. Neither set is applied on main. Whichever of #117 and #118 merges second must renumber its unused migrations to the next free numbers after the first merge, and must keep both GST rules: a blank issuing GSTIN is not assigned from a single current registration, and final CSV/JSON for that company and period wait for review. This PR does not renumber while #118 is still a draft. |
| Not changed | Six levels, G1–G7, ACCESS_SCOPE and OPERATIONAL_SCOPE defaults, Head Office rule, approved views, numbering series, live flags, deployment. |

## Checklist

| Item | Status | Notes |
|---|---|---|
| 01 POS open-session race | fixed | Advisory lock, same cash is a retry, different cash is `opening_cash_differs`. `TestPOSSessionReplay`. |
| 02 Payroll replay | fixed | #109 returned the live run. This branch adds the savepoint, same pay date and notes, and recreation after cancel. `TestPayrollRunReplay`. |
| 03 Request-key contract | fixed | `CreateKey`, `HoldReq`, `SameReq`. Malformed, zero and cross-operation keys refused. |
| 04 Group Party replay | fixed | Group key, stable operation `masters.party.create`. Retry through another company returns the same party. |
| 05 Converted draft replay and FY date | fixed | Convert and receipt bill take a document date separate from the supplier invoice date. Today is the default only when it falls in the selected open year. Past year, closed year, outside year, and unchanged versus changed retries are in `TestConvertAndBillReplay`. |
| 06 Authorised replay | fixed | `CanSeeSaved` on journal, invoice, bill, payment, note, order, receipt and stock-document replay. |
| 07 Voucher cutover preflight | fixed | `api -voucher-preflight` takes a company id, or `-group` plus company code. A company code used in two groups is refused. `TestVoucherPreflightCompanyScope` checks two groups with the same code and that only the intended company is read. The command stays read-only. 00081, issued numbers and branch codes unchanged. Leading-zero serials stay an owner decision: rewrite treats `0001` and `1` as the same serial. |
| 08 GST issuer identity | fixed | A voucher with no saved issuing GSTIN is not assigned because only one registration is current. Final CSV and JSON for that company and period wait. A later clean month's GSTR-1 is not held for an earlier credit review. GSTR-3B stays held only when an earlier unresolved entry affects that month's carried-forward credit. A posted GSTIN stays available after the branch leaves that state, and branch permissions still apply. `TestGSTHandlerMonth`, `TestGSTTwoRegistrationsPOSAndCredit`, `TestGSTAttributionUsesSavedGSTIN`, `TestGSTCreditGSTINRollbackKeepsRows`. |
| 09 Stock and billing engine | recorded | D2 branch/type exemption and audited override stay. Product eligibility precedence is an owner decision before any activation change. |
| 10 Enforce rollout evidence | recorded | Docs refreshed. Flags not switched. Four-mode proof remains `TestF49G1Access`. |
| 11 Allocation reporting | recorded | Party replay identity is separate from MASTER-07. Branch profitability after allocation stays partial. |
| 12 Route contracts and load | recorded | Historical F78/F83 counts are marked historical. No new production latency claim. |
| 13 F09 rollback proof | recorded | Old #112 F09 failure is not an open confirmed defect. Real RTO/RPO is not proven. |
| 14 Deploy summary | fixed | Workflow summary distinguishes wait, skip, success and failure. No live deploy. |
| 15 F28 and F33 | pending | F28 stays pending without approved HTTPS staging. F33 real devices stay open. |
| 16 F56/F94 | recorded | Category baseline recorded. No invented weights. F95 stays HOLD. T01–T64 exact rows wait for the approved redacted extract. |

## Local database evidence, 26 December 2026

Synthetic database `spj_test_corr2` on the disposable server. These passed on this correction:

- `TestGSTAttributionUsesSavedGSTIN` (historical GSTIN with no current branch in the state, and branch permission 403)
- `TestGSTTwoRegistrationsPOSAndCredit` (GSTR-1 export 200 with unreviewed state credit; GSTR-3B export 409)
- `TestGSTHandlerMonth` (January blank GSTIN holds that period; February GSTR-1 export 200; February GSTR-3B export 409)
- `TestGSTCreditGSTINRollbackKeepsRows` (refused down from 84 to 83; state credit 100.00 and GSTIN credit 10.00 stayed; schema stayed 84)
- `TestAccountNeedsRequestIdentity`
- `TestVoucherPreflightCompanyScope`
- `TestConvertAndBillReplay`
- F07 `candidate-clean`: passed

CI links belong on the pull request after the final push.

## Owner decisions

- Leading-zero voucher identifiers: rewrite maps `0001` and `1` to the same serial. Rajan decides if those legacy forms must stay distinct.
- Stock override and product-eligibility precedence before any activation change.
- F95 remains HOLD.
- T01–T64 exact rows wait for Rajan's approved redacted extract.
- F28 needs approved HTTPS staging.
