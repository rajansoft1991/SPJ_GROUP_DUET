-- CODE-LOCK-01 correction round 1: a record that this group is the demo organisation, written
-- by the demo seed in the same transaction that creates the demo group. The demo top-up acts only
-- on a group with this record, or on a demo seeded before this migration that matches the full
-- demo fingerprint (internal/seed demoGroup). A group code alone is never evidence: an ordinary
-- group may have the code SPJG or, from an older setup, SPJ. No row is added for existing
-- databases (no backfill). The runtime login may only read it. The statements can run again on a
-- database that already has the table (release re-run after a lost version row, F11).

-- +goose Up
CREATE TABLE IF NOT EXISTS demo_installations (
  group_id  uuid PRIMARY KEY REFERENCES company_groups(id),
  seeded_at timestamptz NOT NULL DEFAULT now()
);
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON demo_installations FROM erp_app;

-- +goose Down
DROP TABLE IF EXISTS demo_installations;
