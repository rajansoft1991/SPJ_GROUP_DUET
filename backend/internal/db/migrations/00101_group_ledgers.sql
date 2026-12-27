-- Duet D2.6: group common income and expense ledgers with company and branch narrowing
-- (final UAT assignment, D2 part 2; MASTER_REGISTER MR-ACC-01).
--   * A group ledger is defined once for the group: code, name and its income or expense group.
--     A common one is open in every company and branch by default; an optional (specialist) one
--     stays closed until a company opens it.
--   * A company may close a common ledger or open an optional one, for all its branches or for a
--     chosen list. A chosen list never takes in a branch added later. A closed company wins over
--     any branch. Every change keeps a reason, who and when.
--   * Open or closed never grants access, and never touches a past entry, report or settlement.
--     Each company has its own account for a group ledger, keeping its own balances: made for every
--     company when a common ledger is created, and for a new company when it is created. Required
--     system accounts stay company accounts with their system key and are never linked.
--   * The posting contract holds a line on a closed ledger, on create and again when a draft is
--     posted; a cancel's reversal is never held.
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
-- entries never ask. An entry with no branch is open only where the company opened the ledger for
-- all its branches (or never narrowed a common one).
-- +goose StatementBegin
CREATE FUNCTION group_ledger_open(p_company uuid, p_branch uuid, p_ledger uuid) RETURNS boolean LANGUAGE sql STABLE AS $f$
  SELECT l.is_active AND COALESCE(
    (SELECT s.enabled AND (s.branch_mode = 'all' OR (p_branch IS NOT NULL AND p_branch = ANY (s.branch_ids)))
       FROM company_ledger_scopes s WHERE s.company_id = p_company AND s.group_ledger_id = l.id),
    l.kind = 'common')
    FROM group_ledgers l WHERE l.id = p_ledger
$f$;
-- +goose StatementEnd

-- Every company of the group gets its own account for a common ledger as soon as the ledger exists
-- (and a company created later gets one for each common ledger), so a common ledger is usable by
-- default and each company keeps its own balances. An unlinked account with the same code and
-- group, and no system key, is taken; otherwise a new one is made. A clash (same code in another
-- group, or a system account) is left for the company admin to settle in the ledger's scope.
-- +goose StatementBegin
CREATE FUNCTION d26_link_ledger(p_company uuid, p_ledger uuid) RETURNS void
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $f$
DECLARE session_companies text := current_setting('app.company_ids', true);
DECLARE session_branches text := current_setting('app.branch_ids', true);
DECLARE l group_ledgers;
DECLARE acc accounts;
BEGIN
  SELECT * INTO l FROM group_ledgers WHERE id = p_ledger;
  IF NOT FOUND OR NOT EXISTS (SELECT 1 FROM companies WHERE id = p_company AND group_id = l.group_id) THEN
    RETURN;
  END IF;
  PERFORM set_config('app.company_ids', '{' || p_company::text || '}', true);
  PERFORM set_config('app.branch_ids', '', true);
  IF NOT EXISTS (SELECT 1 FROM accounts WHERE company_id = p_company AND group_ledger_id = p_ledger) THEN
    SELECT * INTO acc FROM accounts WHERE company_id = p_company AND upper(code) = upper(l.code) FOR UPDATE;
    IF NOT FOUND THEN
      INSERT INTO accounts (id, company_id, code, name, group_code, nature, group_ledger_id)
      VALUES (gen_random_uuid(), p_company, l.code, l.name, l.group_code,
              CASE WHEN l.group_code IN ('sales', 'other_income') THEN 'income' ELSE 'expense' END, l.id);
    ELSIF acc.group_ledger_id IS NULL AND acc.system_key IS NULL AND acc.group_code = l.group_code THEN
      UPDATE accounts SET group_ledger_id = l.id WHERE id = acc.id;
    END IF;
  END IF;
  PERFORM set_config('app.company_ids', COALESCE(session_companies, ''), true);
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
END
$f$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION d26_link_ledger(uuid, uuid) FROM PUBLIC;

-- +goose StatementBegin
CREATE FUNCTION d26_common_ledger_accounts() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $f$
DECLARE c uuid;
BEGIN
  IF NEW.kind = 'common' AND NEW.is_active THEN
    FOR c IN SELECT id FROM companies WHERE group_id = NEW.group_id LOOP
      PERFORM d26_link_ledger(c, NEW.id);
    END LOOP;
  END IF;
  RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER d26_common_ledger_accounts AFTER INSERT OR UPDATE OF kind, is_active ON group_ledgers
  FOR EACH ROW EXECUTE FUNCTION d26_common_ledger_accounts();

