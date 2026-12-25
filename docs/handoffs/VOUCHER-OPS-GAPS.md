# Voucher and operational gaps · local draft

Current developer: CURSOR since 2026-12-25. Local draft only. Not pushed.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: analyse SPJ_GROUP_DUET and fix voucher and operational gaps that can be fixed now. |
| Branch | `cursor/voucher-ops-gaps-9bfb` from main `fa9db59`. |
| Phase 1 voucher | Filed GST period refusals now answer 409 `gst_period_filed` instead of 500. |
| Phase 2 operational | Current docs that still said locations are group-shared, or G6a/G6b unbuilt, now match main. |
| Not changed | Scope flags stay off. F95 HOLD. F28 PENDING. MASTER-07 keep. HSN quantity on price notes and one GSTIN per state stay as G03 recorded. Negative stock stays held. Numbering cut-over stays off. REFUND-01 stays on open PR #90. BOUNCE-01 and HO-POST-01 have no written rule in this repo. |
