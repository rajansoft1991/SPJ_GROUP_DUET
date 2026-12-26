# Cursor correction through PR #116

Current developer: CURSOR since 2026-12-26. One draft PR to main.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: remaining Cursor gaps through PR #116, in exactly one draft PR. |
| Branch | `cursor/correction-through-116-9bfb` from main `7aa50cd4010734eada822760cc4e4c6dfdf88cb5` (PR #108). |
| Integrated drafts | #109–#116 brought in by fast-forward to `d776ab316e54eafc222b28c83792d9b29b631c6f`. Original PRs stay open as references and are superseded by this consolidation. Do not close, merge or rewrite them. |
| Not included | Local post-#116 identity batch `cursor-identity-batch-9bfb` stays a separate unpushed draft. |
| Main CI at start | Application checks on `7aa50cd` succeeded. Infra shell/compose was still running. Deploy jobs were skipped. |
| Duet | No open Duet PR at start. Duet keeps Cheque Bounce, Refund, Ageing, Party Ledger, Product and Packing UX, list/report screens, company Location review, product settings, report UI and app logout. Cursor writes shared replay, POS/HR concurrency, stock engine, numbering, issuer attribution, contracts and infrastructure. |
| Reserved migration | `00083` if a group request-key table is required. No remote branch held `00083` or higher at start. Existing migrations stay unchanged, including `00081`. |
| Not changed | Six levels, G1–G7, ACCESS_SCOPE and OPERATIONAL_SCOPE defaults, Head Office rule, approved views, numbering series, live flags, deployment. |
| Previous pushed full SHA | none |

## Checklist

| Item | Status | Notes |
|---|---|---|
| 01 POS open-session race | in progress | Atomic open, same opening cash is a retry, different cash is refused. |
| 02 Payroll replay | pending | Savepoint after unique violation; same pay date and notes only. |
| 03 Request-key contract | pending | |
| 04 Group Party replay | pending | Group scope, not the selected company. |
| 05 Converted draft replay and FY date | pending | |
| 06 Authorised replay | pending | |
| 07 Voucher cutover preflight | pending | No edit to 00081. |
| 08 GST issuer identity | pending | Cursor owns posting attribution. Duet owns report UI. |
| 09 Stock and billing engine | pending | Keep D2 until precedence is settled. |
| 10 Enforce rollout evidence | pending | Docs and synthetic proof only. No live flag change. |
| 11 Allocation reporting | pending | |
| 12 Route contracts and load | pending | |
| 13 F09 rollback proof | pending | Old #112 F09 failure is not an open confirmed defect. |
| 14 Deploy summary | pending | No live deploy. |
| 15 F28 and F33 | pending | F28 stays pending without approved HTTPS staging. |
| 16 F56/F94 | pending | Category evidence only. No invented weights. F95 stays HOLD. |

## Owner decisions

- Leading-zero voucher identifiers, if a rule would change.
- Stock override and product-eligibility precedence before any activation change.
- F95 remains HOLD.
- T01–T64 exact rows wait for Rajan's approved redacted extract.
