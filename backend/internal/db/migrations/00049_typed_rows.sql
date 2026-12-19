-- +goose Up
-- B05 F24 CR1: the type of business and own-records rules at the row (docs/F24_ACCESS_ENFORCEMENT.md).
--
-- type_limit: at the branches listed in app.type_branches the user holds the screen only through
-- grants narrowed by type, so only rows whose (branch, type) pair is in app.type_pairs are seen
-- or written. The service sets both per request (authz.LimitTx); unset means no limit, so older
-- releases and untyped grants behave as before.
--
-- own_records: as 00032, and rows at a branch in app.own_except stay visible, because another
-- grant there gives every record. Unset means own-only everywhere, as before.

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoices', 'purchase_bills', 'orders', 'notes', 'goods_receipts'] LOOP
    EXECUTE format($p$CREATE POLICY type_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.type_branches', true), '') IS NULL
             OR NOT (branch_id = ANY (NULLIF(current_setting('app.type_branches', true), '')::uuid[]))
             OR (branch_id::text || ':' || business_type_id::text) = ANY (NULLIF(current_setting('app.type_pairs', true), '')::text[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

DROP POLICY own_records ON orders;
DROP POLICY own_records ON notes;
DROP POLICY own_records ON sales_invoices;
DROP POLICY own_records ON purchase_bills;

CREATE POLICY own_records ON orders AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'quotation' THEN 'sales.quotation' WHEN 'sales_order' THEN 'sales.order' ELSE 'purchase.order' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

CREATE POLICY own_records ON notes AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'credit_note' THEN 'sales.credit_note' ELSE 'purchase.debit_note' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

CREATE POLICY own_records ON sales_invoices AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'sales.invoice'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

CREATE POLICY own_records ON purchase_bills AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'purchase.bill'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

-- +goose Down
DROP POLICY IF EXISTS type_limit ON sales_invoices;
DROP POLICY IF EXISTS type_limit ON purchase_bills;
DROP POLICY IF EXISTS type_limit ON orders;
DROP POLICY IF EXISTS type_limit ON notes;
DROP POLICY IF EXISTS type_limit ON goods_receipts;

DROP POLICY own_records ON orders;
DROP POLICY own_records ON notes;
DROP POLICY own_records ON sales_invoices;
DROP POLICY own_records ON purchase_bills;

CREATE POLICY own_records ON orders AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'quotation' THEN 'sales.quotation' WHEN 'sales_order' THEN 'sales.order' ELSE 'purchase.order' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY own_records ON notes AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'credit_note' THEN 'sales.credit_note' ELSE 'purchase.debit_note' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY own_records ON sales_invoices AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'sales.invoice'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid);
CREATE POLICY own_records ON purchase_bills AS RESTRICTIVE
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'purchase.bill'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid);
