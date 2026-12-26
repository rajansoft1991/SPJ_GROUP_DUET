-- DUET-FIX 03 (REFUND-01 follow-up): a refund voucher may name the advance it pays back, a
-- customer's receipt or a supplier's payment that is not set against bills. The approved refund
-- then uses up that much of the advance, so the payment's unallocated amount, the ageing report's
-- advance and the party's ledger agree, and the same advance cannot be refunded or allocated
-- twice. Cancelling the refund gives the advance back. Existing refunds name no advance and keep
-- their history.
-- +goose Up
ALTER TABLE journal_entries ADD COLUMN refund_payment_id uuid REFERENCES payments(id);
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_refund_source
  CHECK (refund_payment_id IS NULL OR voucher_type = 'RF');
CREATE INDEX journal_entries_refund_payment ON journal_entries (refund_payment_id) WHERE refund_payment_id IS NOT NULL;
-- +goose Down
DROP INDEX IF EXISTS journal_entries_refund_payment;
ALTER TABLE journal_entries DROP CONSTRAINT IF EXISTS journal_entries_refund_source;
ALTER TABLE journal_entries DROP COLUMN IF EXISTS refund_payment_id;
