-- Fuel station 1.3.0: the Fixed Pump screens as the pump works them (Rajan's prompt of 30 Dec 2026,
-- from the inspection of the old ERP's Daily Update and Shift Update screens).
--   * Day Start: the day's reference number, EOD number, manager in charge, start and end time (an
--     operating day may run overnight, 06:00 to 05:59 the next date), the shifts it runs (1 to 5) and
--     the rate of each product, kept as it stood when the day started.
--   * Shift header: its reference number, supervisor in charge, start and end time.
-- A day opened before 1.3.0 keeps these empty and works as before.
-- +goose Up
ALTER TABLE pump_days
  ADD COLUMN ref_no         text CHECK (ref_no IS NULL OR char_length(ref_no) BETWEEN 1 AND 40),
  ADD COLUMN eod_no         int CHECK (eod_no IS NULL OR eod_no > 0),
  ADD COLUMN manager_id     uuid REFERENCES employees(id),
  ADD COLUMN start_at       timestamptz,
  ADD COLUMN end_at         timestamptz,
  ADD COLUMN shifts_planned int CHECK (shifts_planned IS NULL OR shifts_planned BETWEEN 1 AND 5),
  ADD COLUMN updated_by     uuid REFERENCES users(id),
  ADD COLUMN updated_at     timestamptz,
  ADD CONSTRAINT pump_days_window CHECK (end_at IS NULL OR (start_at IS NOT NULL AND end_at > start_at AND end_at <= start_at + interval '24 hours')),
  ADD CONSTRAINT pump_days_header CHECK ((ref_no IS NULL) = (eod_no IS NULL) AND (eod_no IS NULL) = (start_at IS NULL)
                                         AND (start_at IS NULL) = (end_at IS NULL) AND (end_at IS NULL) = (shifts_planned IS NULL));
CREATE UNIQUE INDEX pump_days_eod_no ON pump_days (branch_id, eod_no) WHERE eod_no IS NOT NULL;
CREATE UNIQUE INDEX pump_days_ref_no ON pump_days (company_id, ref_no) WHERE ref_no IS NOT NULL;

-- Each product's rate as it stood when the day started (from the rate master; a change inside a
-- shift stays on the rate master and the shift's readings).
CREATE TABLE pump_day_rates (
  company_id uuid NOT NULL,
  day_id     uuid NOT NULL,
  item_id    uuid NOT NULL REFERENCES items(id),
  rate       numeric(12,2) NOT NULL CHECK (rate > 0),
  PRIMARY KEY (day_id, item_id),
  FOREIGN KEY (company_id, day_id) REFERENCES pump_days (company_id, id) ON DELETE CASCADE
);
ALTER TABLE pump_day_rates ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_day_rates FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_day_rates
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_day_rates TO erp_app;

ALTER TABLE pump_shifts
  ADD COLUMN ref_no        text CHECK (ref_no IS NULL OR char_length(ref_no) BETWEEN 1 AND 40),
  ADD COLUMN supervisor_id uuid REFERENCES employees(id),
  ADD COLUMN start_at      timestamptz,
  ADD COLUMN end_at        timestamptz,
  ADD COLUMN updated_by    uuid REFERENCES users(id),
  ADD COLUMN updated_at    timestamptz,
  ADD CONSTRAINT pump_shifts_window CHECK (end_at IS NULL OR (start_at IS NOT NULL AND end_at > start_at));
CREATE UNIQUE INDEX pump_shifts_ref_no ON pump_shifts (company_id, ref_no) WHERE ref_no IS NOT NULL;
-- Nozzle Sale (B1): the amount the oil company's system shows for the nozzle; the difference against
-- the litres at the rate is shown and reviewed, never posted by itself.
ALTER TABLE pump_readings ADD COLUMN company_amount numeric(14,2) CHECK (company_amount IS NULL OR company_amount >= 0);

