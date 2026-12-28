-- Supplier IRN and e-way bill evidence recorded on a purchase bill.
-- Older bills stay blank. A live bill keeps one IRN and one e-way bill number in the company.
-- +goose Up
ALTER TABLE purchase_bills ADD COLUMN supplier_irn text;
ALTER TABLE purchase_bills ADD COLUMN supplier_irn_date date;
ALTER TABLE purchase_bills ADD COLUMN supplier_ewb_no text;
ALTER TABLE purchase_bills ADD COLUMN supplier_ewb_date date;

ALTER TABLE purchase_bills ADD CONSTRAINT purchase_bills_supplier_irn_shape
  CHECK (supplier_irn IS NULL OR supplier_irn ~ '^[0-9A-F]{64}$');
ALTER TABLE purchase_bills ADD CONSTRAINT purchase_bills_supplier_ewb_shape
  CHECK (supplier_ewb_no IS NULL OR supplier_ewb_no ~ '^[0-9]{12}$');

CREATE UNIQUE INDEX purchase_bills_supplier_irn
  ON purchase_bills (company_id, supplier_irn)
  WHERE supplier_irn IS NOT NULL AND status <> 'cancelled' AND deleted_at IS NULL;
CREATE UNIQUE INDEX purchase_bills_supplier_ewb
  ON purchase_bills (company_id, supplier_ewb_no)
  WHERE supplier_ewb_no IS NOT NULL AND status <> 'cancelled' AND deleted_at IS NULL;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM purchase_bills
     WHERE supplier_irn IS NOT NULL OR supplier_ewb_no IS NOT NULL
  ) THEN
    RAISE EXCEPTION 'preserve supplier IRN and e-way bill evidence and restore the backup taken before this migration';
  END IF;
END $$;
-- +goose StatementEnd

DROP INDEX IF EXISTS purchase_bills_supplier_ewb;
DROP INDEX IF EXISTS purchase_bills_supplier_irn;
ALTER TABLE purchase_bills DROP CONSTRAINT IF EXISTS purchase_bills_supplier_ewb_shape;
ALTER TABLE purchase_bills DROP CONSTRAINT IF EXISTS purchase_bills_supplier_irn_shape;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS supplier_ewb_date;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS supplier_ewb_no;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS supplier_irn_date;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS supplier_irn;
