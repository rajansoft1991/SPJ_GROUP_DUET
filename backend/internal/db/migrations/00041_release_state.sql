-- F09: schema migrations and historical backfills run only from the release command
-- (api -release, or -setup on a new database), never from ordinary API start-up.
--
-- release_state records which historical backfills a release has finished, so an ordinary start
-- can tell whether the database is ready for this build without changing anything itself.
-- release_log keeps one row for every release run that got as far as this table: when it ran,
-- the schema version before and after, how many migrations it applied, the backfill version it
-- finished and the name of the safety backup it took first.

-- +goose Up
CREATE TABLE release_state (
  step            text PRIMARY KEY CHECK (step ~ '^[a-z_]{2,40}$'),
  version         int NOT NULL CHECK (version >= 1),
  schema_version  bigint NOT NULL,
  done_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE release_log (
  id                bigserial PRIMARY KEY,
  started_at        timestamptz NOT NULL,
  finished_at       timestamptz NOT NULL DEFAULT now(),
  from_version      bigint NOT NULL,
  to_version        bigint NOT NULL,
  migrations        int NOT NULL CHECK (migrations >= 0),
  backfill_version  int NOT NULL,
  safety_backup     text,
  note              text NOT NULL DEFAULT ''
);

-- +goose Down
DROP TABLE release_log;
DROP TABLE release_state;