-- Tank Position (Daily Update A2): each active tank's morning position on the day: the automatic tank
-- gauge's (ATG) temperature, height (mm), stock (L) and water level (mm), the manual dip (cm) and the
-- litres it gives by the tank's chart (or typed where the tank has no chart), and the morning
-- density (kg/m3). The manual stock is recorded as the tank's dip (pump_dips), which compares it with
-- the book and waits for a second person when it differs.
CREATE TABLE pump_day_tanks (
  company_id   uuid NOT NULL,
  day_id       uuid NOT NULL,
  tank_id      uuid NOT NULL,
  atg_temp     numeric(5,2) CHECK (atg_temp IS NULL OR atg_temp BETWEEN -20 AND 70),
  atg_height   numeric(8,1) CHECK (atg_height IS NULL OR atg_height >= 0),
  atg_stock    numeric(14,3) CHECK (atg_stock IS NULL OR atg_stock >= 0),
  atg_water    numeric(8,1) CHECK (atg_water IS NULL OR atg_water >= 0),
  dip_cm       numeric(8,2) CHECK (dip_cm IS NULL OR dip_cm >= 0),
  manual_stock numeric(14,3) NOT NULL CHECK (manual_stock >= 0),
  density      numeric(6,1) CHECK (density IS NULL OR density BETWEEN 600 AND 1000),
  dip_id       uuid REFERENCES pump_dips(id),
  entered_by   uuid REFERENCES users(id),
  entered_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (day_id, tank_id),
  FOREIGN KEY (company_id, day_id) REFERENCES pump_days (company_id, id) ON DELETE CASCADE,
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id)
);
-- Meter Reading (Daily Update A3): each active nozzle's morning opening on the day.
CREATE TABLE pump_day_meters (
  company_id uuid NOT NULL,
  day_id     uuid NOT NULL,
  nozzle_id  uuid NOT NULL,
  opening    numeric(14,3) NOT NULL CHECK (opening >= 0),
  entered_by uuid REFERENCES users(id),
  entered_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (day_id, nozzle_id),
  FOREIGN KEY (company_id, day_id) REFERENCES pump_days (company_id, id) ON DELETE CASCADE
);
-- Daily MIS (A4): the day's narration and any other remark.
ALTER TABLE pump_days ADD COLUMN mis_narration text CHECK (mis_narration IS NULL OR char_length(mis_narration) <= 500),
                      ADD COLUMN mis_remark    text CHECK (mis_remark IS NULL OR char_length(mis_remark) <= 500);
ALTER TABLE pump_day_tanks ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_day_tanks FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_day_tanks
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_day_tanks TO erp_app;
ALTER TABLE pump_day_meters ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_day_meters FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_day_meters
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_day_meters TO erp_app;

-- Sales MOP (Shift Update B2): a branch's modes of payment, each a kind of tender with the account it
-- is received in. Cash, UPI, card and fleet card follow the branch's setup accounts unless the MOP
-- names its own (a PhonePe settlement account, say); an "account" MOP (cash deposited at the oil
-- company's office, say) is received straight into the cash, bank or clearing account it names.
CREATE TABLE pump_mops (
  id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id uuid NOT NULL REFERENCES companies(id),
  branch_id  uuid NOT NULL,
  name       text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 40),
  kind       text NOT NULL CHECK (kind IN ('cash', 'upi', 'card', 'fleet', 'account')),
  account_id uuid REFERENCES accounts(id),
  active     boolean NOT NULL DEFAULT true,
  sort       int NOT NULL DEFAULT 0,
  updated_by uuid REFERENCES users(id),
  updated_at timestamptz NOT NULL DEFAULT now(),
  CHECK (kind <> 'account' OR account_id IS NOT NULL),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX pump_mops_name ON pump_mops (branch_id, lower(btrim(name)));
ALTER TABLE pump_mops ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_mops FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_mops
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON pump_mops TO erp_app;
ALTER TABLE pump_tenders ADD COLUMN mop_id uuid,
  ADD CONSTRAINT pump_tenders_mop FOREIGN KEY (company_id, mop_id) REFERENCES pump_mops (company_id, id),
  DROP CONSTRAINT pump_tenders_mode_check,
  ADD CONSTRAINT pump_tenders_mode_check CHECK (mode IN ('cash', 'upi', 'card', 'fleet', 'credit', 'account')),
  ADD CONSTRAINT pump_tenders_account_mop CHECK (mode <> 'account' OR mop_id IS NOT NULL);
-- Credit Customer (B3): the rate a slip billed at: the pump rate, or the customer's agreed rate (the
-- pump rate less their discount a litre).
ALTER TABLE pump_credit_slips ADD COLUMN rate_type text NOT NULL DEFAULT 'pump' CHECK (rate_type IN ('pump', 'customer'));

