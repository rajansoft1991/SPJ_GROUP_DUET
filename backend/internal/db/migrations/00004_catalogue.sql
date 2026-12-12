-- +goose Up
-- Standard catalogue: actions, modules and their resources (screens and documents).
INSERT INTO actions (id, code, bit) VALUES
  (1, 'VIEW',     1),
  (2, 'READ',     2),
  (3, 'CREATE',   4),
  (4, 'EDIT',     8),
  (5, 'DELETE',   16),
  (6, 'DOWNLOAD', 32),
  (7, 'PRINT',    64),
  (8, 'APPROVE',  128),
  (9, 'IMPORT',   256);

INSERT INTO modules (code, name, sort_order) VALUES
  ('finance',       'Finance',        1),
  ('sales',         'Sales',          2),
  ('purchase',      'Purchase',       3),
  ('inventory',     'Inventory',      4),
  ('manufacturing', 'Manufacturing',  5),
  ('pos',           'Point of sale',  6),
  ('hr',            'HR',             7),
  ('payroll',       'Payroll',        8),
  ('reports',       'Reports',        9),
  ('admin',         'Administration', 10);

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, v.code, v.name, v.ord
FROM (VALUES
  ('finance',       'finance.journal',                'Journal entries',        1),
  ('finance',       'finance.account',                'Chart of accounts',      2),
  ('finance',       'finance.payment',                'Payments and receipts',  3),
  ('finance',       'finance.bank',                   'Bank reconciliation',    4),
  ('sales',         'sales.quotation',                'Quotations',             1),
  ('sales',         'sales.order',                    'Sales orders',           2),
  ('sales',         'sales.invoice',                  'Sales invoices',         3),
  ('sales',         'sales.customer',                 'Customers',              4),
  ('purchase',      'purchase.order',                 'Purchase orders',        1),
  ('purchase',      'purchase.bill',                  'Purchase bills',         2),
  ('purchase',      'purchase.supplier',              'Suppliers',              3),
  ('inventory',     'inventory.item',                 'Items',                  1),
  ('inventory',     'inventory.stock_transfer',       'Stock transfers',        2),
  ('inventory',     'inventory.stock_adjustment',     'Stock adjustments',      3),
  ('inventory',     'inventory.stock_ledger',         'Stock ledger',           4),
  ('manufacturing', 'manufacturing.bom',              'Bills of materials',     1),
  ('manufacturing', 'manufacturing.production_order', 'Production orders',      2),
  ('pos',           'pos.sale',                       'POS sales',              1),
  ('pos',           'pos.session',                    'Cash sessions',          2),
  ('hr',            'hr.employee',                    'Employees',              1),
  ('hr',            'hr.attendance',                  'Attendance',             2),
  ('hr',            'hr.leave',                       'Leave',                  3),
  ('payroll',       'payroll.run',                    'Payroll runs',           1),
  ('payroll',       'payroll.payslip',                'Payslips',               2),
  ('reports',       'reports.sales',                  'Sales reports',          1),
  ('reports',       'reports.purchase',               'Purchase reports',       2),
  ('reports',       'reports.inventory',              'Inventory reports',      3),
  ('reports',       'reports.finance',                'Financial statements',   4),
  ('admin',         'admin.company',                  'Company settings',       1),
  ('admin',         'admin.branch',                   'Branches',               2),
  ('admin',         'admin.user',                     'Users and access',       3),
  ('admin',         'admin.role',                     'Roles',                  4),
  ('admin',         'admin.audit',                    'Audit log',              5)
) AS v(module, code, name, ord)
JOIN modules m ON m.code = v.module;

-- Reports, the stock ledger and the audit log are read-only; everything else supports every action.
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id
FROM resources r CROSS JOIN actions a
WHERE (r.code NOT LIKE 'reports.%' AND r.code NOT IN ('inventory.stock_ledger', 'admin.audit'))
   OR a.code IN ('VIEW', 'READ', 'DOWNLOAD', 'PRINT');

-- +goose Down
DELETE FROM resource_actions;
DELETE FROM resources;
DELETE FROM modules;
DELETE FROM actions;
