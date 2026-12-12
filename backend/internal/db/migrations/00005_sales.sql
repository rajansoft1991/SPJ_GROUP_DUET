-- +goose Up
-- Sales invoicing: customers, items, invoices and their lines, and document numbering.
-- Business tables carry company_id (and branch_id where the document belongs to a branch)
-- and are protected by row-level security, as set up by db.InCompanyTx.

-- The API switches to this role inside company transactions, so the policies below apply
-- even when it connects as a superuser or the table owner.
-- +goose StatementBegin
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'erp_app') THEN
    CREATE ROLE erp_app NOLOGIN NOBYPASSRLS;
  END IF;
END
$$;
-- +goose StatementEnd

CREATE TABLE customers (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  code          text NOT NULL,
  name          text NOT NULL,
  gstin         text,                               -- empty for unregistered buyers (B2C)
  state_code    char(2) NOT NULL,                   -- GST state code of the billing address; 96 = outside India
  address       jsonb NOT NULL DEFAULT '{}',        -- line1, line2, city, postalCode
  email         text,
  phone         text,
  credit_days   int NOT NULL DEFAULT 30 CHECK (credit_days BETWEEN 0 AND 365),
  is_active     boolean NOT NULL DEFAULT true,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid REFERENCES users(id),
  updated_at    timestamptz,
  UNIQUE (company_id, code)
);
CREATE INDEX ON customers (company_id, name);

CREATE TABLE items (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  code          text NOT NULL,
  name          text NOT NULL,
  hsn_code      text NOT NULL,                      -- HSN for goods, SAC for services
  unit          text NOT NULL,                      -- NOS, KGS, MTR, ...
  sale_price    numeric(18,2) NOT NULL DEFAULT 0,
  gst_rate      numeric(5,2) NOT NULL,
  is_active     boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, code)
);

-- One running number per company, branch, document kind and financial year.
CREATE TABLE number_series (
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL REFERENCES branches(id),
  doc_type      text NOT NULL,                      -- sales.invoice
  fiscal_year   text NOT NULL,                      -- 2627 for April 2026 to March 2027
  next_no       int NOT NULL DEFAULT 1,
  PRIMARY KEY (company_id, branch_id, doc_type, fiscal_year)
);

CREATE TABLE sales_invoices (
  id                uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  business_type_id  uuid NOT NULL,                  -- line of business; default = primary type
  invoice_no        text,                           -- given when the invoice is approved
  invoice_date      date NOT NULL,
  due_date          date NOT NULL,
  customer_id       uuid NOT NULL REFERENCES customers(id),
  customer          jsonb NOT NULL,                 -- name, GSTIN and address as printed
  place_of_supply   char(2) NOT NULL,
  supply_type       text NOT NULL CHECK (supply_type IN ('intra','inter')),
  reference         text,                           -- buyer's order number
  notes             text,
  subtotal          numeric(18,2) NOT NULL,         -- taxable value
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
  deleted_at        timestamptz,                    -- drafts only; numbered invoices are cancelled, never deleted
  UNIQUE (company_id, invoice_no),
  FOREIGN KEY (company_id, business_type_id)        -- must be one of the company's types
    REFERENCES company_business_types (company_id, business_type_id)
);
CREATE INDEX ON sales_invoices (company_id, branch_id, invoice_date DESC);
CREATE INDEX ON sales_invoices (company_id, customer_id);
CREATE UNIQUE INDEX ON sales_invoices (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE sales_invoice_lines (
  invoice_id    uuid NOT NULL REFERENCES sales_invoices(id) ON DELETE CASCADE,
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
  PRIMARY KEY (invoice_id, line_no)
);

-- Row-level security. NULLIF turns an unset setting ('' on a pooled connection) into NULL = no rows.
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['customers','items','number_series','sales_invoices','sales_invoice_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- A user whose right comes only from branch grants sees only those branches' invoices;
-- an empty app.branch_ids means the whole company.
CREATE POLICY branch_limit ON sales_invoices AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT USAGE ON SCHEMA public TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO erp_app;
GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO erp_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO erp_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public GRANT USAGE, SELECT ON SEQUENCES TO erp_app;

-- +goose Down
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON TABLES FROM erp_app;
ALTER DEFAULT PRIVILEGES IN SCHEMA public REVOKE ALL ON SEQUENCES FROM erp_app;
DROP TABLE sales_invoice_lines;
DROP TABLE sales_invoices;
DROP TABLE number_series;
DROP TABLE items;
DROP TABLE customers;
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM erp_app;
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM erp_app;
REVOKE USAGE ON SCHEMA public FROM erp_app;
