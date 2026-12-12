-- +goose Up
-- HR and payroll: employees, daily attendance, leave, payroll settings, monthly payroll runs and
-- their payslips.
--
-- An employee belongs to one branch. Salary is a fixed monthly structure (basic, HRA, special
-- allowance) with flags for PF, ESI and professional tax and a fixed monthly TDS amount; only users
-- who may see payroll runs see it. Attendance is one row per employee and day; a day with no row
-- counts as present. Approving a leave request marks its days as leave (paid or unpaid by its type).
--
-- A payroll run covers one branch and one month. It works out a payslip for every employee of the
-- branch who was employed in that month: earnings are prorated by paid days (days in the month less
-- absent days, half days and unpaid leave), then PF, ESI, professional tax and TDS are deducted
-- using the company's payroll settings. Approving a run numbers it (HO/PAY/2627/0001) and posts it
-- to Finance: salaries and the employer's contributions are expenses, and the net pay and each
-- deduction are owed until paid. Cancelling an approved run reverses that entry.

CREATE TABLE employees (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  branch_id       uuid NOT NULL REFERENCES branches(id),
  code            text NOT NULL,
  name            text NOT NULL,
  designation     text NOT NULL DEFAULT '',
  department      text NOT NULL DEFAULT '',
  phone           text NOT NULL DEFAULT '',
  email           text NOT NULL DEFAULT '',
  joining_date    date NOT NULL,
  leaving_date    date,
  pan             text NOT NULL DEFAULT '',
  uan             text NOT NULL DEFAULT '',        -- PF universal account number
  esi_no          text NOT NULL DEFAULT '',
  bank_name       text NOT NULL DEFAULT '',
  bank_account    text NOT NULL DEFAULT '',
  ifsc            text NOT NULL DEFAULT '',
  basic           numeric(18,2) NOT NULL DEFAULT 0 CHECK (basic >= 0),     -- monthly, full month
  hra             numeric(18,2) NOT NULL DEFAULT 0 CHECK (hra >= 0),
  special         numeric(18,2) NOT NULL DEFAULT 0 CHECK (special >= 0),
  pf_applicable   boolean NOT NULL DEFAULT true,
  esi_applicable  boolean NOT NULL DEFAULT true,
  pt_applicable   boolean NOT NULL DEFAULT true,
  monthly_tds     numeric(18,2) NOT NULL DEFAULT 0 CHECK (monthly_tds >= 0),
  created_by      uuid NOT NULL REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz,
  UNIQUE (company_id, code),
  CHECK (leaving_date IS NULL OR leaving_date >= joining_date)
);
CREATE INDEX ON employees (company_id, branch_id, name);

CREATE TABLE leave_types (
  id            uuid PRIMARY KEY,
  company_id    uuid NOT NULL REFERENCES companies(id),
  code          text NOT NULL,
  name          text NOT NULL,
  annual_quota  numeric(5,1) NOT NULL DEFAULT 0 CHECK (annual_quota >= 0),  -- days a calendar year; 0 = no limit
  paid          boolean NOT NULL DEFAULT true,
  is_active     boolean NOT NULL DEFAULT true,
  UNIQUE (company_id, code)
);

CREATE TABLE leave_requests (
  id             uuid PRIMARY KEY,
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL REFERENCES branches(id),
  employee_id    uuid NOT NULL REFERENCES employees(id),
  leave_type_id  uuid NOT NULL REFERENCES leave_types(id),
  from_date      date NOT NULL,
  to_date        date NOT NULL,
  half_day       boolean NOT NULL DEFAULT false,               -- one day only
  days           numeric(5,1) NOT NULL CHECK (days > 0),
  reason         text NOT NULL DEFAULT '',
  status         text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','cancelled')),
  decision_note  text NOT NULL DEFAULT '',
  created_by     uuid NOT NULL REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  decided_by     uuid REFERENCES users(id),
  decided_at     timestamptz,
  CHECK (to_date >= from_date),
  CHECK (NOT half_day OR from_date = to_date)
);
CREATE INDEX ON leave_requests (company_id, employee_id, from_date);

CREATE TABLE attendance (
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  employee_id       uuid NOT NULL REFERENCES employees(id),
  att_date          date NOT NULL,
  status            text NOT NULL CHECK (status IN ('present','absent','half_day','leave','unpaid_leave','holiday','weekly_off')),
  leave_request_id  uuid REFERENCES leave_requests(id),        -- set on days marked by an approved leave
  marked_by         uuid NOT NULL REFERENCES users(id),
  marked_at         timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (employee_id, att_date)
);
CREATE INDEX ON attendance (company_id, branch_id, att_date);

