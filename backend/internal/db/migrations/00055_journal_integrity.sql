-- Group 02. Posted and cancelled journals must balance at commit, and a new posting
-- cannot enter a closed financial year. Drafts may stay incomplete. A closed year also
-- keeps posted amounts, lines, dates, companies and removals. A finance.closing journal
-- must match its company, closing record and that closing's end date. A new closing
-- posting must name the current active closing. Posted financial edits and a year close
-- take the same company lock, in company-id order, and recheck after waiting. Existing rows
-- are not rewritten: the migration stops if any posted or cancelled entry already breaks the
-- balance rule.
--
-- PR #48 holds migration 00054. This branch starts at 00055 so the numbers do not collide.
-- Merge PR #48 first, then bring this branch up to date before it merges.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_balance_problem(entry uuid) RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  st text;
  gone timestamptz;
  header numeric(18,2);
  debit_sum numeric(18,2);
  credit_sum numeric(18,2);
  n int;
BEGIN
  SELECT status, deleted_at, total INTO st, gone, header FROM journal_entries WHERE id = entry;
  IF NOT FOUND OR st = 'draft' THEN
    RETURN NULL;
  END IF;
  SELECT count(*), coalesce(sum(debit), 0), coalesce(sum(credit), 0)
    INTO n, debit_sum, credit_sum
    FROM journal_lines WHERE entry_id = entry;
  IF n = 0 OR debit_sum = 0 THEN
    RETURN 'empty';
  END IF;
  IF debit_sum <> credit_sum OR header <> debit_sum OR header <> credit_sum THEN
    RETURN 'unbalanced';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_closed_problem(company uuid, on_date date, source text) RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  locked date;
BEGIN
  IF source = 'finance.closing' THEN
    RETURN NULL;
  END IF;
  SELECT max(end_date) INTO locked FROM fiscal_closings WHERE company_id = company AND reopened_at IS NULL;
  IF locked IS NOT NULL AND on_date <= locked THEN
    RETURN 'closed';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_books_locked(company uuid, on_date date) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT EXISTS (
    SELECT 1 FROM fiscal_closings
     WHERE company_id = company AND reopened_at IS NULL AND on_date <= end_date
  )
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION journal_closing_problem(company uuid, source text, source_id uuid, on_date date) RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  closing_company uuid;
  closing_end date;
BEGIN
  IF source IS DISTINCT FROM 'finance.closing' THEN
    RETURN NULL;
  END IF;
  IF source_id IS NULL THEN
    RETURN 'closing record';
  END IF;
  SELECT company_id, end_date INTO closing_company, closing_end FROM fiscal_closings WHERE id = source_id;
  IF NOT FOUND THEN
    RETURN 'closing record';
  END IF;
  IF closing_company IS DISTINCT FROM company THEN
    RETURN 'closing company';
  END IF;
  IF on_date IS DISTINCT FROM closing_end THEN
    RETURN 'closing date';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_companies_in_order(a uuid, b uuid) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
  first uuid;
  second uuid;
BEGIN
  IF a IS NULL AND b IS NULL THEN
    RETURN;
  END IF;
  IF a IS NULL OR b IS NULL OR a = b THEN
    first := COALESCE(a, b);
    second := NULL;
  ELSIF a < b THEN
    first := a;
    second := b;
  ELSE
    first := b;
    second := a;
  END IF;
  -- FOR NO KEY UPDATE serializes close and financial edits, and does not block the
  -- FOR KEY SHARE that a foreign key takes on the company row.
  PERFORM 1 FROM companies WHERE id = first FOR NO KEY UPDATE;
  IF second IS NOT NULL THEN
    PERFORM 1 FROM companies WHERE id = second FOR NO KEY UPDATE;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  bad text;
BEGIN
  SELECT string_agg(id::text || ':' || journal_balance_problem(id), ', ')
    INTO bad
    FROM journal_entries
   WHERE status IN ('posted', 'cancelled') AND journal_balance_problem(id) IS NOT NULL;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'journal integrity preflight failed: %', bad;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_journal_balance() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  ids uuid[];
  entry uuid;
  problem text;
BEGIN
  IF TG_TABLE_NAME = 'journal_lines' THEN
    IF TG_OP = 'DELETE' THEN
      ids := ARRAY[OLD.entry_id];
    ELSIF TG_OP = 'UPDATE' THEN
      ids := ARRAY[NEW.entry_id, OLD.entry_id];
    ELSE
      ids := ARRAY[NEW.entry_id];
    END IF;
  ELSIF TG_OP = 'DELETE' THEN
    RETURN NULL;
  ELSE
    ids := ARRAY[NEW.id];
  END IF;

  FOREACH entry IN ARRAY ids LOOP
    IF entry IS NULL THEN
      CONTINUE;
    END IF;
    problem := journal_balance_problem(entry);
    IF problem IS NOT NULL THEN
      RAISE EXCEPTION 'journal % is not balanced (%)', entry, problem
        USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_balanced';
    END IF;
  END LOOP;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_journal_closed_year() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  problem text;
  new_posting boolean := false;
BEGIN
  IF NEW.status NOT IN ('posted', 'cancelled') THEN
    RETURN NULL;
  END IF;
  IF TG_OP = 'INSERT' THEN
    new_posting := true;
  ELSIF OLD.status = 'draft' OR OLD.entry_date IS DISTINCT FROM NEW.entry_date OR OLD.company_id IS DISTINCT FROM NEW.company_id THEN
    new_posting := true;
  END IF;
  IF new_posting OR NEW.source = 'finance.closing' THEN
    PERFORM lock_companies_in_order(NEW.company_id, NULL);
  END IF;
  problem := journal_closing_problem(NEW.company_id, NEW.source, NEW.source_id, NEW.entry_date);
  IF problem IS NOT NULL THEN
    RAISE EXCEPTION 'journal % closing %', NEW.id, problem
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closing_bind';
  END IF;
  IF new_posting AND NEW.source = 'finance.closing' AND NOT EXISTS (
       SELECT 1 FROM fiscal_closings
        WHERE id = NEW.source_id AND company_id = NEW.company_id
          AND end_date = NEW.entry_date AND reopened_at IS NULL) THEN
    RAISE EXCEPTION 'journal % closing active', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closing_active';
  END IF;
  IF NOT new_posting THEN
    RETURN NULL;
  END IF;
  problem := journal_closed_problem(NEW.company_id, NEW.entry_date, NEW.source);
  IF problem IS NOT NULL THEN
    RAISE EXCEPTION 'journal % is dated in a closed financial year', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closed_year';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_journal_closed_books() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  on_date date;
  st text;
  financial boolean := false;
BEGIN
  IF TG_TABLE_NAME = 'journal_lines' THEN
    IF TG_OP = 'UPDATE'
       AND NEW.entry_id IS NOT DISTINCT FROM OLD.entry_id
       AND NEW.line_no IS NOT DISTINCT FROM OLD.line_no
       AND NEW.company_id IS NOT DISTINCT FROM OLD.company_id
       AND NEW.branch_id IS NOT DISTINCT FROM OLD.branch_id
       AND NEW.account_id IS NOT DISTINCT FROM OLD.account_id
       AND NEW.party_type IS NOT DISTINCT FROM OLD.party_type
       AND NEW.party_id IS NOT DISTINCT FROM OLD.party_id
       AND NEW.debit IS NOT DISTINCT FROM OLD.debit
       AND NEW.credit IS NOT DISTINCT FROM OLD.credit THEN
      RETURN NULL;
    END IF;
    SELECT e.company_id, e.entry_date, e.status INTO company, on_date, st
      FROM journal_entries e WHERE e.id = COALESCE(NEW.entry_id, OLD.entry_id);
    IF TG_OP = 'INSERT' AND EXISTS (
         SELECT 1 FROM journal_entries e
          WHERE e.id = NEW.entry_id AND e.xmin::text = txid_current()::text) THEN
      RETURN NULL;
    END IF;
    IF st IN ('posted', 'cancelled') THEN
      PERFORM lock_companies_in_order(company, NULL);
      IF journal_books_locked(company, on_date) THEN
        RAISE EXCEPTION 'journal % closed books refuse a line change', COALESCE(NEW.entry_id, OLD.entry_id)
          USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closed_books';
      END IF;
    END IF;
    IF TG_OP = 'UPDATE' AND OLD.entry_id IS DISTINCT FROM NEW.entry_id THEN
      SELECT e.company_id, e.entry_date, e.status INTO company, on_date, st
        FROM journal_entries e WHERE e.id = OLD.entry_id;
      IF st IN ('posted', 'cancelled') THEN
        PERFORM lock_companies_in_order(company, NULL);
        IF journal_books_locked(company, on_date) THEN
          RAISE EXCEPTION 'journal % closed books refuse a line change', OLD.entry_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closed_books';
        END IF;
      END IF;
    END IF;
    RETURN NULL;
  END IF;

  IF TG_OP = 'DELETE' THEN
    IF OLD.status IN ('posted', 'cancelled') THEN
      PERFORM lock_companies_in_order(OLD.company_id, NULL);
      IF journal_books_locked(OLD.company_id, OLD.entry_date) THEN
        RAISE EXCEPTION 'journal % closed books refuse removal', OLD.id
          USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closed_books';
      END IF;
    END IF;
    RETURN NULL;
  END IF;

  IF OLD.status NOT IN ('posted', 'cancelled') THEN
    RETURN NULL;
  END IF;
  financial := NEW.company_id IS DISTINCT FROM OLD.company_id
    OR NEW.branch_id IS DISTINCT FROM OLD.branch_id
    OR NEW.to_branch_id IS DISTINCT FROM OLD.to_branch_id
    OR NEW.source IS DISTINCT FROM OLD.source
    OR NEW.source_id IS DISTINCT FROM OLD.source_id
    OR NEW.entry_no IS DISTINCT FROM OLD.entry_no
    OR NEW.entry_date IS DISTINCT FROM OLD.entry_date
    OR NEW.total IS DISTINCT FROM OLD.total
    OR NEW.status IS DISTINCT FROM OLD.status
    OR NEW.reversal_of IS DISTINCT FROM OLD.reversal_of
    OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at
    OR NEW.deleted_by IS DISTINCT FROM OLD.deleted_by
    OR NEW.posted_by IS DISTINCT FROM OLD.posted_by
    OR NEW.posted_at IS DISTINCT FROM OLD.posted_at
    OR NEW.cancelled_by IS DISTINCT FROM OLD.cancelled_by
    OR NEW.cancelled_at IS DISTINCT FROM OLD.cancelled_at
    OR NEW.cancel_reason IS DISTINCT FROM OLD.cancel_reason
    OR NEW.idempotency_key IS DISTINCT FROM OLD.idempotency_key;
  IF NOT financial THEN
    RETURN NULL;
  END IF;
  PERFORM lock_companies_in_order(OLD.company_id, NEW.company_id);
  IF journal_books_locked(OLD.company_id, OLD.entry_date) OR journal_books_locked(NEW.company_id, NEW.entry_date) THEN
    RAISE EXCEPTION 'journal % closed books refuse a financial change', NEW.id
      USING ERRCODE = 'check_violation', CONSTRAINT = 'journal_closed_books';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_journal_financial_change() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  company uuid;
  other uuid;
  st text;
  financial boolean := false;
