-- +goose Up
-- Documents sent by email from the server (a tax invoice as a PDF attachment today). One row per
-- email sent, so the document page can show when and to whom it went. The message text itself is
-- not kept; the audit log records the send as well.

CREATE TABLE document_emails (
  id          uuid PRIMARY KEY,
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES branches(id),
  doc_type    text NOT NULL,              -- sales.invoice
  doc_id      uuid NOT NULL,
  recipients  text[] NOT NULL,
  cc          text[] NOT NULL DEFAULT '{}',
  subject     text NOT NULL,
  sent_by     uuid NOT NULL REFERENCES users(id),
  sent_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON document_emails (company_id, doc_type, doc_id, sent_at DESC);

ALTER TABLE document_emails ENABLE ROW LEVEL SECURITY;
ALTER TABLE document_emails FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON document_emails
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON document_emails AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT ON document_emails TO erp_app;

-- +goose Down
DROP TABLE document_emails;
