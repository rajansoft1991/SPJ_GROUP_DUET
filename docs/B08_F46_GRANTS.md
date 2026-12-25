# F46 · Grant and mapping inventory

Status: VERIFIED on the B08 branch, awaiting Rajan's merge. Nothing was written. No grant, mapping or flag changed.

`f22access.CompareGroup` reads one group in a read-only transaction. It uses the F22 conversion dry run, then lists unmapped operating branches, head offices, company-only users, head-office users, overlapping roles, owners and approval limits.

## Proof

`TestF46GrantInventory` on a fresh disposable database, group SYNF. Companies COMA and COMB share type GOODS_TRADER. COMA has mapped BRX1, unmapped BRX2 and unmapped head office HOAA. COMB has mapped BRY1.

| Case | Result |
|---|---|
| Type grant | Today opens COMA and COMB whole. Proposed candidates stay on mapped branches only. Flagged review and lost. |
| Company-only user | Direct. Same reach. Listed. |
| Head-office user | Direct on COMA/HOAA. Listed. HOAA is not treated as an unmapped operating branch. |
| Overlapping roles | One user holds a company grant and a branch grant. Listed. |
| Owner | Super admin and GROUP_ADMIN listed. |
| Approval limit | STORE_APPROVER keeps 50000.00 on the proposed grant. |
| Writes | Grant fingerprint unchanged. Widened count 0. |

`ACCESS_SCOPE` and `OPERATIONAL_SCOPE` stay off. F47 was later built as G7-01 (`00071`) and location row-level security (`00076`).
