-- Delivery challan, godown placement and godown transfer.
-- A sales invoice linked to a posted challan does not move stock again.
-- Godown masters stay on the later Duet migration. Until that table exists, a godown id is refused.
-- Existing moves stay unassigned. Branch quantity and cost stay the branch total.
-- +goose Up
ALTER TABLE stock_moves ADD COLUMN godown_id uuid;
ALTER TABLE stock_doc_lines ADD COLUMN godown_id uuid;
ALTER TABLE sales_invoice_lines ADD COLUMN challan_line_no int;
ALTER TABLE sales_invoice_lines ADD COLUMN challan_cost numeric(14,2);
ALTER TABLE sales_invoice_lines ADD COLUMN godown_id uuid;
ALTER TABLE sales_invoices ADD COLUMN challan_id uuid;

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order','pos.sale','pos.return','sales.delivery_challan','inventory.godown_transfer'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation','sales.delivery_challan'));

CREATE TABLE delivery_challans (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  customer_id      uuid NOT NULL REFERENCES customers(id),
  challan_no       text,
  challan_date     date NOT NULL,
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'posted', 'cancelled')),
  version          int NOT NULL DEFAULT 1,
  idempotency_key  uuid,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  posted_by        uuid REFERENCES users(id),
  posted_at        timestamptz,
  cancelled_by     uuid REFERENCES users(id),
  cancelled_at     timestamptz,
  UNIQUE (company_id, challan_no),
  UNIQUE (company_id, idempotency_key)
);

CREATE TABLE delivery_challan_lines (
  challan_id  uuid NOT NULL REFERENCES delivery_challans(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  quantity    numeric(18,3) NOT NULL CHECK (quantity > 0),
  godown_id   uuid,
  PRIMARY KEY (challan_id, line_no)
);

CREATE TABLE godown_transfers (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  transfer_no      text,
  transfer_date    date NOT NULL,
  from_godown_id   uuid NOT NULL,
  to_godown_id     uuid NOT NULL,
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'posted', 'cancelled')),
  version          int NOT NULL DEFAULT 1,
  idempotency_key  uuid,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  posted_by        uuid REFERENCES users(id),
  posted_at        timestamptz,
  CHECK (from_godown_id <> to_godown_id),
  UNIQUE (company_id, transfer_no),
  UNIQUE (company_id, idempotency_key)
);

CREATE TABLE godown_transfer_lines (
  transfer_id  uuid NOT NULL REFERENCES godown_transfers(id) ON DELETE CASCADE,
  line_no      int NOT NULL,
  company_id   uuid NOT NULL REFERENCES companies(id),
  item_id      uuid NOT NULL REFERENCES items(id),
  quantity     numeric(18,3) NOT NULL CHECK (quantity > 0),
  PRIMARY KEY (transfer_id, line_no)
);

ALTER TABLE delivery_challans ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_challans FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON delivery_challans
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE delivery_challan_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE delivery_challan_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON delivery_challan_lines
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE godown_transfers ENABLE ROW LEVEL SECURITY;
ALTER TABLE godown_transfers FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON godown_transfers
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE godown_transfer_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE godown_transfer_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON godown_transfer_lines
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE ON delivery_challans, godown_transfers TO erp_app;
GRANT SELECT, INSERT, DELETE ON delivery_challan_lines, godown_transfer_lines TO erp_app;

-- +goose Down
ALTER TABLE sales_invoices DROP COLUMN challan_id;
ALTER TABLE sales_invoice_lines DROP COLUMN godown_id;
ALTER TABLE sales_invoice_lines DROP COLUMN challan_cost;
ALTER TABLE sales_invoice_lines DROP COLUMN challan_line_no;
ALTER TABLE stock_doc_lines DROP COLUMN godown_id;
DROP TABLE godown_transfer_lines;
DROP TABLE godown_transfers;
DROP TABLE delivery_challan_lines;
DROP TABLE delivery_challans;
ALTER TABLE stock_moves DROP COLUMN godown_id;
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order','pos.sale','pos.return'));
