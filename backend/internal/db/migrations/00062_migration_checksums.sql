-- F37: record the SHA-256 of each applied migration. The application refuses a later
-- migrate when a stored checksum no longer matches the file in this build. Existing
-- migration files are not rewritten. Recovery of an irreversible step is restore from
-- backup, not an automatic repair.

-- +goose Up
CREATE TABLE migration_checksums (
  version_id  bigint PRIMARY KEY,
  filename    text NOT NULL,
  sha256      text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
  recorded_at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE migration_checksums;
