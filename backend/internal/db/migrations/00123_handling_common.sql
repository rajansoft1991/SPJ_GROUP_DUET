-- +goose Up
-- H&T Common contracts: claim journals can name a party (already on journal lines),
-- service bills can map an expense account, sales invoices store reverse-charge and
-- bill-of-supply treatment, and a customer receipt can record tax the customer withheld.

ALTER TABLE items
  ADD COLUMN expense_account_id uuid REFERENCES accounts(id);

ALTER TABLE sales_invoices
  ADD COLUMN tax_treatment text NOT NULL DEFAULT 'taxable'
    CHECK (tax_treatment IN ('taxable', 'exempt', 'reverse_charge', 'bill_of_supply', 'mixed')),
  ADD COLUMN reverse_charge boolean NOT NULL DEFAULT false;

ALTER TABLE sales_invoice_lines
  ADD COLUMN tax_treatment text NOT NULL DEFAULT 'taxable'
    CHECK (tax_treatment IN ('taxable', 'nil', 'exempt', 'non_gst', 'reverse_charge', 'bill_of_supply'));

ALTER TABLE payments
  ADD COLUMN tds_certificate text CHECK (tds_certificate IS NULL OR char_length(tds_certificate) BETWEEN 1 AND 40);

ALTER TABLE payments DROP CONSTRAINT payments_tds_check;
ALTER TABLE payments ADD CONSTRAINT payments_tds_check CHECK (
  (tds_section IS NULL AND tds_amount = 0) OR
  (tds_section IS NOT NULL AND tds_amount > 0 AND tds_amount < amount AND kind IN ('payment', 'receipt'))
);

INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
SELECT gen_random_uuid(), c.id, '1410', 'TDS receivable', 'tax_assets', 'asset', 'tds_receivable'
  FROM companies c
 WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.system_key = 'tds_receivable')
   AND NOT EXISTS (SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.code = '1410');

-- +goose Down
ALTER TABLE payments DROP CONSTRAINT payments_tds_check;
ALTER TABLE payments ADD CONSTRAINT payments_tds_check CHECK (
  (tds_section IS NULL AND tds_amount = 0) OR
  (tds_section IS NOT NULL AND kind = 'payment' AND tds_amount > 0 AND tds_amount < amount));
ALTER TABLE payments DROP COLUMN IF EXISTS tds_certificate;
ALTER TABLE sales_invoice_lines DROP COLUMN IF EXISTS tax_treatment;
ALTER TABLE sales_invoices DROP COLUMN IF EXISTS reverse_charge, DROP COLUMN IF EXISTS tax_treatment;
ALTER TABLE items DROP COLUMN IF EXISTS expense_account_id;
DELETE FROM accounts WHERE system_key = 'tds_receivable';
