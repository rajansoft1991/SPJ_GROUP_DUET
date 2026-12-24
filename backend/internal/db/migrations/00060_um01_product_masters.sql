-- UM-01: five group-wide product reference masters (docs/UM-01.md, Rajan, 2026-12-23).
--
--   product_groups       Product Group: group-wide product classification (not Group of Companies).
--   product_sub_groups   Product Sub-Group: exactly one parent Product Group of the same owning group.
--   product_categories   Product Category: independent classification. Business Category and the six
--                        organisation levels are not touched.
--   manufacturers        Manufacturer: a directory of manufacturing companies. It never creates an
--                        operating company, customer, supplier or ledger, and no Party is inferred from it.
--   packing_sizes        Packing Size: a named pack of an exact positive quantity of an existing unit of
--                        measure of the same group (50 KGS, 500 MLT). No stock conversion.
--
-- Like units of measure (00039), a definition belongs to one Group of Companies and is shared by all its
-- companies, branches, business types and financial years; nothing is shared between groups. Rows are
-- never deleted: an entry is deactivated, which hides it from new choices only. Codes are locked after
-- creation by this migration's own trigger function, which raises the same code_locked error as 00045
-- without depending on 00045's function (so 00045 can still be stepped down and up on its own). Codes and names are unique in the group after normalisation
-- (codes compared in capitals, names in lower case); a packing size is also unique by pack kind,
-- quantity and unit, so 50 and 50.000 KGS bags are the same pack. Unique indexes make two concurrent
-- creates of the same entry fail cleanly for the second.
--
-- Each master is its own screen (View, Create, Edit), given to no role by default. Changing an entry
-- needs the right granted at the group itself (as for units).

-- +goose Up
CREATE TABLE product_groups (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (group_id, id)
);
CREATE UNIQUE INDEX product_groups_code_key ON product_groups (group_id, upper(code));
CREATE UNIQUE INDEX product_groups_name_key ON product_groups (group_id, lower(name));

CREATE TABLE product_sub_groups (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id         uuid NOT NULL REFERENCES company_groups(id),
  product_group_id uuid NOT NULL,
  code             text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name             text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  is_active        boolean NOT NULL DEFAULT true,
  version          int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by       uuid REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid REFERENCES users(id),
  updated_at       timestamptz,
  -- The parent is in the same owning group: a sub-group can never point into another group.
  FOREIGN KEY (group_id, product_group_id) REFERENCES product_groups (group_id, id)
);
CREATE UNIQUE INDEX product_sub_groups_code_key ON product_sub_groups (group_id, upper(code));
CREATE UNIQUE INDEX product_sub_groups_name_key ON product_sub_groups (product_group_id, lower(name));
CREATE INDEX product_sub_groups_parent ON product_sub_groups (product_group_id);

CREATE TABLE product_categories (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz
);
CREATE UNIQUE INDEX product_categories_code_key ON product_categories (group_id, upper(code));
CREATE UNIQUE INDEX product_categories_name_key ON product_categories (group_id, lower(name));

CREATE TABLE manufacturers (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz
);
CREATE UNIQUE INDEX manufacturers_code_key ON manufacturers (group_id, upper(code));
CREATE UNIQUE INDEX manufacturers_name_key ON manufacturers (group_id, lower(name));

CREATE TABLE packing_sizes (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  pack_kind   text NOT NULL CHECK (char_length(pack_kind) BETWEEN 2 AND 30 AND pack_kind = btrim(pack_kind)),
  quantity    numeric(15,3) NOT NULL CHECK (quantity > 0),
  unit_code   text NOT NULL,
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  -- The unit is one of this group's units of measure (00039); a unit is never deleted.
  FOREIGN KEY (group_id, unit_code) REFERENCES units_of_measure (group_id, code)
);
CREATE UNIQUE INDEX packing_sizes_code_key ON packing_sizes (group_id, upper(code));
CREATE UNIQUE INDEX packing_sizes_name_key ON packing_sizes (group_id, lower(name));
CREATE UNIQUE INDEX packing_sizes_pack_key ON packing_sizes (group_id, lower(pack_kind), quantity, unit_code);

-- +goose StatementBegin
CREATE FUNCTION um01_refuse_code_change() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  RAISE EXCEPTION 'the code of a % row is locked after creation', TG_TABLE_NAME
    USING ERRCODE = 'check_violation', CONSTRAINT = 'code_locked', DETAIL = OLD.code;
END
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['product_groups', 'product_sub_groups', 'product_categories', 'manufacturers', 'packing_sizes'] LOOP
    -- Company transactions (role erp_app) see and write only their own companies' groups, as for units.
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY group_isolation ON %I
      USING (group_id IN (SELECT c.group_id FROM companies c
                           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
      WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                                WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO erp_app', t);
    -- The identity code never changes once added.
    EXECUTE format('CREATE TRIGGER um01_code_locked BEFORE UPDATE OF code ON %I FOR EACH ROW '
                   'WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION um01_refuse_code_change()', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, v.code, v.name, v.ord FROM modules m
  CROSS JOIN (VALUES
    ('master.product_group', 'Product groups (group master)', 21),
    ('master.product_sub_group', 'Product sub-groups (group master)', 22),
    ('master.product_category', 'Product categories (group master)', 23),
    ('master.manufacturer', 'Manufacturers (group master)', 24),
    ('master.packing_size', 'Packing sizes (group master)', 25)) AS v(code, name, ord)
 WHERE m.code = 'admin';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code IN ('master.product_group', 'master.product_sub_group', 'master.product_category',
                  'master.manufacturer', 'master.packing_size')
   AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM resources WHERE code IN ('master.product_group', 'master.product_sub_group', 'master.product_category',
                                     'master.manufacturer', 'master.packing_size');
DROP TABLE packing_sizes;
DROP TABLE manufacturers;
DROP TABLE product_categories;
DROP TABLE product_sub_groups;
DROP TABLE product_groups;
DROP FUNCTION um01_refuse_code_change();
