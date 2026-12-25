# CONTRA-01: Contra voucher (CT)

Owner decision (Rajan, 2026-12-22, COMMON-00): contra and refund are separate vouchers with their own
type codes ("Alag voucher"); contra is CT, refund is RF. This change does CT only.

## What it does

- A contra is a manual journal entry marked `voucher_type = 'CT'` (migration 00077; every existing
  entry and every document posting stays `JV`). The database refuses CT on anything but a manual entry.
- It reuses the journal voucher flow: drafts, edit, approval, period lock, working year, cancellation
  by a linked reversal, print, rights (`finance.journal`). A reversal keeps the voucher type.
- Every line must be a cash or bank account (`group_code = 'cash_bank'`), and a bank account owned by
  another branch is refused as for payments (`checkBankUse`).
- Approval numbers it from its own series (`finance.contra`), `BRANCH/CT/FY/NNNN`, separate from JV.
  The 16-character format is unchanged (CutoverDate still empty); CT is in `codes.VoucherTypes`.
- It shows as "Contra" in the journal list (new source filter `contra`; `manual` now means JV only),
  the detail page, the print ("Contra voucher"), the Day Book, the account ledger and the bank book.
- Screens: Journal entries › New contra, and Business › New › Contra, both open
  `finance/journals/new?type=contra`, which lists only cash and bank accounts.

## Not in this change

- Refund voucher (RF), cheque bounce on the bounce date and unmapped admin-only HO posting limits
  follow as REFUND-01, BOUNCE-01 and HO-POST-01.
- No change to payments, bank reconciliation rules, imports (an imported journal stays JV) or live data.

## Checks

- `go test ./internal/finance -run TestContraVoucher` (synthetic): refuses a non-cash account,
  another branch's bank and an unknown type; CT and JV number separately; list filter, detail,
  Day Book and bank ledger say Contra; the reversal stays CT.
- Frontend: entry-forms suite runs the contra form; a dedicated test checks the account list and
  that the save sends `voucherType: "CT"`.
