-- F16 (B03): every company has exactly one valid primary type of business, checked by the
-- database when a transaction commits, not only by the application (docs/ARCHITECTURE.md: "every
-- company has exactly one Primary Business Type"; a company may exist before its branches).
--
-- "Valid" means the type and its sub-category and category are not deleted and the category is in
-- the company's own group. The one_primary_type index (00002) already rules out two primaries; these
-- checks add "at least one, and valid", and that every linked type stays valid. They are deferred to
-- commit, so a change can replace the primary in steps (clear the old flag, set the new one) inside
-- one transaction. A transaction that would leave a company with no primary, a deleted or
-- out-of-group primary, or a linked type whose chain is deleted or in another group fails as a
-- whole with constraint company_primary_business_type; nothing is written and nothing is chosen
-- in the user's place. Closing a company keeps its types; closing or reopening one is checked too.
--
-- Existing rows are not changed or cleaned: the checks run only for companies a transaction
-- touches. Rows that were already inconsistent are listed by the read-only preflight
-- (company_primary_problem for every company; api -org-check) for an administrator to fix.
-- The migration can run again over itself (functions replaced, triggers recreated), like the
-- release's other recent migrations.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION company_primary_problem(company uuid) RETURNS text LANGUAGE sql STABLE AS $$
  SELECT CASE
    WHEN NOT EXISTS (SELECT 1 FROM company_business_types WHERE company_id = co.id AND is_primary) THEN 'no_primary'
    WHEN EXISTS (
      SELECT 1 FROM company_business_types cbt
       WHERE cbt.company_id = co.id AND NOT EXISTS (
         SELECT 1 FROM business_types t
           JOIN business_sub_categories s ON s.id = t.sub_category_id AND s.deleted_at IS NULL
           JOIN business_categories k ON k.id = s.category_id AND k.deleted_at IS NULL
          WHERE t.id = cbt.business_type_id AND t.deleted_at IS NULL AND k.group_id = co.group_id))
    THEN CASE WHEN EXISTS (
      SELECT 1 FROM company_business_types cbt
       WHERE cbt.company_id = co.id AND cbt.is_primary AND NOT EXISTS (
         SELECT 1 FROM business_types t
           JOIN business_sub_categories s ON s.id = t.sub_category_id AND s.deleted_at IS NULL
           JOIN business_categories k ON k.id = s.category_id AND k.deleted_at IS NULL
          WHERE t.id = cbt.business_type_id AND t.deleted_at IS NULL AND k.group_id = co.group_id))
      THEN 'invalid_primary' ELSE 'invalid_link' END
  END
  FROM companies co WHERE co.id = company
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_company_primary() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  c uuid;
  ids uuid[];
  problem text;
BEGIN
  -- Each branch reads only the fields of its own table: PL/pgSQL resolves NEW and OLD fields
  -- when a statement runs, so one expression covering every table would fail.
  IF TG_TABLE_NAME = 'company_business_types' THEN
    IF TG_OP = 'INSERT' THEN ids := ARRAY[NEW.company_id];
    ELSIF TG_OP = 'DELETE' THEN ids := ARRAY[OLD.company_id];
    ELSE ids := ARRAY[NEW.company_id, OLD.company_id];
    END IF;
  ELSIF TG_TABLE_NAME = 'companies' THEN
    ids := ARRAY[NEW.id];
  ELSIF TG_TABLE_NAME = 'business_types' THEN
    ids := ARRAY(SELECT company_id FROM company_business_types WHERE business_type_id = NEW.id);
  ELSIF TG_TABLE_NAME = 'business_sub_categories' THEN
    ids := ARRAY(SELECT cbt.company_id FROM company_business_types cbt
                   JOIN business_types t ON t.id = cbt.business_type_id WHERE t.sub_category_id = NEW.id);
  ELSE
    ids := ARRAY(SELECT cbt.company_id FROM company_business_types cbt
                   JOIN business_types t ON t.id = cbt.business_type_id
                   JOIN business_sub_categories s ON s.id = t.sub_category_id WHERE s.category_id = NEW.id);
  END IF;
  FOR c IN SELECT DISTINCT x FROM unnest(ids) AS x WHERE x IS NOT NULL ORDER BY 1
  LOOP
    -- Lock the company and every linked type's chain so that a concurrent transaction that
    -- deactivates, deletes or moves one of them waits for this one (or this one for it) and
    -- the second check sees the first one's committed rows; without the locks two transactions
    -- could each pass on their own snapshot and leave a deleted primary behind.
    PERFORM 1 FROM companies WHERE id = c FOR SHARE;
    PERFORM 1 FROM company_business_types cbt
      JOIN business_types t ON t.id = cbt.business_type_id
      JOIN business_sub_categories s ON s.id = t.sub_category_id
      JOIN business_categories k ON k.id = s.category_id
     WHERE cbt.company_id = c FOR SHARE OF t, s, k;
    problem := company_primary_problem(c);
    IF problem IS NOT NULL THEN
      RAISE EXCEPTION 'company % has no valid primary type of business (%)', c, problem
        USING ERRCODE = 'check_violation', CONSTRAINT = 'company_primary_business_type', DETAIL = problem, HINT = c::text;
    END IF;
  END LOOP;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

DROP TRIGGER IF EXISTS company_primary_on_types ON company_business_types;
CREATE CONSTRAINT TRIGGER company_primary_on_types
  AFTER INSERT OR UPDATE OR DELETE ON company_business_types
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_company_primary();
DROP TRIGGER IF EXISTS company_primary_on_companies ON companies;
CREATE CONSTRAINT TRIGGER company_primary_on_companies
  AFTER INSERT OR UPDATE OF status, group_id ON companies
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_company_primary();
DROP TRIGGER IF EXISTS company_primary_on_business_types ON business_types;
CREATE CONSTRAINT TRIGGER company_primary_on_business_types
  AFTER UPDATE OF deleted_at, sub_category_id ON business_types
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_company_primary();
DROP TRIGGER IF EXISTS company_primary_on_sub_categories ON business_sub_categories;
CREATE CONSTRAINT TRIGGER company_primary_on_sub_categories
  AFTER UPDATE OF deleted_at, category_id ON business_sub_categories
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_company_primary();
DROP TRIGGER IF EXISTS company_primary_on_categories ON business_categories;
CREATE CONSTRAINT TRIGGER company_primary_on_categories
  AFTER UPDATE OF deleted_at, group_id ON business_categories
  DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_company_primary();

-- +goose Down
DROP TRIGGER IF EXISTS company_primary_on_categories ON business_categories;
DROP TRIGGER IF EXISTS company_primary_on_sub_categories ON business_sub_categories;
DROP TRIGGER IF EXISTS company_primary_on_business_types ON business_types;
DROP TRIGGER IF EXISTS company_primary_on_companies ON companies;
DROP TRIGGER IF EXISTS company_primary_on_types ON company_business_types;
DROP FUNCTION IF EXISTS check_company_primary();
DROP FUNCTION IF EXISTS company_primary_problem(uuid);
