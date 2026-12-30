-- Duet D3 (demo branch): the registry of plug-in business modules. It takes the next free number
-- after Common's last migration (00108, after Common #124's 00105 to 00107) and moves up again if
-- Common adds more. A demo database made by an earlier Duet build holds it at an older number
-- (00104 at e828fd6, 00105 at 275327a and 622c4d1). The release step finds that record by file
-- name and checksum and moves it to migration_history_archive first (plugin.PlanLegacyDemo and
-- AdoptLegacyDemo); nothing else changes, and the tables it made are kept, so every statement here
-- also runs on them unchanged. A business module (Fuel station,
-- and any later one) is a versioned optional package with its own schema, applied by the release
-- step when it is installed; Common carries only this registry, never a module's tables.
--   * plugin_installs: each module's state in this deployment: asked to install, installed at a
--     version, or removed (its data kept; a compatible reinstall shows it again).
--   * plugin_branches: inside a company that has a module on, the branches it is switched on at.
-- +goose Up
-- The registry's tables already there are taken over only when the release adopted them from an
-- earlier Duet demo build (its archived registry record says so). Otherwise they are drift, and
-- the migration stops with the database's error rather than hide it.
-- +goose StatementBegin
DO $$
DECLARE adopted boolean := false;
BEGIN
  IF to_regclass('plugin_installs') IS NOT NULL THEN
    IF to_regclass('migration_history_archive') IS NOT NULL THEN
      EXECUTE $q$SELECT EXISTS (SELECT 1 FROM migration_history_archive WHERE filename LIKE '%\_plugin\_registry.sql')$q$ INTO adopted;
    END IF;
    IF NOT adopted THEN
      RAISE EXCEPTION 'plugin_installs already exists, but no earlier Duet demo build''s registry was adopted; the schema has drifted'
        USING ERRCODE = 'duplicate_table';
    END IF;
  END IF;
END $$;
-- +goose StatementEnd
CREATE TABLE IF NOT EXISTS plugin_installs (
  code          text PRIMARY KEY CHECK (code ~ '^[a-z][a-z0-9_]{1,30}$'),
  version       text NOT NULL CHECK (char_length(version) BETWEEN 1 AND 20),
  status        text NOT NULL CHECK (status IN ('install_requested', 'installed', 'removed')),
  requested_by  uuid REFERENCES users(id),
  requested_at  timestamptz,
  installed_at  timestamptz,
  removed_by    uuid REFERENCES users(id),
  removed_at    timestamptz,
  backup_ref    text CHECK (backup_ref IS NULL OR char_length(btrim(backup_ref)) BETWEEN 3 AND 200),  -- the backup taken before a remove
  CHECK ((status = 'removed') = (removed_at IS NOT NULL))
);
GRANT SELECT, INSERT, UPDATE ON plugin_installs TO erp_app;

CREATE TABLE IF NOT EXISTS plugin_branches (
  company_id  uuid NOT NULL,
  branch_id   uuid NOT NULL,
  code        text NOT NULL REFERENCES plugin_installs(code),
  enabled     boolean NOT NULL,
  changed_by  uuid REFERENCES users(id),
  changed_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (branch_id, code),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id) ON DELETE CASCADE
);
ALTER TABLE plugin_branches ENABLE ROW LEVEL SECURITY;
ALTER TABLE plugin_branches FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS company_isolation ON plugin_branches;
CREATE POLICY company_isolation ON plugin_branches
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

-- Each check of a backup file made before a module is removed: the file, its size and SHA-256, and
-- whether pg_restore could read it and found the module's schema in it. A remove names a passed
-- check of the last day whose file is unchanged.
CREATE TABLE IF NOT EXISTS plugin_backup_checks (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  code          text NOT NULL REFERENCES plugin_installs(code),
  backup_name   text NOT NULL CHECK (char_length(backup_name) BETWEEN 1 AND 200),
  size_bytes    bigint,
  sha256        text,
  file_time     timestamptz,
  result        text NOT NULL CHECK (result IN ('passed', 'failed')),
  reason        text CHECK (reason IS NULL OR char_length(reason) <= 300),
  module_tables int NOT NULL DEFAULT 0,  -- the module's tables the backup holds data of
  checked_by    uuid REFERENCES users(id),
  checked_at    timestamptz NOT NULL DEFAULT now()
);
GRANT SELECT, INSERT ON plugin_backup_checks TO erp_app;
ALTER TABLE plugin_installs ADD COLUMN IF NOT EXISTS backup_check_id uuid REFERENCES plugin_backup_checks(id);

-- Migration records that an adoption moved aside, kept as they were with why and when.
CREATE TABLE IF NOT EXISTS migration_history_archive (
  id          bigserial PRIMARY KEY,
  version_id  bigint NOT NULL,
  filename    text,
  sha256      text,
  applied_at  timestamptz,
  archived_at timestamptz NOT NULL DEFAULT now(),
  reason      text NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON plugin_branches TO erp_app;

-- +goose Down
ALTER TABLE plugin_installs DROP COLUMN IF EXISTS backup_check_id;
DROP TABLE plugin_branches, plugin_backup_checks, plugin_installs;
-- migration_history_archive stays: it is history.
