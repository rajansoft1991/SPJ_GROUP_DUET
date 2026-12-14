-- SPJ_GROUP_DUET: operational scope review (read only).
--
-- Run this before setting OPERATIONAL_SCOPE=enforce for the API. It changes nothing: the whole
-- script runs in a read-only transaction that is rolled back. It lists what the operational
-- scope rule would refuse, so an administrator can fix the setup first (docs/OPERATIONAL_VIEWS.md,
-- "Admin review before rollout"). It never maps a branch, rewrites a grant or touches a document.
--
-- Usage (PowerShell, from the project folder):
--   $env:PGPASSWORD = Get-Content .dev\pg-password.txt
--   psql -h localhost -U postgres -d spj_group_duet -f scripts\operational-scope-review.sql

BEGIN READ ONLY;

\echo '1. Active branches with no line of business mapped (no business entry possible there when enforced)'
SELECT c.short_name AS company, b.code AS branch_code, b.name AS branch, b.kind
  FROM branches b JOIN companies c ON c.id = b.company_id
 WHERE b.is_active AND c.status = 'active'
   AND NOT EXISTS (SELECT 1 FROM branch_business_types m
                     JOIN business_types t ON t.id = m.business_type_id AND t.deleted_at IS NULL
                    WHERE m.branch_id = b.id)
 ORDER BY c.short_name, b.code;

\echo '2. Grants at category, sub-category or type level (do not state a company or branch; need review)'
SELECT u.full_name AS user_name, u.email, r.name AS role,
       CASE WHEN ra.category_id IS NOT NULL THEN 'category'
            WHEN ra.sub_category_id IS NOT NULL THEN 'sub-category'
            ELSE 'type' END AS level,
       COALESCE(k.name, s.name, t.name) AS granted_at,
       ra.valid_from, ra.valid_to
  FROM role_assignments ra
  JOIN users u ON u.id = ra.user_id
  JOIN roles r ON r.id = ra.role_id
  LEFT JOIN business_categories k     ON k.id = ra.category_id
  LEFT JOIN business_sub_categories s ON s.id = ra.sub_category_id
  LEFT JOIN business_types t          ON t.id = ra.business_type_id
 WHERE (ra.category_id IS NOT NULL OR ra.sub_category_id IS NOT NULL OR ra.business_type_id IS NOT NULL)
   AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
 ORDER BY u.full_name, level, granted_at;

\echo '3. Draft documents whose branch does not carry their line of business (approval would be refused when enforced)'
WITH docs AS (
  SELECT 'sales invoice' AS doc, i.company_id, i.branch_id, i.business_type_id, i.id, i.invoice_date AS doc_date
    FROM sales_invoices i WHERE i.status = 'draft' AND i.deleted_at IS NULL
  UNION ALL
  SELECT 'purchase bill', p.company_id, p.branch_id, p.business_type_id, p.id, p.bill_date
    FROM purchase_bills p WHERE p.status = 'draft' AND p.deleted_at IS NULL
  UNION ALL
  SELECT replace(o.kind, '_', ' '), o.company_id, o.branch_id, o.business_type_id, o.id, o.order_date
    FROM orders o WHERE o.status = 'draft' AND o.deleted_at IS NULL
)
SELECT d.doc, c.short_name AS company, b.name AS branch, t.name AS line_of_business, d.doc_date, d.id
  FROM docs d
  JOIN companies c ON c.id = d.company_id
  JOIN branches b ON b.id = d.branch_id
  JOIN business_types t ON t.id = d.business_type_id
 WHERE NOT EXISTS (SELECT 1 FROM branch_business_types m WHERE m.branch_id = d.branch_id AND m.business_type_id = d.business_type_id)
 ORDER BY c.short_name, b.name, d.doc, d.doc_date;

\echo '4. Issued documents whose branch does not carry their line of business (history: reported only, never changed)'
WITH docs AS (
  SELECT 'sales invoice' AS doc, i.company_id, i.branch_id, i.business_type_id FROM sales_invoices i WHERE i.status <> 'draft'
  UNION ALL
  SELECT 'purchase bill', p.company_id, p.branch_id, p.business_type_id FROM purchase_bills p WHERE p.status <> 'draft'
  UNION ALL
  SELECT replace(o.kind, '_', ' '), o.company_id, o.branch_id, o.business_type_id FROM orders o WHERE o.status <> 'draft'
)
SELECT d.doc, c.short_name AS company, b.name AS branch, t.name AS line_of_business, count(*) AS documents
  FROM docs d
  JOIN companies c ON c.id = d.company_id
  JOIN branches b ON b.id = d.branch_id
  JOIN business_types t ON t.id = d.business_type_id
 WHERE NOT EXISTS (SELECT 1 FROM branch_business_types m WHERE m.branch_id = d.branch_id AND m.business_type_id = d.business_type_id)
 GROUP BY d.doc, c.short_name, b.name, t.name
 ORDER BY c.short_name, b.name, d.doc;

ROLLBACK;
