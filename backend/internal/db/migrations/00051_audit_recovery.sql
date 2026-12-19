-- +goose Up
-- Existing append-only rows stay intact. Older writers supplied no reliable
-- result before 48. The reader recognises known failures and labels uncertainty.
ALTER TABLE audit_log ADD COLUMN spool_id uuid UNIQUE, ADD COLUMN recorded_outcome boolean;
ALTER TABLE audit_log ALTER COLUMN recorded_outcome SET DEFAULT true;
CREATE UNIQUE INDEX audit_one_closure ON audit_log(entity_id)
  WHERE action='incident.closed' AND result='success';
CREATE FUNCTION audit_export_action(name text) RETURNS boolean LANGUAGE sql IMMUTABLE AS
  'SELECT name IN (''reports.exported'', ''backup.downloaded'', ''sales.invoice_pdf'') OR right(name,9) = ''_exported'' OR right(name,8) = ''_printed''';
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_incident() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  k text;
  until timestamptz;
BEGIN
  IF NEW.action IN ('auth.login_failed','auth.mfa_failed') AND COALESCE((NEW.details->>'failed_logins')::int, 0) >= 5 THEN
    k := 'account_locked';
  ELSIF NEW.action = 'auth.refresh_token_reuse' THEN
    k := 'token_reuse';
  ELSIF NEW.action = 'auth.mfa_emergency_reset' THEN
    k := 'mfa_emergency_reset';
  ELSIF NEW.result='success' AND NEW.action IN ('access.overrides_saved','access.user_invited','access.grant_created', 'access.grant_revoked', 'role.permissions_saved',
                       'role.approval_limits_saved', 'role.own_records_saved') THEN
    k := 'privilege_change';
  ELSIF NEW.result='success' AND audit_export_action(NEW.action) AND NOT (NEW.details ? 'reconciled') AND NEW.user_id IS NOT NULL
        AND (SELECT count(*) FROM audit_log a
              WHERE a.user_id = NEW.user_id AND a.result='success' AND audit_export_action(a.action) AND NOT (a.details ? 'reconciled')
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

-- +goose Down
-- Disposable test databases only. Prevent loss of any replay or incident evidence.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS(SELECT FROM audit_log WHERE spool_id IS NOT NULL OR action='incident.closed') OR EXISTS(SELECT FROM security_incidents)
 THEN RAISE EXCEPTION 'preserve audit evidence and use a forward repair'; END IF;
END $$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION audit_log_incident() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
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

DROP FUNCTION audit_export_action(text);
DROP INDEX audit_one_closure;
ALTER TABLE audit_log DROP COLUMN spool_id, DROP COLUMN recorded_outcome;
