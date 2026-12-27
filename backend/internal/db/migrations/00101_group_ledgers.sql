-- Duet D2.6: group common income and expense ledgers with company and branch narrowing
-- (final UAT assignment, D2 part 2; MASTER_REGISTER MR-ACC-01).
--   * A group ledger is defined once for the group: code, name and its income or expense group.
--     A common one is open in every company and branch by default; an optional (specialist) one
--     stays closed until a company opens it.
--   * A company may close a common ledger or open an optional one, for all its branches or for a
--     chosen list. A chosen list never takes in a branch added later. A closed company wins over
--     any branch. Every change keeps a reason, who and when.
--   * Open or closed never grants access, and never touches a past entry, report or settlement.
--     The company account that postings use is linked to the group ledger once, keeping its own
--     balances; required system accounts stay company accounts with their system key.
-- +goose Up
CREATE TABLE group_ledgers (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL REFERENCES company_groups(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  group_code  text NOT NULL CHECK (group_code IN ('sales', 'other_income', 'direct_expenses', 'indirect_expenses')),
  kind        text NOT NULL CHECK (kind IN ('common', 'optional')),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (group_id, id)
);
CREATE UNIQUE INDEX group_ledgers_code_key ON group_ledgers (group_id, upper(code));
CREATE UNIQUE INDEX group_ledgers_name_key ON group_ledgers (group_id, lower(name));
ALTER TABLE group_ledgers ENABLE ROW LEVEL SECURITY;
ALTER TABLE group_ledgers FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON group_ledgers
  USING (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON group_ledgers TO erp_app;
CREATE TRIGGER d26_ledger_code_locked BEFORE UPDATE OF code ON group_ledgers FOR EACH ROW
  WHEN (OLD.code IS DISTINCT FROM NEW.code) EXECUTE FUNCTION um01_refuse_code_change();

CREATE TABLE company_ledger_scopes (
  company_id      uuid NOT NULL REFERENCES companies(id),
  group_ledger_id uuid NOT NULL REFERENCES group_ledgers(id),
  enabled         boolean NOT NULL,
  branch_mode     text NOT NULL DEFAULT 'all' CHECK (branch_mode IN ('all', 'selected')),
  branch_ids      uuid[] NOT NULL DEFAULT '{}',
  reason          text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 1 AND 200),
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, group_ledger_id),
  CHECK (branch_mode = 'selected' OR branch_ids = '{}')
);
ALTER TABLE company_ledger_scopes ENABLE ROW LEVEL SECURITY;
ALTER TABLE company_ledger_scopes FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON company_ledger_scopes
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON company_ledger_scopes TO erp_app;

-- The company account that carries a group ledger's postings in one company.
ALTER TABLE accounts ADD COLUMN group_ledger_id uuid REFERENCES group_ledgers(id);
CREATE UNIQUE INDEX accounts_group_ledger_key ON accounts (company_id, group_ledger_id) WHERE group_ledger_id IS NOT NULL;

-- Whether a group ledger is open for new entries at a branch of a company. Reports and past
-- entries never ask. The posting check reads it through the ledger contract.
-- +goose StatementBegin
CREATE FUNCTION group_ledger_open(p_company uuid, p_branch uuid, p_ledger uuid) RETURNS boolean LANGUAGE sql STABLE AS $f$
  SELECT l.is_active AND COALESCE(
    (SELECT s.enabled AND (s.branch_mode = 'all' OR p_branch = ANY (s.branch_ids))
       FROM company_ledger_scopes s WHERE s.company_id = p_company AND s.group_ledger_id = l.id),
    l.kind = 'common')
    FROM group_ledgers l WHERE l.id = p_ledger
$f$;
-- +goose StatementEnd

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'master.ledger', 'Group ledgers (group master)', 28 FROM modules m WHERE m.code = 'admin';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'master.ledger' AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM role_permissions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM user_permission_overrides WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM resource_actions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM resources WHERE code = 'master.ledger';
DROP FUNCTION group_ledger_open(uuid, uuid, uuid);
DROP INDEX accounts_group_ledger_key;
ALTER TABLE accounts DROP COLUMN group_ledger_id;
DROP TABLE company_ledger_scopes;
DROP TABLE group_ledgers;
