-- +goose Up
-- Own records only: a role can grant a document screen for the records its holders created.
-- The service sets app.own_only to that screen's code for the request; rows of that screen
-- created by someone else are then hidden, read and written alike.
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

-- +goose Down
DROP POLICY IF EXISTS own_records ON orders;
DROP POLICY IF EXISTS own_records ON notes;
DROP POLICY IF EXISTS own_records ON sales_invoices;
DROP POLICY IF EXISTS own_records ON purchase_bills;
