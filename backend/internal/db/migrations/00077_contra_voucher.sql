-- CONTRA-01 (Rajan, 22 Dec 2026, "Alag voucher"): a contra is its own voucher with its own type code
-- CT and its own number series, for money moved between cash and bank accounts of the company. It is
-- kept as a manual journal entry marked CT, so it is posted, reversed, period-locked, reconciled and
-- shown exactly as journal vouchers are; only the voucher type, the series and the account rule
-- (cash and bank accounts only, no party) differ. Every existing entry is a JV.

-- +goose Up
ALTER TABLE journal_entries ADD COLUMN voucher_type text NOT NULL DEFAULT 'JV';
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_voucher_type_check
  CHECK (voucher_type IN ('JV', 'CT') AND (voucher_type = 'JV' OR source = 'manual'));

-- +goose Down
-- A contra stays in the books as a journal voucher; only its CT mark goes.
ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS journal_entries_voucher_type_check;
ALTER TABLE journal_entries DROP COLUMN IF EXISTS voucher_type;
