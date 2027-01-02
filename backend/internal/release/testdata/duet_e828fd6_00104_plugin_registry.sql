-- Duet D3 (demo branch): the registry of plug-in business modules. A business module (Fuel station,
-- and any later one) is a versioned optional package with its own schema, applied by the release
-- step when it is installed; Common carries only this registry, never a module's tables.
--   * plugin_installs: each module's state in this deployment: asked to install, installed at a
--     version, or removed (its data kept; a compatible reinstall shows it again).
--   * plugin_branches: inside a company that has a module on, the branches it is switched on at.
-- +goose Up
CREATE TABLE plugin_installs (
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

CREATE TABLE plugin_branches (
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
CREATE POLICY company_isolation ON plugin_branches
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON plugin_branches TO erp_app;

-- +goose Down
DROP TABLE plugin_branches, plugin_installs;
