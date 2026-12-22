-- Group 03. Filing and a document change for the same registration and day share one
-- lock. The filing path takes that lock before it reads the figures, and the document
-- change takes it before the row changes. A line or parent move locks the old scope
-- and the new scope independently, in a fixed order, and rechecks after any wait.
-- A document whose stored GSTIN is still empty shares the unknown-registration lock
-- with every filing of that company and day. A draft child edit locks its parent row
-- through commit, so a post cannot pass an open child change. Filing and those
-- changes require read committed. A correction approval names the documents and the
-- operations it may change, and that set is frozen when the approval commits. The
-- application row keeps the approver, the applying actor and each change once, with
-- the stable row identifiers. An approval with no document scope changes nothing.
-- Two filings for one company and GSTIN may not cover the same day. The comparison
-- is an inclusive date range, so a shared endpoint conflicts and the next day does
-- not. This does not choose a month or a quarter. Existing overlapping filings stop
-- the migration and are left as they are. approved_by and applied_by are stored
-- separately; nothing here requires them to differ, and there is no requester.
-- This migration does not invent a statutory correction rule and does not rewrite rows.
-- The overlap scan locks gst_filings before it reads, so a writer cannot insert a filing
-- between the scan and the trigger that refuses a later overlap. The lock lasts until
-- this migration commits. An ordinary release also refuses while this build's API is
-- still serving (docs/RELEASE.md).
--
-- 00054, 00055 and 00056 are on this branch from merged main.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
  detail text;
BEGIN
  -- SHARE ROW EXCLUSIVE blocks INSERT, UPDATE and DELETE until this transaction ends.
  -- A filing that commits before the lock is visible to the scan. A filing that starts
  -- after the lock waits, then meets the insert trigger.
  LOCK TABLE gst_filings IN SHARE ROW EXCLUSIVE MODE;
  SELECT string_agg(line, '; ' ORDER BY line)
    INTO detail
    FROM (
      SELECT format('filing %s %s through %s overlaps filing %s %s through %s',
                    a.id, to_char(a.period_start, 'YYYY-MM-DD'), to_char(a.period_end, 'YYYY-MM-DD'),
                    b.id, to_char(b.period_start, 'YYYY-MM-DD'), to_char(b.period_end, 'YYYY-MM-DD')) AS line
        FROM gst_filings a
        JOIN gst_filings b
          ON a.company_id = b.company_id
         AND a.gstin = b.gstin
         AND a.id < b.id
         AND daterange(a.period_start, a.period_end, '[]') && daterange(b.period_start, b.period_end, '[]')
       ORDER BY a.period_start, a.id, b.period_start, b.id
       LIMIT 20
    ) pairs;
  IF detail IS NOT NULL THEN
    RAISE EXCEPTION 'GST filings already cover the same company, GSTIN and day. No filing was changed: %', detail
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_filing_overlap';
  END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE gst_corrections ADD COLUMN operation text NOT NULL DEFAULT '';
ALTER TABLE gst_corrections ALTER COLUMN operation DROP DEFAULT;
ALTER TABLE gst_corrections ADD COLUMN approved_xid bigint NOT NULL DEFAULT txid_current();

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
  approved_by   uuid NOT NULL REFERENCES users(id),
  applied_by    uuid NOT NULL REFERENCES users(id),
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
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_gst_application_edit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE'
     AND OLD.applied_xid = txid_current()
     AND NEW.id = OLD.id
     AND NEW.correction_id = OLD.correction_id
     AND NEW.company_id = OLD.company_id
     AND NEW.doc_table = OLD.doc_table
     AND NEW.doc_id = OLD.doc_id
     AND NEW.operation = OLD.operation
     AND NEW.actor = OLD.actor
     AND NEW.approved_by = OLD.approved_by
     AND NEW.applied_by = OLD.applied_by
     AND NEW.reason = OLD.reason
     AND NEW.applied_at = OLD.applied_at
     AND NEW.applied_xid = OLD.applied_xid
     AND NEW.evidence - 'changes' = OLD.evidence - 'changes' THEN
    RETURN NEW;
  END IF;
  RAISE EXCEPTION 'filed GST history cannot be edited'
    USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_history_locked';