BEGIN
  IF TG_TABLE_NAME = 'journal_lines' THEN
    IF TG_OP = 'UPDATE'
       AND NEW.entry_id IS NOT DISTINCT FROM OLD.entry_id
       AND NEW.line_no IS NOT DISTINCT FROM OLD.line_no
       AND NEW.company_id IS NOT DISTINCT FROM OLD.company_id
       AND NEW.branch_id IS NOT DISTINCT FROM OLD.branch_id
       AND NEW.account_id IS NOT DISTINCT FROM OLD.account_id
       AND NEW.party_type IS NOT DISTINCT FROM OLD.party_type
       AND NEW.party_id IS NOT DISTINCT FROM OLD.party_id
       AND NEW.debit IS NOT DISTINCT FROM OLD.debit
       AND NEW.credit IS NOT DISTINCT FROM OLD.credit THEN
      RETURN NEW;
    END IF;
    SELECT e.company_id, e.status INTO company, st
      FROM journal_entries e WHERE e.id = COALESCE(NEW.entry_id, OLD.entry_id);
    IF st IN ('posted', 'cancelled') THEN
      other := NULL;
      IF TG_OP = 'UPDATE' AND OLD.entry_id IS DISTINCT FROM NEW.entry_id THEN
        SELECT e.company_id INTO other FROM journal_entries e WHERE e.id = OLD.entry_id;
      END IF;
      PERFORM lock_companies_in_order(company, other);
    END IF;
    IF TG_OP = 'DELETE' THEN
      RETURN OLD;
    END IF;
    RETURN NEW;
  END IF;

  IF TG_OP = 'DELETE' THEN
    IF OLD.status IN ('posted', 'cancelled') THEN
      PERFORM lock_companies_in_order(OLD.company_id, NULL);
    END IF;
    RETURN OLD;
  END IF;

  IF TG_OP = 'INSERT' THEN
    IF NEW.status IN ('posted', 'cancelled') THEN
      PERFORM lock_companies_in_order(NEW.company_id, NULL);
    END IF;
    RETURN NEW;
  END IF;

  IF OLD.status NOT IN ('posted', 'cancelled') AND NEW.status NOT IN ('posted', 'cancelled') THEN
    RETURN NEW;
  END IF;
  financial := OLD.status IS DISTINCT FROM NEW.status
    OR NEW.company_id IS DISTINCT FROM OLD.company_id
    OR NEW.branch_id IS DISTINCT FROM OLD.branch_id
    OR NEW.to_branch_id IS DISTINCT FROM OLD.to_branch_id
    OR NEW.source IS DISTINCT FROM OLD.source
    OR NEW.source_id IS DISTINCT FROM OLD.source_id
    OR NEW.entry_no IS DISTINCT FROM OLD.entry_no
    OR NEW.entry_date IS DISTINCT FROM OLD.entry_date
    OR NEW.total IS DISTINCT FROM OLD.total
    OR NEW.reversal_of IS DISTINCT FROM OLD.reversal_of
    OR NEW.deleted_at IS DISTINCT FROM OLD.deleted_at
    OR NEW.deleted_by IS DISTINCT FROM OLD.deleted_by
    OR NEW.posted_by IS DISTINCT FROM OLD.posted_by
    OR NEW.posted_at IS DISTINCT FROM OLD.posted_at
    OR NEW.cancelled_by IS DISTINCT FROM OLD.cancelled_by
    OR NEW.cancelled_at IS DISTINCT FROM OLD.cancelled_at
    OR NEW.cancel_reason IS DISTINCT FROM OLD.cancel_reason
    OR NEW.idempotency_key IS DISTINCT FROM OLD.idempotency_key;
  IF financial OR NEW.status IN ('posted', 'cancelled') AND OLD.status = 'draft' THEN
    PERFORM lock_companies_in_order(OLD.company_id, NEW.company_id);
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_company_for_closing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM companies WHERE id = NEW.company_id FOR NO KEY UPDATE;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS journal_balance_on_entries ON journal_entries;
CREATE CONSTRAINT TRIGGER journal_balance_on_entries
  AFTER INSERT OR UPDATE OR DELETE ON journal_entries
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_balance();

