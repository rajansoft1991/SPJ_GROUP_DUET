-- Company financial years. Each company starts and closes its own years. A year is a
-- books record, not a seventh organisational level. Dates follow the company's
-- "Financial year starts in" month. Existing books are backfilled as started years so
-- posted companies keep working. A new company has no year until an authorised user starts one.
--
-- Main holds party migrations 00068 to 00070 and G7 locations 00071. This migration is 00072.

-- +goose Up
CREATE TABLE company_financial_years (
  id           uuid PRIMARY KEY,
  company_id   uuid NOT NULL REFERENCES companies(id),
  fiscal_year  text NOT NULL CHECK (fiscal_year ~ '^[0-9]{4}$'),
  start_date   date NOT NULL,
  end_date     date NOT NULL,
  started_by   uuid REFERENCES users(id),
  started_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (end_date > start_date),
  UNIQUE (company_id, fiscal_year)
);
CREATE INDEX company_financial_years_company ON company_financial_years (company_id, start_date);

ALTER TABLE company_financial_years ENABLE ROW LEVEL SECURITY;
ALTER TABLE company_financial_years FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON company_financial_years
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON company_financial_years TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fy_start_of(d date, start_month int) RETURNS date LANGUAGE sql IMMUTABLE AS $$
  SELECT make_date(
    EXTRACT(YEAR FROM d)::int - CASE WHEN EXTRACT(MONTH FROM d) < start_month THEN 1 ELSE 0 END,
    start_month,
    1)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION fy_code(start_date date, start_month int) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE WHEN start_month = 1 THEN to_char(start_date, 'YYYY')
              ELSE to_char(start_date, 'YY') || to_char(start_date + interval '1 year', 'YY')
         END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  r record;
  ys date;
BEGIN
  FOR r IN
    SELECT c.id, c.fiscal_year_start, d.day
      FROM companies c
      JOIN LATERAL (
        SELECT entry_date AS day FROM journal_entries WHERE company_id = c.id
        UNION SELECT invoice_date FROM sales_invoices WHERE company_id = c.id
        UNION SELECT bill_date FROM purchase_bills WHERE company_id = c.id
        UNION SELECT note_date FROM notes WHERE company_id = c.id
        UNION SELECT payment_date FROM payments WHERE company_id = c.id
        UNION SELECT doc_date FROM stock_docs WHERE company_id = c.id
        UNION SELECT receipt_date FROM goods_receipts WHERE company_id = c.id
        UNION SELECT sale_date FROM pos_sales WHERE company_id = c.id
        UNION SELECT session_date FROM pos_sessions WHERE company_id = c.id
        UNION SELECT order_date FROM production_orders WHERE company_id = c.id
        UNION SELECT pay_date FROM payroll_runs WHERE company_id = c.id
        UNION SELECT start_date FROM fiscal_closings WHERE company_id = c.id
      ) d ON true
  LOOP
    ys := fy_start_of(r.day, r.fiscal_year_start);
    INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
    VALUES (gen_random_uuid(), r.id, fy_code(ys, r.fiscal_year_start), ys, (ys + interval '1 year' - interval '1 day')::date)
    ON CONFLICT (company_id, fiscal_year) DO NOTHING;
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_fiscal_year_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.fiscal_year_start IS DISTINCT FROM OLD.fiscal_year_start AND (
       company_has_transactions(NEW.id)
       OR EXISTS (SELECT 1 FROM company_financial_years WHERE company_id = NEW.id)
     ) THEN
    RAISE EXCEPTION 'company % cannot change its financial-year start after transactions', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'fiscal_year_start_locked';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_fiscal_year_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.fiscal_year_start IS DISTINCT FROM OLD.fiscal_year_start AND company_has_transactions(NEW.id) THEN
    RAISE EXCEPTION 'company % cannot change its financial-year start after transactions', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'fiscal_year_start_locked';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

DROP FUNCTION IF EXISTS fy_code(date, int);
DROP FUNCTION IF EXISTS fy_start_of(date, int);
DROP TABLE company_financial_years;
