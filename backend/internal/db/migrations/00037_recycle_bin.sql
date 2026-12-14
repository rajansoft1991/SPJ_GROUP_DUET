-- Nothing is deleted for good any more. What used to be deleted outright (draft payroll runs,
-- draft production orders, BOMs, company roles, group locations and business categories,
-- sub-categories and types) now gets deleted_at and deleted_by, like the draft vouchers already
-- did. The Recycle Bin lists these rows and closed masters, and can put them back.

-- +goose Up
ALTER TABLE payroll_runs            ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE production_orders       ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE boms                    ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE roles                   ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE locations               ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE business_categories     ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE business_sub_categories ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE business_types          ADD COLUMN deleted_at timestamptz, ADD COLUMN deleted_by uuid REFERENCES users(id);

-- The draft vouchers already had deleted_at; record who deleted them too. The person who last
-- changed a deleted draft is the one who deleted it.
ALTER TABLE sales_invoices  ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE purchase_bills  ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE orders          ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE notes           ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE payments        ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE journal_entries ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE goods_receipts  ADD COLUMN deleted_by uuid REFERENCES users(id);
ALTER TABLE stock_docs      ADD COLUMN deleted_by uuid REFERENCES users(id);
UPDATE sales_invoices  SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE purchase_bills  SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE orders          SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE notes           SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE payments        SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE journal_entries SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE goods_receipts  SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;
UPDATE stock_docs      SET deleted_by = updated_by WHERE deleted_at IS NOT NULL;

-- A deleted row keeps its code, so codes only need to be unique among rows still in use.
-- Restoring a row whose code was taken meanwhile is refused by the application.
DROP INDEX payroll_runs_one_per_month;
CREATE UNIQUE INDEX payroll_runs_one_per_month ON payroll_runs (company_id, branch_id, period)
  WHERE status <> 'cancelled' AND deleted_at IS NULL;
ALTER TABLE boms DROP CONSTRAINT boms_company_id_code_key;
CREATE UNIQUE INDEX boms_company_id_code_key ON boms (company_id, code) WHERE deleted_at IS NULL;
ALTER TABLE roles DROP CONSTRAINT roles_group_id_company_id_code_key;
CREATE UNIQUE INDEX roles_group_id_company_id_code_key ON roles (group_id, company_id, code) NULLS NOT DISTINCT WHERE deleted_at IS NULL;
ALTER TABLE locations DROP CONSTRAINT locations_group_id_code_name_key;
CREATE UNIQUE INDEX locations_group_id_code_name_key ON locations (group_id, code, name) WHERE deleted_at IS NULL;
ALTER TABLE business_categories DROP CONSTRAINT business_categories_group_id_code_key;
CREATE UNIQUE INDEX business_categories_group_id_code_key ON business_categories (group_id, code) WHERE deleted_at IS NULL;
ALTER TABLE business_sub_categories DROP CONSTRAINT business_sub_categories_category_id_code_key;
CREATE UNIQUE INDEX business_sub_categories_category_id_code_key ON business_sub_categories (category_id, code) WHERE deleted_at IS NULL;
ALTER TABLE business_types DROP CONSTRAINT business_types_sub_category_id_code_key;
CREATE UNIQUE INDEX business_types_sub_category_id_code_key ON business_types (sub_category_id, code) WHERE deleted_at IS NULL;

-- The Recycle Bin screen is a resource of its own, with View only. Whoever can see the audit log
-- today can see the Recycle Bin. What it lists is still limited to the screens the user can see,
-- and putting something back needs the right to delete (vouchers) or edit (masters) it.
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'admin.recycle_bin', 'Recycle Bin', 6 FROM modules m WHERE m.code = 'admin';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'admin.recycle_bin' AND a.code = 'VIEW';

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, nr.id, rp.action_id, rp.scope
  FROM role_permissions rp
  JOIN resources src ON src.id = rp.resource_id AND src.code = 'admin.audit'
  JOIN actions a     ON a.id = rp.action_id AND a.code = 'VIEW'
  JOIN resources nr  ON nr.code = 'admin.recycle_bin'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM resources WHERE code = 'admin.recycle_bin';
DROP INDEX business_types_sub_category_id_code_key;
ALTER TABLE business_types ADD CONSTRAINT business_types_sub_category_id_code_key UNIQUE (sub_category_id, code);
DROP INDEX business_sub_categories_category_id_code_key;
ALTER TABLE business_sub_categories ADD CONSTRAINT business_sub_categories_category_id_code_key UNIQUE (category_id, code);
DROP INDEX business_categories_group_id_code_key;
ALTER TABLE business_categories ADD CONSTRAINT business_categories_group_id_code_key UNIQUE (group_id, code);
DROP INDEX locations_group_id_code_name_key;
ALTER TABLE locations ADD CONSTRAINT locations_group_id_code_name_key UNIQUE (group_id, code, name);
DROP INDEX roles_group_id_company_id_code_key;
ALTER TABLE roles ADD CONSTRAINT roles_group_id_company_id_code_key UNIQUE NULLS NOT DISTINCT (group_id, company_id, code);
DROP INDEX boms_company_id_code_key;
ALTER TABLE boms ADD CONSTRAINT boms_company_id_code_key UNIQUE (company_id, code);
DROP INDEX payroll_runs_one_per_month;
CREATE UNIQUE INDEX payroll_runs_one_per_month ON payroll_runs (company_id, branch_id, period) WHERE status <> 'cancelled';
ALTER TABLE stock_docs      DROP COLUMN deleted_by;
ALTER TABLE goods_receipts  DROP COLUMN deleted_by;
ALTER TABLE journal_entries DROP COLUMN deleted_by;
ALTER TABLE payments        DROP COLUMN deleted_by;
ALTER TABLE notes           DROP COLUMN deleted_by;
ALTER TABLE orders          DROP COLUMN deleted_by;
ALTER TABLE purchase_bills  DROP COLUMN deleted_by;
ALTER TABLE sales_invoices  DROP COLUMN deleted_by;
ALTER TABLE business_types          DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE business_sub_categories DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE business_categories     DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE locations               DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE roles                   DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE boms                    DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE production_orders       DROP COLUMN deleted_at, DROP COLUMN deleted_by;
ALTER TABLE payroll_runs            DROP COLUMN deleted_at, DROP COLUMN deleted_by;
