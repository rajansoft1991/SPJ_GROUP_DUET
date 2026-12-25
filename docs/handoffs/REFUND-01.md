# REFUND-01: Refund voucher (RF)

Owner decision (Rajan, 2026-12-22, COMMON-00): contra and refund are separate vouchers with their own
type codes ("Alag voucher"); contra CT, refund RF. Builds on CONTRA-01 (#88); merge #88 first.

## What it does

- A refund is a manual journal entry marked `voucher_type = 'RF'` (migration 00078 widens the check
  to JV, CT, RF; the constraint is renamed `journal_entries_voucher_kind`).
- Duet default (not an owner decision; reversible): a refund is money paid back to a customer or
  received back from a supplier. Every line is a cash or bank account, or a customer or supplier
  (receivables or payables with the party named); it needs at least one cash or bank line and at
  least one party line. A bank account owned by another branch is refused as for payments.
- Refund to a customer: debit the customer, credit cash or bank. Refund from a supplier: debit cash
  or bank, credit the supplier. The party line moves the party's ledger and ageing like any other
  journal party line; it is not allocated against a bill or invoice.
- Approval numbers it from its own series (`finance.refund`), `BRANCH/RF/FY/NNNN`.
- Shows as "Refund" in the journal list (filter `refund`), detail, print ("Refund voucher"), Day Book,
  account ledger and bank book. Screens: Journal entries › New refund, Business › New › Refund
  (`finance/journals/new?type=refund`).

## Not in this change

- No refund against a specific invoice, bill or credit note (bill-wise allocation), no GST on
  advance refunds (adviser item in COMMON-03), no change to payments or live data.

## Checks

- `go test ./internal/finance -run TestRefundVoucher` (synthetic): refuses other accounts, a refund
  with no party or no cash/bank line and another branch's bank; numbers RF/0001 and RF/0002;
  Refund filter and Day Book type.
- Frontend: entry-forms suite runs the refund form; a dedicated test checks the account list and
  `voucherType: "RF"`.
