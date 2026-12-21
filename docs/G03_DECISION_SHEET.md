# Group 03 · Decision sheet

Status: decisions only. No numbering, tax, payroll or accounting rule was changed. No live GST provider was called. Product settings stay on hold.

Source: main `20e7faafa35d9c5c7198d0f63e4061a7f825512f`.

## 03.1 Numbering

Today each series is per company, branch, document type and fiscal year. Approval takes the next number under a row lock. Issued numbers are not reused.

| Document | Format today | Example on a 4-character branch | Length |
|---|---|---|---|
| Sales invoice | `BRANCH/FY/NNNN` | `HOMB/2627/0001` | 14 |
| Credit or debit note | `BRANCH/CN/FY/NNNN` or `DN` | `HOMB/CN/2627/0001` | 16 |
| Inter-state transfer | `BRANCH/TI/FY/NNNN` | `HOMB/TI/2627/0001` | 17 |
| POS sale or return | `BRANCH/C FY/NNNNN` or `R` | `HOMB/C2627/00001` | 16 |

The e-invoice and e-way bill payload accepts 1 to 16 characters. A 4-character branch transfer number is 17 characters and is refused before any provider call. That finding is already recorded in `docs/D3_TRANSFER_NUMBER_DECISION.md`. CODE-LOCK-01 refuses a new branch code that is not 4 characters. A counter past 9999 also grows the number past the reserved width.

Decisions for Rajan, not taken here:

1. Which documents must stay within 16 characters: tax invoice, credit note, debit note, transfer, POS sale and POS return.
2. Whether a new format may drop separators, and only for documents issued after a named cut-over. Old numbers stay as issued. Nothing is truncated or renumbered.
3. The sequence width after the cut-over, and the refusal when that width is exhausted.
4. Whether the fiscal-year change starts a new series on 1 April, which is what the code does today.

## 03.2 GST period

Annual closing already locks posting and cancellation on or before the closed year. There is no separate lock for a GST month that has been treated as filed. A cancellation or a back-dated approval inside an open financial year is still allowed by that annual lock.

Decision for Rajan and the tax adviser: whether a filed GST month needs its own lock, what snapshot of company and GSTIN it keeps, and who may authorise a correction. Existing annual closing stays until that decision.

## 03.3 Notes and HSN

Credit and debit notes carry quantity and value from their lines. This sheet does not change product classification, portal status or legal rules. A value-only note, if required, needs a decision before any form or posting change.

## 03.4 Adviser examples

No statutory rate was added. Examples for the adviser, using only the current books:

- an intra-state invoice and its credit note
- an inter-state invoice
- a payment with TDS, if the adviser wants that register reviewed

The adviser decides the treatment. The software does not assume it.

## 03.5 Fulfilment

No new fulfilment module was started. A request for partial delivery, back-order or dispatch tracking stays a future decision.

## Holds

Product Master, negative stock, Stop Billing, B06, F35 and PR #46 stay on hold. PR #48 and PR #49 are separate.
