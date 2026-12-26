# Cursor correction through PR #116

Current developer: CURSOR since 2026-12-26. One draft PR to main.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: remaining Cursor gaps through PR #116, in exactly one draft PR. |
| Branch | `cursor-correction-through-116-9bfb`. The remote already has branch `cursor`, so a `cursor/...` name cannot be pushed. Started from main `7aa50cd4010734eada822760cc4e4c6dfdf88cb5` (PR #108). Main then moved to `eff6085af07244ca2ace3db44eb4f376ed4fc8d1` when #109 merged; that merge was brought in normally. |
| Integrated drafts | #109–#116. #109 is now on main. #110–#116 stay open as references and are superseded by this consolidation. Do not close, merge or rewrite them. |
| Not included | Local post-#116 identity batch `cursor-identity-batch-9bfb` stays a separate unpushed draft. |
| Main at start | Application checks on `7aa50cd` succeeded. Infra was still running. Deploy jobs were skipped. |
| Duet | No open Duet PR at start. Duet keeps Cheque Bounce, Refund, Ageing, Party Ledger, Product and Packing UX, list/report screens, company Location review, product settings, report UI and app logout. |
| Reserved migration | `00083` `group_request_keys`. Existing migrations stay unchanged, including `00081`. |
| Not changed | Six levels, G1–G7, ACCESS_SCOPE and OPERATIONAL_SCOPE defaults, Head Office rule, approved views, numbering series, live flags, deployment. |

## Checklist

| Item | Status | Notes |
|---|---|---|
| 01 POS open-session race | fixed | Advisory lock, same cash is a retry, different cash is `opening_cash_differs`. `TestPOSSessionReplay`. |
| 02 Payroll replay | fixed | #109 returned the live run. This branch adds the savepoint, same pay date and notes, and recreation after cancel. `TestPayrollRunReplay`. |
| 03 Request-key contract | fixed | `CreateKey`, `HoldReq`, `SameReq`. Malformed, zero and cross-operation keys refused. |
| 04 Group Party replay | fixed | Group key, stable operation `masters.party.create`. Retry through another company returns the same party. |
| 05 Converted draft replay and FY date | fixed | Changed supplier invoice or document date is refused. `documentDate` is checked by the working-year guard. `TestConvertAndBillReplay`. |
| 06 Authorised replay | fixed | `CanSeeSaved` on journal, invoice, bill, payment, note, order, receipt and stock-document replay. |
| 07 Voucher cutover preflight | fixed | Read-only `PreflightRewrite`. Old-number search on the affected registers. 00081 unchanged. Leading-zero identifiers stay an owner decision. |
| 08 GST issuer identity | fixed | Two GSTINs in one state refuse the return. E-invoice and invoice print use the posted GSTIN snapshot. Report UI stays with Duet. |
| 09 Stock and billing engine | recorded | D2 branch/type exemption and audited override stay. Product eligibility precedence is an owner decision before any activation change. |
| 10 Enforce rollout evidence | recorded | Docs refreshed. Flags not switched. Four-mode proof remains `TestF49G1Access`. |
| 11 Allocation reporting | recorded | Party replay identity is separate from MASTER-07. Branch profitability after allocation stays partial. |
| 12 Route contracts and load | recorded | Historical F78/F83 counts are marked historical. No new production latency claim. |
| 13 F09 rollback proof | recorded | Old #112 F09 failure is not an open confirmed defect. Real RTO/RPO is not proven. |
| 14 Deploy summary | fixed | Workflow summary distinguishes wait, skip, success and failure. No live deploy. |
| 15 F28 and F33 | pending | F28 stays pending without approved HTTPS staging. F33 real devices stay open. |
| 16 F56/F94 | recorded | Category baseline recorded. No invented weights. F95 stays HOLD. T01–T64 exact rows wait for the approved redacted extract. |

## Owner decisions

- Leading-zero voucher identifiers, if a rule would change.
- Stock override and product-eligibility precedence before any activation change.
- F95 remains HOLD.
- T01–T64 exact rows wait for Rajan's approved redacted extract.
- F28 needs approved HTTPS staging.
