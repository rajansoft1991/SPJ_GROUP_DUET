-- MASTER-02: the first group master, Unit of Measure (MR-PRD-02).
--
-- A unit belongs to a group and is shared by every company of that group; nothing is shared
-- between groups. Each group is seeded with the fixed list the item form offered until now
-- (same codes, same names, same order), plus every other unit code that items of the group's
-- companies already use, so no saved item or document changes. Units are never deleted: a unit
-- is deactivated, which hides it from new choices only.
--
-- The right to work on units is a new screen, master.uom (View, Create, Edit). It is given to no
-- role by default; a super admin gives it first, after which anyone who holds it can pass it on
-- as with every other right. Changing a unit needs the right at the group itself.

-- +goose Up
CREATE TABLE units_of_measure (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z]{2,8}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 60),
  sort_order  int  NOT NULL DEFAULT 0,
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (group_id, code)
);

-- Company transactions (role erp_app) see and write only the units of their own companies'
-- groups. Not forced, so setting up a new group (which seeds its units) works as before.
ALTER TABLE units_of_measure ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON units_of_measure
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON units_of_measure TO erp_app;

-- +goose StatementBegin
-- The starting list of a group: the units the item form offered before MASTER-02.
CREATE FUNCTION seed_units_of_measure(g uuid) RETURNS void LANGUAGE sql AS $f$
  INSERT INTO units_of_measure (group_id, code, name, sort_order)
  SELECT g, v.code, v.name, v.ord
    FROM (VALUES
      ('NOS', 'Numbers', 1), ('PCS', 'Pieces', 2), ('SET', 'Sets', 3), ('PRS', 'Pairs', 4), ('DOZ', 'Dozens', 5),
      ('KGS', 'Kilograms', 6), ('GMS', 'Grams', 7), ('TON', 'Tonnes', 8), ('QTL', 'Quintals', 9),
      ('LTR', 'Litres', 10), ('MLT', 'Millilitres', 11), ('MTR', 'Metres', 12), ('CMS', 'Centimetres', 13),
      ('SQM', 'Square metres', 14), ('SQF', 'Square feet', 15), ('BOX', 'Boxes', 16), ('CTN', 'Cartons', 17),
      ('BAG', 'Bags', 18), ('PAC', 'Packs', 19), ('ROL', 'Rolls', 20), ('BTL', 'Bottles', 21), ('UNT', 'Units', 22),
      ('JOB', 'Jobs (services)', 23), ('OTH', 'Others', 24)) AS v(code, name, ord)
  ON CONFLICT (group_id, code) DO NOTHING;
$f$;

CREATE FUNCTION seed_units_of_new_group() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  PERFORM seed_units_of_measure(NEW.id);
  RETURN NEW;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER company_groups_seed_units AFTER INSERT ON company_groups
  FOR EACH ROW EXECUTE FUNCTION seed_units_of_new_group();

-- +goose StatementBegin
DO $$
DECLARE g uuid;
BEGIN
  FOR g IN SELECT id FROM company_groups LOOP
    PERFORM seed_units_of_measure(g);
  END LOOP;
  -- Units that items already use but the fixed list did not have stay valid: they are added
  -- with their code as their name, after the starting list. Items are read for every company.
  PERFORM set_config('app.company_ids', COALESCE((SELECT '{' || string_agg(id::text, ',') || '}' FROM companies), ''), true);
  INSERT INTO units_of_measure (group_id, code, name, sort_order)
  SELECT c.group_id, i.unit, i.unit, 100
    FROM items i JOIN companies c ON c.id = i.company_id
   WHERE i.unit ~ '^[A-Z]{2,8}$'
   GROUP BY c.group_id, i.unit
  ON CONFLICT (group_id, code) DO NOTHING;
  PERFORM set_config('app.company_ids', '', true);
END
$$;
-- +goose StatementEnd

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'master.uom', 'Units of measure (group master)', 20 FROM modules m WHERE m.code = 'admin';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code = 'master.uom' AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM resources WHERE code = 'master.uom';
DROP TRIGGER company_groups_seed_units ON company_groups;
DROP FUNCTION seed_units_of_new_group();
DROP FUNCTION seed_units_of_measure(uuid);
DROP TABLE units_of_measure;
