-- +goose Up
-- Company email, SMS and WhatsApp setup. Secrets are sealed by the application and never
-- returned. SMS and WhatsApp are stored for later billing and payment messages; this
-- migration does not send them.
CREATE TABLE company_channel_settings (
  company_id              uuid PRIMARY KEY REFERENCES companies(id),
  email_enabled           boolean NOT NULL DEFAULT false,
  email_host              text NOT NULL DEFAULT '',
  email_port              int NOT NULL DEFAULT 587 CHECK (email_port BETWEEN 1 AND 65535),
  email_user              text NOT NULL DEFAULT '',
  email_from              text NOT NULL DEFAULT '',
  email_password_sealed   bytea,
  sms_enabled             boolean NOT NULL DEFAULT false,
  sms_provider            text NOT NULL DEFAULT '',
  sms_sender              text NOT NULL DEFAULT '',
  sms_api_url             text NOT NULL DEFAULT '',
  sms_api_key_sealed      bytea,
  whatsapp_enabled        boolean NOT NULL DEFAULT false,
  whatsapp_provider       text NOT NULL DEFAULT '',
  whatsapp_phone_id       text NOT NULL DEFAULT '',
  whatsapp_api_url        text NOT NULL DEFAULT '',
  whatsapp_token_sealed   bytea,
  updated_by              uuid REFERENCES users(id),
  updated_at              timestamptz NOT NULL DEFAULT now()
);

ALTER TABLE company_channel_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE company_channel_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON company_channel_settings
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE ON company_channel_settings TO erp_app;

-- +goose Down
DROP TABLE company_channel_settings;
