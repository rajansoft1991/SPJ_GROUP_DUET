# F41 · Stock, accounts and audit stay together

Sales invoice approval writes stock, the journal and the audit row in one transaction.

`TestF41SalesApprovalAtomic` installs a disposable trigger that fails the stock insert, then the journal insert, then the approval audit insert. Each failure leaves the invoice in draft, with no stock move, no journal and no approval audit. After the trigger is dropped, one retry posts the invoice once. A second approval is refused and does not add another journal.

`TestF41OtherPostingPathsAtomic` repeats the same injected failure on:

- purchase bill approval: stock, ledger and `purchase.bill_approved`
- journal approval: the draft-to-posted update and `finance.journal_approved`
- payment approval: settlement, ledger and `finance.payment_approved`
- inventory adjustment approval: stock, ledger and `inventory.stock_adjustment_approved`
- POS sale: stock, ledger and `pos.sale_created`

Each failure leaves the document unchanged. One retry posts it once. A second approve or a repeated POS submit does not add another journal or stock move.

Concurrent period close is covered by `TestJournalAndReferenceIntegrity`.

CI runs both F41 tests with `SPJ_REQUIRE_DB_TESTS=1`.
