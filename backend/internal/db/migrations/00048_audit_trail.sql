-- B05 F27 (docs/F27_AUDIT.md): the audit trail records the request it came from and its result,
-- cannot be changed or deleted by anyone (existing entries are kept as they are), and some events
-- open a security incident that the API mails to the super admins.

-- +goose Up
ALTER TABLE audit_log
  ADD COLUMN request_id text,
  ADD COLUMN result text NOT NULL DEFAULT 'success' CHECK (result IN ('success', 'failed', 'refused'));
CREATE INDEX audit_log_request ON audit_log (request_id) WHERE request_id IS NOT NULL;

-- +goose StatementBegin
CREATE FUNCTION audit_log_append_only() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'the audit trail cannot be changed or deleted (% refused)', TG_OP
    USING ERRCODE = 'insufficient_privilege';
END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_log_no_change BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_log_append_only();
CREATE TRIGGER audit_log_no_truncate BEFORE TRUNCATE ON audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION audit_log_append_only();

CREATE TABLE security_incidents (
  id               bigserial PRIMARY KEY,
  at               timestamptz NOT NULL DEFAULT now(),
  kind             text NOT NULL,       -- account_locked, token_reuse, mfa_emergency_reset, privilege_change, export_burst
  user_id          uuid,
  company_id       uuid,
  audit_id         bigint,
  details          jsonb NOT NULL DEFAULT '{}',
  restricted_until timestamptz,         -- a temporary restriction, never a permanent lock
  notified_at      timestamptz
);
CREATE INDEX security_incidents_unsent ON security_incidents (id) WHERE notified_at IS NULL;
CREATE INDEX security_incidents_user ON security_incidents (user_id, kind, at DESC);

-- Exports of one user within ten minutes that open an export_burst incident; while it lasts
-- (fifteen minutes) that user's exports and downloads are refused.
-- +goose StatementBegin
CREATE FUNCTION audit_log_incident() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  k text;
  until timestamptz;
BEGIN
  IF NEW.action = 'auth.login_failed' AND COALESCE((NEW.details->>'failed_logins')::int, 0) >= 5 THEN
    k := 'account_locked';
  ELSIF NEW.action = 'auth.refresh_token_reuse' THEN
    k := 'token_reuse';
  ELSIF NEW.action = 'auth.mfa_emergency_reset' THEN
    k := 'mfa_emergency_reset';
  ELSIF NEW.action IN ('access.grant_created', 'access.grant_revoked', 'role.permissions_saved',
                       'role.approval_limits_saved', 'role.own_records_saved') THEN
    k := 'privilege_change';
  ELSIF NEW.action IN ('reports.exported', 'backup.downloaded') AND NEW.user_id IS NOT NULL
        AND (SELECT count(*) FROM audit_log a
              WHERE a.user_id = NEW.user_id AND a.action IN ('reports.exported', 'backup.downloaded')
                AND a.at > now() - interval '10 minutes') >= 20
        AND NOT EXISTS (SELECT 1 FROM security_incidents s
                         WHERE s.user_id = NEW.user_id AND s.kind = 'export_burst' AND s.restricted_until > now()) THEN
    k := 'export_burst';
    until := now() + interval '15 minutes';
  ELSE
    RETURN NULL;
  END IF;
  INSERT INTO security_incidents (kind, user_id, company_id, audit_id, details, restricted_until)
  VALUES (k, NEW.user_id, NEW.company_id, NEW.id,
          jsonb_build_object('action', NEW.action, 'entity', NEW.entity, 'entityId', NEW.entity_id), until);
  RETURN NULL;
END $$;
-- +goose StatementEnd
CREATE TRIGGER audit_log_incident AFTER INSERT ON audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_log_incident();

-- +goose Down
DROP TRIGGER audit_log_incident ON audit_log;
DROP FUNCTION audit_log_incident();
DROP TABLE security_incidents;
DROP TRIGGER audit_log_no_truncate ON audit_log;
DROP TRIGGER audit_log_no_change ON audit_log;
DROP FUNCTION audit_log_append_only();
DROP INDEX audit_log_request;
ALTER TABLE audit_log DROP COLUMN result, DROP COLUMN request_id;
