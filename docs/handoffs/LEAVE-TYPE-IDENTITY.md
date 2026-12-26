# Leave type request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-leave-type-identity-9bfb` from `cursor-account-identity-9bfb`. Stacked on the account identity PR. |
| Rule | A new leave type without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the leave type the first request made. The form keeps one identity for the open dialog. Edit stays without a create key. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Leave requests stay as they are. |
| Checks | `TestLeaveTypeNeedsRequestIdentity` and `TestCodeLock` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the account identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
