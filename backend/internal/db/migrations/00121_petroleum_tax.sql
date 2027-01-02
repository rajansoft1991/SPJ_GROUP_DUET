-- +goose Up
-- Petroleum tax handoffs (FP-C5). Nil-rated, exempt and non-GST stay separate.
-- A GST rate of 0 is not enough to call a supply non-GST. Existing 0% rows stay nil-rated
-- until an item is marked otherwise. Purchase-of-goods withholding is recorded on the bill
-- only when the company is marked as a goods-purchase buyer. The rate is entered, not fixed.

ALTER TABLE items
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));
UPDATE items SET gst_supply = 'nil' WHERE gst_rate = 0;

ALTER TABLE sales_invoice_lines
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));
ALTER TABLE pos_sale_lines
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));
ALTER TABLE pos_return_lines
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));
ALTER TABLE note_lines
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));
ALTER TABLE purchase_bill_lines
  ADD COLUMN gst_supply text NOT NULL DEFAULT 'taxable'
  CHECK (gst_supply IN ('taxable', 'nil', 'exempt', 'non_gst'));

-- Filed GST periods refuse a line change. This backfill only records the class already
-- implied by the item or the saved rate, so the period lock is held off for these updates.
ALTER TABLE sales_invoice_lines DISABLE TRIGGER USER;
ALTER TABLE pos_sale_lines DISABLE TRIGGER USER;
ALTER TABLE pos_return_lines DISABLE TRIGGER USER;
ALTER TABLE note_lines DISABLE TRIGGER USER;
ALTER TABLE purchase_bill_lines DISABLE TRIGGER USER;

UPDATE sales_invoice_lines l SET gst_supply = COALESCE(
  (SELECT i.gst_supply FROM items i WHERE i.id = l.item_id),
  CASE WHEN l.gst_rate = 0 THEN 'nil' ELSE 'taxable' END);
UPDATE pos_sale_lines l SET gst_supply = COALESCE(
  (SELECT i.gst_supply FROM items i WHERE i.id = l.item_id),
  CASE WHEN l.gst_rate = 0 THEN 'nil' ELSE 'taxable' END);
UPDATE pos_return_lines l SET gst_supply = COALESCE(
  (SELECT i.gst_supply FROM items i WHERE i.id = l.item_id),
  CASE WHEN l.gst_rate = 0 THEN 'nil' ELSE 'taxable' END);
UPDATE note_lines l SET gst_supply = COALESCE(
  (SELECT i.gst_supply FROM items i WHERE i.id = l.item_id),
  CASE WHEN l.gst_rate = 0 THEN 'nil' ELSE 'taxable' END);
UPDATE purchase_bill_lines l SET gst_supply = COALESCE(
  (SELECT i.gst_supply FROM items i WHERE i.id = l.item_id),
  CASE WHEN l.gst_rate = 0 THEN 'nil' ELSE 'taxable' END);

ALTER TABLE sales_invoice_lines ENABLE TRIGGER USER;
ALTER TABLE pos_sale_lines ENABLE TRIGGER USER;
ALTER TABLE pos_return_lines ENABLE TRIGGER USER;
ALTER TABLE note_lines ENABLE TRIGGER USER;
ALTER TABLE purchase_bill_lines ENABLE TRIGGER USER;

-- +goose StatementBegin
CREATE FUNCTION snapshot_gst_supply() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.item_id IS NOT NULL THEN
    SELECT gst_supply INTO NEW.gst_supply FROM items WHERE id = NEW.item_id;
  END IF;
  IF NEW.gst_supply IS NULL OR NEW.gst_supply = '' THEN
    NEW.gst_supply := CASE WHEN NEW.gst_rate = 0 THEN 'nil' ELSE 'taxable' END;
  END IF;
  RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER sales_invoice_lines_gst_supply BEFORE INSERT ON sales_invoice_lines
  FOR EACH ROW EXECUTE FUNCTION snapshot_gst_supply();
CREATE TRIGGER pos_sale_lines_gst_supply BEFORE INSERT ON pos_sale_lines
  FOR EACH ROW EXECUTE FUNCTION snapshot_gst_supply();
CREATE TRIGGER pos_return_lines_gst_supply BEFORE INSERT ON pos_return_lines
  FOR EACH ROW EXECUTE FUNCTION snapshot_gst_supply();
CREATE TRIGGER note_lines_gst_supply BEFORE INSERT ON note_lines
  FOR EACH ROW EXECUTE FUNCTION snapshot_gst_supply();
CREATE TRIGGER purchase_bill_lines_gst_supply BEFORE INSERT ON purchase_bill_lines
  FOR EACH ROW EXECUTE FUNCTION snapshot_gst_supply();

CREATE TABLE company_tax_settings (
  company_id       uuid PRIMARY KEY REFERENCES companies(id),
  tds_goods_buyer  boolean NOT NULL DEFAULT false
);
ALTER TABLE company_tax_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE company_tax_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON company_tax_settings
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON company_tax_settings TO erp_app;

ALTER TABLE purchase_bills
  ADD COLUMN tds_section text CHECK (tds_section IS NULL OR tds_section = '194Q'),
  ADD COLUMN tds_rate numeric(5,2) NOT NULL DEFAULT 0 CHECK (tds_rate >= 0 AND tds_rate <= 30),
  ADD COLUMN tds_base numeric(18,2) NOT NULL DEFAULT 0 CHECK (tds_base >= 0),
  ADD COLUMN tds_amount numeric(18,2) NOT NULL DEFAULT 0 CHECK (tds_amount >= 0),
  ADD COLUMN seller_collected_tax boolean NOT NULL DEFAULT false,
  ADD CONSTRAINT purchase_bills_tds_check CHECK (
    (tds_section IS NULL AND tds_amount = 0) OR
    (tds_section IS NOT NULL AND tds_amount > 0 AND tds_amount < total AND NOT seller_collected_tax)
  );

-- +goose Down
ALTER TABLE purchase_bills DROP CONSTRAINT IF EXISTS purchase_bills_tds_check;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS seller_collected_tax, DROP COLUMN IF EXISTS tds_amount,
  DROP COLUMN IF EXISTS tds_base, DROP COLUMN IF EXISTS tds_rate, DROP COLUMN IF EXISTS tds_section;
DROP TABLE IF EXISTS company_tax_settings;
DROP TRIGGER IF EXISTS purchase_bill_lines_gst_supply ON purchase_bill_lines;
DROP TRIGGER IF EXISTS note_lines_gst_supply ON note_lines;
DROP TRIGGER IF EXISTS pos_return_lines_gst_supply ON pos_return_lines;
DROP TRIGGER IF EXISTS pos_sale_lines_gst_supply ON pos_sale_lines;
DROP TRIGGER IF EXISTS sales_invoice_lines_gst_supply ON sales_invoice_lines;
DROP FUNCTION IF EXISTS snapshot_gst_supply();
ALTER TABLE purchase_bill_lines DROP COLUMN IF EXISTS gst_supply;
ALTER TABLE note_lines DROP COLUMN IF EXISTS gst_supply;
ALTER TABLE pos_return_lines DROP COLUMN IF EXISTS gst_supply;
ALTER TABLE pos_sale_lines DROP COLUMN IF EXISTS gst_supply;
ALTER TABLE sales_invoice_lines DROP COLUMN IF EXISTS gst_supply;
ALTER TABLE items DROP COLUMN IF EXISTS gst_supply;
