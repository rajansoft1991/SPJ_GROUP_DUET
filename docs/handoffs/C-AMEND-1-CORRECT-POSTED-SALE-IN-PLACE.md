# C-AMEND-1: correct a posted sale in place (Common, for Cursor)

Owner rule (Rajan, 31 Dec 2026, Fixed Pump #126 thread): a wrong sale is not reversed. The same
entry is corrected: "jo sale 10 l thi usi ko badha kar 15 ltr krenge ... 15 ltr wala hi entry 10 ltr
ka update krenge, na ki reverse krenge" and "puarane sale ko hi sudhar kar entry krenge". The
corrected shift posts on its own pump day ("Asli pump din par").

## What Common needs (posting and stock engines are Cursor's)

1. An amend of an approved sales invoice that keeps its number, date and party, and changes its lines
   (litres, rate, amount), totals and round off.
2. The same amend for the invoice's journal (`ledger.SalesInvoice`), its stock moves
   (`stock.SalesInvoice` / `PlaceInvoiceMoves`), a receipt (`payments`, allocations) and a pump shift
   journal (`ledger.PostJournal` source `pump.shift`), each in one transaction.
3. A full before and after record per amend: who, when, reason, every changed line and field.
4. Refusals: the invoice's date in closed books (`ledger.CheckOpen`); a GST-filed period once that lock
   exists; an active e-invoice or e-way bill; receipts or notes settled against it beyond the new total.
5. Reports read the amended figures; the amend history shows behind each voucher.

## Status (checked 1 Jan 2027 against main 5fe469e6)

**Blocked.** Common on main has no amend of a posted invoice, receipt or journal (no
`AmendJournal`, `AmendSalesInvoice`, `AmendReceipt` or amendment record). The pump does not bypass
Common and does not treat whole-shift Take back as an amendment.

## How the Fixed Pump uses it today (#126, FPR-01 to FPR-04)

A reopen keeps every posting of the first close and records them in the round (`before.vouchersKept`,
ids of invoices, receipts and journals, receipt allocations). A change to a posted entry is refused
(`409 amend_pending`) before anything changes; Shift Details, declared reasons and handovers can be
corrected; the reclose posts nothing. The reclose and any settlement first check that the recorded
postings still stand (FPR-04); a shift reopened by the old cancel-and-repost version reads Recovery
required (FPR-03). Once C-AMEND-1 exists, the reclose amends each voucher of the first close in place
(same ids and numbers) and no cancel or reversal is posted.

## Smallest missing interface (what the pump needs first)

1. `AmendSalesInvoice(ctx, tx, id, lines, userID, reason) (Amendment, error)`: same id, number,
   date and party; new lines, totals and round off; the invoice's journal and stock moves replaced
   in the same transaction at the invoice date. This alone covers the summary sale and credit slips
   (litres and rate changes).
2. `AmendReceipt(ctx, tx, id, amount, allocs, userID, reason) error`: same id, number and date; new
   amount and allocations; refuses allocations above a document's open amount.
3. `voucher_amendments` (shared migration): company, doc type, doc id, before, after, reason, by,
   at, caller's reference (the pump passes shift id and round).

`AmendJournal` for the pump's own shift journal (cash lines, expenses) can follow as a second step.

### Test contract (Common side, synthetic, isolated PostgreSQL)

| Case | Expectation |
|---|---|
| Summary invoice 10 L amended to 15 L, then to 8 L, with offsetting summary litres so the meters stay fixed | Same invoice id and number each time; lines, totals, journal and stock moves equal a fresh posting of the final figures; two amendment records |
| Rate changed on the same litres | Amount, journal and round off follow; stock quantity unchanged |
| Two amends on two different correction dates | Both keep the invoice date (pump day); records carry their own dates |
| Receipt amended below what it already allocates, or an allocation above an invoice's open amount | Refused, nothing changed |
| Invoice date in closed books (`ledger.CheckOpen`) | Refused with the lock date, nothing changed |
| Failure part way (e.g. the stock step fails after the journal step) | Whole transaction rolls back: invoice, journal, stock and amendment record as before |
| Cancelled or reversed voucher | Refused |
| Active e-invoice or e-way bill, GST-filed period (once that lock exists) | Refused |

### Pump tests to add once it lands (#126)

10 → 15 → 8 L through two rounds on the same summary invoice, rate change, credit slip added (new
invoice) and deleted (cancel on the pump day), over-allocation refused, locked period refused,
failure mid-reclose rolls back the reclose, and FPR-04 evidence updated to the amended figures.

## Separate Common dependencies (not part of C-AMEND-1)

- C-PAY-1: payroll recovery of a salesman shortage (the pump posts the shortage to Salary advances
  or an employee receivable; the payroll deduction itself is Common's).
- C-HOLD-1: credit hold (stop billing) at the pump's credit slips.
- Bill-wise payment allocation for Payment Made to a party (the pump posts the payment; picking the
  bills it settles is Common's).

## Conflicts to settle with Rajan when it is built

- D1 (25 Dec): a wrong-entry cancel reverses on the cancel date. This rule is for Fixed Pump
  corrections; whether it changes D1 for other vouchers is not decided.
- Common's "issued numbers stay" holds: the number stays, only the content changes.

## Proposed interfaces (for Cursor to confirm or change)

```go
// internal/ledger: replace the lines of an approved entry in place; same entry id, number, date.
// Refuses a date in closed books (CheckOpen), a cancelled or reversed entry, and lines that do not
// balance. Writes the old and new lines to an amendment record (who, when, reason, source round).
func AmendJournal(ctx context.Context, tx pgx.Tx, source string, sourceID uuid.UUID, lines []JournalLine, userID uuid.UUID, reason string) error

// internal/ledger + internal/stock: amend an approved sales invoice in place (same id, number,
// date, party): new lines, totals and round off; its journal re-derived through AmendJournal;
// its stock moves replaced by the new quantities at the same date and cost rule. Refuses an active
// e-invoice or e-way bill, a GST-filed period (once that lock exists), and receipts or notes that
// already settle more than the new total.
func AmendSalesInvoice(ctx context.Context, tx pgx.Tx, id uuid.UUID, lines []InvoiceLine, userID uuid.UUID, reason string) (Amendment, error)

// internal/ledger: amend an approved receipt's amount and allocations in place (same number and
// date); allocations above a document's new open amount are refused.
func AmendReceipt(ctx context.Context, tx pgx.Tx, id uuid.UUID, amount int64, allocs []Allocation, userID uuid.UUID, reason string) error

// Amendment is what changed, for the pump's round record and for reports.
type Amendment struct {
	ID          uuid.UUID
	Before      json.RawMessage
	After       json.RawMessage
}
```

Each call runs inside the caller's transaction, so a failure part way rolls back every amend of
the reclose. A schema for the amendment record (`voucher_amendments`: company, doc type, doc id,
round, before, after, reason, by, at) is Cursor's shared migration.

## What the pump does once these exist

1. Reopen: already as today: no `takeBack`; the shift reads Correction, the first close's vouchers stay posted.
2. Reclose: `buildPlan`-style comparison of the first close's vouchers with the corrected shift:
   an invoice whose lines changed is amended; a line added to a customer slip with no invoice yet
   gets a new invoice (a new sale, not a replacement); a slip deleted cancels its invoice (the sale
   did not happen), on the pump day; the shift journal is amended through `AmendJournal`.
3. The round record keeps the amendment ids beside the field-wise changes.
4. Tests: 10 → 15 L, 15 → 8 L, rate and amount change, slip added and deleted, two rounds, an
   amend failing half way (all rolled back), a settled receipt refusing the amend.