-- One row per company, made with the defaults below the first time it is read.
-- Percentages have two decimals; amounts are rupees. pt_slabs is a list of
-- {"upTo": rupees or null for the top slab, "amount": rupees, "february": rupees}, applied to the
-- month's earned gross; the defaults are Maharashtra's.
CREATE TABLE payroll_settings (
  company_id         uuid PRIMARY KEY REFERENCES companies(id),
  pf_employee_pct    numeric(5,2) NOT NULL DEFAULT 12,
  pf_employer_pct    numeric(5,2) NOT NULL DEFAULT 12,
  pf_wage_ceiling    numeric(18,2) NOT NULL DEFAULT 15000,   -- 0 = PF on the whole basic
  esi_employee_pct   numeric(5,2) NOT NULL DEFAULT 0.75,
  esi_employer_pct   numeric(5,2) NOT NULL DEFAULT 3.25,
  esi_wage_limit     numeric(18,2) NOT NULL DEFAULT 21000,   -- ESI applies when monthly gross is at most this
  pt_state           text NOT NULL DEFAULT 'Maharashtra',
  pt_slabs           jsonb NOT NULL DEFAULT '[{"upTo":"7500","amount":"0","february":"0"},{"upTo":"10000","amount":"175","february":"175"},{"upTo":null,"amount":"200","february":"300"}]',
  updated_by         uuid REFERENCES users(id),
  updated_at         timestamptz
);

CREATE TABLE payroll_runs (
  id                uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  run_no            text,                                -- given on approval
  period            date NOT NULL CHECK (extract(day FROM period) = 1),   -- first day of the month
  pay_date          date NOT NULL,                       -- the date the entry is posted on
  notes             text NOT NULL DEFAULT '',
  employees         int NOT NULL DEFAULT 0,
  gross             numeric(18,2) NOT NULL DEFAULT 0,
  deductions        numeric(18,2) NOT NULL DEFAULT 0,
  net               numeric(18,2) NOT NULL DEFAULT 0,
  employer_cost     numeric(18,2) NOT NULL DEFAULT 0,    -- employer PF and ESI
  status            text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','approved','cancelled')),
  version           int NOT NULL DEFAULT 1,
  created_by        uuid NOT NULL REFERENCES users(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid REFERENCES users(id),
  updated_at        timestamptz,
  approved_by       uuid REFERENCES users(id),
  approved_at       timestamptz,
  cancelled_by      uuid REFERENCES users(id),
  cancelled_at      timestamptz,
  cancel_reason     text,
  UNIQUE (company_id, run_no)
);
CREATE UNIQUE INDEX payroll_runs_one_per_month ON payroll_runs (company_id, branch_id, period) WHERE status <> 'cancelled';

CREATE TABLE payslips (
  run_id            uuid NOT NULL REFERENCES payroll_runs(id) ON DELETE CASCADE,
  employee_id       uuid NOT NULL REFERENCES employees(id),
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL REFERENCES branches(id),
  employee          jsonb NOT NULL,                      -- code, name, designation, PAN, UAN, bank, as at the run
  days_in_month     int NOT NULL,
  employed_days     numeric(5,1) NOT NULL,
  lop_days          numeric(5,1) NOT NULL,               -- absent, half days and unpaid leave
  paid_days         numeric(5,1) NOT NULL,
  basic             numeric(18,2) NOT NULL,
  hra               numeric(18,2) NOT NULL,
  special           numeric(18,2) NOT NULL,
  other_earnings    numeric(18,2) NOT NULL DEFAULT 0,    -- typed in the draft: bonus, arrears
  gross             numeric(18,2) NOT NULL,
  pf_employee       numeric(18,2) NOT NULL,
  esi_employee      numeric(18,2) NOT NULL,
  pt                numeric(18,2) NOT NULL,
  tds               numeric(18,2) NOT NULL,
  other_deductions  numeric(18,2) NOT NULL DEFAULT 0,    -- typed in the draft: advance recovery
  total_deductions  numeric(18,2) NOT NULL,
  net               numeric(18,2) NOT NULL,
  pf_employer       numeric(18,2) NOT NULL,
  esi_employer      numeric(18,2) NOT NULL,
  print_count       int NOT NULL DEFAULT 0,
  PRIMARY KEY (run_id, employee_id)
);
CREATE INDEX ON payslips (company_id, employee_id);

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run'));

-- The standard chart already has 5210 Salaries and wages; payroll posts to it, so it gets a key.
UPDATE accounts a SET system_key = 'salaries'
 WHERE a.code = '5210' AND a.system_key IS NULL AND a.name = 'Salaries and wages'
   AND NOT EXISTS (SELECT 1 FROM accounts x WHERE x.company_id = a.company_id AND x.system_key = 'salaries');

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['employees','leave_types','leave_requests','attendance','payroll_settings','payroll_runs','payslips'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['employees','leave_requests','attendance','payroll_runs','payslips'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
             OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON employees, leave_types, leave_requests, attendance, payroll_settings,
  payroll_runs, payslips TO erp_app;

-- +goose Down
DELETE FROM journal_lines WHERE entry_id IN (SELECT id FROM journal_entries WHERE source = 'payroll.run');
DELETE FROM journal_entries WHERE source = 'payroll.run' AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source = 'payroll.run';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt'));
UPDATE accounts SET system_key = NULL WHERE system_key = 'salaries' AND code = '5210';
DROP TABLE payslips, payroll_runs, payroll_settings, attendance, leave_requests, leave_types, employees;
