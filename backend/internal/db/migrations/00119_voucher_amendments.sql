-- +goose Up
-- In-place correction of a posted voucher (C-AMEND-1). The original id, number, date and
-- party stay. Each correction keeps the before and after figures, the reason, the actor
-- and the caller's request identity so a retry does not amend twice.
CREATE TABLE voucher_amendments (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  doc_type      text NOT NULL CHECK (doc_type IN ('sales.invoice', 'finance.payment', 'journal')),
  doc_id        uuid NOT NULL,
  request_key   uuid NOT NULL,
  expected_version int NOT NULL,
  reason        text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  shift_ref     text,
  round_ref     text,
  before_doc    jsonb NOT NULL,
  after_doc     jsonb NOT NULL,
  amended_by    uuid NOT NULL REFERENCES users(id),
  amended_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, request_key)
);
CREATE INDEX ON voucher_amendments (company_id, doc_type, doc_id, amended_at);
ALTER TABLE voucher_amendments ENABLE ROW LEVEL SECURITY;
ALTER TABLE voucher_amendments FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON voucher_amendments
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON voucher_amendments TO erp_app;

-- +goose Down
DROP TABLE IF EXISTS voucher_amendments;
