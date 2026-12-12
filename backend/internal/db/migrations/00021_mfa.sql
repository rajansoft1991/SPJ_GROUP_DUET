-- +goose Up
-- Two-step sign-in with an authenticator app (TOTP), recovery codes, and a per-user rule
-- that an administrator can set. users.mfa_secret (from 00001) holds the encrypted secret.
ALTER TABLE users
  ADD COLUMN mfa_enabled_at     timestamptz,
  ADD COLUMN mfa_pending_secret bytea,        -- encrypted; set while the user is scanning the code
  ADD COLUMN mfa_last_step      bigint,       -- last accepted 30-second step, so a code works once
  ADD COLUMN mfa_required       boolean NOT NULL DEFAULT false;

-- One-time recovery codes, stored only as SHA-256 hashes.
CREATE TABLE mfa_recovery_codes (
  id          bigserial PRIMARY KEY,
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash   bytea NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  used_at     timestamptz
);
CREATE INDEX mfa_recovery_codes_user ON mfa_recovery_codes (user_id) WHERE used_at IS NULL;

-- The step between a correct password and a correct code. The token is stored only as a hash.
CREATE TABLE mfa_challenges (
  id          uuid PRIMARY KEY,
  user_id     uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash  bytea NOT NULL UNIQUE,
  attempts    int NOT NULL DEFAULT 0,
  ip          inet,
  created_at  timestamptz NOT NULL DEFAULT now(),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz
);
CREATE INDEX mfa_challenges_user ON mfa_challenges (user_id, created_at DESC);

-- +goose Down
DROP TABLE mfa_challenges;
DROP TABLE mfa_recovery_codes;
ALTER TABLE users
  DROP COLUMN mfa_required,
  DROP COLUMN mfa_last_step,
  DROP COLUMN mfa_pending_secret,
  DROP COLUMN mfa_enabled_at;
