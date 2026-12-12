-- +goose Up
-- Goods receipts (GRN): what actually arrived against an approved purchase order, before or without
-- the supplier's bill. A receipt copies the order's supplier and branch; each line points at a line
-- of the order and takes its rate after discount. Like other documents it is a draft until approved:
-- approval numbers it (HO/GRN/2627/0001), brings the goods into stock and posts them to Stock in
-- hand against "Goods received, not billed". A bill made from a receipt points each of its lines at
-- a receipt line: those lines move no stock again, and clear "Goods received, not billed" instead
-- of adding to stock. What live bills take from a receipt line never exceeds what was received.

CREATE TABLE goods_receipts (
  id                uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  business_type_id  uuid NOT NULL,
  receipt_no        text,                                   -- given on approval
  receipt_date      date NOT NULL,
  order_id          uuid NOT NULL REFERENCES orders(id),
  supplier_id       uuid NOT NULL REFERENCES suppliers(id),
  supplier          jsonb NOT NULL,                         -- copied from the order
  challan_no        text,                                   -- the supplier's delivery challan
  challan_date      date,
  vehicle_no        text,
  notes             text,
  total_value       numeric(18,2) NOT NULL,                 -- quantity x rate, before tax
  status            text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
  print_count       int NOT NULL DEFAULT 0,
  version           int NOT NULL DEFAULT 1,
  idempotency_key   uuid,
  created_by        uuid NOT NULL REFERENCES users(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid REFERENCES users(id),
  updated_at        timestamptz,
  posted_by         uuid REFERENCES users(id),
  posted_at         timestamptz,
  cancelled_by      uuid REFERENCES users(id),
  cancelled_at      timestamptz,
  cancel_reason     text,
  deleted_at        timestamptz,
  UNIQUE (company_id, receipt_no),
  FOREIGN KEY (company_id, business_type_id)
    REFERENCES company_business_types (company_id, business_type_id)
);
CREATE INDEX ON goods_receipts (company_id, branch_id, receipt_date DESC);
CREATE INDEX ON goods_receipts (order_id);
CREATE UNIQUE INDEX ON goods_receipts (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE goods_receipt_lines (
  receipt_id     uuid NOT NULL REFERENCES goods_receipts(id) ON DELETE CASCADE,
  line_no        int NOT NULL,
  company_id     uuid NOT NULL REFERENCES companies(id),
  order_line_no  int NOT NULL,
  item_id        uuid NOT NULL REFERENCES items(id),
  description    text NOT NULL,
  hsn_code       text NOT NULL,
  quantity       numeric(18,3) NOT NULL CHECK (quantity > 0),
  unit           text NOT NULL,
  rate           numeric(18,2) NOT NULL CHECK (rate >= 0),   -- the order's rate after discount
  value          numeric(18,2) NOT NULL,
  PRIMARY KEY (receipt_id, line_no),
  UNIQUE (receipt_id, order_line_no)
);

-- A bill made from a receipt.
ALTER TABLE purchase_bills ADD COLUMN receipt_id uuid REFERENCES goods_receipts(id);
ALTER TABLE purchase_bill_lines ADD COLUMN receipt_line_no int;
CREATE INDEX ON purchase_bills (company_id, receipt_id) WHERE receipt_id IS NOT NULL;

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['goods_receipts','goods_receipt_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

CREATE POLICY branch_limit ON goods_receipts AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON goods_receipts, goods_receipt_lines TO erp_app;

-- A new permission resource. Whoever holds a right on purchase orders gets the same right on goods
-- receipts, so existing roles keep working.
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'purchase.goods_receipt', 'Goods receipts', 2 FROM modules m WHERE m.code = 'purchase';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'purchase.goods_receipt';

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, nr.id, rp.action_id, rp.scope
  FROM role_permissions rp
  JOIN resources src ON src.id = rp.resource_id AND src.code = 'purchase.order'
  JOIN resources nr  ON nr.code = 'purchase.goods_receipt'
  JOIN resource_actions ra ON ra.resource_id = nr.id AND ra.action_id = rp.action_id
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code = 'purchase.goods_receipt');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code = 'purchase.goods_receipt');
DELETE FROM resources WHERE code = 'purchase.goods_receipt';
DELETE FROM journal_entries WHERE source = 'purchase.goods_receipt' AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source = 'purchase.goods_receipt';
DELETE FROM stock_moves WHERE doc_type = 'purchase.goods_receipt';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note'));
DROP INDEX IF EXISTS purchase_bills_company_id_receipt_id_idx;
ALTER TABLE purchase_bill_lines DROP COLUMN receipt_line_no;
ALTER TABLE purchase_bills DROP COLUMN receipt_id;
DROP TABLE goods_receipt_lines;
DROP TABLE goods_receipts;
