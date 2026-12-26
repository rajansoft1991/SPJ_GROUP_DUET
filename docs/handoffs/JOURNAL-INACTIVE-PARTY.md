# Journal inactive party

Current developer: CURSOR since 2026-12-26. Local draft only. Do not push until Rajan asks.

| Field | Record |
|---|---|
| Assignment | Keep the next delivery gap as a local draft. The earlier document request-identity draft stays local on `cursor-doc-identity-9bfb`. |
| Branch | `cursor-journal-party-9bfb` from `cursor-doc-identity-9bfb` at `1fee720`. Not pushed. |
| Rule | Saving, editing or approving a journal, contra or refund is refused when a named customer or supplier is inactive. A journal CSV commit is refused the same way and writes nothing. The draft stays a draft. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestJournalRefusesInactiveParty` passed locally. `TestContraVoucher` was not run: the shared test database is missing migration 79. |
| Previous pushed full SHA | none |
| Next | Keep this draft local until Rajan says to push. Push the earlier document-identity draft first, one PR at a time. |
