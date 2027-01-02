-- Moving Pump MP-18 (Round 7): a posted delivery's correction is one operation with its own key. The
-- record is written in the same transaction as the line, the shift's version step and the audit, so a
-- retry of the same correction answers the first result once, and the same key with another payload
-- or another operator is refused.
-- +goose Up
CREATE TABLE mpump_line_corrections (
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  request_key  uuid NOT NULL,
  line_id      uuid NOT NULL,
  shift_id     uuid NOT NULL,
  round        int NOT NULL CHECK (round > 0),
  actor        uuid NOT NULL REFERENCES users(id),
  payload_hash text NOT NULL CHECK (char_length(payload_hash) = 64),
  result       jsonb NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, request_key),
  FOREIGN KEY (company_id, shift_id) REFERENCES mpump_shifts (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX mpump_line_corrections_line ON mpump_line_corrections (line_id);

ALTER TABLE mpump_line_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE mpump_line_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON mpump_line_corrections
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON mpump_line_corrections AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON mpump_line_corrections TO erp_app;

-- +goose Down
DROP TABLE mpump_line_corrections;
