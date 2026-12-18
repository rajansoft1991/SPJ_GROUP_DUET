-- +goose Up
-- A committed dispatch reservation survives restarts and ambiguous SMTP outcomes.
CREATE UNIQUE INDEX audit_invoice_dispatch ON audit_log (company_id,user_id,entity_id,(details->>'dispatch'))
 WHERE action='sales.invoice_email_requested' AND result='success';
CREATE OR REPLACE FUNCTION audit_export_action(name text) RETURNS boolean LANGUAGE sql IMMUTABLE AS
  'SELECT name IN (''reports.exported'', ''backup.downloaded'', ''sales.invoice_pdf'', ''sales.invoice_emailed'', ''sales.invoice_email_exposed'') OR right(name,9) = ''_exported'' OR right(name,8) = ''_printed''';

-- +goose Down
DROP INDEX audit_invoice_dispatch;
CREATE OR REPLACE FUNCTION audit_export_action(name text) RETURNS boolean LANGUAGE sql IMMUTABLE AS
  'SELECT name IN (''reports.exported'', ''backup.downloaded'', ''sales.invoice_pdf'') OR right(name,9) = ''_exported'' OR right(name,8) = ''_printed''';
