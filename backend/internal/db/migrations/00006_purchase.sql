-- +goose Up
-- Purchase bills: suppliers, the bills they send us and their lines. Same rules as sales:
-- company_id on every row, row-level security, branch limits on bills, our number given on approval.

ALTER TABLE items ADD COLUMN purchase_price numeric(18,2) NOT NULL DEFAULT 0;

CREATE TABLE suppliers (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  code          text NOT NULL,
  name          text NOT NULL,
  gstin         text,                               -- empty for unregistered and foreign suppliers
  state_code    char(2) NOT NULL,                   -- GST state code of the supplier; 96 = outside India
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
CREATE INDEX ON suppliers (company_id, name);

CREATE TABLE purchase_bills (
  id                     uuid PRIMARY KEY,
  company_id             uuid NOT NULL REFERENCES companies(id),
  branch_id              uuid NOT NULL REFERENCES branches(id),   -- the branch that receives the goods or service
  business_type_id       uuid NOT NULL,                           -- line of business; default = primary type
  bill_no                text,                                    -- our number, given on approval: HO/PB/2627/0001
  bill_date              date NOT NULL,                           -- when the bill is booked
  supplier_id            uuid NOT NULL REFERENCES suppliers(id),
  supplier               jsonb NOT NULL,                          -- name, GSTIN and address as on the bill
  supplier_invoice_no    text NOT NULL,                           -- the supplier's own invoice number
  supplier_invoice_date  date NOT NULL,
  supplier_invoice_fy    text NOT NULL,                           -- its financial year, for the duplicate check
  due_date               date NOT NULL,
  place_of_supply        char(2) NOT NULL,
  supply_type            text NOT NULL CHECK (supply_type IN ('intra','inter')),
  reverse_charge         boolean NOT NULL DEFAULT false,          -- we pay the GST to the government, not the supplier
  reference              text,                                    -- our order or goods receipt number
  notes                  text,
  subtotal               numeric(18,2) NOT NULL,                  -- taxable value
  cgst                   numeric(18,2) NOT NULL,
  sgst                   numeric(18,2) NOT NULL,
  igst                   numeric(18,2) NOT NULL,
  round_off              numeric(18,2) NOT NULL,
  total                  numeric(18,2) NOT NULL,                  -- owed to the supplier
  status                 text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
  print_count            int NOT NULL DEFAULT 0,
  version                int NOT NULL DEFAULT 1,
  idempotency_key        uuid,
  created_by             uuid NOT NULL REFERENCES users(id),
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_by             uuid REFERENCES users(id),
  updated_at             timestamptz,
  posted_by              uuid REFERENCES users(id),
  posted_at              timestamptz,
  cancelled_by           uuid REFERENCES users(id),
  cancelled_at           timestamptz,
  cancel_reason          text,
  deleted_at             timestamptz,                             -- drafts only; numbered bills are cancelled
  UNIQUE (company_id, bill_no),
  FOREIGN KEY (company_id, business_type_id)
    REFERENCES company_business_types (company_id, business_type_id)
);
CREATE INDEX ON purchase_bills (company_id, branch_id, bill_date DESC);
CREATE INDEX ON purchase_bills (company_id, supplier_id);
CREATE UNIQUE INDEX ON purchase_bills (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
-- A supplier's invoice is booked once: one live bill per supplier, invoice number and financial year.
CREATE UNIQUE INDEX purchase_bills_supplier_invoice
  ON purchase_bills (company_id, supplier_id, upper(supplier_invoice_no), supplier_invoice_fy)
  WHERE status <> 'cancelled' AND deleted_at IS NULL;

CREATE TABLE purchase_bill_lines (
  bill_id       uuid NOT NULL REFERENCES purchase_bills(id) ON DELETE CASCADE,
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
  PRIMARY KEY (bill_id, line_no)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['suppliers','purchase_bills','purchase_bill_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

CREATE POLICY branch_limit ON purchase_bills AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON suppliers, purchase_bills, purchase_bill_lines TO erp_app;

-- +goose Down
DROP TABLE purchase_bill_lines;
DROP TABLE purchase_bills;
DROP TABLE suppliers;
ALTER TABLE items DROP COLUMN purchase_price;
