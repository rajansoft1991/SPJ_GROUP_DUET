# Employee request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-employee-identity-9bfb` from `cursor-master-identity-9bfb`. Stacked on the master identity PR. |
| Rule | A new employee without a UUID `Idempotency-Key` is refused and writes nothing. The same key returns the employee the first request made, including a blank code that was assigned automatically. The form keeps one identity for the open dialog. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. Employee CSV import keeps its own key rule. |
| Checks | `TestEmployeeNeedsRequestIdentity`, `TestCodeLock` and `TestF24AccessSweep` passed locally on 26 December 2026. Frontend `tsc --noEmit` and `codelock-edit.test.tsx` passed. |
| Previous pushed full SHA | none |
| Next | Stacked on the master identity PR. Merge this PR only after that PR is merged and this PR CI is green. |
