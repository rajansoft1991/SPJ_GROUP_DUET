-- Group 03. Filing and a document change for the same registration and day share one
-- lock. The filing path takes that lock before it reads the figures, and the document
-- change takes it before the row changes. A correction approval names the documents
-- and the operation it may change. An approval with no document scope changes nothing.
-- This migration does not invent a statutory correction rule and does not rewrite rows.
--
-- 00054, 00055 and 00056 stay reserved for draft PR #48 and draft PR #49.

-- +goose Up
ALTER TABLE gst_corrections ADD COLUMN operation text NOT NULL DEFAULT '';
ALTER TABLE gst_corrections ALTER COLUMN operation DROP DEFAULT;

CREATE TABLE gst_correction_operations (
  correction_id uuid NOT NULL REFERENCES gst_corrections(id),
  company_id    uuid NOT NULL REFERENCES companies(id),
  operation     text NOT NULL CHECK (operation <> ''),
  PRIMARY KEY (correction_id, operation)
);

CREATE TABLE gst_correction_targets (
  correction_id uuid NOT NULL REFERENCES gst_corrections(id),
  company_id    uuid NOT NULL REFERENCES companies(id),
  doc_table     text NOT NULL CHECK (doc_table <> ''),
  doc_id        uuid NOT NULL,
  PRIMARY KEY (correction_id, doc_table, doc_id)
);
CREATE TABLE gst_correction_applications (
  id            uuid PRIMARY KEY,
  correction_id uuid NOT NULL REFERENCES gst_corrections(id),
  company_id    uuid NOT NULL REFERENCES companies(id),
  doc_table     text NOT NULL,
  doc_id        uuid NOT NULL,
  operation     text NOT NULL,
  actor         uuid NOT NULL REFERENCES users(id),
  reason        text NOT NULL,
  evidence      jsonb NOT NULL,
  applied_at    timestamptz NOT NULL DEFAULT now(),
  applied_xid bigint NOT NULL DEFAULT txid_current(),
  UNIQUE (correction_id, doc_table, doc_id, operation)
);
ALTER TABLE gst_correction_targets ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_correction_targets FORCE ROW LEVEL SECURITY;
ALTER TABLE gst_correction_applications ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_correction_applications FORCE ROW LEVEL SECURITY;
ALTER TABLE gst_correction_operations ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_correction_operations FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON gst_correction_targets
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY company_isolation ON gst_correction_applications
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY company_isolation ON gst_correction_operations
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON gst_correction_targets, gst_correction_applications, gst_correction_operations TO erp_app;

CREATE TRIGGER gst_correction_targets_locked
  BEFORE UPDATE OR DELETE ON gst_correction_targets
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();
CREATE TRIGGER gst_correction_applications_locked
  BEFORE UPDATE OR DELETE ON gst_correction_applications
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();
CREATE TRIGGER gst_correction_operations_locked
  BEFORE UPDATE OR DELETE ON gst_correction_operations
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_gst_correction_operation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.operation <> '' THEN
    INSERT INTO gst_correction_operations (correction_id, company_id, operation)
    VALUES (NEW.id, NEW.company_id, NEW.operation);
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER gst_corrections_operation
  AFTER INSERT ON gst_corrections
  FOR EACH ROW EXECUTE FUNCTION record_gst_correction_operation();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_day(p_company uuid, p_gstin text, p_day date) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF p_company IS NULL OR p_day IS NULL THEN
    RETURN;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(p_company::text || '|' || COALESCE(p_gstin, '') || '|' || p_day::text, 59));
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_filing_period(p_company uuid, p_gstin text, p_start date, p_end date) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  d date;
BEGIN
  IF p_start IS NULL OR p_end IS NULL OR p_end < p_start THEN
    RETURN;
  END IF;
  d := p_start;
  WHILE d <= p_end LOOP
    PERFORM lock_gst_day(p_company, p_gstin, d);
    d := d + 1;
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION begin_gst_filing(p_company uuid, p_gstin text, p_start date, p_end date) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM lock_gst_filing_period(p_company, p_gstin, p_start, p_end);
  PERFORM set_config('app.gst_filing_scope', p_company::text || '|' || COALESCE(p_gstin, '') || '|' || p_start::text || '|' || p_end::text, true);
