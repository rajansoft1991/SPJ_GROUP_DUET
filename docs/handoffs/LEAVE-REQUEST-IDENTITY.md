# Leave request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-leave-request-identity-9bfb` from `cursor-leave-type-identity-9bfb`. Stacked on the leave-type identity PR. |
| Rule | A new leave request without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the leave request the first request made. The form keeps one identity for the open dialog. Approve, reject and cancel stay without a create key. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestLeaveRequestNeedsRequestIdentity` and `TestLeaveTypeNeedsRequestIdentity` passed locally on 26 December 2026. Frontend `tsc --noEmit` passed. Regression and recovery test packages compiled. |
| Previous pushed full SHA | none |
| Next | Stacked on the leave-type identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
