-- Duet D3 (demo branch): Sample yard, a small synthetic plug-in module. It exists only to prove that
-- two independently managed business modules run in one deployment: its own schema, tracked in its
-- own version table, its own permission and route, switched on per company and branch.
-- +goose Up
INSERT INTO modules (code, name, sort_order) VALUES ('yard', 'Sample yard', 90) ON CONFLICT (code) DO NOTHING;
INSERT INTO resources (module_id, code, name, sort_order)
SELECT id, 'yard.notes', 'Yard notes', 1 FROM modules WHERE code = 'yard';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'yard.notes' AND a.code IN ('VIEW', 'CREATE');

CREATE TABLE yard_notes (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  note        text NOT NULL CHECK (char_length(btrim(note)) BETWEEN 1 AND 200),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
ALTER TABLE yard_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE yard_notes FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON yard_notes
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON yard_notes TO erp_app;

-- +goose Down
DROP TABLE yard_notes;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code = 'yard.notes');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code = 'yard.notes');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code = 'yard.notes');
DELETE FROM resources WHERE code = 'yard.notes';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'yard');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'yard');
DELETE FROM modules WHERE code = 'yard';
