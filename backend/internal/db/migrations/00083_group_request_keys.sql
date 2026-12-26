-- +goose Up
-- A group Party is one record for every company of the group. Its request key is kept
-- on the group, so a retry through another company of the same group returns the first party.
-- Company-owned masters keep their keys on request_keys.
CREATE TABLE group_request_keys (
  group_id      uuid NOT NULL REFERENCES company_groups(id),
  key           uuid NOT NULL,
  payload_hash  text NOT NULL,
  result        text,
  created_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (group_id, key)
);
ALTER TABLE group_request_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE group_request_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON group_request_keys
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON group_request_keys TO erp_app;

-- +goose Down
DROP TABLE group_request_keys;
