-- +goose Up
-- D2: negative stock is blocked by default. An admin may allow it for one branch and one
-- Type of Business. A user with Approve on inventory.negative_stock may override a block.

CREATE TABLE negative_stock_exemptions (
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL,
  business_type_id uuid NOT NULL,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (branch_id, business_type_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id) ON DELETE CASCADE,
  FOREIGN KEY (company_id, business_type_id) REFERENCES company_business_types (company_id, business_type_id) ON DELETE CASCADE
);
CREATE INDEX negative_stock_exemptions_company_idx ON negative_stock_exemptions (company_id);

ALTER TABLE negative_stock_exemptions ENABLE ROW LEVEL SECURITY;
ALTER TABLE negative_stock_exemptions FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON negative_stock_exemptions
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, DELETE ON negative_stock_exemptions TO erp_app;

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'inventory.negative_stock', 'Negative stock override', 6 FROM modules m WHERE m.code = 'inventory';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code = 'inventory.negative_stock' AND a.code IN ('VIEW', 'APPROVE');

-- +goose Down
DELETE FROM resources WHERE code = 'inventory.negative_stock';
DROP TABLE negative_stock_exemptions;