END
$$;
-- +goose StatementEnd
CREATE TRIGGER gst_correction_applications_locked
  BEFORE UPDATE OR DELETE ON gst_correction_applications
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_application_edit();
CREATE TRIGGER gst_correction_operations_locked
  BEFORE UPDATE OR DELETE ON gst_correction_operations
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_history_edit();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_gst_correction_scope_insert() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  born bigint;
BEGIN
  SELECT approved_xid INTO born FROM gst_corrections WHERE id = NEW.correction_id;
  IF born IS NULL OR born IS DISTINCT FROM txid_current() THEN
    RAISE EXCEPTION 'correction scope is frozen at approval'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_correction_scope_frozen';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER gst_correction_targets_frozen
  BEFORE INSERT ON gst_correction_targets
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_correction_scope_insert();
CREATE TRIGGER gst_correction_operations_frozen
  BEFORE INSERT ON gst_correction_operations
  FOR EACH ROW EXECUTE FUNCTION refuse_gst_correction_scope_insert();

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
CREATE OR REPLACE FUNCTION require_gst_read_committed() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF current_setting('transaction_isolation') IS DISTINCT FROM 'read committed' THEN
    RAISE EXCEPTION 'GST filing and filed-period changes require read committed'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_isolation';
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_day(p_company uuid, p_gstin text, p_day date) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF p_company IS NULL OR p_day IS NULL THEN
    RETURN;
  END IF;
  -- YYYY-MM-DD keeps the lock identity and sort order the same in every DateStyle.
  PERFORM pg_advisory_xact_lock(hashtextextended(p_company::text || '|' || COALESCE(p_gstin, '') || '|' || to_char(p_day, 'YYYY-MM-DD'), 59));
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_scopes(p_scopes text[]) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  scope text;
  parts text[];
BEGIN
  IF p_scopes IS NULL THEN
    RETURN;
  END IF;
  FOREACH scope IN ARRAY p_scopes LOOP
    parts := string_to_array(scope, '|');
    PERFORM lock_gst_day(parts[1]::uuid, parts[2], to_date(parts[3], 'YYYY-MM-DD'));
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_scope_key(p_company uuid, p_gstin text, p_day date) RETURNS text LANGUAGE sql IMMUTABLE AS $$
  SELECT p_company::text || '|' || COALESCE(p_gstin, '') || '|' || to_char(p_day, 'YYYY-MM-DD')
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_parent_scope(p_table text, p_id uuid, OUT company uuid, OUT gstin text, OUT on_date date, OUT st text) LANGUAGE plpgsql AS $$
BEGIN
  IF p_id IS NULL THEN
    RETURN;
  END IF;
  IF p_table = 'sales_invoices' THEN
    SELECT i.company_id, COALESCE(i.gstin, ''), i.invoice_date, i.status INTO company, gstin, on_date, st FROM sales_invoices i WHERE i.id = p_id;
  ELSIF p_table = 'purchase_bills' THEN
    SELECT b.company_id, COALESCE(b.gstin, ''), b.bill_date, b.status INTO company, gstin, on_date, st FROM purchase_bills b WHERE b.id = p_id;
  ELSIF p_table = 'notes' THEN
    SELECT n.company_id, COALESCE(n.gstin, ''), n.note_date, n.status INTO company, gstin, on_date, st FROM notes n WHERE n.id = p_id;
  ELSIF p_table = 'journal_entries' THEN
    SELECT j.company_id, COALESCE(j.gstin, ''), j.entry_date, j.status INTO company, gstin, on_date, st FROM journal_entries j WHERE j.id = p_id;
  ELSIF p_table = 'stock_docs' THEN
    SELECT d.company_id, COALESCE(d.gstin, ''), d.doc_date, d.status INTO company, gstin, on_date, st FROM stock_docs d WHERE d.id = p_id;
  ELSIF p_table = 'pos_sales' THEN
    SELECT s.company_id, COALESCE(s.gstin, ''), s.sale_date, s.status INTO company, gstin, on_date, st FROM pos_sales s WHERE s.id = p_id;
  ELSIF p_table = 'pos_returns' THEN
    SELECT r.company_id, COALESCE(r.gstin, ''), r.return_date, r.status INTO company, gstin, on_date, st FROM pos_returns r WHERE r.id = p_id;
  ELSIF p_table = 'payments' THEN
    SELECT p.company_id, COALESCE(p.gstin, ''), p.payment_date, p.status INTO company, gstin, on_date, st FROM payments p WHERE p.id = p_id;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_filing_period(p_company uuid, p_gstin text, p_start date, p_end date) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  d date;
  scopes text[] := ARRAY[]::text[];
