-- CODE-LOCK-01 (B04): identity codes are add-only, and a new code at each of the six levels (and a
-- location, which shares the branch code) meets the rule Rajan set on 2026-12-17:
--   Group                                exactly 4, first a letter, then A-Z, 0-9 or _
--   Business Category, Sub-Category, Type 5 to 30, first a letter, then A-Z, 0-9 or _
--   Company, Branch, Head Office, Location exactly 4, A-Z and 0-9
--
-- Two triggers per table:
--   * check_new_code (BEFORE INSERT): the stored form must match the level's pattern (the
--     application trims and uppercases first and never pads, cuts or replaces a value), and no
--     other row in the same scope, closed or deleted rows included, may hold the same code compared
--     trimmed and case-insensitively. The scoped check takes a transaction advisory lock on the
--     scope and code, so two transactions adding the same code wait for each other and the second
--     sees the first; the existing unique indexes stay as they are.
--   * code_locked (BEFORE UPDATE OF code): a different code is refused for every row, old or new.
--     An update that leaves the code as it is, or does not touch it, is not checked, so rows made
--     under older rules (any length) keep working and keep their codes.
-- One exception keeps identity, not a new code: a location row copied from an existing location
-- of the same group with the same code and pointing to it in original_location_id (the G7 split).
-- The masters (items, customers, suppliers, units, accounts, employees, leave types, BOMs, roles)
-- get only code_locked: their own length rules stay as they are.
--
-- Nothing existing is changed or checked by this migration; the read-only preflight
-- (`api -code-check`) lists existing codes that do not meet the new-code rule, for review.
-- The migration can run again over itself, and Down removes exactly what Up adds.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_new_code() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  pat text;
  scope uuid;
  taken boolean;
  original text;
BEGIN
  -- A location row that copies an existing location of the same group under the same code, and
  -- says so in original_location_id, keeps that location's identity: it is the per-company copy
  -- that Rajan's approved G7 design makes when a shared location is split, with today's code kept
  -- (docs/G7_LOCATIONS_DESIGN.md). It is not a new code, so the new-code rule does not apply. The
  -- column exists only where that conversion has added it, so it is read through to_jsonb.
  IF TG_TABLE_NAME = 'locations' THEN
    original := to_jsonb(NEW) ->> 'original_location_id';
    IF original IS NOT NULL AND EXISTS (SELECT 1 FROM locations o WHERE o.id = original::uuid
         AND o.group_id = NEW.group_id AND o.code = NEW.code) THEN
      RETURN NEW;
    END IF;
  END IF;
  IF TG_TABLE_NAME = 'company_groups' THEN
    pat := '^[A-Z][A-Z0-9_]{3}$';
  ELSIF TG_TABLE_NAME IN ('business_categories', 'business_sub_categories', 'business_types') THEN
    pat := '^[A-Z][A-Z0-9_]{4,29}$';
  ELSE
    pat := '^[A-Z0-9]{4}$';
  END IF;
  IF NEW.code IS NULL OR NEW.code !~ pat THEN
    RAISE EXCEPTION 'a new % code must match %', TG_TABLE_NAME, pat
      USING ERRCODE = 'check_violation', CONSTRAINT = 'code_format', DETAIL = coalesce(NEW.code, '');
  END IF;
  -- Each branch reads only the fields of its own table (PL/pgSQL resolves NEW fields per statement).
  IF TG_TABLE_NAME = 'company_groups' THEN
    scope := '00000000-0000-0000-0000-000000000000';
  ELSIF TG_TABLE_NAME = 'locations' AND to_jsonb(NEW) ->> 'company_id' IS NOT NULL THEN
    -- After the G7 conversion a location belongs to one company and its code is unique per
    -- company (Rajan's approved G7 choice); before it, locations are shared in the group.
    scope := (to_jsonb(NEW) ->> 'company_id')::uuid;
  ELSIF TG_TABLE_NAME IN ('business_categories', 'companies', 'locations') THEN
    scope := NEW.group_id;
  ELSIF TG_TABLE_NAME = 'business_sub_categories' THEN
    scope := NEW.category_id;
  ELSIF TG_TABLE_NAME = 'business_types' THEN
    scope := NEW.sub_category_id;
  ELSE
    scope := NEW.company_id;
  END IF;
  PERFORM pg_advisory_xact_lock(hashtextextended(TG_TABLE_NAME || ':' || scope::text || ':' || NEW.code, 45));
  EXECUTE format('SELECT EXISTS (SELECT 1 FROM %I WHERE upper(btrim(code)) = $1 AND %s)', TG_TABLE_NAME,
    CASE TG_TABLE_NAME
      WHEN 'company_groups' THEN 'true'
      WHEN 'business_categories' THEN 'group_id = $2'
      WHEN 'companies' THEN 'group_id = $2'
      WHEN 'locations' THEN CASE WHEN to_jsonb(NEW) ->> 'company_id' IS NOT NULL
                                 THEN 'to_jsonb(locations) ->> ''company_id'' = $2::text' ELSE 'group_id = $2' END
      WHEN 'business_sub_categories' THEN 'category_id = $2'
      WHEN 'business_types' THEN 'sub_category_id = $2'
      ELSE 'company_id = $2'
    END) INTO taken USING NEW.code, scope;
  IF taken THEN
    RAISE EXCEPTION 'this % code is already in use in its scope', TG_TABLE_NAME
      USING ERRCODE = 'unique_violation', CONSTRAINT = TG_TABLE_NAME || '_code_in_scope', DETAIL = NEW.code;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION refuse_code_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'the code of a % row is locked after creation', TG_TABLE_NAME
    USING ERRCODE = 'check_violation', CONSTRAINT = 'code_locked', DETAIL = OLD.code;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['company_groups', 'business_categories', 'business_sub_categories', 'business_types',
                           'companies', 'branches', 'locations'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS check_new_code ON %I', t);
    EXECUTE format('CREATE TRIGGER check_new_code BEFORE INSERT ON %I FOR EACH ROW EXECUTE FUNCTION check_new_code()', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['company_groups', 'business_categories', 'business_sub_categories', 'business_types',
                           'companies', 'branches', 'locations', 'items', 'customers', 'suppliers', 'units_of_measure',
                           'accounts', 'employees', 'leave_types', 'boms', 'roles'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS code_locked ON %I', t);
    EXECUTE format('CREATE TRIGGER code_locked BEFORE UPDATE OF code ON %I FOR EACH ROW '
                   'WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION refuse_code_change()', t);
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
  FOREACH t IN ARRAY ARRAY['company_groups', 'business_categories', 'business_sub_categories', 'business_types',
                           'companies', 'branches', 'locations', 'items', 'customers', 'suppliers', 'units_of_measure',
                           'accounts', 'employees', 'leave_types', 'boms', 'roles'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS check_new_code ON %I', t);
    EXECUTE format('DROP TRIGGER IF EXISTS code_locked ON %I', t);
  END LOOP;
END
$$;
-- +goose StatementEnd
DROP FUNCTION IF EXISTS check_new_code();
DROP FUNCTION IF EXISTS refuse_code_change();
