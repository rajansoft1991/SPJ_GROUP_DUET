-- +goose Up
-- Input tax credit carried in the electronic credit ledger when a state's returns start in this
-- system: the balance at the start of from_month, which the GSTR-3B of later months brings forward.
CREATE TABLE gst_credit_opening (
  company_id  uuid NOT NULL REFERENCES companies(id),
  state_code  text NOT NULL,
  from_month  date NOT NULL CHECK (extract(day FROM from_month) = 1),
  igst        numeric(18,2) NOT NULL DEFAULT 0 CHECK (igst >= 0),
  cgst        numeric(18,2) NOT NULL DEFAULT 0 CHECK (cgst >= 0),
  sgst        numeric(18,2) NOT NULL DEFAULT 0 CHECK (sgst >= 0),
  updated_by  uuid NOT NULL REFERENCES users(id),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, state_code)
);

ALTER TABLE gst_credit_opening ENABLE ROW LEVEL SECURITY;
ALTER TABLE gst_credit_opening FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON gst_credit_opening
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON gst_credit_opening TO erp_app;

-- Setting the opening credit is an edit of the GST returns, given to roles that may edit vouchers.
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.gst' AND a.code = 'EDIT'
ON CONFLICT DO NOTHING;

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, g.id, e.id, 'all'
  FROM role_permissions rp
  JOIN resources j ON j.id = rp.resource_id AND j.code = 'finance.journal'
  JOIN actions ea ON ea.id = rp.action_id AND ea.code = 'EDIT'
  JOIN resources g ON g.code = 'reports.gst'
  JOIN actions e ON e.code = 'EDIT'
 WHERE EXISTS (SELECT 1 FROM role_permissions v WHERE v.role_id = rp.role_id AND v.resource_id = g.id)
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE resource_id = (SELECT id FROM resources WHERE code = 'reports.gst')
  AND action_id = (SELECT id FROM actions WHERE code = 'EDIT');
DELETE FROM resource_actions WHERE resource_id = (SELECT id FROM resources WHERE code = 'reports.gst')
  AND action_id = (SELECT id FROM actions WHERE code = 'EDIT');
DROP TABLE gst_credit_opening;