BEGIN
  IF p_company IS NULL OR p_start IS NULL OR p_end IS NULL OR p_end < p_start THEN
    RETURN;
  END IF;
  d := p_start;
  WHILE d <= p_end LOOP
    scopes := scopes || gst_scope_key(p_company, COALESCE(p_gstin, ''), d);
    IF COALESCE(p_gstin, '') <> '' THEN
      scopes := scopes || gst_scope_key(p_company, '', d);
    END IF;
    d := d + 1;
  END LOOP;
  PERFORM lock_gst_scopes(scopes);
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION begin_gst_filing(p_company uuid, p_gstin text, p_start date, p_end date) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM require_gst_read_committed();
  PERFORM lock_gst_filing_period(p_company, p_gstin, p_start, p_end);
  PERFORM set_config('app.gst_filing_scope', p_company::text || '|' || COALESCE(p_gstin, '') || '|' || to_char(p_start, 'YYYY-MM-DD') || '|' || to_char(p_end, 'YYYY-MM-DD'), true);
END
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION begin_gst_filing(uuid, text, date, date) TO erp_app;
GRANT EXECUTE ON FUNCTION lock_gst_filing_period(uuid, text, date, date) TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_filing_insert() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  scope text;
  existing uuid;
  covered_from date;
  covered_to date;
BEGIN
  PERFORM require_gst_read_committed();
  scope := NULLIF(current_setting('app.gst_filing_scope', true), '');
  IF scope IS DISTINCT FROM (NEW.company_id::text || '|' || NEW.gstin || '|' || to_char(NEW.period_start, 'YYYY-MM-DD') || '|' || to_char(NEW.period_end, 'YYYY-MM-DD')) THEN
    RAISE EXCEPTION 'GST filing must lock the period before reading figures'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_filing_lock';
  END IF;
  PERFORM lock_gst_filing_period(NEW.company_id, NEW.gstin, NEW.period_start, NEW.period_end);
  SELECT f.id, f.period_start, f.period_end
    INTO existing, covered_from, covered_to
    FROM gst_filings f
   WHERE f.company_id = NEW.company_id
     AND f.gstin = NEW.gstin
     AND daterange(f.period_start, f.period_end, '[]') && daterange(NEW.period_start, NEW.period_end, '[]')
   ORDER BY f.period_start, f.id
   LIMIT 1;
  IF existing IS NOT NULL THEN
    RAISE EXCEPTION 'GST filing overlaps an existing filing for this company and GSTIN. No filing was changed: existing filing % covers % through %',
      existing, to_char(covered_from, 'YYYY-MM-DD'), to_char(covered_to, 'YYYY-MM-DD')
      USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_filing_overlap';
  END IF;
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
  raw_user text;
  cid uuid;
  approver uuid;
  applier uuid;
  why text;
BEGIN
  raw := NULLIF(current_setting('app.gst_correction', true), '');
  IF raw IS NULL OR raw !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN false;
  END IF;
  raw_user := NULLIF(current_setting('app.user_id', true), '');
  IF raw_user IS NULL OR raw_user !~* '^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$' THEN
    RETURN false;
  END IF;
  applier := raw_user::uuid;
  IF NOT EXISTS (SELECT 1 FROM users WHERE id = applier) THEN
    RETURN false;
  END IF;
  cid := raw::uuid;
  SELECT c.approved_by, c.reason INTO approver, why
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
  IF approver IS NULL THEN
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
  INSERT INTO gst_correction_applications (id, correction_id, company_id, doc_table, doc_id, operation, actor, approved_by, applied_by, reason, evidence)
  VALUES (gen_random_uuid(), cid, p_company, p_table, p_doc, p_operation, applier, approver, applier, why,
          jsonb_build_object('gstin', p_gstin, 'date', p_date, 'table', p_table, 'document', p_doc, 'operation', p_operation,
                             'approved_by', approver, 'applied_by', applier, 'changes', '[]'::jsonb));
  RETURN true;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION append_gst_correction_evidence(p_table text, p_doc uuid, p_operation text, p_change jsonb)
RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  raw text;
BEGIN
  raw := NULLIF(current_setting('app.gst_correction', true), '');
  IF raw IS NULL OR p_change IS NULL THEN
    RETURN;
  END IF;
  UPDATE gst_correction_applications
     SET evidence = jsonb_set(evidence, '{changes}', COALESCE(evidence->'changes', '[]'::jsonb) || jsonb_build_array(p_change))
   WHERE correction_id = raw::uuid
     AND doc_table = p_table
     AND doc_id = p_doc
     AND operation = p_operation
     AND applied_xid = txid_current();
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION append_gst_correction_evidence(text, uuid, text, jsonb) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION append_gst_correction_evidence(text, uuid, text, jsonb) TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_stable_row(p_row jsonb) RETURNS jsonb LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE
    WHEN p_row IS NULL THEN NULL
    WHEN p_row ? 'id' THEN jsonb_build_object('id', p_row->'id')
    ELSE jsonb_strip_nulls(jsonb_build_object(
      'invoice_id', p_row->'invoice_id',
      'bill_id', p_row->'bill_id',
      'note_id', p_row->'note_id',
      'entry_id', p_row->'entry_id',
      'doc_id', p_row->'doc_id',
      'sale_id', p_row->'sale_id',
      'return_id', p_row->'return_id',
      'payment_id', p_row->'payment_id',
      'line_no', p_row->'line_no'
    ))
  END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION gst_row_change(p_op text, p_old jsonb, p_new jsonb) RETURNS jsonb LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
  key text;
  before jsonb := '{}'::jsonb;
  after jsonb := '{}'::jsonb;
BEGIN
  IF p_old IS NOT NULL THEN
    FOR key IN SELECT jsonb_object_keys(p_old) LOOP
      IF p_new IS NULL OR p_old->key IS DISTINCT FROM p_new->key THEN
        before := before || jsonb_build_object(key, p_old->key);
      END IF;
    END LOOP;
  END IF;
  IF p_new IS NOT NULL THEN
    FOR key IN SELECT jsonb_object_keys(p_new) LOOP
      IF p_old IS NULL OR p_old->key IS DISTINCT FROM p_new->key THEN
        after := after || jsonb_build_object(key, p_new->key);
      END IF;
    END LOOP;
  END IF;
  RETURN jsonb_build_object(
    'op', p_op,
    'old_row', gst_stable_row(p_old),
    'new_row', gst_stable_row(p_new),
    'before', before,
    'after', after
  );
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

  DECLARE
    recorded boolean := false;
  BEGIN
    IF st IS DISTINCT FROM 'draft' THEN
      gstin := COALESCE(NULLIF(stored, ''), '');
      IF gst_identity_filed(company, gstin, on_date) AND NOT gst_identity_allows(company, gstin, on_date, TG_TABLE_NAME, doc, TG_TABLE_NAME) THEN
        RAISE EXCEPTION 'GST period is filed for this company and GSTIN'
          USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_filed';
      END IF;
      IF gst_identity_filed(company, gstin, on_date) THEN
        recorded := true;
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
      IF gst_identity_filed(company, gstin, on_date) THEN
        recorded := true;
      END IF;
    END IF;
    IF recorded THEN
      PERFORM append_gst_correction_evidence(TG_TABLE_NAME, doc, TG_TABLE_NAME,
        gst_row_change(TG_OP, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE to_jsonb(OLD) END, CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE to_jsonb(NEW) END));
    END IF;
  END;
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
  IF parent IS NOT NULL THEN
    PERFORM append_gst_correction_evidence(parent_table, parent, TG_TABLE_NAME,
      gst_row_change(TG_OP, CASE WHEN TG_OP = 'INSERT' THEN NULL ELSE to_jsonb(OLD) END, CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE to_jsonb(NEW) END));
  END IF;
  IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
    PERFORM append_gst_correction_evidence(parent_table, other, TG_TABLE_NAME,
      gst_row_change(TG_OP, to_jsonb(OLD), CASE WHEN TG_OP = 'DELETE' THEN NULL ELSE to_jsonb(NEW) END));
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
  doc uuid;
