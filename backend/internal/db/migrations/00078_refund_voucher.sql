-- REFUND-01: a refund voucher (RF) is a manual journal entry, like a contra (CT), with its own
-- series: money paid back to a customer or received back from a supplier (Rajan, 22 Dec 2026,
-- "Alag voucher"; codes CT and RF). Every existing entry keeps its type.
-- +goose Up
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_voucher_type_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_voucher_kind
  CHECK (voucher_type IN ('JV', 'CT', 'RF') AND (voucher_type = 'JV' OR source = 'manual'));
-- +goose Down
ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS journal_entries_voucher_kind;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_voucher_type_check
  CHECK (voucher_type IN ('JV', 'CT') AND (voucher_type = 'JV' OR source = 'manual'));
