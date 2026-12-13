-- +goose Up
-- Counter sales to a GST-registered buyer are e-invoiced like invoices.
ALTER TABLE einvoices DROP CONSTRAINT einvoices_doc_type_check;
ALTER TABLE einvoices ADD CONSTRAINT einvoices_doc_type_check CHECK (doc_type IN ('sales.invoice', 'sales.credit_note', 'pos.sale'));

-- +goose Down
DELETE FROM einvoices WHERE doc_type = 'pos.sale';
ALTER TABLE einvoices DROP CONSTRAINT einvoices_doc_type_check;
ALTER TABLE einvoices ADD CONSTRAINT einvoices_doc_type_check CHECK (doc_type IN ('sales.invoice', 'sales.credit_note'));
