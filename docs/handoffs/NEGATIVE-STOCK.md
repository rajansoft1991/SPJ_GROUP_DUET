# Negative stock D2

Current developer: CURSOR since 2026-12-25. Rajan asked on 25 December 2026 to push the ready work.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: negative-stock owner answer, recorded as D2. Override: a user with the override right can post anyway; audit it. |
| Branch | `cursor-scope-flags-enforce-9bfb`. Local only. |
| Decision | Negative stock blocked by default. Admin exemption by branch and Type of Business. Where the block applies, Approve on `inventory.negative_stock` may override. Below-zero goods use last known cost. Purchase-bill cancel that would take sold goods below zero is refused; correction is a debit note. |
| Built | Migration `00080`. Table `negative_stock_exemptions`. Right `inventory.negative_stock` VIEW+APPROVE, given to no role by default. Super admin holds every action. Sales, POS, notes, inventory and production check stock on the way out. Untyped POS, production and stock documents may go below zero only when the branch is mapped and every mapped Type is exempt. Empty mapping stays blocked. Bill cancel is a hard refuse. Admin card on Company settings. Posting screens retry with override when the caller has the right. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE defaults stay off. No live flag, grant, mapping or production server was changed. F95 HOLD. |
| Checks | `TestNegativeStockD2` passed. Full `go test ./cmd/api/` passed. Candidate regression passed. Frontend typecheck passed. Browser: Company settings exemption save and reload; Pune invoice 50 of 20 overrode to `PUNE/2627/0001`; Andheri POS bill overrode to `ANDH/C2627/00001`. |
