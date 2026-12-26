# Journal and payment request identity

Current developer: CURSOR since 2026-12-26. Rajan asked on 26 December 2026 to push the next PR after PR #100 merged.

| Field | Record |
|---|---|
| Assignment | Rajan, 26 December 2026: after PR #100 merges, push the next ready PR. |
| Branch | `cursor-journal-identity-9bfb` → `main`, rebased onto main at `40e4b0e` after PR #100 merged. |
| Rule | A new journal, receipt or payment without a UUID `Idempotency-Key` is refused with 422 and writes nothing. The journal and payment forms already send that header. |
| Not changed | ACCESS_SCOPE and OPERATIONAL_SCOPE stay off. Six levels unchanged. No live data. |
| Checks | `TestJournalAndPaymentNeedRequestIdentity` passed again after the rebase. Earlier local checks: inactive-party approval, F41 posting, F51 posting, financial years, F66–F83 journal and payment paths, F38, F23, F24, F45. Recovery and regression packages compiled. `TestContraVoucher` was not run: the shared test database is missing migration 79. |
| Previous pushed full SHA | none |
| Post-merge main CI | PR #100 merged at `40e4b0e`. Merge of this PR waits for this PR CI and post-merge main CI to be green. The previous main deploy of `f70dc7d` failed on a VPS SSH timeout; that is not retried here. |
