-- SPJ_GROUP_DUET: operational scope review (read only).
--
-- Run this before setting OPERATIONAL_SCOPE=enforce for the API. It changes nothing: the whole
-- script runs in a read-only transaction that is rolled back. It lists what the operational
-- scope rule would refuse, so an administrator can fix the setup first (docs/OPERATIONAL_VIEWS.md,
-- "Admin review before rollout"). It never maps a branch, rewrites a grant or touches a document.
--
-- It has three parts, kept apart on purpose:
--   A. Branch setup: closed branches, branches with no usable line of business, and mapping rows
--      that point at a line of business in the recycle bin (the server ignores those rows).
--   B. Grant review: grants that do not state a company or branch. This is about people, not
--      documents; nothing in part C depends on it.
--   C. Document checks, using the same branch and line of business the server checks:
--        sales invoice, purchase bill, quotation, sales order, purchase order: their own;
--        credit note, debit note: the invoice's or bill's (a note keeps its document's);
--        goods receipt: its purchase order's (a receipt keeps its order's).
--      C1 lists drafts that would be refused (blockers to fix before enforcing).
--      C2 counts issued entries in the same state (history: information only, never changed).
--      Entries in the recycle bin are left out of part C.
--
-- Usage (PowerShell, from the project folder):
--   $env:PGPASSWORD = Get-Content .dev\pg-password.txt
--   psql -h localhost -U postgres -d spj_group_duet -f scripts\operational-scope-review.sql

BEGIN READ ONLY;

-- ---------------------------------------------------------------- A. Branch setup

\echo 'A1. Active branches with no usable line of business (no business entry possible there when enforced)'
SELECT c.short_name AS company, b.code AS branch_code, b.name AS branch, b.kind,
       CASE WHEN EXISTS (SELECT 1 FROM branch_business_types m WHERE m.branch_id = b.id)
            THEN 'only lines of business in the recycle bin are mapped'
            ELSE 'nothing mapped' END AS problem
  FROM branches b JOIN companies c ON c.id = b.company_id
 WHERE b.is_active AND c.status = 'active'
   AND NOT EXISTS (SELECT 1 FROM branch_business_types m
                     JOIN business_types t ON t.id = m.business_type_id AND t.deleted_at IS NULL
                    WHERE m.branch_id = b.id)
 ORDER BY c.short_name, b.code;

\echo 'A2. Mapping rows that point at a line of business in the recycle bin (unusable; the server ignores them)'
SELECT c.short_name AS company, b.code AS branch_code, b.name AS branch, t.code AS type_code, t.name AS line_of_business,
       t.deleted_at::date AS deleted_on
  FROM branch_business_types m
  JOIN branches b ON b.id = m.branch_id
  JOIN companies c ON c.id = b.company_id
  JOIN business_types t ON t.id = m.business_type_id
 WHERE t.deleted_at IS NOT NULL
 ORDER BY c.short_name, b.code, t.name;

\echo 'A3. Closed branches (no entry can be made, edited in place or approved there when enforced; their drafts are in C1)'
SELECT c.short_name AS company, b.code AS branch_code, b.name AS branch, b.kind
  FROM branches b JOIN companies c ON c.id = b.company_id
 WHERE NOT b.is_active
 ORDER BY c.short_name, b.code;

-- ---------------------------------------------------------------- B. Grant review (people, not documents)

\echo 'B1. Grants at category, sub-category or type level (do not state a company or branch; need review)'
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

-- ---------------------------------------------------------------- C. Document checks

