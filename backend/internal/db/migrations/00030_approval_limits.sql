-- +goose Up
-- Approval limits: a role that may approve a document can be held to an amount. A user may then
-- approve a document only up to the highest limit among the roles that let them approve it there;
-- a role with no limit for the screen, an allow exception or super admin means no limit.

CREATE TABLE role_approval_limits (
  role_id      uuid NOT NULL REFERENCES roles(id) ON DELETE CASCADE,
  resource_id  int  NOT NULL REFERENCES resources(id) ON DELETE CASCADE,
  max_amount   numeric(18,2) NOT NULL CHECK (max_amount >= 0),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (role_id, resource_id)
);

GRANT SELECT, INSERT, UPDATE, DELETE ON role_approval_limits TO erp_app;

-- +goose Down
DROP TABLE role_approval_limits;
