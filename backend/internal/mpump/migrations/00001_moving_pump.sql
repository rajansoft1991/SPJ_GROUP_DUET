-- Duet: Petroleum Moving Pump (Fuel On Call Delivery), a plug-in business module of its own
-- (Rajan's prompt of 31 Dec 2026, after the hold was lifted). Standalone: its own tankers and storage
-- units, its own days, shifts, rates, staff roles and postings, its own switch; it shares no table with
-- the Fixed Pump (pump_*), whose bowser delivery stays as it is. Stage 1: the masters, the unit stock
-- and the Daily Update (Day Start, Tank Position, Morning Meter Reading, MIS).
--   * A unit is a tanker (a vehicle), a storage tank (such as a yard tank), a metered point that holds
--     no stock (such as a fleet sale meter), or a logical unit (no stock, no meter). Only tankers and
--     storage tanks hold stock; only metered units have a meter.
--   * Unit stock is a ledger of signed litres per unit (mpump_unit_moves). The branch's Common stock
--     is the pool: a unit is filled from the branch's stock not yet in any unit, so the units never
--     hold more than the branch has. A move between two units changes no Common stock.
-- +goose Up
INSERT INTO modules (code, name, sort_order) VALUES ('mpump', 'Moving Pump (Fuel On Call Delivery)', 21) ON CONFLICT (code) DO NOTHING;
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, r.code, r.name, r.ord FROM modules m,
  (VALUES ('mpump.setup', 'Moving Pump masters: tankers and units, products, rates, staff roles', 1),
          ('mpump.day', 'Moving Pump day: Day Start, tank position, meter reading, MIS', 2),
          ('mpump.shift', 'Moving Pump shift: tanker detail, transfers, sales and reconciliation', 3),
          ('mpump.stock', 'Moving Pump unit stock: filling units from the branch stock', 4)) AS r(code, name, ord)
 WHERE m.code = 'mpump';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code LIKE 'mpump.%' AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'APPROVE');

-- The branch's Moving Pump settings: the RO, the products it sells and the shifts a day may run
-- (one full-day shift unless the owner allows more).
CREATE TABLE mpump_branches (
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid PRIMARY KEY,
  ro_code      text CHECK (ro_code IS NULL OR char_length(btrim(ro_code)) BETWEEN 1 AND 40),
  ro_name      text CHECK (ro_name IS NULL OR char_length(btrim(ro_name)) BETWEEN 1 AND 120),
  max_shifts   int NOT NULL DEFAULT 1 CHECK (max_shifts BETWEEN 1 AND 5),
  customer_id  uuid REFERENCES customers(id),
  cash_account_id uuid REFERENCES accounts(id),
  bank_account_id uuid REFERENCES accounts(id),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE mpump_products (
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES mpump_branches(branch_id),
  item_id     uuid NOT NULL REFERENCES items(id),
  PRIMARY KEY (branch_id, item_id)
);

CREATE TABLE mpump_units (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  kind        text NOT NULL CHECK (kind IN ('tanker', 'storage', 'metered', 'logical')),
  vehicle     text CHECK (vehicle IS NULL OR char_length(btrim(vehicle)) BETWEEN 1 AND 15),
  item_id     uuid REFERENCES items(id),
  capacity    numeric(14,3) CHECK (capacity IS NULL OR capacity > 0),
  compartments int CHECK (compartments IS NULL OR compartments BETWEEN 1 AND 9),
  meter_code  text CHECK (meter_code IS NULL OR char_length(btrim(meter_code)) BETWEEN 1 AND 40),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  -- a tanker carries its vehicle; stock-holding units carry a product and a capacity; a logical unit neither
  CHECK ((kind = 'tanker') = (vehicle IS NOT NULL)),
  CHECK (kind NOT IN ('tanker', 'storage') OR (item_id IS NOT NULL AND capacity IS NOT NULL)),
  CHECK (kind IN ('tanker', 'storage') OR (capacity IS NULL AND compartments IS NULL)),
  CHECK (kind <> 'logical' OR meter_code IS NULL),
  CHECK (kind <> 'metered' OR (meter_code IS NOT NULL AND item_id IS NOT NULL))
);
CREATE UNIQUE INDEX mpump_units_code_key ON mpump_units (branch_id, upper(code));

-- A unit's own calibration chart (litres at each dip in mm); never another unit's or a fixed tank's.
CREATE TABLE mpump_unit_charts (
  company_id uuid NOT NULL,
  unit_id    uuid NOT NULL,
  dip_mm     numeric(8,1) NOT NULL CHECK (dip_mm >= 0),
  litres     numeric(14,3) NOT NULL CHECK (litres >= 0),
  PRIMARY KEY (unit_id, dip_mm),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id) ON DELETE CASCADE
);

