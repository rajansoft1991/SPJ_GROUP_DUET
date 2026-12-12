-- +goose Up
-- Professional tax by state, and TDS on salary worked out from the income-tax slabs.
--
-- Professional tax now has one rule per state (pt_rules), and each employee pays by the rule of the
-- state their branch is in. A rule's slabs go either by the month's earned gross (Maharashtra) or
-- by the yearly salary (Jharkhand, Bihar), and a yearly amount is taken in equal monthly parts or
-- all in one chosen month. Until the settings are saved again, pt_rules is null and the rules are
-- the built-in ones for Jharkhand and Bihar plus the state and slabs saved before (pt_state,
-- pt_slabs), which stay only for that.
--
-- TDS on salary: an employee is under the new regime, the old regime with the yearly deductions
-- they declared, or a fixed monthly amount (as before). For the two regimes each payroll run
-- estimates the year's tax on the salary paid so far in the financial year, this month's and the
-- months left, and deducts what is left to pay spread over the months left. Salary and TDS from a
-- previous employer count in the financial year the employee joined in. Employees who had a fixed
-- monthly TDS keep it.

ALTER TABLE payroll_settings ADD COLUMN pt_rules jsonb;

ALTER TABLE employees
  ADD COLUMN tds_regime text NOT NULL DEFAULT 'new' CHECK (tds_regime IN ('new', 'old', 'fixed')),
  ADD COLUMN old_regime_deductions numeric(18,2) NOT NULL DEFAULT 0 CHECK (old_regime_deductions >= 0), -- yearly: 80C, 80D, HRA exemption
  ADD COLUMN prev_employer_salary numeric(18,2) NOT NULL DEFAULT 0 CHECK (prev_employer_salary >= 0),
  ADD COLUMN prev_employer_tds numeric(18,2) NOT NULL DEFAULT 0 CHECK (prev_employer_tds >= 0);
UPDATE employees SET tds_regime = 'fixed' WHERE monthly_tds > 0;

ALTER TABLE payslips
  ADD COLUMN pt_state text NOT NULL DEFAULT '',   -- the state code whose rule applied, '' when none
  ADD COLUMN tax_calc jsonb;                      -- how TDS was worked out, for the payslip

-- +goose Down
ALTER TABLE payslips DROP COLUMN tax_calc, DROP COLUMN pt_state;
ALTER TABLE employees DROP COLUMN prev_employer_tds, DROP COLUMN prev_employer_salary, DROP COLUMN old_regime_deductions,
  DROP COLUMN tds_regime;
ALTER TABLE payroll_settings DROP COLUMN pt_rules;
