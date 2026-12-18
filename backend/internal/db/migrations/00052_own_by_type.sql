-- +goose Up
-- Exempt only a full grant on this branch and this type. Unset means no typed exemption.
ALTER POLICY own_records ON orders
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'quotation' THEN 'sales.quotation' WHEN 'sales_order' THEN 'sales.order' ELSE 'purchase.order' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[] )
         OR (branch_id::text || ':' || business_type_id::text) = ANY (NULLIF(current_setting('app.own_except_pairs', true), '')::text[]));

ALTER POLICY own_records ON notes
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'credit_note' THEN 'sales.credit_note' ELSE 'purchase.debit_note' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[] )
         OR (branch_id::text || ':' || business_type_id::text) = ANY (NULLIF(current_setting('app.own_except_pairs', true), '')::text[]));

ALTER POLICY own_records ON sales_invoices
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'sales.invoice'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[] )
         OR (branch_id::text || ':' || business_type_id::text) = ANY (NULLIF(current_setting('app.own_except_pairs', true), '')::text[]));

ALTER POLICY own_records ON purchase_bills
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'purchase.bill'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[] )
         OR (branch_id::text || ':' || business_type_id::text) = ANY (NULLIF(current_setting('app.own_except_pairs', true), '')::text[]));
ALTER POLICY own_records ON sales_invoices RENAME TO own_records_by_type;

-- +goose Down
ALTER POLICY own_records_by_type ON sales_invoices RENAME TO own_records;
ALTER POLICY own_records ON orders
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'quotation' THEN 'sales.quotation' WHEN 'sales_order' THEN 'sales.order' ELSE 'purchase.order' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

ALTER POLICY own_records ON notes
  USING (current_setting('app.own_only', true) IS DISTINCT FROM
           CASE kind WHEN 'credit_note' THEN 'sales.credit_note' ELSE 'purchase.debit_note' END
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

ALTER POLICY own_records ON sales_invoices
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'sales.invoice'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));

ALTER POLICY own_records ON purchase_bills
  USING (current_setting('app.own_only', true) IS DISTINCT FROM 'purchase.bill'
         OR created_by = NULLIF(current_setting('app.user_id', true), '')::uuid
         OR branch_id = ANY (NULLIF(current_setting('app.own_except', true), '')::uuid[]));
