-- Fixed Pump Correction Mode rework (Rajan's prompt of 31 Dec 2026, after a second inspection of the old
-- ERP with a shift opened in Correction Mode). Forward only: rows saved under schema 4 keep their
-- values, and new rules on old rows are added NOT VALID so those rows stay as they are.
--
--   * A closed shift can be reopened for correction (status correction): what its close posted is
--     reversed, it is edited like an open shift, and it closes again under a new correction round.
--     Each round is recorded with its reason, who and when, and the totals before and after.
--   * Declared totals: the four totals the old ERP let a corrector type are kept as declared figures
--     with a reason; the shift closes only when they meet the calculated ones.
--   * Pump staff roles: which employees are a branch's day managers, supervisors, DSMs and drivers,
--     for the person categories of the shift screens.
--   * Transaction modes: the branch MOP list also holds adjustment modes (to an income or expense
--     account) and allocation modes (shown from their own screens, never typed as a tender), and says
--     which modes may take a receipt or a payment.
--   * Four rate types on every fuel line (day rate, rate rounded up, rate rounded down, manual).
--   * Person categories on credit sales, shortages, receipts, payments and Apna Card Reconcile.
--   * Expense heads and their particulars, each with its expense account.
--   * Net Loading lines: a fleet card sale's loading as the oil company records it, linked to the sale.

-- +goose Up
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed', 'reversed', 'correction'));
ALTER TABLE pump_shifts ADD COLUMN correction_round int NOT NULL DEFAULT 0 CHECK (correction_round >= 0);

CREATE TABLE pump_shift_corrections (
  id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id uuid NOT NULL,
  shift_id   uuid NOT NULL,
  round      int NOT NULL CHECK (round > 0),
  reason     text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 250),
  before     jsonb NOT NULL,   -- the shift's totals and posted vouchers when it was reopened
  after      jsonb,            -- its totals and vouchers when it closed again
  opened_by  uuid NOT NULL REFERENCES users(id),
  opened_at  timestamptz NOT NULL DEFAULT now(),
  closed_by  uuid REFERENCES users(id),
  closed_at  timestamptz,
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id),
  UNIQUE (shift_id, round),
  CHECK ((closed_at IS NULL) = (closed_by IS NULL) AND (closed_at IS NULL) = (after IS NULL))
);

CREATE TABLE pump_shift_declared (
  company_id uuid NOT NULL,
  shift_id   uuid NOT NULL,
  field      text NOT NULL CHECK (field IN ('nozzle_sale', 'cash_loading', 'dues_receipt', 'payment_made')),
  amount     numeric(14,2) NOT NULL CHECK (amount >= 0),
  reason     text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 250),
  set_by     uuid NOT NULL REFERENCES users(id),
  set_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (shift_id, field),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);

