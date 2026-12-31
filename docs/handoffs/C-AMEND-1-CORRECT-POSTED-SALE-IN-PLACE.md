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
