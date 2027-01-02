-- +goose Up
-- Business modules with their own schema on Common's plug-in registry (Duet, 30 December 2026).
-- Common's 00112 keeps the registry: plugin_installs with kind, version and installed or removed, the
-- company switch and company_enabled_modules. A business module that brings its own migrations
-- (Fuel station, H&T, Warehouse) also needs:
--   * install_requested: Install asks, and the release step applies the module's schema with the
--     owner's rights before it reads installed;
--   * who asked and when, who removed it, and the backup checked before a remove;
--   * plugin_branches: inside a company that has the module on, the branches it is on at;
--   * plugin_backup_checks: each check of a backup file before a remove;
--   * migration_history_archive: migration records an upgrade moved aside, kept with the reason.
-- An earlier Duet demo build made its own plugin_installs (00104, 00105 or 00108). The release step
-- sets that table aside as plugin_installs_duet_legacy before 00112 runs (plugin.AdoptLegacyDemo);
-- this step carries its rows over as business modules, points the branch switches and backup checks
-- at Common's table, and keeps the old table as history. 00112 is not changed.
-- A Duet database that already applied 00113_plugin_registry_business.sql already has this shape.
-- The release step archives that record, and this step then leaves the existing tables as they are.
-- Its tables already there are taken over only from that adopted Duet registry, or when they are
-- already this business shape. Any other copy is drift, and the step stops rather than hide it.
-- +goose StatementBegin
DO $$
DECLARE legacy boolean := false;
BEGIN
  IF to_regclass('plugin_installs_duet_legacy') IS NOT NULL THEN
    legacy := obj_description(to_regclass('plugin_installs_duet_legacy'), 'pg_class') IS DISTINCT FROM 'carried over by 00113'
          AND obj_description(to_regclass('plugin_installs_duet_legacy'), 'pg_class') IS DISTINCT FROM 'carried over by 00116';
  END IF;
  IF NOT legacy AND (to_regclass('plugin_branches') IS NOT NULL OR to_regclass('plugin_backup_checks') IS NOT NULL
                     OR EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plugin_installs' AND column_name = 'requested_by')) THEN
    -- Already the business shape, from this step or from Duet's 00113: leave it.
    IF NOT (to_regclass('plugin_branches') IS NOT NULL AND to_regclass('plugin_backup_checks') IS NOT NULL
            AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plugin_installs' AND column_name = 'requested_by')
            AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plugin_installs' AND column_name = 'kind')) THEN
      RAISE EXCEPTION 'the business-module registry tables already exist, but no earlier Duet demo registry is waiting to be carried over; the schema has drifted'
        USING ERRCODE = 'duplicate_table';
    END IF;
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE plugin_installs DROP CONSTRAINT IF EXISTS plugin_installs_status_check;
ALTER TABLE plugin_installs ADD CONSTRAINT plugin_installs_status_check CHECK (status IN ('install_requested', 'installed', 'removed'));
ALTER TABLE plugin_installs
  ADD COLUMN IF NOT EXISTS requested_by uuid REFERENCES users(id),
  ADD COLUMN IF NOT EXISTS requested_at timestamptz,
  ADD COLUMN IF NOT EXISTS removed_by   uuid REFERENCES users(id),
  ADD COLUMN IF NOT EXISTS backup_ref   text CHECK (backup_ref IS NULL OR char_length(btrim(backup_ref)) BETWEEN 3 AND 200);

CREATE TABLE IF NOT EXISTS migration_history_archive (
  id          bigserial PRIMARY KEY,
  version_id  bigint NOT NULL,
  filename    text,
  sha256      text,
  applied_at  timestamptz,
  archived_at timestamptz NOT NULL DEFAULT now(),
  reason      text NOT NULL
);

-- The earlier Duet registry's rows, as business modules; a code Common seeded as common because the
-- module's row was already in modules takes the business row it really is.
-- +goose StatementBegin
DO $$
BEGIN
  IF to_regclass('plugin_installs_duet_legacy') IS NOT NULL THEN
    INSERT INTO plugin_installs (code, kind, version, status, installed_at, removed_at, requested_by, requested_at, removed_by, backup_ref)
    SELECT l.code, 'business', l.version, l.status, l.installed_at, l.removed_at, l.requested_by, l.requested_at, l.removed_by, l.backup_ref
      FROM plugin_installs_duet_legacy l
    ON CONFLICT (code) DO UPDATE SET kind = 'business', version = EXCLUDED.version, status = EXCLUDED.status,
      installed_at = EXCLUDED.installed_at, removed_at = EXCLUDED.removed_at, requested_by = EXCLUDED.requested_by,
      requested_at = EXCLUDED.requested_at, removed_by = EXCLUDED.removed_by, backup_ref = EXCLUDED.backup_ref;
    REVOKE ALL ON plugin_installs_duet_legacy FROM erp_app;
    COMMENT ON TABLE plugin_installs_duet_legacy IS 'carried over by 00116';
  END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS plugin_backup_checks (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code          text NOT NULL,
  backup_name   text NOT NULL CHECK (char_length(backup_name) BETWEEN 1 AND 200),
  size_bytes    bigint,
  sha256        text,
  file_time     timestamptz,
  result        text NOT NULL CHECK (result IN ('passed', 'failed')),
  reason        text CHECK (reason IS NULL OR char_length(reason) <= 300),
  module_tables int NOT NULL DEFAULT 0,
  checked_by    uuid REFERENCES users(id),
  checked_at    timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT ON plugin_backup_checks TO erp_app;
ALTER TABLE plugin_backup_checks DROP CONSTRAINT IF EXISTS plugin_backup_checks_code_fkey;
ALTER TABLE plugin_backup_checks ADD CONSTRAINT plugin_backup_checks_code_fkey FOREIGN KEY (code) REFERENCES plugin_installs(code);

ALTER TABLE plugin_installs ADD COLUMN IF NOT EXISTS backup_check_id uuid REFERENCES plugin_backup_checks(id);
-- +goose StatementBegin
DO $$
BEGIN
  -- The first Duet demo build (00104) had no backup checks.
  IF EXISTS (SELECT 1 FROM information_schema.columns WHERE table_name = 'plugin_installs_duet_legacy' AND column_name = 'backup_check_id') THEN
    UPDATE plugin_installs p SET backup_check_id = l.backup_check_id
      FROM plugin_installs_duet_legacy l WHERE l.code = p.code AND l.backup_check_id IS NOT NULL;
  END IF;
END $$;
-- +goose StatementEnd

CREATE TABLE IF NOT EXISTS plugin_branches (
  company_id  uuid NOT NULL,
  branch_id   uuid NOT NULL,
  code        text NOT NULL,
  enabled     boolean NOT NULL,
  changed_by  uuid REFERENCES users(id),
  changed_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (branch_id, code),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id) ON DELETE CASCADE
);
ALTER TABLE plugin_branches DROP CONSTRAINT IF EXISTS plugin_branches_code_fkey;
ALTER TABLE plugin_branches ADD CONSTRAINT plugin_branches_code_fkey FOREIGN KEY (code) REFERENCES plugin_installs(code);
ALTER TABLE plugin_branches ENABLE ROW LEVEL SECURITY;
ALTER TABLE plugin_branches FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS company_isolation ON plugin_branches;
CREATE POLICY company_isolation ON plugin_branches
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON plugin_branches TO erp_app;

-- +goose Down
-- Back to Common's 00112 alone: the business-module columns and tables go. The old Duet registry
-- table, when there was one, stays as history (its rows are carried over again by a new Up).
-- Branch switches and backup checks made since are lost: take a backup before a rollback.
DROP TABLE IF EXISTS plugin_branches;
ALTER TABLE plugin_installs DROP COLUMN IF EXISTS backup_check_id;
DROP TABLE IF EXISTS plugin_backup_checks;
ALTER TABLE plugin_installs DROP COLUMN IF EXISTS requested_by, DROP COLUMN IF EXISTS requested_at, DROP COLUMN IF EXISTS removed_by, DROP COLUMN IF EXISTS backup_ref;
DELETE FROM plugin_installs WHERE status = 'install_requested';
ALTER TABLE plugin_installs DROP CONSTRAINT IF EXISTS plugin_installs_status_check;
ALTER TABLE plugin_installs ADD CONSTRAINT plugin_installs_status_check CHECK (status IN ('installed', 'removed'));
-- +goose StatementBegin
DO $$
BEGIN
  IF to_regclass('plugin_installs_duet_legacy') IS NOT NULL THEN
    COMMENT ON TABLE plugin_installs_duet_legacy IS NULL;
  ELSE
    DROP TABLE IF EXISTS migration_history_archive;
  END IF;
END $$;
-- +goose StatementEnd