-- The people of a branch by role, for the dependent Particular lists (day manager, supervisor, DSM, driver).
CREATE TABLE mpump_staff_roles (
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  employee_id uuid NOT NULL REFERENCES employees(id),
  role        text NOT NULL CHECK (role IN ('day_manager', 'supervisor', 'dsm', 'driver')),
  PRIMARY KEY (branch_id, employee_id, role),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE mpump_rates (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  item_id        uuid NOT NULL REFERENCES items(id),
  rate           numeric(14,2) NOT NULL CHECK (rate > 0),
  effective_from timestamptz NOT NULL,
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (branch_id, item_id, effective_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE mpump_days (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  ref_no         text NOT NULL,
  eod_no         int NOT NULL CHECK (eod_no > 0),
  day            date NOT NULL,
  manager_id     uuid NOT NULL REFERENCES employees(id),
  start_at       timestamptz NOT NULL,
  end_at         timestamptz NOT NULL CHECK (end_at > start_at),
  shifts_planned int NOT NULL CHECK (shifts_planned BETWEEN 1 AND 5),
  status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'correction')),
  correction_round int NOT NULL DEFAULT 0,
  mis_narration  text CHECK (mis_narration IS NULL OR char_length(mis_narration) <= 250),
  mis_remark     text CHECK (mis_remark IS NULL OR char_length(mis_remark) <= 250),
  opened_by      uuid REFERENCES users(id),
  opened_at      timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid REFERENCES users(id),
  updated_at     timestamptz,
  closed_by      uuid REFERENCES users(id),
  closed_at      timestamptz,
  version        int NOT NULL DEFAULT 1,
  UNIQUE (company_id, id),
  UNIQUE (branch_id, day),
  UNIQUE (branch_id, eod_no),
  UNIQUE (company_id, ref_no),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
-- one open (or in correction) day per branch at a time
CREATE UNIQUE INDEX mpump_days_one_open ON mpump_days (branch_id) WHERE status IN ('open', 'correction');

CREATE TABLE mpump_day_rates (
  company_id uuid NOT NULL,
  day_id     uuid NOT NULL,
  item_id    uuid NOT NULL REFERENCES items(id),
  rate       numeric(14,2) NOT NULL CHECK (rate > 0),
  PRIMARY KEY (day_id, item_id),
  FOREIGN KEY (company_id, day_id) REFERENCES mpump_days (company_id, id)
);

-- Tank Position: each stock-holding unit's morning reading.
CREATE TABLE mpump_day_units (
  company_id   uuid NOT NULL,
  day_id       uuid NOT NULL,
  unit_id      uuid NOT NULL,
  atg_temp     numeric(6,2) CHECK (atg_temp IS NULL OR atg_temp BETWEEN -20 AND 80),
  atg_height   numeric(8,1) CHECK (atg_height IS NULL OR atg_height >= 0),
  atg_stock    numeric(14,3) CHECK (atg_stock IS NULL OR atg_stock >= 0),
  dip_cm       numeric(8,2) CHECK (dip_cm IS NULL OR dip_cm >= 0),
  manual_stock numeric(14,3) CHECK (manual_stock IS NULL OR manual_stock >= 0),
  atg_water    numeric(8,1) CHECK (atg_water IS NULL OR atg_water >= 0),
  density      numeric(7,1) NOT NULL CHECK (density BETWEEN 600 AND 1100),
  book         numeric(14,3) NOT NULL,
  entered_by   uuid REFERENCES users(id),
  entered_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (day_id, unit_id),
  FOREIGN KEY (company_id, day_id) REFERENCES mpump_days (company_id, id),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id)
);

-- Morning Meter Reading: each metered unit's opening, with the reason when it differs from the last closing.
CREATE TABLE mpump_day_meters (
  company_id  uuid NOT NULL,
  day_id      uuid NOT NULL,
  unit_id     uuid NOT NULL,
  opening     numeric(14,3) NOT NULL CHECK (opening >= 0),
  carried     numeric(14,3),
  event       text CHECK (event IS NULL OR event IN ('correction', 'reset', 'replacement', 'rollover')),
  reason      text CHECK (reason IS NULL OR char_length(btrim(reason)) BETWEEN 3 AND 250),
  entered_by  uuid REFERENCES users(id),
  entered_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (day_id, unit_id),
  CHECK (carried IS NULL OR opening = carried OR (event IS NOT NULL AND reason IS NOT NULL)),
  FOREIGN KEY (company_id, day_id) REFERENCES mpump_days (company_id, id),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id)
);

-- The units' stock ledger: signed litres, each move with its source. A transfer is two rows sharing a source.
CREATE TABLE mpump_unit_moves (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id uuid NOT NULL,
  branch_id  uuid NOT NULL,
  unit_id    uuid NOT NULL,
  item_id    uuid NOT NULL REFERENCES items(id),
  qty        numeric(14,3) NOT NULL CHECK (qty <> 0),
  kind       text NOT NULL CHECK (kind IN ('fill', 'unfill', 'transfer_in', 'transfer_out', 'sale', 'test', 'shortage', 'excess')),
  source     text NOT NULL,
  source_id  uuid NOT NULL,
  move_at    timestamptz NOT NULL DEFAULT now(),
  day_id     uuid,
  remarks    text CHECK (remarks IS NULL OR char_length(remarks) <= 250),
  created_by uuid REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX mpump_unit_moves_unit ON mpump_unit_moves (unit_id, move_at);
CREATE INDEX mpump_unit_moves_source ON mpump_unit_moves (source, source_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['mpump_branches', 'mpump_products', 'mpump_units', 'mpump_unit_charts', 'mpump_staff_roles', 'mpump_rates', 'mpump_days',
                           'mpump_day_rates', 'mpump_day_units', 'mpump_day_meters', 'mpump_unit_moves'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['mpump_branches', 'mpump_products', 'mpump_units', 'mpump_staff_roles', 'mpump_rates', 'mpump_days', 'mpump_unit_moves'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE mpump_unit_moves, mpump_day_meters, mpump_day_units, mpump_day_rates, mpump_days, mpump_rates, mpump_staff_roles, mpump_unit_charts, mpump_units, mpump_products, mpump_branches;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'mpump.%');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'mpump.%');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'mpump.%');
DELETE FROM resources WHERE code LIKE 'mpump.%';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'mpump');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'mpump');
DELETE FROM modules WHERE code = 'mpump';
