# Negative stock D2

Current developer: CURSOR since 2026-12-25. Local draft. Do not push until Rajan says to push.

| Field | Record |
|---|---|
| Assignment | Rajan, 25 December 2026: negative-stock owner answer, recorded as D2. |
| Branch | `cursor-scope-flags-enforce-9bfb`. Local only. |
| Decision | Negative stock blocked by default. Admin exemption by branch and Type of Business. Where the block applies, override still works. Below-zero goods use last known cost. Purchase-bill cancel that would take sold goods below zero is refused; correction is a debit note. |
| Not changed | Sales and POS can still take stock below zero. Transfer, adjustment and production still refuse a short branch, with no override. Purchase-bill cancel still sends sold goods out. No exemption table, override right or live setting. |
| Still needed | How override works. Runtime build waits for that answer. |
