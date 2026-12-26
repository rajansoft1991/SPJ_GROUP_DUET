# Account request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-account-identity-9bfb` from `cursor-party-identity-9bfb`. Stacked on the party identity PR. |
| Rule | A new account without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the account the first request made, so a lost reply is not shown as a duplicate code. The form keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Bank owner and operators stay on the existing bank save. |
| Checks | `TestAccountNeedsRequestIdentity`, `TestCodeLock` and `TestF23ScopeModes` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the party identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
