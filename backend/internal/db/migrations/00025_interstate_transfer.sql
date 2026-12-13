-- +goose Up
-- Transfers between states. Goods sent to a branch in another state are a supply between two GST
-- registrations of the same business: they go on a tax invoice with integrated tax, which the
-- sending branch reports as an outward supply and the receiving branch takes credit for when the
-- goods arrive. The tax is worked out on approval, on the cost the goods leave at.

ALTER TABLE stock_docs
  ADD COLUMN supply_type text NOT NULL DEFAULT 'intra' CHECK (supply_type IN ('intra', 'inter')),
  ADD COLUMN igst        numeric(18,2) NOT NULL DEFAULT 0,
  ADD COLUMN from_gstin  text,
  ADD COLUMN to_gstin    text;

ALTER TABLE stock_doc_lines
  ADD COLUMN hsn_code text,
  ADD COLUMN gst_rate numeric(5,2),
  ADD COLUMN igst     numeric(18,2) NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE stock_doc_lines DROP COLUMN hsn_code, DROP COLUMN gst_rate, DROP COLUMN igst;
ALTER TABLE stock_docs DROP COLUMN supply_type, DROP COLUMN igst, DROP COLUMN from_gstin, DROP COLUMN to_gstin;
