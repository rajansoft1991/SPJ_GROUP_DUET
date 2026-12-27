-- Duet D2.5: company masters for storage and cost (MASTER_REGISTER MR-INV-01, MR-INV-06, MR-ACC-04).
--   * A godown is a storage place inside one branch, never a new level of the organisation. A bin
--     (rack) is a place inside a godown. Codes are unique per branch and per godown, fixed once made;
--     used ones are made inactive, never deleted. Stock by godown or bin is posted by the stock
--     contract (Cursor); these are the places it can name. Godown-level restriction stays off.
--   * A cost centre belongs to a company, optionally under a cost category (its parent centre). It
--     never grants access and never changes a posted entry.
-- +goose Up
CREATE TABLE godowns (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name         text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  storage_type text NOT NULL DEFAULT 'godown' CHECK (storage_type IN ('godown', 'shed', 'yard', 'tank', 'cold_store', 'counter', 'other')),
  capacity     text CHECK (capacity IS NULL OR char_length(capacity) <= 40),
  is_active    boolean NOT NULL DEFAULT true,
  version      int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX godowns_code_key ON godowns (branch_id, upper(code));
CREATE UNIQUE INDEX godowns_name_key ON godowns (branch_id, lower(name));

CREATE TABLE godown_bins (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  godown_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80 AND name = btrim(name)),
  capacity    text CHECK (capacity IS NULL OR char_length(capacity) <= 40),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  FOREIGN KEY (company_id, godown_id) REFERENCES godowns (company_id, id)
);
CREATE UNIQUE INDEX godown_bins_code_key ON godown_bins (godown_id, upper(code));

CREATE TABLE cost_centres (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  parent_id   uuid,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80 AND name = btrim(name)),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (company_id, parent_id) REFERENCES cost_centres (company_id, id),
  CHECK (parent_id IS NULL OR parent_id <> id)
);
CREATE UNIQUE INDEX cost_centres_code_key ON cost_centres (company_id, upper(code));
CREATE UNIQUE INDEX cost_centres_name_key ON cost_centres (company_id, lower(name));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['godowns', 'godown_bins', 'cost_centres'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY branch_limit ON godowns AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- Codes are fixed once made, like every other master code.
CREATE TRIGGER d25_godown_code_locked BEFORE UPDATE OF code, branch_id ON godowns FOR EACH ROW
  WHEN (OLD.code IS DISTINCT FROM NEW.code OR OLD.branch_id IS DISTINCT FROM NEW.branch_id) EXECUTE FUNCTION um01_refuse_code_change();
CREATE TRIGGER d25_bin_code_locked BEFORE UPDATE OF code, godown_id ON godown_bins FOR EACH ROW
  WHEN (OLD.code IS DISTINCT FROM NEW.code OR OLD.godown_id IS DISTINCT FROM NEW.godown_id) EXECUTE FUNCTION um01_refuse_code_change();
CREATE TRIGGER d25_centre_code_locked BEFORE UPDATE OF code ON cost_centres FOR EACH ROW
  WHEN (OLD.code IS DISTINCT FROM NEW.code) EXECUTE FUNCTION um01_refuse_code_change();

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'inventory.godown', 'Godowns and bins', 7 FROM modules m WHERE m.code = 'inventory';
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'finance.cost_centre', 'Cost centres', 12 FROM modules m WHERE m.code = 'finance';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code IN ('inventory.godown', 'finance.cost_centre') AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('inventory.godown', 'finance.cost_centre'));
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('inventory.godown', 'finance.cost_centre'));
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('inventory.godown', 'finance.cost_centre'));
DELETE FROM resources WHERE code IN ('inventory.godown', 'finance.cost_centre');
DROP TABLE cost_centres;
DROP TABLE godown_bins;
DROP TABLE godowns;
