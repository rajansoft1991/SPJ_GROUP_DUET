-- Duet D3 (demo branch), Fuel station schema 3: the Dispenser master. A dispenser is the pump unit
-- on the forecourt that holds one or more nozzles; a nozzle may sit on one dispenser. Nozzles made
-- before this keep no dispenser until one is set, and nothing that reads nozzles changes.
-- A new migration, so a database at schema 2 keeps everything it has and adds only this.
-- +goose Up
CREATE TABLE pump_dispensers (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  make        text CHECK (make IS NULL OR char_length(btrim(make)) BETWEEN 1 AND 80),
  serial_no   text CHECK (serial_no IS NULL OR char_length(btrim(serial_no)) BETWEEN 1 AND 40),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX pump_dispensers_code_key ON pump_dispensers (branch_id, upper(code));

ALTER TABLE pump_dispensers ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_dispensers FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_dispensers
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_dispensers AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_dispensers TO erp_app;

-- The dispenser a nozzle sits on: of the nozzle's own branch.
ALTER TABLE pump_nozzles ADD COLUMN dispenser_id uuid;
ALTER TABLE pump_nozzles ADD CONSTRAINT pump_nozzles_dispenser_fkey FOREIGN KEY (dispenser_id, branch_id) REFERENCES pump_dispensers (id, branch_id);
CREATE INDEX pump_nozzles_dispenser_idx ON pump_nozzles (dispenser_id) WHERE dispenser_id IS NOT NULL;

-- +goose Down
ALTER TABLE pump_nozzles DROP CONSTRAINT pump_nozzles_dispenser_fkey;
ALTER TABLE pump_nozzles DROP COLUMN dispenser_id;
DROP TABLE pump_dispensers;
