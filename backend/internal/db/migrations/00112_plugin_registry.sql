-- +goose Up
-- Plug-in registry. Common modules stay installed. A later specific business is a module row
-- plus an install record: installed, it can be switched on or off per company; removed, it leaves
-- every company and its data stays for a later reinstall. A module switch still grants no right.
CREATE TABLE plugin_installs (
  code         text PRIMARY KEY CHECK (code ~ '^[a-z][a-z0-9_]{1,30}$'),
  kind         text NOT NULL CHECK (kind IN ('common', 'business')),
  version      text NOT NULL CHECK (char_length(version) BETWEEN 1 AND 20),
  status       text NOT NULL CHECK (status IN ('installed', 'removed')),
  installed_at timestamptz,
  removed_at   timestamptz,
  changed_by   uuid REFERENCES users(id),
  CHECK ((status = 'removed') = (removed_at IS NOT NULL)),
  CHECK (kind = 'business' OR status = 'installed')
);

INSERT INTO plugin_installs (code, kind, version, status, installed_at)
SELECT code, 'common', '1', 'installed', now() FROM modules;

GRANT SELECT, INSERT, UPDATE ON plugin_installs TO erp_app;

-- A company uses a module only while that module is installed and the company switch (or its types) leaves it on.
CREATE OR REPLACE VIEW company_enabled_modules AS
SELECT c.id AS company_id, m.id AS module_id
FROM companies c
CROSS JOIN modules m
JOIN plugin_installs pi ON pi.code = m.code AND pi.status = 'installed'
LEFT JOIN company_modules cm
       ON cm.company_id = c.id AND cm.module_id = m.id
WHERE COALESCE(cm.enabled, EXISTS (
        SELECT 1
        FROM company_business_types cbt
        JOIN business_type_enabled_modules tem
          ON tem.business_type_id = cbt.business_type_id
        WHERE cbt.company_id = c.id AND tem.module_id = m.id));

-- +goose Down
CREATE OR REPLACE VIEW company_enabled_modules AS
SELECT c.id AS company_id, m.id AS module_id
FROM companies c
CROSS JOIN modules m
LEFT JOIN company_modules cm
       ON cm.company_id = c.id AND cm.module_id = m.id
WHERE COALESCE(cm.enabled, EXISTS (
        SELECT 1
        FROM company_business_types cbt
        JOIN business_type_enabled_modules tem
          ON tem.business_type_id = cbt.business_type_id
        WHERE cbt.company_id = c.id AND tem.module_id = m.id));
REVOKE ALL ON plugin_installs FROM erp_app;
DROP TABLE plugin_installs;