-- Sales MOP differences (Rajan, 30 Dec 2026): what the oil company's system shows for the shift and
-- what the litres at the rate come to can differ. A small one goes to Rounding Off, a larger one to
-- the Reliance System Invoice Difference head; each posts to the income or expense account it names
-- against the summary party when the shift closes. A positive amount is collected less than the
-- nozzle sale (an expense), a negative one more (an income).
CREATE TABLE pump_adjustments (
  id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id uuid NOT NULL,
  shift_id   uuid NOT NULL,
  kind       text NOT NULL CHECK (kind IN ('rounding', 'difference')),
  amount     numeric(14,2) NOT NULL CHECK (amount <> 0),
  account_id uuid NOT NULL REFERENCES accounts(id),
  note       text CHECK (note IS NULL OR char_length(btrim(note)) BETWEEN 1 AND 120),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);
ALTER TABLE pump_adjustments ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_adjustments FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_adjustments
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_adjustments TO erp_app;

-- Fleet cards (Shift Update B4 to B6, B11, Rajan 30 Dec 2026): the oil company's fleet cards seen at
-- the pump, a fleet customer's or the business's own (Own Party). Their shift lines:
--   fleet     a fleet customer's fuel on the card at the nozzle (Net Loading): the customer pays
--             nothing, the oil company credits the pump next day, so it waits in fleet card clearing;
--   own       fuel drawn on an own card, then given to cash, PhonePe or credit customers: the amount
--             moves from the own card balance to fleet card clearing; the litres are sold once, to
--             whoever took them;
--   loading   Cash Loading, the reverse of Net Loading: a customer pays the pump to top up a card, the
--             pump keeps the money and the oil company debits the pump next day;
--   reconcile Apna Card Reconcile: how the own-card fuel was disposed of; its total meets the own lines.
CREATE TABLE pump_fleet_cards (
  id          uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  card_no     text NOT NULL CHECK (char_length(btrim(card_no)) BETWEEN 4 AND 30),
  card_name   text NOT NULL CHECK (char_length(btrim(card_name)) BETWEEN 1 AND 80),
  own         boolean NOT NULL DEFAULT false,
  customer_id uuid REFERENCES customers(id),  -- the fleet customer the card belongs to, when known
  active      boolean NOT NULL DEFAULT true,
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  CHECK (NOT own OR customer_id IS NULL),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX pump_fleet_cards_no ON pump_fleet_cards (branch_id, upper(btrim(card_no)));
CREATE TABLE pump_fleet_lines (
  id          uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('fleet', 'own', 'loading', 'reconcile')),
  card_id     uuid,
  particular  text CHECK (particular IS NULL OR char_length(btrim(particular)) BETWEEN 1 AND 80),
  vehicle     text CHECK (vehicle IS NULL OR char_length(btrim(vehicle)) BETWEEN 1 AND 20),
  item_id     uuid REFERENCES items(id),
  litres      numeric(14,3) CHECK (litres IS NULL OR litres > 0),
  rate        numeric(12,2) CHECK (rate IS NULL OR rate > 0),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  challan_no  text CHECK (challan_no IS NULL OR char_length(btrim(challan_no)) BETWEEN 1 AND 30),
  mode        text CHECK (mode IS NULL OR mode IN ('cash', 'upi', 'card', 'cheque', 'transfer', 'credit')),
  remarks     text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 120),
  payment_id  uuid UNIQUE REFERENCES payments(id),  -- a fleet sale's receipt into fleet card clearing
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  FOREIGN KEY (company_id, card_id) REFERENCES pump_fleet_cards (company_id, id),
  CHECK ((kind = 'reconcile') = (card_id IS NULL)),
  CHECK (kind <> 'reconcile' OR particular IS NOT NULL),
  CHECK ((kind IN ('loading', 'reconcile')) = (mode IS NOT NULL)),
  CHECK ((kind IN ('fleet', 'own')) = (item_id IS NOT NULL AND litres IS NOT NULL AND rate IS NOT NULL))
);
ALTER TABLE pump_fleet_cards ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_fleet_cards FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_fleet_cards
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
ALTER TABLE pump_fleet_lines ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_fleet_lines FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_fleet_lines
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON pump_fleet_cards TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON pump_fleet_lines TO erp_app;
-- Where the business's money on its own fleet cards is kept (an asset account).
ALTER TABLE pump_branches ADD COLUMN own_card_account_id uuid REFERENCES accounts(id);