END
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION begin_gst_filing(uuid, text, date, date) TO erp_app;
GRANT EXECUTE ON FUNCTION lock_gst_filing_period(uuid, text, date, date) TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_filing_insert() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  scope text;
BEGIN
  scope := NULLIF(current_setting('app.gst_filing_scope', true), '');
  IF scope IS DISTINCT FROM (NEW.company_id::text || '|' || NEW.gstin || '|' || NEW.period_start::text || '|' || NEW.period_end::text) THEN
    RAISE EXCEPTION 'GST filing must lock the period before reading figures'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_filing_lock';
  END IF;
  PERFORM lock_gst_filing_period(NEW.company_id, NEW.gstin, NEW.period_start, NEW.period_end);
  RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER gst_filings_lock
  BEFORE INSERT ON gst_filings
  FOR EACH ROW EXECUTE FUNCTION lock_gst_filing_insert();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_correction_allows(p_company uuid, p_gstin text, p_date date, p_table text, p_doc uuid, p_operation text)
RETURNS boolean LANGUAGE plpgsql AS $$
DECLARE
  raw text;
  cid uuid;
  actor uuid;
  why text;
BEGIN
  raw := NULLIF(current_setting('app.gst_correction', true), '');
  IF raw IS NULL OR raw !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN false;
  END IF;
  cid := raw::uuid;
  SELECT c.approved_by, c.reason INTO actor, why
    FROM gst_corrections c
    JOIN gst_filings f ON f.id = c.filing_id
   WHERE c.id = cid
     AND c.company_id = p_company
     AND c.gstin = p_gstin
     AND EXISTS (
       SELECT 1 FROM gst_correction_operations o
        WHERE o.correction_id = c.id AND o.company_id = p_company AND o.operation = p_operation
     )
     AND f.company_id = p_company
     AND f.gstin = p_gstin
     AND p_date BETWEEN f.period_start AND f.period_end
     AND EXISTS (
       SELECT 1 FROM gst_correction_targets t
        WHERE t.correction_id = c.id AND t.company_id = p_company AND t.doc_table = p_table AND t.doc_id = p_doc
     );
  IF actor IS NULL THEN
    RETURN false;
  END IF;
  IF EXISTS (
    SELECT 1 FROM gst_correction_applications a
     WHERE a.correction_id = cid AND a.doc_table = p_table AND a.doc_id = p_doc AND a.operation = p_operation
  ) THEN
    RETURN EXISTS (
      SELECT 1 FROM gst_correction_applications a
       WHERE a.correction_id = cid AND a.doc_table = p_table AND a.doc_id = p_doc AND a.operation = p_operation
         AND a.applied_xid = txid_current()
    );
  END IF;
  INSERT INTO gst_correction_applications (id, correction_id, company_id, doc_table, doc_id, operation, actor, reason, evidence)
  VALUES (gen_random_uuid(), cid, p_company, p_table, p_doc, p_operation, actor, why,
          jsonb_build_object('gstin', p_gstin, 'date', p_date, 'table', p_table, 'document', p_doc, 'operation', p_operation));
  RETURN true;
END
$$;
-- +goose StatementEnd

