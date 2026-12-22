-- +goose Up
-- A repeated request is identified by its key. The hash is the body of the first request, so a
-- later request with the same key and a different body is refused instead of being treated as
-- the first document.
CREATE TABLE request_keys (
  company_id    uuid NOT NULL REFERENCES companies(id),
  key           uuid NOT NULL,
  payload_hash  text NOT NULL,
  result        text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, key)
);
ALTER TABLE request_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE request_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON request_keys
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON request_keys TO erp_app;

-- +goose Down
DROP TABLE request_keys;
