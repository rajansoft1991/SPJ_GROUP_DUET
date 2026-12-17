-- F10: erp_app is the role every company transaction switches to. Migration 00005 granted it
-- SELECT, INSERT, UPDATE and DELETE on every table, and later tables inherited that by default,
-- which included the schema history, the release records and the audit trail. The serving API
-- never writes the schema history or the release records (only the release command does, as the
-- schema owner), and it only adds to the audit trail. Take back what erp_app never needs, so a
-- company transaction cannot rewrite them either.

-- +goose Up
REVOKE INSERT, UPDATE, DELETE, TRUNCATE ON goose_db_version, release_state, release_log FROM erp_app;
REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM erp_app;

-- +goose Down
GRANT SELECT, INSERT, UPDATE, DELETE ON goose_db_version, release_state, release_log, audit_log TO erp_app;
