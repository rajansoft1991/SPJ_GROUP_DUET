-- +goose Up
-- Manufacturing: bills of materials and production orders.
--
-- A bill of materials (BOM) says what goes into one batch of a finished item: the components and
-- their quantities for the batch's output quantity, and an overhead per batch (labour, power,
-- machine time) added to the cost of what is made. It belongs to the company, not to a branch.
--
-- A production order makes a quantity of the finished item at one branch. While a draft, its
-- components (worked out from the BOM for the quantity) and its overhead can be changed to what was
-- really used. Completing it numbers it (NSK/PRD/2627/0001), takes the components out of the
-- branch's stock at their average cost and brings the finished goods in at the cost of the
-- components plus the overhead, and posts that to Finance. Cancelling a completed order puts the
-- components back and takes the finished goods out, at the same values, and reverses the entry.

CREATE TABLE boms (
  id          uuid PRIMARY KEY,
  company_id  uuid NOT NULL REFERENCES companies(id),
  code        text NOT NULL,
  name        text NOT NULL,
  item_id     uuid NOT NULL REFERENCES items(id),           -- the finished item
  output_qty  numeric(18,3) NOT NULL CHECK (output_qty > 0),  -- what one batch makes
  overhead    numeric(18,2) NOT NULL DEFAULT 0 CHECK (overhead >= 0),  -- per batch
  notes       text NOT NULL DEFAULT '',
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid NOT NULL REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (company_id, code)
);
CREATE INDEX ON boms (company_id, item_id);

CREATE TABLE bom_lines (
  bom_id      uuid NOT NULL REFERENCES boms(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(18,3) NOT NULL CHECK (qty > 0),         -- per batch
  note        text NOT NULL DEFAULT '',
  PRIMARY KEY (bom_id, line_no)
);

CREATE TABLE production_orders (
  id             uuid PRIMARY KEY,
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL REFERENCES branches(id),
  order_no       text,                                       -- given on completion
  bom_id         uuid REFERENCES boms(id),
  item_id        uuid NOT NULL REFERENCES items(id),
  qty            numeric(18,3) NOT NULL CHECK (qty > 0),     -- finished goods made
  order_date     date NOT NULL,
  reference      text NOT NULL DEFAULT '',
  notes          text NOT NULL DEFAULT '',
  overhead       numeric(18,2) NOT NULL DEFAULT 0 CHECK (overhead >= 0),
  material_cost  numeric(18,2) NOT NULL DEFAULT 0,           -- set on completion
  total_cost     numeric(18,2) NOT NULL DEFAULT 0,
  status         text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','completed','cancelled')),
  version        int NOT NULL DEFAULT 1,
  print_count    int NOT NULL DEFAULT 0,
  created_by     uuid NOT NULL REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid REFERENCES users(id),
  updated_at     timestamptz,
  completed_by   uuid REFERENCES users(id),
  completed_at   timestamptz,
  cancelled_by   uuid REFERENCES users(id),
  cancelled_at   timestamptz,
  cancel_reason  text,
  UNIQUE (company_id, order_no)
);
CREATE INDEX ON production_orders (company_id, branch_id, order_date);

CREATE TABLE production_order_lines (
  order_id    uuid NOT NULL REFERENCES production_orders(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(18,3) NOT NULL CHECK (qty > 0),         -- consumed
  value       numeric(18,2) NOT NULL DEFAULT 0,               -- cost, set on completion
  note        text NOT NULL DEFAULT '',
  PRIMARY KEY (order_id, line_no)
);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['boms','bom_lines','production_orders','production_order_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
  EXECUTE $p$CREATE POLICY branch_limit ON production_orders AS RESTRICTIVE
    USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
           OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$;
END
$$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON boms, bom_lines, production_orders, production_order_lines TO erp_app;

-- +goose Down
DELETE FROM journal_lines WHERE entry_id IN (SELECT id FROM journal_entries WHERE source = 'manufacturing.production_order');
DELETE FROM journal_entries WHERE source = 'manufacturing.production_order' AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source = 'manufacturing.production_order';
DELETE FROM stock_moves WHERE doc_type = 'manufacturing.production_order';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt'));
DROP TABLE production_order_lines, production_orders, bom_lines, boms;
