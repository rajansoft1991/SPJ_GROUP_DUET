-- +goose Up
-- Employee shortage recovery (C-PAY-1). An approved named shortage is charged to one employee
-- by employee id and a unique source reference. Payroll may recover part of the open balance.
-- A name, an unapproved difference or a stock shortage is not charged here.
ALTER TABLE payslips ADD COLUMN recovery_deduction numeric(18,2) NOT NULL DEFAULT 0 CHECK (recovery_deduction >= 0);

CREATE TABLE employee_recovery_charges (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  employee_id     uuid NOT NULL REFERENCES employees(id),
  source_ref      text NOT NULL CHECK (char_length(btrim(source_ref)) BETWEEN 3 AND 80),
  kind            text NOT NULL CHECK (kind IN ('shortage', 'handover')),
  amount          numeric(18,2) NOT NULL CHECK (amount > 0),
  approved        boolean NOT NULL DEFAULT false,
  recovered       numeric(18,2) NOT NULL DEFAULT 0 CHECK (recovered >= 0),
  settled_other   numeric(18,2) NOT NULL DEFAULT 0 CHECK (settled_other >= 0),
  created_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, source_ref),
  CHECK (recovered + settled_other <= amount)
);
CREATE INDEX ON employee_recovery_charges (company_id, employee_id);

CREATE TABLE payroll_recovery_lines (
  run_id       uuid NOT NULL REFERENCES payroll_runs(id),
  charge_id    uuid NOT NULL REFERENCES employee_recovery_charges(id),
  company_id   uuid NOT NULL REFERENCES companies(id),
  employee_id  uuid NOT NULL REFERENCES employees(id),
  amount       numeric(18,2) NOT NULL CHECK (amount > 0),
  PRIMARY KEY (run_id, charge_id)
);

ALTER TABLE employee_recovery_charges ENABLE ROW LEVEL SECURITY;
ALTER TABLE employee_recovery_charges FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON employee_recovery_charges
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE payroll_recovery_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE payroll_recovery_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON payroll_recovery_lines
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON employee_recovery_charges TO erp_app;
GRANT SELECT, INSERT, DELETE ON payroll_recovery_lines TO erp_app;

-- +goose Down
DROP TABLE IF EXISTS payroll_recovery_lines;
DROP TABLE IF EXISTS employee_recovery_charges;
ALTER TABLE payslips DROP COLUMN IF EXISTS recovery_deduction;
