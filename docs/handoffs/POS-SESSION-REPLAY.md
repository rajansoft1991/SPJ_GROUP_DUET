# POS session replay

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push every ready draft.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: push every ready draft. Merge as each PR CI goes green, in stack order. |
| Branch | `cursor-pos-session-replay-9bfb` from `cursor-approve-inactive-item-9bfb`. Stacked on the approve-inactive-item PR. |
| Rule | Opening a cash session again while the same user already has one open at that store returns the open session. A second session is not written. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestPOSSessionReplay` passed locally on 26 December 2026. The second open returned 200 with the same session id and wrote one session. |
| Previous pushed full SHA | none |
| Next | Stacked on the approve-inactive-item PR. Merge this PR only after that PR is merged and this PR CI is green. |
