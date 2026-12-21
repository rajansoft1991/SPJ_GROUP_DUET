-- Group 03. A financial-year start cannot change after the company has a transaction.
-- A filed GST period locks that company and GSTIN. The filing snapshot is not edited.
-- A correction needs an approved row with a reason; the correction row is the audit trail.
-- No filing is created by this migration. Statutory treatment stays with the adviser.
--
-- 00054, 00055 and 00056 are reserved for draft PR #48 and draft PR #49.

-- +goose Up
CREATE TABLE gst_filings (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  gstin         text NOT NULL CHECK (gstin <> ''),
  period_start  date NOT NULL,
  period_end    date NOT NULL,
  snapshot      jsonb NOT NULL,
  filed_by      uuid NOT NULL REFERENCES users(id),
  filed_at      timestamptz NOT NULL DEFAULT now(),
  CHECK (period_end >= period_start),
  UNIQUE (company_id, gstin, period_start, period_end)
);
CREATE TABLE gst_corrections (
  id            uuid PRIMARY KEY,
  filing_id     uuid NOT NULL REFERENCES gst_filings(id),
  company_id    uuid NOT NULL REFERENCES companies(id),
  gstin         text NOT NULL,
  reason        text NOT NULL CHECK (length(reason) BETWEEN 3 AND 200),
  approved_by   uuid NOT NULL REFERENCES users(id),
  approved_at   timestamptz NOT NULL DEFAULT now()
);
ALTER TABLE gst_filings ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_filings FORCE ROW LEVEL SECURITY;
ALTER TABLE gst_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON gst_filings
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY company_isolation ON gst_corrections
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON gst_filings, gst_corrections TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_gst_history_edit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'filed GST history cannot be edited'
    USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_history_locked';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER gst_filings_locked
  BEFORE UPDATE OR DELETE ON gst_filings
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();
CREATE TRIGGER gst_corrections_locked
  BEFORE UPDATE OR DELETE ON gst_corrections
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION company_has_transactions(company uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (SELECT 1 FROM journal_entries WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM sales_invoices WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM purchase_bills WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM notes WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM payments WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM stock_docs WHERE company_id = company)
      OR EXISTS (SELECT 1 FROM pos_sales WHERE company_id = company)
$$;
-- +goose StatementEnd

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

CREATE TRIGGER companies_fiscal_year_start_locked
  BEFORE UPDATE OF fiscal_year_start ON companies
  FOR EACH ROW EXECUTE FUNCTION refuse_fiscal_year_change();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION document_gstin(company uuid, branch uuid) RETURNS text LANGUAGE sql STABLE AS $$
  SELECT COALESCE(NULLIF(b.gstin, ''), NULLIF(c.tax_id, ''), '')
    FROM companies c
    LEFT JOIN branches b ON b.id = branch AND b.company_id = c.id
   WHERE c.id = company
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_period_filed(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT p_gstin <> '' AND EXISTS (
    SELECT 1 FROM gst_filings f
     WHERE f.company_id = p_company AND f.gstin = p_gstin AND p_date BETWEEN f.period_start AND f.period_end
  )
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_correction_allows(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE plpgsql STABLE AS $$
DECLARE
  raw text;
  cid uuid;
BEGIN
  raw := NULLIF(current_setting('app.gst_correction', true), '');
  IF raw IS NULL OR raw !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN false;
  END IF;
  cid := raw::uuid;
  RETURN EXISTS (
    SELECT 1
      FROM gst_corrections c
      JOIN gst_filings f ON f.id = c.filing_id
     WHERE c.id = cid
       AND c.company_id = p_company
       AND c.gstin = p_gstin
       AND f.company_id = p_company
       AND f.gstin = p_gstin
       AND p_date BETWEEN f.period_start AND f.period_end
  );
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_filed_gst_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  branch uuid;
  on_date date;
  st text;
  gstin text;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoices' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.invoice_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.invoice_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.bill_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.bill_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'notes' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.note_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.note_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'payments' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.payment_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.payment_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'journal_entries' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.entry_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.entry_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'stock_docs' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.doc_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.doc_date; st := NEW.status; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sales' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.sale_date; st := OLD.status;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.sale_date; st := NEW.status; END IF;
  ELSE
    RETURN NULL;
  END IF;

  IF st IS DISTINCT FROM 'draft' THEN
    gstin := document_gstin(company, branch);
    IF gst_period_filed(company, gstin, on_date) AND NOT gst_correction_allows(company, gstin, on_date) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;

  IF TG_OP = 'UPDATE' AND OLD.status IS DISTINCT FROM 'draft' THEN
    IF TG_TABLE_NAME = 'sales_invoices' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.invoice_date;
    ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.bill_date;
    ELSIF TG_TABLE_NAME = 'notes' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.note_date;
    ELSIF TG_TABLE_NAME = 'payments' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.payment_date;
    ELSIF TG_TABLE_NAME = 'journal_entries' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.entry_date;
    ELSIF TG_TABLE_NAME = 'stock_docs' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.doc_date;
    ELSIF TG_TABLE_NAME = 'pos_sales' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.sale_date;
    END IF;
    gstin := document_gstin(company, branch);
    IF gst_period_filed(company, gstin, on_date) AND NOT gst_correction_allows(company, gstin, on_date) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoices','purchase_bills','notes','payments','journal_entries','stock_docs','pos_sales'] LOOP
    EXECUTE format('CREATE CONSTRAINT TRIGGER gst_period_filed AFTER INSERT OR UPDATE OR DELETE ON %I DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_filed_gst_change()', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoices','purchase_bills','notes','payments','journal_entries','stock_docs','pos_sales'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS gst_period_filed ON %I', t);
  END LOOP;
END
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS companies_fiscal_year_start_locked ON companies;
DROP TRIGGER IF EXISTS gst_corrections_locked ON gst_corrections;
DROP TRIGGER IF EXISTS gst_filings_locked ON gst_filings;
DROP FUNCTION IF EXISTS refuse_filed_gst_change();
DROP FUNCTION IF EXISTS gst_correction_allows(uuid, text, date);
DROP FUNCTION IF EXISTS gst_period_filed(uuid, text, date);
DROP FUNCTION IF EXISTS document_gstin(uuid, uuid);
DROP FUNCTION IF EXISTS refuse_fiscal_year_change();
DROP FUNCTION IF EXISTS company_has_transactions(uuid);
DROP FUNCTION IF EXISTS refuse_gst_history_edit();
DROP TABLE IF EXISTS gst_corrections;
DROP TABLE IF EXISTS gst_filings;