BEGIN
  IF TG_OP = 'UPDATE' AND gst_operational_only(to_jsonb(OLD), to_jsonb(NEW)) THEN
    RETURN NEW;
  END IF;
  IF TG_OP <> 'INSERT' THEN
    IF TG_OP = 'DELETE' THEN doc := OLD.id; ELSE doc := NEW.id; END IF;
    PERFORM lock_gst_parent_row(TG_TABLE_NAME, doc);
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
  DECLARE
    scopes text[] := ARRAY[]::text[];
    old_company uuid;
    old_gstin text;
  BEGIN
    IF TG_OP <> 'INSERT' AND (TG_OP = 'DELETE' OR old_st IS DISTINCT FROM 'draft') THEN
      IF TG_TABLE_NAME = 'sales_invoices' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.invoice_date;
      ELSIF TG_TABLE_NAME = 'purchase_bills' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.bill_date;
      ELSIF TG_TABLE_NAME = 'notes' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.note_date;
      ELSIF TG_TABLE_NAME = 'payments' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.payment_date;
      ELSIF TG_TABLE_NAME = 'journal_entries' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.entry_date;
      ELSIF TG_TABLE_NAME = 'stock_docs' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.doc_date;
      ELSIF TG_TABLE_NAME = 'pos_sales' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.sale_date;
      ELSIF TG_TABLE_NAME = 'pos_returns' THEN
        old_company := OLD.company_id; old_gstin := OLD.gstin; old_date := OLD.return_date;
      END IF;
      scopes := scopes || gst_scope_key(old_company, COALESCE(old_gstin, ''), old_date);
    END IF;
    IF TG_OP <> 'DELETE' AND st IS DISTINCT FROM 'draft' THEN
      scopes := scopes || gst_scope_key(company, COALESCE(stored, ''), on_date);
    END IF;
    IF coalesce(array_length(scopes, 1), 0) = 0 THEN
      IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
      RETURN NEW;
    END IF;
    PERFORM require_gst_read_committed();
    SELECT array_agg(DISTINCT s ORDER BY s) INTO scopes FROM unnest(scopes) AS s;
    PERFORM lock_gst_scopes(scopes);
  END;
  IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_gst_parent_row(p_table text, p_id uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  IF p_table IS NULL OR p_id IS NULL THEN
    RETURN;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended('gst-parent|' || p_table || '|' || p_id::text, 60));
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_filed_gst_child() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  parent_table text;
  parent uuid;
  other uuid;
  held text[] := ARRAY[]::text[];
  needed text[];
  scope text;
  company uuid;
  stored text;
  on_date date;
  st text;
  pass int;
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
    IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
    RETURN NEW;
  END IF;

  IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
    IF other < parent THEN
      PERFORM lock_gst_parent_row(parent_table, other);
      PERFORM lock_gst_parent_row(parent_table, parent);
    ELSE
      PERFORM lock_gst_parent_row(parent_table, parent);
      PERFORM lock_gst_parent_row(parent_table, other);
    END IF;
  ELSIF parent IS NOT NULL THEN
    PERFORM lock_gst_parent_row(parent_table, parent);
  END IF;

  FOR pass IN 1..8 LOOP
    needed := ARRAY[]::text[];
    IF parent IS NOT NULL THEN
      SELECT s.company, s.gstin, s.on_date, s.st INTO company, stored, on_date, st FROM gst_parent_scope(parent_table, parent) s;
      IF st IS DISTINCT FROM 'draft' AND company IS NOT NULL AND on_date IS NOT NULL THEN
        needed := needed || gst_scope_key(company, stored, on_date);
      END IF;
    END IF;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT s.company, s.gstin, s.on_date, s.st INTO company, stored, on_date, st FROM gst_parent_scope(parent_table, other) s;
      IF st IS DISTINCT FROM 'draft' AND company IS NOT NULL AND on_date IS NOT NULL THEN
        needed := needed || gst_scope_key(company, stored, on_date);
      END IF;
    END IF;
    SELECT COALESCE(array_agg(DISTINCT s ORDER BY s), ARRAY[]::text[]) INTO needed FROM unnest(needed) AS s;
    IF coalesce(array_length(needed, 1), 0) > 0 THEN
      PERFORM require_gst_read_committed();
    END IF;
    SELECT COALESCE(array_agg(DISTINCT s ORDER BY s), ARRAY[]::text[]) INTO held
      FROM unnest(held || needed) AS s;
    PERFORM lock_gst_scopes(held);
    needed := ARRAY[]::text[];
    IF parent IS NOT NULL THEN
      SELECT s.company, s.gstin, s.on_date, s.st INTO company, stored, on_date, st FROM gst_parent_scope(parent_table, parent) s;
      IF st IS DISTINCT FROM 'draft' AND company IS NOT NULL AND on_date IS NOT NULL THEN
        needed := needed || gst_scope_key(company, stored, on_date);
      END IF;
    END IF;
    IF other IS NOT NULL AND other IS DISTINCT FROM parent THEN
      SELECT s.company, s.gstin, s.on_date, s.st INTO company, stored, on_date, st FROM gst_parent_scope(parent_table, other) s;
      IF st IS DISTINCT FROM 'draft' AND company IS NOT NULL AND on_date IS NOT NULL THEN
        needed := needed || gst_scope_key(company, stored, on_date);
      END IF;
    END IF;
    IF NOT EXISTS (
      SELECT 1 FROM unnest(needed) AS s WHERE NOT (s = ANY (held))
    ) THEN
      IF TG_OP = 'DELETE' THEN RETURN OLD; END IF;
      RETURN NEW;
    END IF;
  END LOOP;
  RAISE EXCEPTION 'GST period lock did not settle'
    USING ERRCODE = 'check_violation', CONSTRAINT = 'gst_period_lock';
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
-- Refuse before any destructive step when a correction, approval scope or application exists.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM gst_corrections)
     OR EXISTS (SELECT 1 FROM gst_correction_targets)
     OR EXISTS (SELECT 1 FROM gst_correction_operations)
     OR EXISTS (SELECT 1 FROM gst_correction_applications) THEN
    RAISE EXCEPTION 'preserve GST correction history and use a forward repair';
  END IF;
