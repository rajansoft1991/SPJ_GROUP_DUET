-- +goose Up
-- Duet D2.2 (UAT assignment of 26 December 2026): the group's shared reference catalogues that
-- MASTER-03, MASTER-05, MASTER-06 and MASTER-08 still lacked, in one table. Each row belongs to one
-- Group of Companies and is the same record in every company, branch, line of business and
-- financial year. Codes are locked after creation; a used entry is disabled and reactivated, never
-- deleted; an unused entry may be removed to the recycle bin and restored when its code is free.
--
-- Catalogues and their parents (the rules live in backend/internal/masters/refcat.go):
--   geography: country > state (GST state code) > district > sub-district, block, town;
--              block > village or panchayat; district > police station (thana), post office (PIN)
--   reference: payment mode, adjustment reason, bank > bank branch (IFSC)
--   product:   brand
--   tax:       HSN/SAC, TDS section, TCS section
--   people:    department, designation (optionally under one department)
CREATE TABLE reference_entries (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  catalogue   text NOT NULL CHECK (catalogue ~ '^[a-z][a-z_]{1,39}$'),
  parent_id   uuid,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_/.-]{0,29}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120 AND name = btrim(name)),
  -- The name folded for look-alike checks: lower case, letters and digits only.
  name_key    text NOT NULL,
  -- One catalogue-specific value: GST state code, PIN, IFSC, rate. Checked by the catalogue's rule.
  ref         text CHECK (ref IS NULL OR (char_length(ref) BETWEEN 1 AND 40 AND ref = btrim(ref))),
  -- Other names the entry has been known by; kept when the name changes.
  aliases     text[] NOT NULL DEFAULT '{}',
  is_active   boolean NOT NULL DEFAULT true,
  deleted_at  timestamptz,
  deleted_by  uuid REFERENCES users(id),
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (group_id, id),
  -- A parent is always in the same group.
  FOREIGN KEY (group_id, parent_id) REFERENCES reference_entries (group_id, id)
);
-- One live code per catalogue in a group, compared without case: two saves at once cannot both win.
CREATE UNIQUE INDEX reference_entries_code_key ON reference_entries (group_id, catalogue, upper(code)) WHERE deleted_at IS NULL;
-- One live name per parent: two villages of one name can stand in two blocks.
CREATE UNIQUE INDEX reference_entries_name_key ON reference_entries
  (group_id, catalogue, COALESCE(parent_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(name)) WHERE deleted_at IS NULL;
CREATE INDEX reference_entries_parent ON reference_entries (group_id, catalogue, parent_id);
CREATE INDEX reference_entries_name_fold ON reference_entries (group_id, catalogue, name_key);

ALTER TABLE reference_entries ENABLE ROW LEVEL SECURITY;
ALTER TABLE reference_entries FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON reference_entries
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON reference_entries TO erp_app;

CREATE TRIGGER reference_entries_code_locked BEFORE UPDATE OF code ON reference_entries FOR EACH ROW
  WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION um01_refuse_code_change();

-- +goose StatementBegin
CREATE FUNCTION reference_entries_same_catalogue() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  -- The catalogue of a row never changes, so a village can never become a district.
  IF TG_OP = 'UPDATE' AND NEW.catalogue IS DISTINCT FROM OLD.catalogue THEN
    RAISE EXCEPTION 'the catalogue of a reference entry is fixed' USING ERRCODE = 'check_violation', CONSTRAINT = 'catalogue_locked';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER reference_entries_catalogue_locked BEFORE UPDATE OF catalogue ON reference_entries FOR EACH ROW
  EXECUTE FUNCTION reference_entries_same_catalogue();

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, v.code, v.name, v.ord FROM modules m
  CROSS JOIN (VALUES
    ('master.geography', 'Geography: countries to villages, police stations and post offices (group master)', 31),
    ('master.reference', 'Payment modes, adjustment reasons and bank directory (group master)', 32),
    ('master.brand', 'Brands (group master)', 33),
    ('master.tax_reference', 'HSN/SAC, TDS and TCS references (group master)', 34),
    ('master.people', 'Departments and designations (group master)', 35)) AS v(code, name, ord)
 WHERE m.code = 'admin';

-- View covers lookup; Create, Edit (rename, disable, reactivate), Delete (recycle an unused entry
-- and restore it) and Download (export) are separate rights.
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code IN ('master.geography', 'master.reference', 'master.brand', 'master.tax_reference', 'master.people')
   AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'DELETE', 'DOWNLOAD');

-- +goose Down
DELETE FROM resources WHERE code IN ('master.geography', 'master.reference', 'master.brand', 'master.tax_reference', 'master.people');
DROP TABLE reference_entries;
DROP FUNCTION reference_entries_same_catalogue();
