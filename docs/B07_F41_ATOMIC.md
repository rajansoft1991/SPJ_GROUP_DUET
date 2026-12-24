# F41 · Stock, accounts and audit stay together

Sales invoice approval writes stock, the journal and the audit row in one transaction.

`TestF41SalesApprovalAtomic` installs a disposable trigger that fails the stock insert, then the journal insert, then the approval audit insert. Each failure leaves the invoice in draft, with no stock move, no journal and no approval audit. After the trigger is dropped, one retry posts the invoice once. A second approval is refused and does not add another journal.

Purchase, POS, journal, payment and inventory posting still need the same injected-failure proof. Concurrent period close is covered by `TestJournalAndReferenceIntegrity`.
