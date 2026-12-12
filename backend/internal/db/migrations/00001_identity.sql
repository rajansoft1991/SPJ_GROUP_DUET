-- +goose Up
CREATE EXTENSION IF NOT EXISTS citext;

CREATE TABLE users (
  id                   uuid PRIMARY KEY,
  email                citext UNIQUE NOT NULL,
  phone                text,
  full_name            text NOT NULL,
  password_hash        text NOT NULL,                 -- argon2id
  password_changed_at  timestamptz NOT NULL DEFAULT now(),
  must_change_password boolean NOT NULL DEFAULT false, -- set for new users and admin resets
  is_super_admin       boolean NOT NULL DEFAULT false,
  status               text NOT NULL DEFAULT 'active'
                       CHECK (status IN ('active','locked','disabled')),
  mfa_secret           bytea,                         -- encrypted
  failed_logins        int NOT NULL DEFAULT 0,
  locked_until         timestamptz,
  default_company_id   uuid,                          -- checked against grants at login
  perm_version         bigint NOT NULL DEFAULT 1,     -- bumped on any grant change; refreshes caches
  preferences          jsonb NOT NULL DEFAULT '{}',   -- UI theme, accent, menu layout
  last_login_at        timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now()
);

-- One row per signed-in device. The refresh token is stored only as a SHA-256 hash
-- and rotated on every refresh; presenting the previous token again revokes the session.
CREATE TABLE sessions (
  id             uuid PRIMARY KEY,
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  refresh_hash   bytea NOT NULL UNIQUE,
  previous_hash  bytea,
  user_agent     text,
  ip             inet,
  created_at     timestamptz NOT NULL DEFAULT now(),
  last_used_at   timestamptz NOT NULL DEFAULT now(),
  expires_at     timestamptz NOT NULL,
  revoked_at     timestamptz
);
CREATE INDEX sessions_user_active ON sessions (user_id) WHERE revoked_at IS NULL;
CREATE INDEX sessions_previous_hash ON sessions (previous_hash) WHERE previous_hash IS NOT NULL;

-- Reset and invite links. Only the hash is stored; tokens are single use.
CREATE TABLE password_reset_tokens (
  id            uuid PRIMARY KEY,
  user_id       uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  token_hash    bytea NOT NULL UNIQUE,
  purpose       text NOT NULL CHECK (purpose IN ('reset','invite')),
  requested_ip  inet,
  created_at    timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz NOT NULL,
  used_at       timestamptz
);
CREATE INDEX password_reset_tokens_user ON password_reset_tokens (user_id, created_at DESC);

-- The last passwords of each user, to block reuse.
CREATE TABLE password_history (
  id             bigserial PRIMARY KEY,
  user_id        uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  password_hash  text NOT NULL,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX password_history_user ON password_history (user_id, created_at DESC);

CREATE TABLE audit_log (
  id          bigserial PRIMARY KEY,
  at          timestamptz NOT NULL DEFAULT now(),
  user_id     uuid,
  company_id  uuid,
  branch_id   uuid,
  action      text NOT NULL,           -- auth.login, auth.password_reset, grant.create, ...
  entity      text,
  entity_id   text,
  ip          inet,
  user_agent  text,
  details     jsonb NOT NULL DEFAULT '{}'
);
CREATE INDEX audit_log_user ON audit_log (user_id, at DESC);
CREATE INDEX audit_log_company ON audit_log (company_id, at DESC);

-- +goose Down
DROP TABLE audit_log;
DROP TABLE password_history;
DROP TABLE password_reset_tokens;
DROP TABLE sessions;
DROP TABLE users;