-- Credit Receipt and Payment Made (Shift Update B9, B10): a collection from a credit customer may come
-- by any mode (only cash goes in the drawer), and a payment to a party (a supplier) is made from the
-- shift by any mode, on the party's account.
ALTER TABLE pump_cash_lines
  ADD COLUMN mode text NOT NULL DEFAULT 'cash' CHECK (mode IN ('cash', 'upi', 'card', 'cheque', 'transfer')),
  ADD COLUMN supplier_id uuid REFERENCES suppliers(id),
  DROP CONSTRAINT pump_cash_lines_kind_check,
  ADD CONSTRAINT pump_cash_lines_kind_check CHECK (kind IN ('collection', 'expense', 'employee_payment', 'return', 'transfer_out', 'shortage', 'excess', 'party_payment')),
  ADD CONSTRAINT pump_cash_lines_supplier CHECK ((kind = 'party_payment') = (supplier_id IS NOT NULL)),
  ADD CONSTRAINT pump_cash_lines_mode CHECK (mode = 'cash' OR kind IN ('collection', 'party_payment'));

-- +goose Down
DELETE FROM pump_cash_lines WHERE kind = 'party_payment';
ALTER TABLE pump_cash_lines DROP CONSTRAINT IF EXISTS pump_cash_lines_mode, DROP CONSTRAINT IF EXISTS pump_cash_lines_supplier,
  DROP CONSTRAINT IF EXISTS pump_cash_lines_kind_check, DROP COLUMN IF EXISTS supplier_id, DROP COLUMN IF EXISTS mode,
  ADD CONSTRAINT pump_cash_lines_kind_check CHECK (kind IN ('collection', 'expense', 'employee_payment', 'return', 'transfer_out', 'shortage', 'excess'));
ALTER TABLE pump_branches DROP COLUMN IF EXISTS own_card_account_id;
DROP TABLE IF EXISTS pump_fleet_lines;
DROP TABLE IF EXISTS pump_fleet_cards;
DROP TABLE IF EXISTS pump_adjustments;
ALTER TABLE pump_credit_slips DROP COLUMN IF EXISTS rate_type;
DELETE FROM pump_tenders WHERE mode = 'account';
ALTER TABLE pump_tenders DROP CONSTRAINT IF EXISTS pump_tenders_account_mop, DROP CONSTRAINT IF EXISTS pump_tenders_mop,
  DROP CONSTRAINT IF EXISTS pump_tenders_mode_check, DROP COLUMN IF EXISTS mop_id,
  ADD CONSTRAINT pump_tenders_mode_check CHECK (mode IN ('cash', 'upi', 'card', 'fleet', 'credit'));
DROP TABLE IF EXISTS pump_mops;
ALTER TABLE pump_readings DROP COLUMN IF EXISTS company_amount;
ALTER TABLE pump_days DROP COLUMN IF EXISTS mis_narration, DROP COLUMN IF EXISTS mis_remark;
DROP TABLE IF EXISTS pump_day_meters;
DROP TABLE IF EXISTS pump_day_tanks;
DROP INDEX IF EXISTS pump_shifts_ref_no;
ALTER TABLE pump_shifts DROP CONSTRAINT IF EXISTS pump_shifts_window,
  DROP COLUMN IF EXISTS ref_no, DROP COLUMN IF EXISTS supervisor_id, DROP COLUMN IF EXISTS start_at,
  DROP COLUMN IF EXISTS end_at, DROP COLUMN IF EXISTS updated_by, DROP COLUMN IF EXISTS updated_at;
DROP TABLE IF EXISTS pump_day_rates;
DROP INDEX IF EXISTS pump_days_ref_no;
DROP INDEX IF EXISTS pump_days_eod_no;
ALTER TABLE pump_days DROP CONSTRAINT IF EXISTS pump_days_header, DROP CONSTRAINT IF EXISTS pump_days_window,
  DROP COLUMN IF EXISTS ref_no, DROP COLUMN IF EXISTS eod_no, DROP COLUMN IF EXISTS manager_id, DROP COLUMN IF EXISTS start_at,
  DROP COLUMN IF EXISTS end_at, DROP COLUMN IF EXISTS shifts_planned, DROP COLUMN IF EXISTS updated_by, DROP COLUMN IF EXISTS updated_at;