CREATE TABLE pump_staff_roles (
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  employee_id uuid NOT NULL REFERENCES employees(id),
  role        text NOT NULL CHECK (role IN ('manager', 'supervisor', 'dsm', 'driver')),
  set_by      uuid REFERENCES users(id),
  set_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (branch_id, employee_id, role),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE pump_expense_items (
  id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id uuid NOT NULL REFERENCES companies(id),
  head       text NOT NULL CHECK (char_length(btrim(head)) BETWEEN 1 AND 60),
  particular text NOT NULL CHECK (char_length(btrim(particular)) BETWEEN 1 AND 60),
  account_id uuid NOT NULL REFERENCES accounts(id),
  active     boolean NOT NULL DEFAULT true,
  updated_by uuid REFERENCES users(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX pump_expense_items_name ON pump_expense_items (company_id, lower(btrim(head)), lower(btrim(particular)));

-- Transaction modes.
ALTER TABLE pump_mops DROP CONSTRAINT pump_mops_kind_check;
ALTER TABLE pump_mops ADD CONSTRAINT pump_mops_kind_check CHECK (kind IN ('cash', 'upi', 'card', 'fleet', 'account', 'adjustment', 'allocation'));
ALTER TABLE pump_mops
  ADD COLUMN source  text CHECK (source IS NULL OR source IN ('credit', 'fleet_customer', 'fleet_own', 'shortage', 'expense', 'cash_loading', 'payable')),
  ADD COLUMN receipt boolean NOT NULL DEFAULT true,   -- may take a receipt (Credit Receipt, Cash Loading, Net Loading)
  ADD COLUMN payment boolean NOT NULL DEFAULT false,  -- may make a payment (Payment Made)
  ADD CONSTRAINT pump_mops_source CHECK ((kind = 'allocation') = (source IS NOT NULL));
ALTER TABLE pump_branches ADD COLUMN rounding_limit numeric(8,2) NOT NULL DEFAULT 10 CHECK (rounding_limit BETWEEN 0 AND 1000);

ALTER TABLE pump_adjustments ADD COLUMN mop_id uuid,
  ADD CONSTRAINT pump_adjustments_mop FOREIGN KEY (company_id, mop_id) REFERENCES pump_mops (company_id, id),
  DROP CONSTRAINT pump_adjustments_kind_check,
  ADD CONSTRAINT pump_adjustments_kind_check CHECK (kind IN ('rounding', 'difference', 'mop')),
  ADD CONSTRAINT pump_adjustments_mop_kind CHECK ((kind = 'mop') = (mop_id IS NOT NULL));

-- Credit Customer: rate types, person categories, challans up to 50.
ALTER TABLE pump_credit_slips DROP CONSTRAINT pump_credit_slips_rate_type_check;
ALTER TABLE pump_credit_slips ADD CONSTRAINT pump_credit_slips_rate_type_check CHECK (rate_type IN ('pump', 'customer', 'day', 'up', 'down', 'manual'));
ALTER TABLE pump_credit_slips DROP CONSTRAINT pump_credit_slips_slip_no_check;
ALTER TABLE pump_credit_slips ADD CONSTRAINT pump_credit_slips_slip_no_check CHECK (char_length(btrim(slip_no)) BETWEEN 1 AND 50);
ALTER TABLE pump_credit_slips ALTER COLUMN customer_id DROP NOT NULL;
ALTER TABLE pump_credit_slips
  ADD COLUMN category    text NOT NULL DEFAULT 'customer' CHECK (category IN ('customer', 'manager', 'supervisor', 'dsm', 'driver', 'employee')),
  ADD COLUMN employee_id uuid REFERENCES employees(id),
  ADD CONSTRAINT pump_credit_slips_party CHECK ((category = 'customer') = (customer_id IS NOT NULL) AND (category <> 'customer') = (employee_id IS NOT NULL));

-- Fleet lines: rate types, categories, links, Net Loading.
ALTER TABLE pump_fleet_cards ADD COLUMN verified boolean NOT NULL DEFAULT true;  -- false: typed on a shift, waiting for a master check
ALTER TABLE pump_fleet_lines DROP CONSTRAINT pump_fleet_lines_kind_check;
ALTER TABLE pump_fleet_lines ADD CONSTRAINT pump_fleet_lines_kind_check CHECK (kind IN ('fleet', 'own', 'loading', 'reconcile', 'netload'));
ALTER TABLE pump_fleet_lines DROP CONSTRAINT pump_fleet_lines_check2, DROP CONSTRAINT pump_fleet_lines_check3;
ALTER TABLE pump_fleet_lines
  ADD COLUMN rate_type   text CHECK (rate_type IS NULL OR rate_type IN ('day', 'up', 'down', 'manual')),
  ADD COLUMN category    text CHECK (category IS NULL OR category IN ('customer', 'manager', 'supervisor', 'dsm', 'driver', 'employee', 'mode')),
  ADD COLUMN customer_id uuid REFERENCES customers(id),
  ADD COLUMN employee_id uuid REFERENCES employees(id),
  ADD COLUMN mop_id      uuid,
  ADD COLUMN source_id   uuid REFERENCES pump_fleet_lines(id) ON DELETE CASCADE,
  ADD CONSTRAINT pump_fleet_lines_mop FOREIGN KEY (company_id, mop_id) REFERENCES pump_mops (company_id, id),
  ADD CONSTRAINT pump_fleet_lines_mode CHECK (kind NOT IN ('loading', 'reconcile') OR mode IS NOT NULL),
  ADD CONSTRAINT pump_fleet_lines_fuel CHECK (kind NOT IN ('fleet', 'own') OR (item_id IS NOT NULL AND litres IS NOT NULL AND rate IS NOT NULL)),
  ADD CONSTRAINT pump_fleet_lines_money_only CHECK (kind NOT IN ('loading', 'netload') OR item_id IS NULL);
ALTER TABLE pump_fleet_lines
  ADD CONSTRAINT pump_fleet_lines_reconcile CHECK (kind <> 'reconcile' OR (category IS NOT NULL AND source_id IS NOT NULL AND item_id IS NOT NULL AND litres IS NOT NULL AND rate IS NOT NULL)) NOT VALID,
  ADD CONSTRAINT pump_fleet_lines_netload CHECK (kind <> 'netload' OR (source_id IS NOT NULL AND mop_id IS NOT NULL)),
  ADD CONSTRAINT pump_fleet_lines_person CHECK (num_nonnulls(customer_id, employee_id, mop_id) <= 1 OR kind = 'netload') NOT VALID;

ALTER TABLE pump_fleet_lines DROP CONSTRAINT pump_fleet_lines_remarks_check, DROP CONSTRAINT pump_fleet_lines_challan_no_check,
  ADD CONSTRAINT pump_fleet_lines_remarks_check CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 250),
  ADD CONSTRAINT pump_fleet_lines_challan_no_check CHECK (challan_no IS NULL OR char_length(btrim(challan_no)) BETWEEN 1 AND 50);

-- Shift cash lines: categories, transaction modes, expense particulars, optional remarks up to 250.
ALTER TABLE pump_cash_lines DROP CONSTRAINT pump_cash_lines_check, DROP CONSTRAINT pump_cash_lines_check1, DROP CONSTRAINT pump_cash_lines_supplier;
ALTER TABLE pump_cash_lines DROP CONSTRAINT pump_cash_lines_note_check;
ALTER TABLE pump_cash_lines
  ADD COLUMN category   text CHECK (category IS NULL OR category IN ('customer', 'supplier', 'manager', 'supervisor', 'dsm', 'driver', 'employee')),
  ADD COLUMN mop_id     uuid,
  ADD COLUMN expense_id uuid,
  ADD CONSTRAINT pump_cash_lines_mop FOREIGN KEY (company_id, mop_id) REFERENCES pump_mops (company_id, id),
  ADD CONSTRAINT pump_cash_lines_expense FOREIGN KEY (company_id, expense_id) REFERENCES pump_expense_items (company_id, id),
  ADD CONSTRAINT pump_cash_lines_note_check CHECK (char_length(note) <= 250),
  ADD CONSTRAINT pump_cash_lines_collection CHECK (kind <> 'collection' OR num_nonnulls(customer_id, employee_id) = 1),
  ADD CONSTRAINT pump_cash_lines_employee CHECK (kind NOT IN ('employee_payment', 'shortage') OR employee_id IS NOT NULL),
  ADD CONSTRAINT pump_cash_lines_party CHECK (kind <> 'party_payment' OR num_nonnulls(supplier_id, customer_id, employee_id) = 1),
  ADD CONSTRAINT pump_cash_lines_customer CHECK (customer_id IS NULL OR kind IN ('collection', 'party_payment')),
  ADD CONSTRAINT pump_cash_lines_supplier CHECK (supplier_id IS NULL OR kind = 'party_payment');

ALTER TABLE pump_cash_lines DROP CONSTRAINT pump_cash_lines_mode;
ALTER TABLE pump_cash_lines ADD CONSTRAINT pump_cash_lines_mode CHECK (mode = 'cash' OR kind IN ('collection', 'party_payment'));

ALTER TABLE pump_shift_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_shift_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_shift_corrections
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE pump_shift_declared ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_shift_declared FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_shift_declared
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE pump_staff_roles ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_staff_roles FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_staff_roles
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE pump_expense_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_expense_items FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_expense_items
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON pump_shift_corrections TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_shift_declared TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_staff_roles TO erp_app;
GRANT SELECT, INSERT, UPDATE ON pump_expense_items TO erp_app;

-- +goose Down
DELETE FROM pump_fleet_lines WHERE kind = 'netload';
DELETE FROM pump_adjustments WHERE kind = 'mop';
DELETE FROM pump_mops WHERE kind IN ('adjustment', 'allocation');
DELETE FROM pump_credit_slips WHERE category <> 'customer';
DELETE FROM pump_cash_lines WHERE (kind = 'collection' AND customer_id IS NULL) OR (kind = 'party_payment' AND supplier_id IS NULL);
UPDATE pump_shifts SET status = 'closed' WHERE status = 'correction';
ALTER TABLE pump_cash_lines DROP CONSTRAINT IF EXISTS pump_cash_lines_mode, DROP CONSTRAINT IF EXISTS pump_cash_lines_supplier, DROP CONSTRAINT IF EXISTS pump_cash_lines_customer,
  DROP CONSTRAINT IF EXISTS pump_cash_lines_party, DROP CONSTRAINT IF EXISTS pump_cash_lines_employee, DROP CONSTRAINT IF EXISTS pump_cash_lines_collection,
  DROP CONSTRAINT IF EXISTS pump_cash_lines_note_check, DROP CONSTRAINT IF EXISTS pump_cash_lines_expense, DROP CONSTRAINT IF EXISTS pump_cash_lines_mop,
  DROP COLUMN IF EXISTS expense_id, DROP COLUMN IF EXISTS mop_id, DROP COLUMN IF EXISTS category;
UPDATE pump_cash_lines SET note = left(note, 120) WHERE char_length(note) > 120;
UPDATE pump_cash_lines SET note = '-' WHERE btrim(note) = '';
ALTER TABLE pump_cash_lines
  ADD CONSTRAINT pump_cash_lines_note_check CHECK (char_length(btrim(note)) BETWEEN 1 AND 120),
  ADD CONSTRAINT pump_cash_lines_check CHECK ((kind = 'collection') = (customer_id IS NOT NULL)),
  ADD CONSTRAINT pump_cash_lines_check1 CHECK ((kind IN ('employee_payment', 'shortage')) = (employee_id IS NOT NULL)),
  ADD CONSTRAINT pump_cash_lines_supplier CHECK ((kind = 'party_payment') = (supplier_id IS NOT NULL)),
  ADD CONSTRAINT pump_cash_lines_mode CHECK (mode = 'cash' OR kind IN ('collection', 'party_payment'));
ALTER TABLE pump_fleet_lines DROP CONSTRAINT IF EXISTS pump_fleet_lines_person, DROP CONSTRAINT IF EXISTS pump_fleet_lines_netload, DROP CONSTRAINT IF EXISTS pump_fleet_lines_reconcile,
  DROP CONSTRAINT IF EXISTS pump_fleet_lines_money_only, DROP CONSTRAINT IF EXISTS pump_fleet_lines_fuel, DROP CONSTRAINT IF EXISTS pump_fleet_lines_mode,
  DROP CONSTRAINT IF EXISTS pump_fleet_lines_mop, DROP COLUMN IF EXISTS source_id, DROP COLUMN IF EXISTS mop_id, DROP COLUMN IF EXISTS employee_id,
  DROP COLUMN IF EXISTS customer_id, DROP COLUMN IF EXISTS category, DROP COLUMN IF EXISTS rate_type,
  DROP CONSTRAINT IF EXISTS pump_fleet_lines_kind_check;
UPDATE pump_fleet_lines SET item_id = NULL, litres = NULL, rate = NULL WHERE kind = 'reconcile';
ALTER TABLE pump_fleet_lines ADD CONSTRAINT pump_fleet_lines_kind_check CHECK (kind IN ('fleet', 'own', 'loading', 'reconcile')),
  ADD CONSTRAINT pump_fleet_lines_check2 CHECK ((kind IN ('loading', 'reconcile')) = (mode IS NOT NULL)),
  ADD CONSTRAINT pump_fleet_lines_check3 CHECK ((kind IN ('fleet', 'own')) = (item_id IS NOT NULL AND litres IS NOT NULL AND rate IS NOT NULL));
ALTER TABLE pump_fleet_lines DROP CONSTRAINT IF EXISTS pump_fleet_lines_remarks_check, DROP CONSTRAINT IF EXISTS pump_fleet_lines_challan_no_check;
UPDATE pump_fleet_lines SET remarks = left(remarks, 120) WHERE char_length(remarks) > 120;
UPDATE pump_fleet_lines SET challan_no = left(challan_no, 30) WHERE char_length(challan_no) > 30;
ALTER TABLE pump_fleet_lines ADD CONSTRAINT pump_fleet_lines_remarks_check CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 120),
  ADD CONSTRAINT pump_fleet_lines_challan_no_check CHECK (challan_no IS NULL OR char_length(btrim(challan_no)) BETWEEN 1 AND 30);
ALTER TABLE pump_fleet_cards DROP COLUMN IF EXISTS verified;
ALTER TABLE pump_credit_slips DROP CONSTRAINT IF EXISTS pump_credit_slips_party, DROP COLUMN IF EXISTS employee_id, DROP COLUMN IF EXISTS category;
ALTER TABLE pump_credit_slips ALTER COLUMN customer_id SET NOT NULL;
ALTER TABLE pump_credit_slips DROP CONSTRAINT IF EXISTS pump_credit_slips_slip_no_check;
ALTER TABLE pump_credit_slips ADD CONSTRAINT pump_credit_slips_slip_no_check CHECK (char_length(btrim(slip_no)) BETWEEN 1 AND 30) NOT VALID;
UPDATE pump_credit_slips SET rate_type = 'pump' WHERE rate_type NOT IN ('pump', 'customer');
ALTER TABLE pump_credit_slips DROP CONSTRAINT IF EXISTS pump_credit_slips_rate_type_check;
ALTER TABLE pump_credit_slips ADD CONSTRAINT pump_credit_slips_rate_type_check CHECK (rate_type IN ('pump', 'customer'));
ALTER TABLE pump_adjustments DROP CONSTRAINT IF EXISTS pump_adjustments_mop_kind, DROP CONSTRAINT IF EXISTS pump_adjustments_kind_check,
  DROP CONSTRAINT IF EXISTS pump_adjustments_mop, DROP COLUMN IF EXISTS mop_id,
  ADD CONSTRAINT pump_adjustments_kind_check CHECK (kind IN ('rounding', 'difference'));
ALTER TABLE pump_branches DROP COLUMN IF EXISTS rounding_limit;
ALTER TABLE pump_mops DROP CONSTRAINT IF EXISTS pump_mops_source, DROP COLUMN IF EXISTS payment, DROP COLUMN IF EXISTS receipt, DROP COLUMN IF EXISTS source,
  DROP CONSTRAINT IF EXISTS pump_mops_kind_check,
  ADD CONSTRAINT pump_mops_kind_check CHECK (kind IN ('cash', 'upi', 'card', 'fleet', 'account'));
DROP TABLE IF EXISTS pump_expense_items;
DROP TABLE IF EXISTS pump_staff_roles;
DROP TABLE IF EXISTS pump_shift_declared;
DROP TABLE IF EXISTS pump_shift_corrections;
ALTER TABLE pump_shifts DROP COLUMN IF EXISTS correction_round;
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed', 'reversed'));