-- The previous three-argument check cannot name a document. It no longer authorises a change.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_correction_allows(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT false
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_identity_allows(p_company uuid, p_gstin text, p_date date, p_table text, p_doc uuid, p_operation text)
RETURNS boolean LANGUAGE sql AS $$
  SELECT COALESCE(p_gstin, '') <> '' AND gst_correction_allows(p_company, p_gstin, p_date, p_table, p_doc, p_operation)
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
  stored text;
  doc uuid;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoices' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.invoice_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.invoice_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.bill_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.bill_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'notes' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.note_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.note_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'payments' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.payment_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.payment_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'journal_entries' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.entry_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.entry_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'stock_docs' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.doc_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.doc_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sales' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.sale_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.sale_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_returns' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.return_date; st := OLD.status; stored := OLD.gstin; doc := OLD.id;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.return_date; st := NEW.status; stored := NEW.gstin; doc := NEW.id; END IF;
  ELSE
    RETURN NULL;
  END IF;

  IF TG_OP = 'UPDATE' AND gst_operational_only(to_jsonb(OLD), to_jsonb(NEW)) THEN
    RETURN NULL;
  END IF;

  IF st IS DISTINCT FROM 'draft' THEN
    gstin := COALESCE(NULLIF(stored, ''), '');
    IF gst_identity_filed(company, gstin, on_date) AND NOT gst_identity_allows(company, gstin, on_date, TG_TABLE_NAME, doc, TG_TABLE_NAME) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;

  IF TG_OP = 'UPDATE' AND OLD.status IS DISTINCT FROM 'draft' THEN
    IF TG_TABLE_NAME = 'sales_invoices' THEN
      company := OLD.company_id; on_date := OLD.invoice_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
      company := OLD.company_id; on_date := OLD.bill_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'notes' THEN
      company := OLD.company_id; on_date := OLD.note_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'payments' THEN
      company := OLD.company_id; on_date := OLD.payment_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'journal_entries' THEN
      company := OLD.company_id; on_date := OLD.entry_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'stock_docs' THEN
      company := OLD.company_id; on_date := OLD.doc_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'pos_sales' THEN
      company := OLD.company_id; on_date := OLD.sale_date; stored := OLD.gstin; doc := OLD.id;
    ELSIF TG_TABLE_NAME = 'pos_returns' THEN
      company := OLD.company_id; on_date := OLD.return_date; stored := OLD.gstin; doc := OLD.id;
    END IF;
    gstin := COALESCE(NULLIF(stored, ''), '');
    IF gst_identity_filed(company, gstin, on_date) AND NOT gst_identity_allows(company, gstin, on_date, TG_TABLE_NAME, doc, TG_TABLE_NAME) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_filed_gst_parent(p_table text, p_id uuid, p_operation text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  on_date date;
  st text;
  stored text;
BEGIN
  IF p_id IS NULL THEN
    RETURN;
  END IF;
  IF p_table = 'sales_invoices' THEN
    SELECT company_id, invoice_date, status, gstin INTO company, on_date, st, stored FROM sales_invoices WHERE id = p_id;
  ELSIF p_table = 'purchase_bills' THEN
    SELECT company_id, bill_date, status, gstin INTO company, on_date, st, stored FROM purchase_bills WHERE id = p_id;
  ELSIF p_table = 'notes' THEN
    SELECT company_id, note_date, status, gstin INTO company, on_date, st, stored FROM notes WHERE id = p_id;
  ELSIF p_table = 'journal_entries' THEN
    SELECT company_id, entry_date, status, gstin INTO company, on_date, st, stored FROM journal_entries WHERE id = p_id;
  ELSIF p_table = 'stock_docs' THEN
    SELECT company_id, doc_date, status, gstin INTO company, on_date, st, stored FROM stock_docs WHERE id = p_id;
  ELSIF p_table = 'pos_sales' THEN
    SELECT company_id, sale_date, status, gstin INTO company, on_date, st, stored FROM pos_sales WHERE id = p_id;
  ELSIF p_table = 'pos_returns' THEN
    SELECT company_id, return_date, status, gstin INTO company, on_date, st, stored FROM pos_returns WHERE id = p_id;
  ELSIF p_table = 'payments' THEN
    SELECT company_id, payment_date, status, gstin INTO company, on_date, st, stored FROM payments WHERE id = p_id;
  ELSE
    RETURN;
  END IF;
  IF st IS DISTINCT FROM 'draft' AND gst_identity_filed(company, COALESCE(NULLIF(stored, ''), ''), on_date)
     AND NOT gst_identity_allows(company, COALESCE(NULLIF(stored, ''), ''), on_date, p_table, p_id, p_operation) THEN
    RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_filed_gst_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  parent_table text;
  parent uuid;
  other uuid;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoice_lines' THEN
    parent_table := 'sales_invoices';
    IF TG_OP = 'DELETE' THEN parent := OLD.invoice_id; ELSE parent := NEW.invoice_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.invoice_id; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bill_lines' THEN
    parent_table := 'purchase_bills';
    IF TG_OP = 'DELETE' THEN parent := OLD.bill_id; ELSE parent := NEW.bill_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.bill_id; END IF;
  ELSIF TG_TABLE_NAME = 'note_lines' THEN
    parent_table := 'notes';
    IF TG_OP = 'DELETE' THEN parent := OLD.note_id; ELSE parent := NEW.note_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.note_id; END IF;
  ELSIF TG_TABLE_NAME = 'journal_lines' THEN
    parent_table := 'journal_entries';
    IF TG_OP = 'DELETE' THEN parent := OLD.entry_id; ELSE parent := NEW.entry_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.entry_id; END IF;
  ELSIF TG_TABLE_NAME = 'stock_doc_lines' THEN
    parent_table := 'stock_docs';
    IF TG_OP = 'DELETE' THEN parent := OLD.doc_id; ELSE parent := NEW.doc_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.doc_id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sale_lines' THEN
    parent_table := 'pos_sales';
    IF TG_OP = 'DELETE' THEN parent := OLD.sale_id; ELSE parent := NEW.sale_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.sale_id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_return_lines' THEN
    parent_table := 'pos_returns';
    IF TG_OP = 'DELETE' THEN parent := OLD.return_id; ELSE parent := NEW.return_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.return_id; END IF;
  ELSIF TG_TABLE_NAME = 'payment_allocations' THEN
    parent_table := 'payments';
    IF TG_OP = 'DELETE' THEN parent := OLD.payment_id; ELSE parent := NEW.payment_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.payment_id; END IF;
  ELSE
    RETURN NULL;
  END IF;
  PERFORM refuse_filed_gst_parent(parent_table, parent, TG_TABLE_NAME);
  IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
    PERFORM refuse_filed_gst_parent(parent_table, other, TG_TABLE_NAME);
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_filed_gst_document() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  stored text;
  on_date date;
  old_date date;
  st text;
  old_st text;
BEGIN
  IF TG_OP = 'UPDATE' AND gst_operational_only(to_jsonb(OLD), to_jsonb(NEW)) THEN
    RETURN NEW;
  END IF;
  IF TG_TABLE_NAME = 'sales_invoices' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.invoice_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.invoice_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.invoice_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.bill_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.bill_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.bill_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'notes' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.note_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.note_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.note_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'payments' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.payment_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.payment_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.payment_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'journal_entries' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.entry_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.entry_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.entry_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'stock_docs' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.doc_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.doc_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.doc_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sales' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.sale_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.sale_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.sale_date; old_st := OLD.status; END IF;
  ELSIF TG_TABLE_NAME = 'pos_returns' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; stored := OLD.gstin; on_date := OLD.return_date; st := OLD.status;
    ELSE company := NEW.company_id; stored := NEW.gstin; on_date := NEW.return_date; st := NEW.status; END IF;
    IF TG_OP = 'UPDATE' THEN old_date := OLD.return_date; old_st := OLD.status; END IF;
  ELSE
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
  END IF;
  IF st = 'draft' AND (TG_OP <> 'UPDATE' OR old_st = 'draft') THEN
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
  END IF;
  IF old_date IS NOT NULL AND old_date IS DISTINCT FROM on_date THEN
    IF old_date < on_date THEN
      PERFORM lock_gst_day(company, COALESCE(stored, ''), old_date);
      PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
    ELSE
      PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
      PERFORM lock_gst_day(company, COALESCE(stored, ''), old_date);
    END IF;
  ELSE
    PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
  END IF;
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_filed_gst_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  parent uuid;
  other uuid;
  company uuid;
  stored text;
  on_date date;
  other_date date;
  st text;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoice_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.invoice_id; ELSE parent := NEW.invoice_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.invoice_id; END IF;
    SELECT company_id, gstin, invoice_date, status INTO company, stored, on_date, st FROM sales_invoices WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT invoice_date INTO other_date FROM sales_invoices WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bill_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.bill_id; ELSE parent := NEW.bill_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.bill_id; END IF;
    SELECT company_id, gstin, bill_date, status INTO company, stored, on_date, st FROM purchase_bills WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT bill_date INTO other_date FROM purchase_bills WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'note_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.note_id; ELSE parent := NEW.note_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.note_id; END IF;
    SELECT company_id, gstin, note_date, status INTO company, stored, on_date, st FROM notes WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT note_date INTO other_date FROM notes WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'journal_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.entry_id; ELSE parent := NEW.entry_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.entry_id; END IF;
    SELECT company_id, gstin, entry_date, status INTO company, stored, on_date, st FROM journal_entries WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT entry_date INTO other_date FROM journal_entries WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'stock_doc_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.doc_id; ELSE parent := NEW.doc_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.doc_id; END IF;
    SELECT company_id, gstin, doc_date, status INTO company, stored, on_date, st FROM stock_docs WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT doc_date INTO other_date FROM stock_docs WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'pos_sale_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.sale_id; ELSE parent := NEW.sale_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.sale_id; END IF;
    SELECT company_id, gstin, sale_date, status INTO company, stored, on_date, st FROM pos_sales WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT sale_date INTO other_date FROM pos_sales WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'pos_return_lines' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.return_id; ELSE parent := NEW.return_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.return_id; END IF;
    SELECT company_id, gstin, return_date, status INTO company, stored, on_date, st FROM pos_returns WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT return_date INTO other_date FROM pos_returns WHERE id = other;
    END IF;
  ELSIF TG_TABLE_NAME = 'payment_allocations' THEN
    IF TG_OP = 'DELETE' THEN parent := OLD.payment_id; ELSE parent := NEW.payment_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.payment_id; END IF;
    SELECT company_id, gstin, payment_date, status INTO company, stored, on_date, st FROM payments WHERE id = parent;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT payment_date INTO other_date FROM payments WHERE id = other;
    END IF;
  ELSE
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
  END IF;
  IF st IS DISTINCT FROM 'draft' THEN
    IF other_date IS NOT NULL AND other_date IS DISTINCT FROM on_date THEN
      IF other_date < on_date THEN
        PERFORM lock_gst_day(company, COALESCE(stored, ''), other_date);
        PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
      ELSE
        PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
        PERFORM lock_gst_day(company, COALESCE(stored, ''), other_date);
      END IF;
    ELSE
      PERFORM lock_gst_day(company, COALESCE(stored, ''), on_date);
    END IF;
  END IF;
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoices','purchase_bills','notes','payments','journal_entries','stock_docs','pos_sales','pos_returns'] LOOP
    EXECUTE format('CREATE TRIGGER gst_period_lock BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION lock_filed_gst_document()', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['sales_invoice_lines','purchase_bill_lines','note_lines','journal_lines','stock_doc_lines','pos_sale_lines','pos_return_lines','payment_allocations'] LOOP
    EXECUTE format('CREATE TRIGGER gst_period_lock BEFORE INSERT OR UPDATE OR DELETE ON %I FOR EACH ROW EXECUTE FUNCTION lock_filed_gst_child()', t);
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
  FOREACH t IN ARRAY ARRAY['sales_invoices','purchase_bills','notes','payments','journal_entries','stock_docs','pos_sales','pos_returns','sales_invoice_lines','purchase_bill_lines','note_lines','journal_lines','stock_doc_lines','pos_sale_lines','pos_return_lines','payment_allocations'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS gst_period_lock ON %I', t);
  END LOOP;
END
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS gst_filings_lock ON gst_filings;
DROP TRIGGER IF EXISTS gst_corrections_operation ON gst_corrections;
DROP TRIGGER IF EXISTS gst_correction_applications_locked ON gst_correction_applications;
DROP TRIGGER IF EXISTS gst_correction_targets_locked ON gst_correction_targets;
DROP TRIGGER IF EXISTS gst_correction_operations_locked ON gst_correction_operations;
DROP FUNCTION IF EXISTS record_gst_correction_operation();
DROP FUNCTION IF EXISTS lock_filed_gst_child();
DROP FUNCTION IF EXISTS lock_filed_gst_document();
DROP FUNCTION IF EXISTS lock_gst_filing_insert();
DROP FUNCTION IF EXISTS begin_gst_filing(uuid, text, date, date);
DROP FUNCTION IF EXISTS lock_gst_filing_period(uuid, text, date, date);
DROP FUNCTION IF EXISTS lock_gst_day(uuid, text, date);
DROP FUNCTION IF EXISTS gst_identity_allows(uuid, text, date, text, uuid, text);
DROP FUNCTION IF EXISTS gst_correction_allows(uuid, text, date, text, uuid, text);
DROP TABLE IF EXISTS gst_correction_applications;
DROP TABLE IF EXISTS gst_correction_targets;
DROP TABLE IF EXISTS gst_correction_operations;
ALTER TABLE gst_corrections DROP COLUMN IF EXISTS operation;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_filed_gst_parent(p_table text, p_id uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  on_date date;
  st text;
  stored text;
BEGIN
  IF p_id IS NULL THEN
    RETURN;
  END IF;
  IF p_table = 'sales_invoices' THEN
    SELECT company_id, invoice_date, status, gstin INTO company, on_date, st, stored FROM sales_invoices WHERE id = p_id;
  ELSIF p_table = 'purchase_bills' THEN
    SELECT company_id, bill_date, status, gstin INTO company, on_date, st, stored FROM purchase_bills WHERE id = p_id;
  ELSIF p_table = 'notes' THEN
    SELECT company_id, note_date, status, gstin INTO company, on_date, st, stored FROM notes WHERE id = p_id;
  ELSIF p_table = 'journal_entries' THEN
    SELECT company_id, entry_date, status, gstin INTO company, on_date, st, stored FROM journal_entries WHERE id = p_id;
  ELSIF p_table = 'stock_docs' THEN
    SELECT company_id, doc_date, status, gstin INTO company, on_date, st, stored FROM stock_docs WHERE id = p_id;
  ELSIF p_table = 'pos_sales' THEN
    SELECT company_id, sale_date, status, gstin INTO company, on_date, st, stored FROM pos_sales WHERE id = p_id;
  ELSIF p_table = 'pos_returns' THEN
    SELECT company_id, return_date, status, gstin INTO company, on_date, st, stored FROM pos_returns WHERE id = p_id;
  ELSIF p_table = 'payments' THEN
    SELECT company_id, payment_date, status, gstin INTO company, on_date, st, stored FROM payments WHERE id = p_id;
  ELSE
    RETURN;
  END IF;
  IF st IS DISTINCT FROM 'draft' AND gst_identity_filed(company, COALESCE(NULLIF(stored, ''), ''), on_date)
     AND NOT gst_identity_allows(company, COALESCE(NULLIF(stored, ''), ''), on_date) THEN
    RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
  END IF;
END
$$;
-- +goose StatementEnd
DROP FUNCTION IF EXISTS refuse_filed_gst_parent(text, uuid, text);

-- Restore the 00058 checks, which accept a correction for the registration and period only.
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
CREATE OR REPLACE FUNCTION gst_identity_allows(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT COALESCE(p_gstin, '') <> '' AND gst_correction_allows(p_company, p_gstin, p_date)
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
  stored text;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoices' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.invoice_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.invoice_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.bill_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.bill_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'notes' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.note_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.note_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'payments' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.payment_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.payment_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'journal_entries' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.entry_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.entry_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'stock_docs' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.doc_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.doc_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sales' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.sale_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.sale_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSIF TG_TABLE_NAME = 'pos_returns' THEN
    IF TG_OP = 'DELETE' THEN company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.return_date; st := OLD.status; stored := OLD.gstin;
    ELSE company := NEW.company_id; branch := NEW.branch_id; on_date := NEW.return_date; st := NEW.status; stored := NEW.gstin; END IF;
  ELSE
    RETURN NULL;
  END IF;

  IF TG_OP = 'UPDATE' AND gst_operational_only(to_jsonb(OLD), to_jsonb(NEW)) THEN
    RETURN NULL;
  END IF;

  IF st IS DISTINCT FROM 'draft' THEN
    gstin := COALESCE(NULLIF(stored, ''), '');
    IF gst_identity_filed(company, gstin, on_date) AND NOT gst_identity_allows(company, gstin, on_date) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;

  IF TG_OP = 'UPDATE' AND OLD.status IS DISTINCT FROM 'draft' THEN
    IF TG_TABLE_NAME = 'sales_invoices' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.invoice_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.bill_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'notes' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.note_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'payments' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.payment_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'journal_entries' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.entry_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'stock_docs' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.doc_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'pos_sales' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.sale_date; stored := OLD.gstin;
    ELSIF TG_TABLE_NAME = 'pos_returns' THEN
      company := OLD.company_id; branch := OLD.branch_id; on_date := OLD.return_date; stored := OLD.gstin;
    END IF;
    gstin := COALESCE(NULLIF(stored, ''), '');
    IF gst_identity_filed(company, gstin, on_date) AND NOT gst_identity_allows(company, gstin, on_date) THEN
      RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
    END IF;
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_filed_gst_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  parent_table text;
  parent uuid;
  other uuid;
BEGIN
  IF TG_TABLE_NAME = 'sales_invoice_lines' THEN
    parent_table := 'sales_invoices';
    IF TG_OP = 'DELETE' THEN parent := OLD.invoice_id; ELSE parent := NEW.invoice_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.invoice_id; END IF;
  ELSIF TG_TABLE_NAME = 'purchase_bill_lines' THEN
    parent_table := 'purchase_bills';
    IF TG_OP = 'DELETE' THEN parent := OLD.bill_id; ELSE parent := NEW.bill_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.bill_id; END IF;
  ELSIF TG_TABLE_NAME = 'note_lines' THEN
    parent_table := 'notes';
    IF TG_OP = 'DELETE' THEN parent := OLD.note_id; ELSE parent := NEW.note_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.note_id; END IF;
  ELSIF TG_TABLE_NAME = 'journal_lines' THEN
    parent_table := 'journal_entries';
    IF TG_OP = 'DELETE' THEN parent := OLD.entry_id; ELSE parent := NEW.entry_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.entry_id; END IF;
  ELSIF TG_TABLE_NAME = 'stock_doc_lines' THEN
    parent_table := 'stock_docs';
    IF TG_OP = 'DELETE' THEN parent := OLD.doc_id; ELSE parent := NEW.doc_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.doc_id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_sale_lines' THEN
    parent_table := 'pos_sales';
    IF TG_OP = 'DELETE' THEN parent := OLD.sale_id; ELSE parent := NEW.sale_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.sale_id; END IF;
  ELSIF TG_TABLE_NAME = 'pos_return_lines' THEN
    parent_table := 'pos_returns';
    IF TG_OP = 'DELETE' THEN parent := OLD.return_id; ELSE parent := NEW.return_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.return_id; END IF;
  ELSIF TG_TABLE_NAME = 'payment_allocations' THEN
    parent_table := 'payments';
    IF TG_OP = 'DELETE' THEN parent := OLD.payment_id; ELSE parent := NEW.payment_id; END IF;
    IF TG_OP = 'UPDATE' THEN other := OLD.payment_id; END IF;
  ELSE
    RETURN NULL;
  END IF;
  PERFORM refuse_filed_gst_parent(parent_table, parent);
  IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
    PERFORM refuse_filed_gst_parent(parent_table, other);
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd
