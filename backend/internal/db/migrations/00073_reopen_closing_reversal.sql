-- Reopening a year marks the closing reopened, then reverses its closing journals.
-- A new closing posting must still name the active closing. A reversal of that
-- closing is allowed after the closing has been marked reopened.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION journal_closing_needs_active(source text, reversal uuid) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT source = 'finance.closing' AND reversal IS NULL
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
  IF new_posting AND journal_closing_needs_active(NEW.source, NEW.reversal_of) AND NOT EXISTS (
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

-- +goose Down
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

DROP FUNCTION IF EXISTS journal_closing_needs_active(text, uuid);
