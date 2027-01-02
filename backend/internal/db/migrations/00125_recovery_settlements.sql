-- +goose Up
-- One other settlement of an employee recovery has its own identity, distinct from the charge source.
CREATE TABLE employee_recovery_settlements (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  charge_id       uuid NOT NULL REFERENCES employee_recovery_charges(id),
  settlement_ref  text NOT NULL CHECK (char_length(btrim(settlement_ref)) BETWEEN 3 AND 80),
  amount          numeric(18,2) NOT NULL CHECK (amount > 0),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, settlement_ref)
);
ALTER TABLE employee_recovery_settlements ENABLE ROW LEVEL SECURITY;
ALTER TABLE employee_recovery_settlements FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON employee_recovery_settlements
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON employee_recovery_settlements TO erp_app;

-- +goose Down
DROP TABLE IF EXISTS employee_recovery_settlements;
