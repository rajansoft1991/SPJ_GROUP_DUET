-- +goose Up
-- Bind a retry to the original operation. A request key returns the committed result
-- only when the document, party, branch and financial payload still match.

ALTER TABLE voucher_amendments
  ADD COLUMN payload_hash text,
  ADD COLUMN branch_id uuid,
  ADD COLUMN party_id uuid;

CREATE TABLE operation_keys (
  company_id   uuid NOT NULL REFERENCES companies(id),
  request_key  uuid NOT NULL,
  operation    text NOT NULL,
  target_id    uuid,
  branch_id    uuid,
  party_id     uuid,
  payload_hash text NOT NULL,
  result       jsonb NOT NULL DEFAULT '{}',
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, request_key)
);
ALTER TABLE operation_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE operation_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON operation_keys
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON operation_keys TO erp_app;

-- +goose Down
DROP TABLE IF EXISTS operation_keys;
ALTER TABLE voucher_amendments
  DROP COLUMN IF EXISTS party_id,
  DROP COLUMN IF EXISTS branch_id,
  DROP COLUMN IF EXISTS payload_hash;
