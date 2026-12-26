# Leave type request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-leave-type-identity-9bfb` from `cursor-account-identity-9bfb` at `60e2ca0`. Not pushed. |
| Rule | A new leave type without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the leave type the first request made. The form keeps one identity for the open dialog. Edit stays without a create key. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Leave requests stay as they are. |
| Checks | `TestLeaveTypeNeedsRequestIdentity` and `TestCodeLock` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
