# Leave request identity

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while PR #102 is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-leave-request-identity-9bfb` from `cursor-leave-type-identity-9bfb` at `1963faf`. Not pushed. |
| Rule | A new leave request without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the leave request the first request made. The form keeps one identity for the open dialog. Approve, reject and cancel stay without a create key. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestLeaveRequestNeedsRequestIdentity` and `TestLeaveTypeNeedsRequestIdentity` passed locally on 26 December 2026. Frontend `tsc --noEmit` passed. Regression and recovery test packages compiled. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