END
$$;
-- +goose StatementEnd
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
DROP TRIGGER IF EXISTS gst_correction_targets_frozen ON gst_correction_targets;
DROP TRIGGER IF EXISTS gst_correction_operations_frozen ON gst_correction_operations;
DROP FUNCTION IF EXISTS record_gst_correction_operation();
DROP FUNCTION IF EXISTS refuse_gst_correction_scope_insert();
DROP FUNCTION IF EXISTS refuse_gst_application_edit();
DROP FUNCTION IF EXISTS append_gst_correction_evidence(text, uuid, text, jsonb);
DROP FUNCTION IF EXISTS gst_row_change(text, jsonb, jsonb);
DROP FUNCTION IF EXISTS gst_stable_row(jsonb);
DROP FUNCTION IF EXISTS lock_filed_gst_child();
DROP FUNCTION IF EXISTS lock_gst_parent_row(text, uuid);
DROP FUNCTION IF EXISTS lock_filed_gst_document();
DROP FUNCTION IF EXISTS lock_gst_filing_insert();
DROP FUNCTION IF EXISTS begin_gst_filing(uuid, text, date, date);
DROP FUNCTION IF EXISTS lock_gst_filing_period(uuid, text, date, date);
DROP FUNCTION IF EXISTS lock_gst_scopes(text[]);
DROP FUNCTION IF EXISTS lock_gst_day(uuid, text, date);
DROP FUNCTION IF EXISTS gst_parent_scope(text, uuid);
DROP FUNCTION IF EXISTS gst_scope_key(uuid, text, date);
DROP FUNCTION IF EXISTS require_gst_read_committed();
DROP FUNCTION IF EXISTS gst_identity_allows(uuid, text, date, text, uuid, text);
DROP FUNCTION IF EXISTS gst_correction_allows(uuid, text, date, text, uuid, text);
DROP TABLE IF EXISTS gst_correction_applications;
DROP TABLE IF EXISTS gst_correction_targets;
DROP TABLE IF EXISTS gst_correction_operations;
ALTER TABLE gst_corrections DROP COLUMN IF EXISTS operation;
ALTER TABLE gst_corrections DROP COLUMN IF EXISTS approved_xid;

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
