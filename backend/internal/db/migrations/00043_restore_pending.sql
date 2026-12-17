-- R2-3 (F11): a restore that has replaced the database but whose release has not finished yet.
-- The in-app restore writes a row in the same transaction as the restored data, and
-- deploy/restore-db.sh writes one into the restored copy before it takes the live name; only a
-- release that finishes on that database deletes it. While a row is here the API does not start
-- and turns business requests away, also after a restart. The runtime login and erp_app may only
-- read it. A backup older than this migration gets the table from the restore itself, so it is
-- created only when missing.

-- +goose Up
CREATE TABLE IF NOT EXISTS restore_pending (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  backup      text NOT NULL,
  restored_at timestamptz NOT NULL DEFAULT now()
);
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON restore_pending FROM erp_app;

-- +goose Down
DROP TABLE IF EXISTS restore_pending;
