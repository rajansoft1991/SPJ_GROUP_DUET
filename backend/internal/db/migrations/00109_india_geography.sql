-- +goose Up
-- GEO-01: shared India geography fields and the bulk import record. The geography masters stay in
-- reference_entries (migration 00098), one record per Group of Companies, the same in every company,
-- branch and financial year. Existing keys, GST state codes, PINs, ids, aliases, parents and the
-- address and voucher snapshots that point at them are not changed.
--
--   state:    state_kind STATE or UNION_TERRITORY; capital and capital_role; an optional
--             additional_capital with its own additional_capital_role
--   district: short_code (JH-PAL, BR-AUR), fixed once saved, and the official lgd_code
--   any geography row: lgd_code where the catalogue has one; source and confidence for entries that
--             came from a mapped source (police stations); link_basis for a parent link made from
--             coordinates (post offices)
--
-- Nothing is seeded. The India package is previewed and applied only by an explicit group action.
ALTER TABLE reference_entries
  ADD COLUMN state_kind text CHECK (state_kind IS NULL OR state_kind IN ('STATE', 'UNION_TERRITORY')),
  ADD COLUMN capital text CHECK (capital IS NULL OR (char_length(capital) BETWEEN 1 AND 120 AND capital = btrim(capital))),
  ADD COLUMN capital_role text CHECK (capital_role IS NULL OR (char_length(capital_role) BETWEEN 1 AND 60 AND capital_role = btrim(capital_role))),
  ADD COLUMN additional_capital text CHECK (additional_capital IS NULL OR (char_length(additional_capital) BETWEEN 1 AND 120 AND additional_capital = btrim(additional_capital))),
  ADD COLUMN additional_capital_role text CHECK (additional_capital_role IS NULL OR (char_length(additional_capital_role) BETWEEN 1 AND 60 AND additional_capital_role = btrim(additional_capital_role))),
  ADD COLUMN short_code text CHECK (short_code IS NULL OR short_code ~ '^[A-Z]{2}-[A-Z0-9]{1,10}$'),
  ADD COLUMN lgd_code text CHECK (lgd_code IS NULL OR lgd_code ~ '^[1-9][0-9]{0,9}$'),
  ADD COLUMN source text CHECK (source IS NULL OR (char_length(source) BETWEEN 1 AND 1000 AND source = btrim(source))),
  ADD COLUMN record_type text CHECK (record_type IS NULL OR record_type IN ('VILLAGE', 'PANCHAYAT')),
  ADD COLUMN confidence text CHECK (confidence IS NULL OR confidence IN ('HIGH', 'MEDIUM', 'LOW')),
  ADD COLUMN link_basis text CHECK (link_basis IS NULL OR link_basis IN ('OFFICIAL', 'COORDINATE')),
  -- State fields belong to states, the short code to districts.
  ADD CONSTRAINT reference_entries_state_fields CHECK (catalogue = 'state' OR
    (state_kind IS NULL AND capital IS NULL AND capital_role IS NULL AND additional_capital IS NULL AND additional_capital_role IS NULL)),
  ADD CONSTRAINT reference_entries_short_code_district CHECK (short_code IS NULL OR catalogue = 'district'),
  ADD CONSTRAINT reference_entries_additional_capital_pair CHECK ((additional_capital IS NULL) = (additional_capital_role IS NULL)),
  ADD CONSTRAINT reference_entries_capital_role_needs_capital CHECK (capital_role IS NULL OR capital IS NOT NULL),
  ADD CONSTRAINT reference_entries_record_type_village CHECK (record_type IS NULL OR catalogue = 'village');

-- One live district short code and one live LGD code per catalogue in a group.
CREATE UNIQUE INDEX reference_entries_short_code_key ON reference_entries (group_id, short_code)
  WHERE short_code IS NOT NULL AND deleted_at IS NULL;
-- Villages and panchayats share the village catalogue and separate LGD namespaces, so the same
-- numeric LGD code may exist once as VILLAGE and once as PANCHAYAT.
CREATE UNIQUE INDEX reference_entries_lgd_key ON reference_entries (group_id, catalogue, COALESCE(record_type, ''), lgd_code)
  WHERE lgd_code IS NOT NULL AND deleted_at IS NULL;

