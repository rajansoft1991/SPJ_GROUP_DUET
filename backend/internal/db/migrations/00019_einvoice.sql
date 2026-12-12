-- +goose Up
-- GST e-invoicing. A B2B or export sales invoice or credit note is reported to the Invoice
-- Registration Portal (IRP), which answers with an IRN (a 64-character hash), an acknowledgement
-- number and date, and a QR code signed by the portal. The IRN must be on the printed copy.
--
-- einvoice_settings holds each company's choice: whether e-invoicing is on, from which date, and
-- how the portal is reached (sandbox, which answers locally for testing, or live through a GST
-- Suvidha Provider). Passwords and client secrets are never kept here: they come from the server's
-- environment, so the database and its backups hold none.
--
-- einvoices holds one row per document reported: what was sent, what came back and, once
-- cancelled on the portal (allowed within 24 hours), why.

ALTER TABLE branches ADD COLUMN gstin text;  -- the location's own GSTIN, when it differs from the company's

CREATE TABLE einvoice_settings (
  company_id      uuid PRIMARY KEY REFERENCES companies(id),
  enabled         boolean NOT NULL DEFAULT false,
  applies_from    date,
  mode            text NOT NULL DEFAULT 'sandbox' CHECK (mode IN ('sandbox', 'live')),
  provider        text NOT NULL DEFAULT '',   -- name of the GST Suvidha Provider, for live
  api_url         text NOT NULL DEFAULT '',
  client_id       text NOT NULL DEFAULT '',
  username        text NOT NULL DEFAULT '',
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz
);

CREATE TABLE einvoices (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  branch_id       uuid NOT NULL REFERENCES branches(id),
  doc_type        text NOT NULL CHECK (doc_type IN ('sales.invoice', 'sales.credit_note')),
  doc_id          uuid NOT NULL,
  doc_no          text NOT NULL,
  doc_date        date NOT NULL,
  status          text NOT NULL CHECK (status IN ('generated', 'failed', 'cancelled')),
  mode            text NOT NULL CHECK (mode IN ('sandbox', 'live')),
  irn             char(64),
  ack_no          text,
  ack_at          timestamptz,
  signed_invoice  text,
  signed_qr       text,
  payload         jsonb NOT NULL,             -- the JSON sent, in the portal's schema
  error           text,                       -- the portal's answer when it refused
  cancel_reason   text CHECK (cancel_reason IN ('1', '2', '3', '4')),
  cancel_remark   text,
  cancelled_at    timestamptz,
  cancelled_by    uuid REFERENCES users(id),
  created_by      uuid NOT NULL REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz,
  UNIQUE (company_id, doc_type, doc_id)
);
CREATE INDEX ON einvoices (company_id, status, doc_date DESC);
CREATE UNIQUE INDEX ON einvoices (irn) WHERE irn IS NOT NULL;

ALTER TABLE einvoice_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE einvoice_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON einvoice_settings
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

ALTER TABLE einvoices ENABLE ROW LEVEL SECURITY;
ALTER TABLE einvoices FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON einvoices
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON einvoices AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON einvoice_settings, einvoices TO erp_app;

-- +goose Down
DROP TABLE einvoices;
DROP TABLE einvoice_settings;
ALTER TABLE branches DROP COLUMN gstin;
