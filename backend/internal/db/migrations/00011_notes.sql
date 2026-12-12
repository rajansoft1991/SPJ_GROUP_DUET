-- +goose Up
-- Credit notes against sales invoices and debit notes against purchase bills, with or without a
-- return of goods. A note always points at one approved document and copies its party, branch,
-- place of supply and tax treatment, so its GST mirrors the document's. Like other documents a note
-- is a draft until approved: approval numbers it (HO/CN/2627/0001, HO/DN/2627/0001), moves any
-- returned goods, posts the reversing entry and lowers what the party still owes on the document
-- (amount_credited). Cancelling undoes all three.

CREATE TABLE notes (
  id                uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  business_type_id  uuid NOT NULL,
  kind              text NOT NULL CHECK (kind IN ('credit_note','debit_note')),
  note_no           text,                                   -- given on approval
  note_date         date NOT NULL,
  invoice_id        uuid REFERENCES sales_invoices(id),     -- credit notes
  bill_id           uuid REFERENCES purchase_bills(id),     -- debit notes
  customer_id       uuid REFERENCES customers(id),
  supplier_id       uuid REFERENCES suppliers(id),
  party             jsonb NOT NULL,                         -- copied from the document
  place_of_supply   char(2) NOT NULL,
  supply_type       text NOT NULL CHECK (supply_type IN ('intra','inter')),
  reverse_charge    boolean NOT NULL DEFAULT false,
  reason            text NOT NULL CHECK (reason IN ('return','price','other')),
  notes             text,
  subtotal          numeric(18,2) NOT NULL,
  cgst              numeric(18,2) NOT NULL,
  sgst              numeric(18,2) NOT NULL,
  igst              numeric(18,2) NOT NULL,
  round_off         numeric(18,2) NOT NULL,
  total             numeric(18,2) NOT NULL,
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
  UNIQUE (company_id, note_no),
  FOREIGN KEY (company_id, business_type_id)
    REFERENCES company_business_types (company_id, business_type_id),
  CHECK ((kind = 'credit_note') = (invoice_id IS NOT NULL AND customer_id IS NOT NULL)),
  CHECK ((kind = 'debit_note') = (bill_id IS NOT NULL AND supplier_id IS NOT NULL))
);
CREATE INDEX ON notes (company_id, kind, branch_id, note_date DESC);
CREATE INDEX ON notes (invoice_id) WHERE invoice_id IS NOT NULL;
CREATE INDEX ON notes (bill_id) WHERE bill_id IS NOT NULL;
CREATE UNIQUE INDEX ON notes (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

-- One line per document line credited or debited. quantity is what is returned (reason return) or
-- what the rate difference applies to; discount and GST rate come from the document's line.
CREATE TABLE note_lines (
  note_id       uuid NOT NULL REFERENCES notes(id) ON DELETE CASCADE,
  line_no       int NOT NULL,
  company_id    uuid NOT NULL REFERENCES companies(id),
  doc_line_no   int NOT NULL,
  item_id       uuid REFERENCES items(id),
  description   text NOT NULL,
  hsn_code      text NOT NULL,
  quantity      numeric(18,3) NOT NULL CHECK (quantity > 0),
  unit          text NOT NULL,
  rate          numeric(18,2) NOT NULL CHECK (rate >= 0),
  discount_pct  numeric(5,2) NOT NULL DEFAULT 0,
  taxable       numeric(18,2) NOT NULL,
  gst_rate      numeric(5,2) NOT NULL,
  cgst          numeric(18,2) NOT NULL,
  sgst          numeric(18,2) NOT NULL,
  igst          numeric(18,2) NOT NULL,
  total         numeric(18,2) NOT NULL,
  PRIMARY KEY (note_id, line_no),
  UNIQUE (note_id, doc_line_no)
);

ALTER TABLE sales_invoices ADD COLUMN amount_credited numeric(18,2) NOT NULL DEFAULT 0 CHECK (amount_credited >= 0);
ALTER TABLE purchase_bills ADD COLUMN amount_credited numeric(18,2) NOT NULL DEFAULT 0 CHECK (amount_credited >= 0);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['notes','note_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

CREATE POLICY branch_limit ON notes AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON notes, note_lines TO erp_app;

-- Two new permission resources. Whoever holds a right on invoices (bills) gets the same right on
-- credit (debit) notes, so existing roles keep working.
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, v.code, v.name, v.ord
  FROM (VALUES ('sales',    'sales.credit_note',   'Credit notes', 5),
               ('purchase', 'purchase.debit_note', 'Debit notes',  4)) AS v(module, code, name, ord)
  JOIN modules m ON m.code = v.module;

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code IN ('sales.credit_note','purchase.debit_note');

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, nr.id, rp.action_id, rp.scope
  FROM role_permissions rp
  JOIN resources src ON src.id = rp.resource_id
  JOIN resources nr  ON (src.code, nr.code) IN (('sales.invoice','sales.credit_note'), ('purchase.bill','purchase.debit_note'))
  JOIN resource_actions ra ON ra.resource_id = nr.id AND ra.action_id = rp.action_id
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('sales.credit_note','purchase.debit_note'));
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('sales.credit_note','purchase.debit_note'));
DELETE FROM resources WHERE code IN ('sales.credit_note','purchase.debit_note');
DELETE FROM journal_entries WHERE source IN ('sales.credit_note','purchase.debit_note') AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source IN ('sales.credit_note','purchase.debit_note');
DELETE FROM stock_moves WHERE doc_type IN ('sales.credit_note','purchase.debit_note');
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer'));
ALTER TABLE purchase_bills DROP COLUMN amount_credited;
ALTER TABLE sales_invoices DROP COLUMN amount_credited;
DROP TABLE note_lines;
DROP TABLE notes;