\echo 'C1. Draft blockers: drafts the server would refuse to approve when enforced (fix the setup, or correct or delete the draft)'
\echo '    Linked drafts, notes and goods receipts keep their source branch and type, so moving them is no fix.'
WITH docs AS (
  SELECT 'sales invoice' AS doc, i.company_id, i.id, i.invoice_date AS doc_date, i.status,
         i.branch_id AS check_branch, i.business_type_id AS check_type, 'own' AS checked_at
    FROM sales_invoices i WHERE i.deleted_at IS NULL
  UNION ALL
  SELECT 'purchase bill', p.company_id, p.id, p.bill_date, p.status, p.branch_id, p.business_type_id, 'own'
    FROM purchase_bills p WHERE p.deleted_at IS NULL
  UNION ALL
  SELECT replace(o.kind, '_', ' '), o.company_id, o.id, o.order_date, o.status, o.branch_id, o.business_type_id, 'own'
    FROM orders o WHERE o.deleted_at IS NULL
  UNION ALL
  SELECT replace(n.kind, '_', ' '), n.company_id, n.id, n.note_date, n.status,
         COALESCE(si.branch_id, pb.branch_id), COALESCE(si.business_type_id, pb.business_type_id),
         CASE WHEN n.kind = 'credit_note' THEN 'its invoice' ELSE 'its bill' END
    FROM notes n
    LEFT JOIN sales_invoices si ON si.id = n.invoice_id
    LEFT JOIN purchase_bills pb ON pb.id = n.bill_id
   WHERE n.deleted_at IS NULL
  UNION ALL
  SELECT 'goods receipt', g.company_id, g.id, g.receipt_date, g.status, o.branch_id, o.business_type_id, 'its purchase order'
    FROM goods_receipts g JOIN orders o ON o.id = g.order_id
   WHERE g.deleted_at IS NULL
), issues AS (
  -- The first reason the server would refuse the entry, in the order the server checks (NULL: none).
  SELECT d.*, c.short_name AS company, b.name AS branch, t.name AS line_of_business,
         CASE WHEN b.id IS NULL OR b.company_id <> d.company_id THEN 'branch is not in this company'
              WHEN NOT b.is_active THEN 'branch is closed'
              WHEN NOT EXISTS (SELECT 1 FROM branch_business_types m
                                 JOIN business_types mt ON mt.id = m.business_type_id AND mt.deleted_at IS NULL
                                WHERE m.branch_id = d.check_branch) THEN 'branch has no usable line of business'
              WHEN t.id IS NULL THEN 'no line of business on the entry'
              WHEN t.deleted_at IS NOT NULL THEN 'line of business is in the recycle bin'
              WHEN NOT EXISTS (SELECT 1 FROM branch_business_types m
                                WHERE m.branch_id = d.check_branch AND m.business_type_id = d.check_type)
                   THEN 'line of business is not mapped at the branch'
         END AS issue
    FROM docs d
    JOIN companies c ON c.id = d.company_id
    LEFT JOIN branches b ON b.id = d.check_branch
    LEFT JOIN business_types t ON t.id = d.check_type
)
SELECT doc, company, branch, line_of_business, checked_at, issue, doc_date, id
  FROM issues
 WHERE status = 'draft' AND issue IS NOT NULL
 ORDER BY company, branch, doc, doc_date;

\echo 'C2. History: issued entries in the same state (information only; issued entries are never changed by this rule)'
WITH docs AS (
  SELECT 'sales invoice' AS doc, i.company_id, i.id, i.invoice_date AS doc_date, i.status,
         i.branch_id AS check_branch, i.business_type_id AS check_type, 'own' AS checked_at
    FROM sales_invoices i WHERE i.deleted_at IS NULL
  UNION ALL
  SELECT 'purchase bill', p.company_id, p.id, p.bill_date, p.status, p.branch_id, p.business_type_id, 'own'
    FROM purchase_bills p WHERE p.deleted_at IS NULL
  UNION ALL
  SELECT replace(o.kind, '_', ' '), o.company_id, o.id, o.order_date, o.status, o.branch_id, o.business_type_id, 'own'
    FROM orders o WHERE o.deleted_at IS NULL
  UNION ALL
  SELECT replace(n.kind, '_', ' '), n.company_id, n.id, n.note_date, n.status,
         COALESCE(si.branch_id, pb.branch_id), COALESCE(si.business_type_id, pb.business_type_id),
         CASE WHEN n.kind = 'credit_note' THEN 'its invoice' ELSE 'its bill' END
    FROM notes n
    LEFT JOIN sales_invoices si ON si.id = n.invoice_id
    LEFT JOIN purchase_bills pb ON pb.id = n.bill_id
   WHERE n.deleted_at IS NULL
  UNION ALL
  SELECT 'goods receipt', g.company_id, g.id, g.receipt_date, g.status, o.branch_id, o.business_type_id, 'its purchase order'
    FROM goods_receipts g JOIN orders o ON o.id = g.order_id
   WHERE g.deleted_at IS NULL
), issues AS (
  -- The first reason the server would refuse the entry, in the order the server checks (NULL: none).
  SELECT d.*, c.short_name AS company, b.name AS branch, t.name AS line_of_business,
         CASE WHEN b.id IS NULL OR b.company_id <> d.company_id THEN 'branch is not in this company'
              WHEN NOT b.is_active THEN 'branch is closed'
              WHEN NOT EXISTS (SELECT 1 FROM branch_business_types m
                                 JOIN business_types mt ON mt.id = m.business_type_id AND mt.deleted_at IS NULL
                                WHERE m.branch_id = d.check_branch) THEN 'branch has no usable line of business'
              WHEN t.id IS NULL THEN 'no line of business on the entry'
              WHEN t.deleted_at IS NOT NULL THEN 'line of business is in the recycle bin'
              WHEN NOT EXISTS (SELECT 1 FROM branch_business_types m
                                WHERE m.branch_id = d.check_branch AND m.business_type_id = d.check_type)
                   THEN 'line of business is not mapped at the branch'
         END AS issue
    FROM docs d
    JOIN companies c ON c.id = d.company_id
    LEFT JOIN branches b ON b.id = d.check_branch
    LEFT JOIN business_types t ON t.id = d.check_type
)
SELECT doc, company, branch, line_of_business, issue, count(*) AS entries
  FROM issues
 WHERE status <> 'draft' AND issue IS NOT NULL
 GROUP BY doc, company, branch, line_of_business, issue
 ORDER BY company, branch, doc;

ROLLBACK;
