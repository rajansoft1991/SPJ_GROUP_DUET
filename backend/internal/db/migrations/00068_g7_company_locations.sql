-- F47 / G7: each company owns its own location rows (docs/G7_LOCATIONS_DESIGN.md, Option A,
-- approved 2026-12-17). A location used by one company becomes that company's, with the same id.
-- A location shared by several companies is split: each company gets a new row copying today's
-- code, name and address; the old row is kept, marked retired. A location with no branch stays
-- unassigned. Branch ids never change. Ambiguous records stop the migration with nothing kept.
--
-- WA-07: locations gain row-level security for the restricted runtime role erp_app.
-- Reversal (Down) restores the shared model only while no split copy has been edited.

-- +goose Up
ALTER TABLE locations
  ADD COLUMN company_id uuid REFERENCES companies(id),
  ADD COLUMN original_location_id uuid REFERENCES locations(id),
  ADD COLUMN retired_at timestamptz;

CREATE TABLE g7_location_review (
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  location_id uuid,
  kind        text NOT NULL,
  detail      text NOT NULL
);
CREATE TABLE g7_splits (
  new_location_id      uuid PRIMARY KEY,
  original_location_id uuid NOT NULL,
  group_id             uuid NOT NULL,
  company_id           uuid NOT NULL,
  code                 text NOT NULL,
  name                 text NOT NULL,
  address              jsonb NOT NULL
);
CREATE TABLE g7_branch_moves (
  branch_id        uuid PRIMARY KEY,
  group_id         uuid NOT NULL,
  from_location_id uuid NOT NULL,
  to_location_id   uuid NOT NULL
);

-- The split copies keep today's code and name, so the group-wide (code, name) rule must go first.
DROP INDEX IF EXISTS locations_group_id_code_name_key;

-- +goose StatementBegin
DO $$
DECLARE
  blocking text;
  loc RECORD;
  co uuid;
  new_id uuid;
  moved int;
BEGIN
  SELECT string_agg(msg, '; ') INTO blocking FROM (
    SELECT format('deleted location %s still used by a branch', l.id) AS msg
      FROM locations l
     WHERE l.deleted_at IS NOT NULL
       AND EXISTS (SELECT 1 FROM branches b WHERE b.location_id = l.id)
    UNION ALL
    SELECT format('branch %s of %s differs from location %s', b.id, c.short_name, l.id)
      FROM branches b
      JOIN locations l ON l.id = b.location_id
      JOIN companies c ON c.id = b.company_id
     WHERE b.code <> l.code OR b.name <> l.name OR COALESCE(b.address, '{}') <> l.address
    UNION ALL
    SELECT format('branch %s points to a location of another group', b.id)
      FROM branches b
      JOIN companies c ON c.id = b.company_id
      JOIN locations l ON l.id = b.location_id
     WHERE c.group_id <> l.group_id
  ) s;
  IF blocking IS NOT NULL THEN
    RAISE EXCEPTION 'G7 conversion stopped: %', blocking;
  END IF;

  FOR loc IN
    SELECT l.id, l.group_id, l.code, l.name, l.address, l.deleted_at IS NOT NULL AS deleted,
           COALESCE(array_agg(DISTINCT b.company_id ORDER BY b.company_id) FILTER (WHERE b.id IS NOT NULL), '{}') AS companies
      FROM locations l
      LEFT JOIN branches b ON b.location_id = l.id
     GROUP BY l.id
  LOOP
    IF loc.deleted THEN
      CONTINUE;
    END IF;
    IF coalesce(array_length(loc.companies, 1), 0) = 0 THEN
      INSERT INTO g7_location_review (group_id, location_id, kind, detail)
      VALUES (loc.group_id, loc.id, 'unlinked', 'no branch uses this location; it stays unassigned');
    ELSIF array_length(loc.companies, 1) = 1 THEN
      UPDATE locations SET company_id = loc.companies[1] WHERE id = loc.id;
    ELSE
      FOREACH co IN ARRAY loc.companies LOOP
        new_id := gen_random_uuid();
        INSERT INTO locations (id, group_id, code, name, address, company_id, original_location_id)
        VALUES (new_id, loc.group_id, loc.code, loc.name, loc.address, co, loc.id);
        INSERT INTO g7_splits (new_location_id, original_location_id, group_id, company_id, code, name, address)
        VALUES (new_id, loc.id, loc.group_id, co, loc.code, loc.name, loc.address);
        UPDATE branches SET location_id = new_id WHERE location_id = loc.id AND company_id = co;
        GET DIAGNOSTICS moved = ROW_COUNT;
        INSERT INTO g7_branch_moves (branch_id, group_id, from_location_id, to_location_id)
        SELECT b.id, loc.group_id, loc.id, new_id FROM branches b WHERE b.location_id = new_id;
      END LOOP;
      UPDATE locations SET retired_at = now() WHERE id = loc.id;
      INSERT INTO g7_location_review (group_id, location_id, kind, detail)
      VALUES (loc.group_id, loc.id, 'shared_split', 'split into company-owned copies; check each company''s address');
    END IF;
  END LOOP;

  IF EXISTS (
    SELECT 1 FROM branches b
      JOIN locations l ON l.id = b.location_id
     WHERE l.company_id IS DISTINCT FROM b.company_id OR l.retired_at IS NOT NULL
  ) THEN
    RAISE EXCEPTION 'G7 conversion stopped: a branch does not point to an open location of its own company';
  END IF;
