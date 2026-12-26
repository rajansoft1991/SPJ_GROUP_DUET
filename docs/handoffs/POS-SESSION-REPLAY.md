# POS session replay

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks. No new push while an earlier PR is unmerged.

| Field | Record |
|---|---|
| Assignment | Keep working and keep each next delivery gap as a local draft. |
| Branch | `cursor-pos-session-replay-9bfb` from `cursor-approve-inactive-item-9bfb` at `2179108`. Not pushed. |
| Rule | Opening a cash session again while the same user already has one open at that store returns the open session. A second session is not written. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestPOSSessionReplay` passed locally on 26 December 2026. The second open returned 200 with the same session id and wrote one session. |
| Previous pushed full SHA | none |
| Next | Keep this draft local. Push one ready draft only when Rajan says to push, and only after the previous PR is merged. |
