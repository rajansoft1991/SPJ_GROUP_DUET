-- Photos and papers for a party or an employee. Each file is at most 100 KB. Raw Aadhaar is not stored.
-- +goose Up
CREATE TABLE identity_attachments (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id      uuid NOT NULL REFERENCES company_groups(id),
  company_id    uuid REFERENCES companies(id),
  owner_kind    text NOT NULL CHECK (owner_kind IN ('party', 'employee')),
  owner_id      uuid NOT NULL,
  file_name     text NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 80),
  content_type  text NOT NULL CHECK (content_type IN ('image/jpeg', 'image/png', 'application/pdf')),
  byte_size     int NOT NULL CHECK (byte_size BETWEEN 1 AND 102400),
  content       bytea NOT NULL,
  expires_at    timestamptz NOT NULL,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  CHECK ((owner_kind = 'party' AND company_id IS NULL) OR (owner_kind = 'employee' AND company_id IS NOT NULL)),
  CHECK (octet_length(content) = byte_size)
);
CREATE INDEX identity_attachments_owner ON identity_attachments (owner_kind, owner_id, created_at DESC);

ALTER TABLE identity_attachments ENABLE ROW LEVEL SECURITY;
ALTER TABLE identity_attachments FORCE ROW LEVEL SECURITY;
CREATE POLICY identity_attachment_scope ON identity_attachments
  USING (
    (owner_kind = 'party' AND group_id IN (
      SELECT c.group_id FROM companies c
       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
    OR (owner_kind = 'employee' AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  )
  WITH CHECK (
    (owner_kind = 'party' AND group_id IN (
      SELECT c.group_id FROM companies c
       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
    OR (owner_kind = 'employee' AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  );
GRANT SELECT, INSERT ON identity_attachments TO erp_app;

-- +goose Down
DROP TABLE identity_attachments;
