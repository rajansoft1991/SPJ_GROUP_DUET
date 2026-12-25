# BOUNCE-01: cheque bounce reversed on the bounce date

Owner decision OD6 (Rajan, 22 Dec 2026, his words "Bounce ki tareekh"): when the cheque of an approved
receipt or payment bounces, its reversal posts on the bounce date, not on the original date. Reports
for earlier dates do not change, and a bounce dated in an open year is accepted even when the
original year is closed. Builds on REFUND-01 (which builds on CONTRA-01); merge those first.

## What it does

- Cancelling an approved receipt or payment now takes the date the cancellation takes effect
  (default today; not before the receipt's or payment's own date, not after today) and a "cheque
  bounced" mark. The reversing journal entry is dated that day; the original entry keeps its date.
- The period lock and working year are checked on the effective date (`ledger.ReverseOn`), so a
  bounce in an open period is accepted even if the original date is now locked or in a closed year.
- The invoices or bills the receipt or payment settled are owed again at once, as before.
- `payments.cancel_effective_on` and `payments.bounced` (migration 00079) keep the date and the mark;
  rows cancelled before this change keep NULL and were reversed on their own date.
- The receipt or payment page shows "Cheque bounced on ..." or "Cancelled with effect from ...".
  The cancel dialog has the bounce tick box and the date.
- Other documents (invoices, bills, journals) still reverse on their original date: OD6 covers
  receipts and payments; DD5 (a wrong entry reversed on the actual cancel date for every document)
  is a delegated default, not an owner decision, and is not built here.

## Checks

- `go test ./internal/finance -run TestPaymentBounceDate` (synthetic): a bounce before the receipt
  date or in the future is refused; a bounce posts the reversal on the bounce date; the bank balance
  the day before the bounce still shows the receipt and is zero on the bounce date; the receipt page
  returns cancelDate and bounced.
- Frontend `payment-bounce.test.tsx`: the dialog sends reason, date and bounced; a cancelled receipt
  shows the bounce date.
