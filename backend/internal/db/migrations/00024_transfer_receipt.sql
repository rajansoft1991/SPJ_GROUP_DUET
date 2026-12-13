-- +goose Up
-- Goods in transit. A transfer approved from now on takes the goods out of the sending branch on
-- approval; they are in transit until the receiving branch confirms they arrived, which brings
-- them into its stock on the date of receipt. Transfers approved before this change moved both
-- ends at once: they keep needs_receipt false and count as received on their own date.

ALTER TABLE stock_docs
  ADD COLUMN needs_receipt boolean NOT NULL DEFAULT false,
  ADD COLUMN received_date date,
  ADD COLUMN received_by   uuid REFERENCES users(id),
  ADD COLUMN received_at   timestamptz,
  ADD COLUMN receipt_note  text;

UPDATE stock_docs SET received_date = doc_date, received_by = posted_by, received_at = posted_at
 WHERE kind = 'transfer' AND status <> 'draft' AND posted_at IS NOT NULL;

CREATE INDEX stock_docs_in_transit ON stock_docs (company_id, to_branch_id)
 WHERE kind = 'transfer' AND status = 'posted' AND received_at IS NULL AND deleted_at IS NULL;

-- The receiving branch's entry when it confirms receipt: Goods in transit to Stock in hand.
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order','pos.sale','pos.session',
  'inventory.stock_transfer_receipt'));

-- A transfer that is received has two entries of its own, one per source.
DROP INDEX journal_entries_posting;
CREATE UNIQUE INDEX journal_entries_posting ON journal_entries (source, source_id)
  WHERE source_id IS NOT NULL AND reversal_of IS NULL AND source <> 'finance.closing';

-- +goose Down
DROP INDEX journal_entries_posting;
CREATE UNIQUE INDEX journal_entries_posting ON journal_entries (source_id)
  WHERE source_id IS NOT NULL AND reversal_of IS NULL AND source <> 'finance.closing';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order','pos.sale','pos.session'));
DROP INDEX stock_docs_in_transit;
ALTER TABLE stock_docs DROP COLUMN needs_receipt, DROP COLUMN received_date, DROP COLUMN received_by,
  DROP COLUMN received_at, DROP COLUMN receipt_note;
