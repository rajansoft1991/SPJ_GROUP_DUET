-- +goose Up
-- Quotations, sales orders and purchase orders. They share one table, told apart by kind, and
-- follow the rules of invoices and bills: a draft is numbered when approved, then can only be
-- cancelled. They move no stock and post nothing to the books; that happens when the order is
-- turned into an invoice or a bill and that document is approved.

CREATE TABLE orders (
  id                uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  business_type_id  uuid NOT NULL,
  kind              text NOT NULL CHECK (kind IN ('quotation','sales_order','purchase_order')),
  order_no          text,                           -- given on approval: HO/QT/2627/0001
  order_date        date NOT NULL,
  until_date        date NOT NULL,                  -- quotation: valid until; sales order: deliver by; purchase order: expected by
  customer_id       uuid REFERENCES customers(id),  -- quotations and sales orders
  supplier_id       uuid REFERENCES suppliers(id),  -- purchase orders
  party             jsonb NOT NULL,                 -- name, GSTIN and address as printed
  place_of_supply   char(2) NOT NULL,
  supply_type       text NOT NULL CHECK (supply_type IN ('intra','inter')),
  reverse_charge    boolean NOT NULL DEFAULT false, -- purchase orders only
  reference         text,
  notes             text,
  subtotal          numeric(18,2) NOT NULL,
  cgst              numeric(18,2) NOT NULL,
  sgst              numeric(18,2) NOT NULL,
  igst              numeric(18,2) NOT NULL,
  round_off         numeric(18,2) NOT NULL,
  total             numeric(18,2) NOT NULL,
  status            text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
  source_id         uuid REFERENCES orders(id),     -- the quotation a sales order was made from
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
  UNIQUE (company_id, order_no),
  FOREIGN KEY (company_id, business_type_id)
    REFERENCES company_business_types (company_id, business_type_id),
  CHECK ((kind = 'purchase_order') = (supplier_id IS NOT NULL)),
  CHECK ((kind = 'purchase_order') = (customer_id IS NULL))
);
CREATE INDEX ON orders (company_id, kind, branch_id, order_date DESC);
CREATE INDEX ON orders (company_id, source_id) WHERE source_id IS NOT NULL;
CREATE UNIQUE INDEX ON orders (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE order_lines (
  order_id      uuid NOT NULL REFERENCES orders(id) ON DELETE CASCADE,
  line_no       int NOT NULL,
  company_id    uuid NOT NULL REFERENCES companies(id),
  item_id       uuid REFERENCES items(id),
  description   text NOT NULL,
  hsn_code      text NOT NULL,
  quantity      numeric(18,3) NOT NULL CHECK (quantity > 0),
  unit          text NOT NULL,
  rate          numeric(18,2) NOT NULL CHECK (rate >= 0),
  discount_pct  numeric(5,2) NOT NULL DEFAULT 0 CHECK (discount_pct BETWEEN 0 AND 100),
  taxable       numeric(18,2) NOT NULL,
  gst_rate      numeric(5,2) NOT NULL,
  cgst          numeric(18,2) NOT NULL,
  sgst          numeric(18,2) NOT NULL,
  igst          numeric(18,2) NOT NULL,
  total         numeric(18,2) NOT NULL,
  PRIMARY KEY (order_id, line_no)
);

-- The invoice or bill an order was turned into.
ALTER TABLE sales_invoices ADD COLUMN order_id uuid REFERENCES orders(id);
ALTER TABLE purchase_bills ADD COLUMN order_id uuid REFERENCES orders(id);
CREATE INDEX ON sales_invoices (company_id, order_id) WHERE order_id IS NOT NULL;
CREATE INDEX ON purchase_bills (company_id, order_id) WHERE order_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['orders','order_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

CREATE POLICY branch_limit ON orders AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON orders, order_lines TO erp_app;

-- +goose Down
DROP INDEX IF EXISTS purchase_bills_company_id_order_id_idx;
DROP INDEX IF EXISTS sales_invoices_company_id_order_id_idx;
ALTER TABLE purchase_bills DROP COLUMN order_id;
ALTER TABLE sales_invoices DROP COLUMN order_id;
DROP TABLE order_lines;
DROP TABLE orders;
