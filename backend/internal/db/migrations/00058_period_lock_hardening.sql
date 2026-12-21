-- Group 03 correction. 00057 stays as applied. This migration keeps a posted document's
-- GSTIN from the moment it is posted, locks child lines of a filed period, and still allows
-- a later settlement, a valid credit and a reprint. Legacy rows keep a null GSTIN: the lock
-- does not copy today's masters onto them.
--
-- 00054, 00055 and 00056 stay reserved for draft PR #48 and draft PR #49.

-- +goose Up
ALTER TABLE sales_invoices ADD COLUMN gstin text;
ALTER TABLE purchase_bills ADD COLUMN gstin text;
ALTER TABLE notes ADD COLUMN gstin text;
ALTER TABLE payments ADD COLUMN gstin text;
ALTER TABLE journal_entries ADD COLUMN gstin text;
ALTER TABLE stock_docs ADD COLUMN gstin text;
ALTER TABLE pos_sales ADD COLUMN gstin text;
ALTER TABLE pos_returns ADD COLUMN gstin text;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION snapshot_document_gstin() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.status IS DISTINCT FROM 'draft' THEN
    IF TG_OP = 'INSERT' OR OLD.status = 'draft' THEN
      IF NEW.gstin IS NULL OR NEW.gstin = '' THEN
        NEW.gstin := document_gstin(NEW.company_id, NEW.branch_id);
      END IF;
    ELSIF NEW.gstin IS DISTINCT FROM OLD.gstin THEN
      RAISE EXCEPTION 'posted GSTIN cannot be changed'
        USING ERRCODE = 'check_violation', CONSTRAINT = 'document_gstin_locked';
    END IF;
  END IF;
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
    EXECUTE format('CREATE TRIGGER document_gstin_snapshot BEFORE INSERT OR UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION snapshot_document_gstin()', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_identity_filed(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN COALESCE(p_gstin, '') <> '' THEN gst_period_filed(p_company, p_gstin, p_date)
    ELSE EXISTS (
      SELECT 1 FROM gst_filings f
       WHERE f.company_id = p_company AND p_date BETWEEN f.period_start AND f.period_end
    )
  END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_identity_allows(p_company uuid, p_gstin text, p_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT COALESCE(p_gstin, '') <> '' AND gst_correction_allows(p_company, p_gstin, p_date)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_operational_only(old_row jsonb, new_row jsonb) RETURNS boolean LANGUAGE sql IMMUTABLE AS $$
  SELECT (old_row - 'print_count' - 'amount_paid' - 'amount_credited' - 'version' - 'updated_by' - 'updated_at')
       = (new_row - 'print_count' - 'amount_paid' - 'amount_credited' - 'version' - 'updated_by' - 'updated_at')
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

CREATE CONSTRAINT TRIGGER gst_period_filed
  AFTER INSERT OR UPDATE OR DELETE ON pos_returns
  DEFERRABLE INITIALLY DEFERRED
  FOR EACH ROW EXECUTE FUNCTION refuse_filed_gst_change();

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

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoice_lines','purchase_bill_lines','note_lines','journal_lines','stock_doc_lines','pos_sale_lines','pos_return_lines','payment_allocations'] LOOP
    EXECUTE format('CREATE CONSTRAINT TRIGGER gst_period_filed AFTER INSERT OR UPDATE OR DELETE ON %I DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION refuse_filed_gst_child()', t);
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
  FOREACH t IN ARRAY ARRAY['sales_invoice_lines','purchase_bill_lines','note_lines','journal_lines','stock_doc_lines','pos_sale_lines','pos_return_lines','payment_allocations'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS gst_period_filed ON %I', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['sales_invoices','purchase_bills','notes','payments','journal_entries','stock_docs','pos_sales','pos_returns'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS document_gstin_snapshot ON %I', t);
  END LOOP;
END
$$;
-- +goose StatementEnd
DROP TRIGGER IF EXISTS gst_period_filed ON pos_returns;
DROP FUNCTION IF EXISTS refuse_filed_gst_child();
DROP FUNCTION IF EXISTS refuse_filed_gst_parent(text, uuid);
DROP FUNCTION IF EXISTS gst_operational_only(jsonb, jsonb);
DROP FUNCTION IF EXISTS gst_identity_allows(uuid, text, date);
DROP FUNCTION IF EXISTS gst_identity_filed(uuid, text, date);
DROP FUNCTION IF EXISTS snapshot_document_gstin();
ALTER TABLE sales_invoices DROP COLUMN IF EXISTS gstin;
ALTER TABLE purchase_bills DROP COLUMN IF EXISTS gstin;
ALTER TABLE notes DROP COLUMN IF EXISTS gstin;
ALTER TABLE payments DROP COLUMN IF EXISTS gstin;
ALTER TABLE journal_entries DROP COLUMN IF EXISTS gstin;
ALTER TABLE stock_docs DROP COLUMN IF EXISTS gstin;
ALTER TABLE pos_sales DROP COLUMN IF EXISTS gstin;
ALTER TABLE pos_returns DROP COLUMN IF EXISTS gstin;

-- Restore the 00057 header check, which reads the current masters and locks every posted change.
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
