# Voucher and operational gaps · local draft

Current developer: CURSOR since 2026-12-25. Draft PR requested by Rajan on 2026-12-25.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: analyse SPJ_GROUP_DUET and fix voucher and operational gaps that can be fixed now. |
| Branch | `cursor-voucher-ops-gaps-9bfb` from main `fa9db59`. |
| Phase 1 voucher | Filed GST period refusals now answer 409 `gst_period_filed` instead of 500. Closed-year and closed-books database refusals answer 409 `period_closed`. A journal CSV commit needs one Idempotency-Key and a repeat returns the first answer. Customer, supplier, item and employee CSV commits do the same, so a blank-code retry cannot add a second row. |
| Phase 2 operational | Current docs that still said locations are group-shared, or G6a/G6b unbuilt, now match main. Remaining stale G7 design and F47 checklist lines now say G7-01 is built. `sharedWith` stays: G7 left some pre-G7 shared locations for review. Attendance import upserts marks, and bank statement import uses `ON CONFLICT DO NOTHING`, so those retries do not create a second row. |
| Not changed | Scope flags stay off. F95 HOLD. F28 PENDING. MASTER-07 keep. HSN quantity on price notes and one GSTIN per state stay as G03 recorded. Negative stock stays held. Numbering cut-over stays off. REFUND-01 stays on open PR #90. BOUNCE-01 and HO-POST-01 have no written rule in this repo. Manufacturing cost visibility stays as G04 recorded: a later correction needs its own approval. |
| Checks | `go test ./internal/httpx`; `TestF81RecoverableWrites` on a disposable local PostgreSQL 17 database. Journal import without a key answered 422, the same key replayed the first draft, and a changed body answered 409. Customer import with a blank code did the same: no key 422, first commit 200, same-key retry 200 with the first customer, changed body 409, one customer. Masters `TestItemFormUsesUnits` passed with an import key. |