DROP TRIGGER IF EXISTS journal_balance_on_lines ON journal_lines;
CREATE CONSTRAINT TRIGGER journal_balance_on_lines
  AFTER INSERT OR UPDATE OR DELETE ON journal_lines
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_balance();

DROP TRIGGER IF EXISTS journal_closed_year_on_entries ON journal_entries;
CREATE CONSTRAINT TRIGGER journal_closed_year_on_entries
  AFTER INSERT OR UPDATE OF status, entry_date, company_id, source, source_id ON journal_entries
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_closed_year();

DROP TRIGGER IF EXISTS journal_closed_books_on_entries ON journal_entries;
CREATE CONSTRAINT TRIGGER journal_closed_books_on_entries
  AFTER UPDATE OR DELETE ON journal_entries
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_closed_books();

DROP TRIGGER IF EXISTS journal_closed_books_on_lines ON journal_lines;
CREATE CONSTRAINT TRIGGER journal_closed_books_on_lines
  AFTER INSERT OR UPDATE OR DELETE ON journal_lines
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_closed_books();

DROP TRIGGER IF EXISTS fiscal_closings_lock_company ON fiscal_closings;
CREATE TRIGGER fiscal_closings_lock_company
  BEFORE INSERT OR UPDATE ON fiscal_closings
  FOR EACH ROW EXECUTE FUNCTION lock_company_for_closing();

DROP TRIGGER IF EXISTS journal_books_lock_on_entries ON journal_entries;
CREATE TRIGGER journal_books_lock_on_entries
  BEFORE INSERT OR UPDATE OR DELETE ON journal_entries
  FOR EACH ROW EXECUTE FUNCTION lock_journal_financial_change();

DROP TRIGGER IF EXISTS journal_books_lock_on_lines ON journal_lines;
CREATE TRIGGER journal_books_lock_on_lines
  BEFORE INSERT OR UPDATE OR DELETE ON journal_lines
  FOR EACH ROW EXECUTE FUNCTION lock_journal_financial_change();

-- +goose Down
DROP TRIGGER IF EXISTS journal_books_lock_on_lines ON journal_lines;
DROP TRIGGER IF EXISTS journal_books_lock_on_entries ON journal_entries;
DROP TRIGGER IF EXISTS fiscal_closings_lock_company ON fiscal_closings;
DROP TRIGGER IF EXISTS journal_closed_books_on_lines ON journal_lines;
DROP TRIGGER IF EXISTS journal_closed_books_on_entries ON journal_entries;
DROP TRIGGER IF EXISTS journal_closed_year_on_entries ON journal_entries;
DROP TRIGGER IF EXISTS journal_balance_on_lines ON journal_lines;
DROP TRIGGER IF EXISTS journal_balance_on_entries ON journal_entries;
DROP FUNCTION IF EXISTS lock_company_for_closing();
DROP FUNCTION IF EXISTS lock_journal_financial_change();
DROP FUNCTION IF EXISTS lock_companies_in_order(uuid, uuid);
DROP FUNCTION IF EXISTS check_journal_closed_books();
DROP FUNCTION IF EXISTS check_journal_closed_year();
DROP FUNCTION IF EXISTS check_journal_balance();
DROP FUNCTION IF EXISTS journal_closing_problem(uuid, text, uuid, date);
DROP FUNCTION IF EXISTS journal_books_locked(uuid, date);
DROP FUNCTION IF EXISTS journal_closed_problem(uuid, date, text);
DROP FUNCTION IF EXISTS journal_balance_problem(uuid);