-- +goose StatementBegin
CREATE FUNCTION d26_new_company_ledgers() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $f$
DECLARE session_companies text := current_setting('app.company_ids', true);
DECLARE l uuid;
DECLARE list uuid[];
BEGIN
  -- Read the group's common ledgers under the new company, then link each.
  PERFORM set_config('app.company_ids', '{' || NEW.id::text || '}', true);
  SELECT array_agg(id) INTO list FROM group_ledgers WHERE group_id = NEW.group_id AND kind = 'common' AND is_active;
  PERFORM set_config('app.company_ids', COALESCE(session_companies, ''), true);
  FOREACH l IN ARRAY COALESCE(list, '{}') LOOP
    PERFORM d26_link_ledger(NEW.id, l);
  END LOOP;
  RETURN NULL;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER d26_new_company_ledgers AFTER INSERT ON companies
  FOR EACH ROW EXECUTE FUNCTION d26_new_company_ledgers();

-- The posting contract: a line on a group ledger's account goes in only where that ledger is open
-- for the line's company and branch, and a draft is checked again when it is posted. A reversal of
-- an earlier entry (a cancel) is never held, so past entries stay correctable; nothing already
-- posted is touched and reports read every entry as before.
-- +goose StatementBegin
CREATE FUNCTION d26_ledger_closed_line(p_entry uuid) RETURNS text LANGUAGE sql STABLE AS $f$
  SELECT format('Ledger %s %s is closed for %s in this company, so this entry cannot use it.',
                a.code, a.name, COALESCE(b.name, 'entries without a branch'))
    FROM journal_lines jl JOIN accounts a ON a.id = jl.account_id
    LEFT JOIN branches b ON b.id = jl.branch_id
   WHERE jl.entry_id = p_entry AND a.group_ledger_id IS NOT NULL
     AND NOT COALESCE(group_ledger_open(jl.company_id, jl.branch_id, a.group_ledger_id), false)
   LIMIT 1
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION d26_check_ledger_line() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE ledger uuid;
DECLARE msg text;
BEGIN
  SELECT a.group_ledger_id INTO ledger FROM accounts a WHERE a.id = NEW.account_id;
  IF ledger IS NULL OR COALESCE(group_ledger_open(NEW.company_id, NEW.branch_id, ledger), false) THEN
    RETURN NEW;
  END IF;
  IF EXISTS (SELECT 1 FROM journal_entries e WHERE e.id = NEW.entry_id AND e.reversal_of IS NOT NULL) THEN
    RETURN NEW;
  END IF;
  SELECT format('Ledger %s %s is closed for %s in this company, so this entry cannot use it.',
                a.code, a.name, COALESCE((SELECT b.name FROM branches b WHERE b.id = NEW.branch_id), 'entries without a branch'))
    INTO msg FROM accounts a WHERE a.id = NEW.account_id;
  RAISE EXCEPTION '%', msg USING ERRCODE = 'check_violation', CONSTRAINT = 'group_ledger_closed';
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER d26_check_ledger_line BEFORE INSERT ON journal_lines
  FOR EACH ROW EXECUTE FUNCTION d26_check_ledger_line();

-- +goose StatementBegin
CREATE FUNCTION d26_check_ledger_post() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE msg text;
BEGIN
  msg := d26_ledger_closed_line(NEW.id);
  IF msg IS NOT NULL THEN
    RAISE EXCEPTION '%', msg USING ERRCODE = 'check_violation', CONSTRAINT = 'group_ledger_closed';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER d26_check_ledger_post BEFORE UPDATE OF status ON journal_entries
  FOR EACH ROW WHEN (NEW.status = 'posted' AND OLD.status IS DISTINCT FROM 'posted' AND NEW.reversal_of IS NULL)
  EXECUTE FUNCTION d26_check_ledger_post();

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'master.ledger', 'Group ledgers (group master)', 28 FROM modules m WHERE m.code = 'admin';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'master.ledger' AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM role_permissions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM user_permission_overrides WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM resource_actions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.ledger');
DELETE FROM resources WHERE code = 'master.ledger';
DROP TRIGGER d26_check_ledger_post ON journal_entries;
DROP FUNCTION d26_check_ledger_post();
DROP TRIGGER d26_check_ledger_line ON journal_lines;
DROP FUNCTION d26_check_ledger_line();
DROP FUNCTION d26_ledger_closed_line(uuid);
DROP TRIGGER d26_new_company_ledgers ON companies;
DROP FUNCTION d26_new_company_ledgers();
DROP TRIGGER d26_common_ledger_accounts ON group_ledgers;
DROP FUNCTION d26_common_ledger_accounts();
DROP FUNCTION d26_link_ledger(uuid, uuid);
DROP FUNCTION group_ledger_open(uuid, uuid, uuid);
DROP INDEX accounts_group_ledger_key;
ALTER TABLE accounts DROP COLUMN group_ledger_id;
DROP TABLE company_ledger_scopes;
DROP TABLE group_ledgers;