-- A district short code is fixed once saved, like the code.
-- +goose StatementBegin
CREATE FUNCTION geo01_refuse_short_code_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'a district short code is fixed once saved' USING ERRCODE = 'check_violation';
END $$;
-- +goose StatementEnd
CREATE TRIGGER reference_entries_short_code_locked BEFORE UPDATE OF short_code ON reference_entries FOR EACH ROW
  WHEN (OLD.short_code IS NOT NULL AND NEW.short_code IS DISTINCT FROM OLD.short_code) EXECUTE FUNCTION geo01_refuse_short_code_change();

-- One bulk import of the India package. The preview writes only this record and its staged rows;
-- the apply writes the masters in batches and can be resumed after an interruption. The same
-- package applied again changes nothing.
CREATE TABLE geography_imports (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id      uuid NOT NULL REFERENCES company_groups(id),
  package_name  text NOT NULL CHECK (char_length(package_name) BETWEEN 1 AND 200),
  package_sha256 text NOT NULL CHECK (package_sha256 ~ '^[0-9a-f]{64}$'),
  status        text NOT NULL CHECK (status IN ('PREVIEWED', 'APPLYING', 'APPLIED', 'REFUSED')),
  -- Counts per state and catalogue: additions, existing, enrichments, conflicts, review rows.
  summary       jsonb NOT NULL,
  rows_total    int NOT NULL CHECK (rows_total >= 0),
  rows_done     int NOT NULL DEFAULT 0 CHECK (rows_done >= 0),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  applied_by    uuid REFERENCES users(id),
  applied_at    timestamptz,
  updated_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX geography_imports_group ON geography_imports (group_id, created_at DESC);
-- One open apply of a package in a group: a second apply of the same package waits or resumes it.
CREATE UNIQUE INDEX geography_imports_open ON geography_imports (group_id, package_sha256) WHERE status IN ('PREVIEWED', 'APPLYING');

-- Staged rows of one import, in apply order. action is decided by the preview and checked again by
-- the apply: ADD, EXISTING, ENRICH, CONFLICT or REVIEW (review rows are never applied).
CREATE TABLE geography_import_rows (
  import_id   uuid NOT NULL REFERENCES geography_imports(id) ON DELETE CASCADE,
  seq         int NOT NULL,
  catalogue   text NOT NULL,
  state_code  text,
  code        text NOT NULL,
  name        text NOT NULL,
  parent_code text,
  meta        jsonb NOT NULL DEFAULT '{}',
  action      text NOT NULL CHECK (action IN ('ADD', 'EXISTING', 'ENRICH', 'CONFLICT', 'REVIEW')),
  reason      text,
  entry_id    uuid,
  applied     boolean NOT NULL DEFAULT false,
  PRIMARY KEY (import_id, seq)
);
CREATE INDEX geography_import_rows_pending ON geography_import_rows (import_id, seq) WHERE NOT applied;

ALTER TABLE geography_imports ENABLE ROW LEVEL SECURITY;
ALTER TABLE geography_imports FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON geography_imports
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
ALTER TABLE geography_import_rows ENABLE ROW LEVEL SECURITY;
ALTER TABLE geography_import_rows FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON geography_import_rows
  USING (import_id IN (SELECT id FROM geography_imports))
  WITH CHECK (import_id IN (SELECT id FROM geography_imports));
GRANT SELECT, INSERT, UPDATE ON geography_imports, geography_import_rows TO erp_app;

-- +goose Down
REVOKE ALL ON geography_imports, geography_import_rows FROM erp_app;
DROP TABLE geography_import_rows;
DROP TABLE geography_imports;
DROP TRIGGER reference_entries_short_code_locked ON reference_entries;
DROP FUNCTION geo01_refuse_short_code_change();
DROP INDEX reference_entries_lgd_key;
DROP INDEX reference_entries_short_code_key;
ALTER TABLE reference_entries
  DROP CONSTRAINT reference_entries_record_type_village,
  DROP CONSTRAINT reference_entries_capital_role_needs_capital,
  DROP CONSTRAINT reference_entries_additional_capital_pair,
  DROP CONSTRAINT reference_entries_short_code_district,
  DROP CONSTRAINT reference_entries_state_fields,
  DROP COLUMN record_type, DROP COLUMN link_basis, DROP COLUMN confidence, DROP COLUMN source, DROP COLUMN lgd_code, DROP COLUMN short_code,
  DROP COLUMN additional_capital_role, DROP COLUMN additional_capital, DROP COLUMN capital_role, DROP COLUMN capital, DROP COLUMN state_kind;
