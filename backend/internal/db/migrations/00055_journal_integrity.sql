-- Group 02. Posted and cancelled journals must balance at commit, and a new posting
-- cannot enter a closed financial year. Drafts may stay incomplete. Year-end closing
-- entries use source finance.closing and are the lock itself. Existing rows are not
-- rewritten: the migration stops if any posted or cancelled entry already breaks the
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
  IF NOT new_posting THEN
    RETURN NULL;
  END IF;
  PERFORM 1 FROM companies WHERE id = NEW.company_id FOR UPDATE;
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
CREATE OR REPLACE FUNCTION lock_company_for_closing() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM companies WHERE id = NEW.company_id FOR UPDATE;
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
  AFTER INSERT OR UPDATE OF status, entry_date, company_id, source ON journal_entries
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_journal_closed_year();

DROP TRIGGER IF EXISTS fiscal_closings_lock_company ON fiscal_closings;
CREATE TRIGGER fiscal_closings_lock_company
  BEFORE INSERT OR UPDATE ON fiscal_closings
  FOR EACH ROW EXECUTE FUNCTION lock_company_for_closing();

-- +goose Down
DROP TRIGGER IF EXISTS fiscal_closings_lock_company ON fiscal_closings;
DROP TRIGGER IF EXISTS journal_closed_year_on_entries ON journal_entries;
DROP TRIGGER IF EXISTS journal_balance_on_lines ON journal_lines;
DROP TRIGGER IF EXISTS journal_balance_on_entries ON journal_entries;
DROP FUNCTION IF EXISTS lock_company_for_closing();
DROP FUNCTION IF EXISTS check_journal_closed_year();
DROP FUNCTION IF EXISTS check_journal_balance();
DROP FUNCTION IF EXISTS journal_closed_problem(uuid, date, text);
DROP FUNCTION IF EXISTS journal_balance_problem(uuid);
