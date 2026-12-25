# HO-POST-01: unmapped admin-only Head Office posts only JV, RC, PY, CT, RF

Owner decision (Rajan, 22 Dec 2026, COMMON-05 decision 5, his words "Sirf JV, RC, PY, CT, RF"): a
Head Office that stays unmapped (admin-only, allowed by G2) may post only journal vouchers, receipts,
payments, contra and refund vouchers. Builds on BOUNCE-01, REFUND-01 and CONTRA-01; merge those first.

## What it does

- `opscope.CommonOnlyAtHeadOffice` refuses a business entry at a company's active Head Office that has
  no line of business mapped (error `head_office_common_only` on `branchId`), with a reason that names
  what may still be posted there. `opscope.Check`, `CheckReady` and `ResolveType`, which every business
  entry already calls (sales invoices, purchase bills, quotations and orders, credit and debit notes,
  goods receipts, POS, stock documents, production and payroll), ask it first.
- Like the rest of the operational rule, it applies only while `OPERATIONAL_SCOPE=enforce` is set
  (F23: with the rule off, nothing is restricted until an administrator has reviewed mappings).
  Before, an enforced unmapped Head Office was already refused with the general `branch_not_ready`;
  now the reason is specific. Owner decision (Rajan, 25 Dec 2026, his words "1 Rule chalu hone par"):
  the Head Office limit applies only while the operational rule is on, so nothing changes on the live
  server until the rule is turned on.
- Journal vouchers (JV, CT, RF) and receipts and payments (RC, PY) are common entries and never ask
  opscope, so they stay open at the Head Office.
- A Head Office with at least one line of business mapped is an ordinary branch for this rule. Other
  unmapped branches are unchanged (refused only when enforcement is on, as before).

## Not in this change

- Expense allocation (G6a, booked once at the Head Office and spread to branches) and year-end
  closing are finance postings outside opscope and stay as they are.
- Entry forms still list the Head Office in their branch choice when enforcement is off; saving there
  shows the reason. No live data change.

## Checks

- `go test ./internal/opscope -run 'TestCheck|TestHeadOfficeCommonOnly'`: refused at the unmapped Head
  Office with enforcement on, unchanged with it off; a mapped branch is not refused.
- `go test ./cmd/api -run TestF23ScopeModes`: the enforced row for the admin-only Head Office now
  answers `head_office_common_only`; the rule-off row is unchanged.
- `go test ./internal/finance -run TestHeadOfficeCommonOnly` (synthetic DB): the real query refuses
  at an unmapped Head Office, not at an ordinary branch; JV, CT, RF, a receipt and a payment save there.
