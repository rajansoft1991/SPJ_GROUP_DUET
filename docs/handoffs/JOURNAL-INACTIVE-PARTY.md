# Journal inactive party

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to release a new PR.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: New PR Release. One PR at a time. |
| Branch | `cursor-journal-party-9bfb` → `main`, rebased onto main at `381b20b` after PR #102 merged. |
| Rule | Saving, editing or approving a journal, contra or refund is refused when a named customer or supplier is inactive. A journal CSV commit is refused the same way and writes nothing. The draft stays a draft. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestJournalRefusesInactiveParty` passed again after the rebase onto main. |
| Previous pushed full SHA | none |
| Next | Merge waits for this PR CI to be green. Later local drafts stay unpushed until this PR is merged and Rajan asks to push the next. |