END
$$;
-- +goose StatementEnd

CREATE UNIQUE INDEX locations_company_code_key ON locations (company_id, code)
  WHERE company_id IS NOT NULL AND deleted_at IS NULL AND retired_at IS NULL;
CREATE UNIQUE INDEX locations_group_unowned_code_name_key ON locations (group_id, code, name)
  WHERE company_id IS NULL AND retired_at IS NULL AND deleted_at IS NULL;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION locations_branch_owner() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  owner uuid;
  retired timestamptz;
BEGIN
  SELECT company_id, retired_at INTO owner, retired FROM locations WHERE id = NEW.location_id;
  IF retired IS NOT NULL THEN
    RAISE EXCEPTION 'a branch cannot use a retired location'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_branch_owner';
  END IF;
  IF owner IS NOT NULL AND owner IS DISTINCT FROM NEW.company_id THEN
    RAISE EXCEPTION 'a branch can use only a location of its own company'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'locations_branch_owner';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER locations_branch_owner
  BEFORE INSERT OR UPDATE OF location_id, company_id ON branches
  FOR EACH ROW EXECUTE FUNCTION locations_branch_owner();

ALTER TABLE locations ENABLE ROW LEVEL SECURITY;
ALTER TABLE locations FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON locations
  USING (
    (company_id IS NOT NULL AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
    OR (company_id IS NULL AND group_id IN (
          SELECT c.group_id FROM companies c
           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  )
  WITH CHECK (
    (company_id IS NOT NULL AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
    OR (company_id IS NULL AND group_id IN (
          SELECT c.group_id FROM companies c
           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  );

-- +goose Down
DROP TRIGGER IF EXISTS locations_branch_owner ON branches;
DROP FUNCTION IF EXISTS locations_branch_owner();

-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM g7_splits s
      JOIN locations n ON n.id = s.new_location_id
     WHERE n.code IS DISTINCT FROM s.code OR n.name IS DISTINCT FROM s.name OR n.address IS DISTINCT FROM s.address
  ) THEN
    RAISE EXCEPTION 'G7 reversal refused: a company copy was edited after the conversion';
  END IF;
  IF EXISTS (
    SELECT 1 FROM g7_branch_moves m
      JOIN branches b ON b.id = m.branch_id
     WHERE b.location_id IS DISTINCT FROM m.to_location_id
  ) THEN
    RAISE EXCEPTION 'G7 reversal refused: a moved branch no longer points to its company copy';
  END IF;
END
$$;
-- +goose StatementEnd

UPDATE branches b SET location_id = m.from_location_id FROM g7_branch_moves m WHERE b.id = m.branch_id;
DELETE FROM locations WHERE id IN (SELECT new_location_id FROM g7_splits);
UPDATE locations SET company_id = NULL, original_location_id = NULL, retired_at = NULL;

DROP POLICY IF EXISTS company_isolation ON locations;
ALTER TABLE locations NO FORCE ROW LEVEL SECURITY;
ALTER TABLE locations DISABLE ROW LEVEL SECURITY;
DROP INDEX IF EXISTS locations_company_code_key;
DROP INDEX IF EXISTS locations_group_unowned_code_name_key;
CREATE UNIQUE INDEX locations_group_id_code_name_key ON locations (group_id, code, name) WHERE deleted_at IS NULL;
DROP TABLE g7_branch_moves;
DROP TABLE g7_splits;
DROP TABLE g7_location_review;
ALTER TABLE locations DROP COLUMN company_id, DROP COLUMN original_location_id, DROP COLUMN retired_at;
