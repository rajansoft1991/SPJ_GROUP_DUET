-- +goose Up
-- One journal source registry (C-POST-1 / C-SRC-1). Common and plug-in modules name a source
-- here. journal_entries no longer carries a rewritten CHECK list, so a later Common migration
-- cannot drop a module source, and a module does not rewrite Common's constraint.
CREATE TABLE journal_sources (
  code       text PRIMARY KEY CHECK (code ~ '^[a-z][a-z0-9_.]{1,62}$'),
  label      text NOT NULL CHECK (char_length(btrim(label)) BETWEEN 1 AND 80),
  module     text,
  created_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO journal_sources (code, label, module) VALUES
  ('manual', 'Journal voucher', NULL),
  ('sales.invoice', 'Sales invoice', NULL),
  ('purchase.bill', 'Purchase bill', NULL),
  ('inventory.stock_adjustment', 'Stock adjustment', NULL),
  ('inventory.stock_transfer', 'Stock transfer', NULL),
  ('inventory.stock_transfer_receipt', 'Stock transfer received', NULL),
  ('finance.payment', 'Payment or receipt', NULL),
  ('finance.closing', 'Year-end closing', NULL),
  ('sales.credit_note', 'Credit note', NULL),
  ('purchase.debit_note', 'Debit note', NULL),
  ('purchase.goods_receipt', 'Goods receipt', NULL),
  ('payroll.run', 'Payroll run', NULL),
  ('manufacturing.production_order', 'Production order', NULL),
  ('pos.sale', 'Counter sale', NULL),
  ('pos.session', 'Cash session', NULL),
  ('pos.return', 'Counter return', NULL),
  ('finance.allocation', 'Expense allocation', NULL),
  ('sales.delivery_challan', 'Delivery challan', NULL),
  ('pump.shift', 'Fuel station shift', 'pump'),
  ('pump.settlement', 'Fuel station settlement', 'pump'),
  ('pump.claim', 'Fuel station shortage claim', 'pump'),
  ('pump.cashdiff', 'Fuel station cash difference', 'pump'),
  ('mpump.shift', 'Moving Pump shift', 'mpump'),
  ('handling.claim', 'H&T shortage claim', 'handling');
-- Warehouse custody posts no company goods journal (C-SRC-2).
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries
  ADD CONSTRAINT journal_entries_source_fkey FOREIGN KEY (source) REFERENCES journal_sources(code);
GRANT SELECT ON journal_sources TO erp_app;

-- +goose Down
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_fkey;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation','sales.delivery_challan'));
DROP TABLE journal_sources;
