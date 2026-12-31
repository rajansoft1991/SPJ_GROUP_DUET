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

## How the Fixed Pump uses it

Today (#126) a correction cancels the shift's vouchers on the correction date and posts new ones on
the pump day under the next round's keys. Once C-AMEND-1 exists, the reclose amends each voucher of
the first close in place (same numbers) and no cancel or reversal is posted. The pump already keeps
the field-wise record of each round (`pump_shift_corrections`).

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

1. Reopen: no `takeBack`; the shift reads Correction, the first close's vouchers stay posted.
2. Reclose: `buildPlan`-style comparison of the first close's vouchers with the corrected shift:
   an invoice whose lines changed is amended; a line added to a customer slip with no invoice yet
   gets a new invoice (a new sale, not a replacement); a slip deleted cancels its invoice (the sale
   did not happen), on the pump day; the shift journal is amended through `AmendJournal`.
3. The round record keeps the amendment ids beside the field-wise changes.
4. Tests: 10 → 15 L, 15 → 8 L, rate and amount change, slip added and deleted, two rounds, an
   amend failing half way (all rolled back), a settled receipt refusing the amend.
