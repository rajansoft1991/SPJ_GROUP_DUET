-- Linked intercompany references. Each company confirms its own side. Nothing posts the other
-- company's books, stock or bank. A retry returns the same pair.
-- +goose Up
CREATE TABLE intercompany_pairs (
  id               uuid PRIMARY KEY,
  group_id         uuid NOT NULL REFERENCES company_groups(id),
  source_company_id uuid NOT NULL REFERENCES companies(id),
  target_company_id uuid NOT NULL REFERENCES companies(id),
  source_ref       text,
  target_ref       text,
  status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'matched')),
  idempotency_key  uuid NOT NULL,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  CHECK (source_company_id <> target_company_id),
  UNIQUE (group_id, idempotency_key)
);

ALTER TABLE intercompany_pairs ENABLE ROW LEVEL SECURITY;
ALTER TABLE intercompany_pairs FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON intercompany_pairs
  USING (
    source_company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])
    OR target_company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])
  )
  WITH CHECK (
    source_company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])
    OR target_company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])
  );
GRANT SELECT, INSERT, UPDATE ON intercompany_pairs TO erp_app;

-- +goose Down
DROP TABLE intercompany_pairs;
