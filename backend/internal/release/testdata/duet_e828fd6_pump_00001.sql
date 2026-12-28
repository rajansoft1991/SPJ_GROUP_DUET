-- Duet D3: Petroleum Fixed Pump, the first industry workflow of the final UAT assignment.
-- The Fuel station plug-in module's own schema (package internal/pump, tracked in its own version
-- table plugin_pump_db_version): applied when the module is installed, never part of a Common-only
-- build. A specialist module ('pump'), off unless a business type and company enable it. Everything is
-- per company and branch; the six organisation levels are untouched.
--   * Setup: tanks (one product each), nozzles, the tank a nozzle draws from over time, and pump
--     rates by product with the moment each takes effect.
--   * Day and shift: a Day Manager opens and closes the day, a Shift Manager each shift; they are
--     separate rights. A shift keeps nozzle meter readings (testing returned is not a sale), the
--     litres already billed on ordinary bills, how the rest is resolved (an authorised summary sale
--     with its price and settlement, or a documented variance), the split to tanks, the tenders and
--     the cash count. A shift closes only when stock, tenders and cash all agree; nothing is assumed.
--   * Dips: a measured tank level against its book level; any difference waits for a second person.
--   * Posting: a closed shift's summary sales become approved sales invoices to the branch's summary
--     party, its cash, UPI and card tenders approved receipts against those invoices, and an
--     approved dip difference a posted stock adjustment, through the shared stock and ledger engines. Each keeps the voucher it made, so a retry never makes a second one. A bill
--     line counts toward one shift only.
-- +goose Up
INSERT INTO modules (code, name, sort_order) VALUES ('pump', 'Fuel station', 20) ON CONFLICT (code) DO NOTHING;
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, r.code, r.name, r.ord FROM modules m,
  (VALUES ('pump.setup', 'Tanks, nozzles and rates', 1), ('pump.shift', 'Shifts and meter readings', 2),
          ('pump.day', 'Pump day open and close', 3), ('pump.dip', 'Tank dips', 4)) AS r(code, name, ord)
 WHERE m.code = 'pump';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code IN ('pump.setup', 'pump.shift', 'pump.day', 'pump.dip') AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'APPROVE');

CREATE TABLE pump_tanks (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  item_id     uuid NOT NULL REFERENCES items(id),
  capacity    numeric(14,3) NOT NULL CHECK (capacity > 0),
  -- A fixed underground tank, or a bowser: the mobile tank of a Fuel On Call Delivery branch,
  -- with the registration of the vehicle it is mounted on.
  kind        text NOT NULL DEFAULT 'fixed' CHECK (kind IN ('fixed', 'bowser')),
  vehicle     text CHECK (vehicle IS NULL OR char_length(vehicle) BETWEEN 1 AND 20),
  CHECK ((kind = 'bowser') = (vehicle IS NOT NULL)),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX pump_tanks_code_key ON pump_tanks (branch_id, upper(code));

-- A tank's calibration chart: the litres it holds at each dip rod reading, in millimetres. A dip
-- given in millimetres converts by it, straight-line between the two readings around it.
CREATE TABLE pump_tank_charts (
  company_id  uuid NOT NULL,
  tank_id     uuid NOT NULL,
  dip_mm      numeric(8,1) NOT NULL CHECK (dip_mm >= 0),
  litres      numeric(14,3) NOT NULL CHECK (litres >= 0),
  PRIMARY KEY (tank_id, dip_mm),
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id) ON DELETE CASCADE
);

CREATE TABLE pump_nozzles (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX pump_nozzles_code_key ON pump_nozzles (branch_id, upper(code));

-- The tank a nozzle draws from, from one moment to the next (valid_to exclusive, open = current).
CREATE TABLE pump_nozzle_tanks (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  nozzle_id   uuid NOT NULL,
  tank_id     uuid NOT NULL,
  valid_from  timestamptz NOT NULL,
  valid_to    timestamptz,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, nozzle_id) REFERENCES pump_nozzles (company_id, id),
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id),
  CHECK (valid_to IS NULL OR valid_to > valid_from)
);
CREATE UNIQUE INDEX pump_nozzle_tanks_open_key ON pump_nozzle_tanks (nozzle_id) WHERE valid_to IS NULL;

CREATE TABLE pump_rates (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  item_id        uuid NOT NULL REFERENCES items(id),
  rate           numeric(12,2) NOT NULL CHECK (rate > 0),
  effective_from timestamptz NOT NULL,
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  UNIQUE (branch_id, item_id, effective_from)
);

-- The party and line of business a branch's summary sales are billed to (a walk-in cash party).
CREATE TABLE pump_branches (
  branch_id         uuid PRIMARY KEY,
  company_id        uuid NOT NULL REFERENCES companies(id),
  customer_id       uuid NOT NULL REFERENCES customers(id),
  business_type_id  uuid NOT NULL REFERENCES business_types(id),
  cash_account_id   uuid REFERENCES accounts(id),  -- where cash tenders are received
  bank_account_id   uuid REFERENCES accounts(id),  -- where UPI and card tenders are received
  fleet_account_id  uuid REFERENCES accounts(id),  -- the clearing account fleet card tenders wait in until the oil company pays
  upi_account_id    uuid REFERENCES accounts(id),  -- a clearing account UPI tenders wait in until the bank settles; none: the bank account
  card_account_id   uuid REFERENCES accounts(id),  -- a clearing account card tenders wait in until the bank settles; none: the bank account
  -- Fuel On Call Delivery: the service item a delivery charge is billed as, and its rate a litre
  -- (tax included) when a delivery gives no charge of its own.
  delivery_item_id  uuid REFERENCES items(id),
  delivery_rate     numeric(10,2) CHECK (delivery_rate IS NULL OR delivery_rate >= 0),
  testing_limit     numeric(7,3) NOT NULL DEFAULT 5 CHECK (testing_limit >= 0),  -- testing litres a nozzle may return a shift without approval
  CHECK (delivery_rate IS NULL OR delivery_item_id IS NOT NULL),
  updated_by        uuid REFERENCES users(id),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- The variation a branch allows for each product (evaporation and handling), as a percent of the
-- litres sold. The DSR flags a loss beyond it.
CREATE TABLE pump_loss_limits (
  company_id  uuid NOT NULL,
  branch_id   uuid NOT NULL,
  item_id     uuid NOT NULL REFERENCES items(id),
  pct         numeric(5,2) NOT NULL CHECK (pct >= 0 AND pct <= 10),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (branch_id, item_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- A credit customer's vehicles allowed to fill on credit. When a customer keeps a list, a credit
-- slip or delivery order for it names one of them. vehicle is kept upper case without spaces.
CREATE TABLE pump_customer_vehicles (
  company_id   uuid NOT NULL REFERENCES companies(id),
  customer_id  uuid NOT NULL REFERENCES customers(id),
  vehicle      text NOT NULL CHECK (vehicle ~ '^[A-Z0-9-]{1,20}$'),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (customer_id, vehicle)
);

-- The licences, stampings and checks a branch keeps valid, with the date each runs out. A stamping
-- names its nozzle, a tank calibration its tank.
CREATE TABLE pump_compliance (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  branch_id    uuid NOT NULL,
  kind         text NOT NULL CHECK (kind IN ('explosives_licence', 'stamping', 'fire_safety', 'trade_licence', 'pollution', 'tank_calibration', 'other')),
  nozzle_id    uuid REFERENCES pump_nozzles(id),
  tank_id      uuid REFERENCES pump_tanks(id),
  reference    text NOT NULL CHECK (char_length(btrim(reference)) BETWEEN 1 AND 60),
  valid_until  date NOT NULL,
  note         text CHECK (note IS NULL OR char_length(note) <= 200),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK (kind <> 'stamping' OR nozzle_id IS NOT NULL),
  CHECK (kind <> 'tank_calibration' OR tank_id IS NOT NULL)
);

-- A card, UPI or fleet card settlement: the bank or the oil company paying out what tenders left in
-- a clearing account, net of its charges (MDR, fee). Posts a journal on the day the money arrived.
CREATE TABLE pump_settlements (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id         uuid NOT NULL,
  branch_id          uuid NOT NULL,
  day                date NOT NULL,
  mode               text NOT NULL CHECK (mode IN ('upi', 'card', 'fleet')),  -- whose tenders it clears
  from_account_id    uuid NOT NULL REFERENCES accounts(id),  -- the clearing account
  to_account_id      uuid NOT NULL REFERENCES accounts(id),  -- the bank the money arrived in
  gross              numeric(14,2) NOT NULL CHECK (gross > 0),
  charges            numeric(14,2) NOT NULL DEFAULT 0 CHECK (charges >= 0 AND charges < gross),
  charge_account_id  uuid REFERENCES accounts(id),
  reference          text NOT NULL CHECK (char_length(reference) BETWEEN 1 AND 60),  -- the bank's or oil company's settlement number
  request_key        uuid,  -- the client's key for one submit: a retry with it gets the same settlement back
  created_by         uuid NOT NULL REFERENCES users(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  reversed_at        timestamptz,  -- reversed by a linked journal on the reversal day; the row and its journal stay
  reversed_by        uuid REFERENCES users(id),
  reverse_reason     text CHECK (reverse_reason IS NULL OR char_length(reverse_reason) BETWEEN 3 AND 200),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK (from_account_id <> to_account_id),
  CHECK ((reversed_at IS NULL) = (reverse_reason IS NULL)),
  CHECK (charges = 0 OR charge_account_id IS NOT NULL)
);
CREATE UNIQUE INDEX pump_settlements_request ON pump_settlements (company_id, request_key) WHERE request_key IS NOT NULL;
-- One live settlement a reference a mode at a branch: a re-submitted bank statement line posts once.
CREATE UNIQUE INDEX pump_settlements_reference ON pump_settlements (branch_id, mode, lower(reference)) WHERE reversed_at IS NULL;

-- A credit customer's discount a litre off the pump rate on a fuel; its slips bill at the rate less it.
CREATE TABLE pump_customer_discounts (
  company_id   uuid NOT NULL,
  customer_id  uuid NOT NULL REFERENCES customers(id),
  item_id      uuid NOT NULL REFERENCES items(id),
  discount     numeric(8,2) NOT NULL CHECK (discount > 0 AND discount <= 20),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (customer_id, item_id)
);

-- The complaint and suggestion register the oil companies' marketing discipline rules ask for.
CREATE TABLE pump_complaints (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  branch_id    uuid NOT NULL,
  received_at  timestamptz NOT NULL,
  kind         text NOT NULL CHECK (kind IN ('quality', 'quantity', 'behaviour', 'facility', 'billing', 'other')),
  customer     text NOT NULL CHECK (char_length(btrim(customer)) BETWEEN 1 AND 80),
  contact      text CHECK (contact IS NULL OR char_length(contact) <= 60),
  details      text NOT NULL CHECK (char_length(btrim(details)) BETWEEN 1 AND 500),
  status       text NOT NULL CHECK (status IN ('open', 'closed')),
  action       text CHECK (action IS NULL OR char_length(action) <= 500),
  recorded_by  uuid REFERENCES users(id),
  closed_by    uuid REFERENCES users(id),
  closed_at    timestamptz,
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK ((status = 'closed') = (action IS NOT NULL AND closed_at IS NOT NULL))
);

CREATE TABLE pump_days (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  day         date NOT NULL,
  status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  opened_by   uuid REFERENCES users(id),
  opened_at   timestamptz NOT NULL DEFAULT now(),
  closed_by   uuid REFERENCES users(id),
  closed_at   timestamptz,
  UNIQUE (company_id, id),
  UNIQUE (branch_id, day),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE pump_shifts (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL,
  day_id        uuid NOT NULL,
  branch_id     uuid NOT NULL,
  shift_no      int NOT NULL CHECK (shift_no BETWEEN 1 AND 9),
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed')),
  opening_cash  numeric(14,2) NOT NULL DEFAULT 0 CHECK (opening_cash >= 0),
  counted_cash  numeric(14,2),
  cash_count    jsonb,  -- the counted cash by denomination: rupee note or coin -> how many
  opened_by     uuid REFERENCES users(id),
  opened_at     timestamptz NOT NULL DEFAULT now(),
  closed_by     uuid REFERENCES users(id),
  closed_at     timestamptz,
  version       int NOT NULL DEFAULT 1,
  UNIQUE (company_id, id),
  UNIQUE (day_id, shift_no),
  FOREIGN KEY (company_id, day_id) REFERENCES pump_days (company_id, id)
);

CREATE TABLE pump_readings (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  nozzle_id   uuid NOT NULL,
  tank_id     uuid NOT NULL,
  item_id     uuid NOT NULL,
  opening     numeric(14,3) NOT NULL CHECK (opening >= 0),
  closing     numeric(14,3),
  testing     numeric(12,3) NOT NULL DEFAULT 0 CHECK (testing >= 0),
  operator    text CHECK (operator IS NULL OR char_length(operator) <= 80),  -- the salesman on the nozzle
  testing_tank_id uuid,  -- the tank the testing litres went back into; none: the nozzle's own tank
  -- A meter replaced or reset during the shift: the old meter's last reading, the new meter's first
  -- and why. The litres are then (old last - opening) + (closing - new first); jump carries the
  -- difference, so every sum reads closing - opening + jump.
  change_old    numeric(14,3),
  change_new    numeric(14,3) CHECK (change_new IS NULL OR change_new >= 0),
  change_reason text CHECK (change_reason IS NULL OR char_length(btrim(change_reason)) BETWEEN 1 AND 200),
  jump        numeric(14,3) GENERATED ALWAYS AS (COALESCE(change_old - change_new, 0)) STORED,
  updated_by    uuid REFERENCES users(id),  -- who last changed the reading
  testing_ok_by uuid REFERENCES users(id),  -- who approved testing above the branch's limit
  change_ok_by  uuid REFERENCES users(id),  -- who approved the meter change
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  UNIQUE (shift_id, nozzle_id),
  CHECK ((change_old IS NULL) = (change_new IS NULL) AND (change_old IS NULL) = (change_reason IS NULL)),
  CHECK (change_old IS NULL OR change_old >= opening),
  CHECK (closing IS NULL OR closing >= COALESCE(change_new, opening)),
  CHECK (closing IS NULL OR testing <= closing - opening + COALESCE(change_old - change_new, 0))
);

-- A salesman handing a nozzle over during the shift: from this meter reading on, the nozzle is the
-- named salesman's, so each one's litres and value come out right. The reading's operator has it
-- from the opening. Not on a nozzle whose meter was replaced or reset in the shift.
CREATE TABLE pump_reading_handovers (
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  nozzle_id   uuid NOT NULL,
  at_reading  numeric(14,3) NOT NULL CHECK (at_reading >= 0),
  salesman    text NOT NULL CHECK (char_length(btrim(salesman)) BETWEEN 1 AND 80),
  PRIMARY KEY (shift_id, nozzle_id, at_reading),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);

-- A rate change inside a shift: each nozzle of the product gives its meter reading at the moment the
-- new rate took effect, so the litres before it sell at the old rate and those after at the new one.
CREATE TABLE pump_rate_readings (
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  nozzle_id   uuid NOT NULL,
  rate_id     uuid NOT NULL REFERENCES pump_rates(id),
  reading     numeric(14,3) NOT NULL CHECK (reading >= 0),
  PRIMARY KEY (shift_id, nozzle_id, rate_id),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);

-- Litres of a shift already billed on approved sales invoices: each invoice line is counted by
-- one shift only, with its number and litres as they were when counted.
CREATE TABLE pump_shift_bills (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  invoice_id  uuid NOT NULL,
  line_no     int NOT NULL,
  item_id     uuid NOT NULL,
  doc_ref     text NOT NULL CHECK (char_length(doc_ref) BETWEEN 1 AND 40),
  litres      numeric(14,3) NOT NULL CHECK (litres > 0),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  FOREIGN KEY (invoice_id, line_no) REFERENCES sales_invoice_lines (invoice_id, line_no),
  UNIQUE (invoice_id, line_no)
);

-- Other products sold over the counter in a shift (lubricants, 2T oil, AdBlue, coolant): billed at
-- close to the summary party at the rate given (tax included), the cash in the shift's drawer.
CREATE TABLE pump_counter_sales (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(14,3) NOT NULL CHECK (qty > 0),
  rate        numeric(12,2) NOT NULL CHECK (rate > 0),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  list_rate   numeric(12,2),  -- the item's price, tax included, when the sale went below it
  proposed_by uuid REFERENCES users(id),
  approved_by uuid REFERENCES users(id),  -- a sale below the price stands once someone else approves it
  invoice_id  uuid UNIQUE REFERENCES sales_invoices(id),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);

-- How the litres left after bills are resolved: a summary sale at a real price, or a documented variance.
CREATE TABLE pump_resolutions (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  item_id     uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('summary_sale', 'variance')),
  litres      numeric(14,3) NOT NULL CHECK (litres <> 0),
  rate        numeric(12,2),
  amount      numeric(14,2),
  reason      text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 1 AND 200),
  approved_by uuid REFERENCES users(id),
  proposed_by uuid REFERENCES users(id),  -- who entered it; a variance is approved by someone else
  invoice_id  uuid UNIQUE REFERENCES sales_invoices(id),  -- the sales invoice the summary sale posted as
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  CHECK ((kind = 'summary_sale') = (rate IS NOT NULL AND amount IS NOT NULL)),
  CHECK (invoice_id IS NULL OR kind = 'summary_sale')
);

-- Fuel On Call orders: a delivery a customer booked before the trip, numbered per branch. Delivery
-- slips that fulfil it name it, over one trip or several; when their shifts close it reads part
-- delivered until the litres booked are delivered. What is left can be closed short with a reason,
-- and the litres booked changed only by an amendment with a reason, never below what is delivered.
CREATE TABLE pump_orders (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL,
  branch_id     uuid NOT NULL,
  order_no      int NOT NULL CHECK (order_no > 0),
  customer_id   uuid NOT NULL REFERENCES customers(id),
  site          text NOT NULL CHECK (char_length(btrim(site)) BETWEEN 1 AND 120),
  vehicle       text NOT NULL CHECK (char_length(btrim(vehicle)) BETWEEN 1 AND 20),
  item_id       uuid NOT NULL REFERENCES items(id),
  litres        numeric(14,3) NOT NULL CHECK (litres > 0),
  wanted_at     timestamptz NOT NULL,
  note          text CHECK (note IS NULL OR char_length(note) <= 200),
  status        text NOT NULL DEFAULT 'booked' CHECK (status IN ('booked', 'part_delivered', 'delivered', 'cancelled', 'short_closed')),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(cancel_reason) <= 200),
  cancelled_litres numeric(14,3) NOT NULL DEFAULT 0 CHECK (cancelled_litres >= 0),  -- booked litres given up: all on a cancel, the rest on a short close
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  cancelled_by  uuid REFERENCES users(id),
  cancelled_at  timestamptz,
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  UNIQUE (branch_id, order_no),
  CHECK ((status IN ('cancelled', 'short_closed')) = (cancel_reason IS NOT NULL)),
  CHECK (cancelled_litres <= litres)
);

-- A delivery that did not happen as booked: failed (nobody took it, the site was closed) or
-- returned (the fuel came back on the bowser). Neither makes a sale or a receivable; the fuel stays
-- in the bowser's stock, and the order stays open for another trip.
CREATE TABLE pump_delivery_attempts (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  order_id    uuid NOT NULL REFERENCES pump_orders(id),
  shift_id    uuid NOT NULL,
  outcome     text NOT NULL CHECK (outcome IN ('failed', 'returned')),
  litres      numeric(14,3) NOT NULL DEFAULT 0 CHECK (litres >= 0),  -- fuel brought back on the bowser
  reason      text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id)
);
CREATE INDEX ON pump_delivery_attempts (order_id);

-- Every change to an order's litres, with why: the order's history.
CREATE TABLE pump_order_amendments (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  order_id    uuid NOT NULL REFERENCES pump_orders(id),
  old_litres  numeric(14,3) NOT NULL,
  new_litres  numeric(14,3) NOT NULL CHECK (new_litres > 0),
  reason      text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);

-- Credit slips: litres a credit customer's vehicle took during the shift, at the pump rate. Each
-- counts toward the shift like a bill and, when the shift closes, posts as an approved sales invoice
-- to the customer. A slip number is used once at a branch.
CREATE TABLE pump_credit_slips (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  branch_id   uuid NOT NULL,
  slip_no     text NOT NULL CHECK (char_length(btrim(slip_no)) BETWEEN 1 AND 30),
  customer_id uuid NOT NULL REFERENCES customers(id),
  vehicle     text NOT NULL CHECK (char_length(btrim(vehicle)) BETWEEN 1 AND 20),
  site        text CHECK (site IS NULL OR char_length(btrim(site)) BETWEEN 1 AND 120),  -- where a bowser delivered
  charge      numeric(14,2) NOT NULL DEFAULT 0 CHECK (charge >= 0),  -- a delivery charge, tax included
  -- Where a bowser delivered, as the driver's phone placed it, and when: the trip's route.
  latitude    numeric(9,6) CHECK (latitude IS NULL OR latitude BETWEEN -90 AND 90),
  longitude   numeric(9,6) CHECK (longitude IS NULL OR longitude BETWEEN -180 AND 180),
  pinned_at   timestamptz,
  salesman    text CHECK (salesman IS NULL OR char_length(salesman) BETWEEN 1 AND 60),  -- who filled on credit, as named on the readings
  CHECK ((latitude IS NULL) = (longitude IS NULL) AND (latitude IS NULL) = (pinned_at IS NULL)),
  order_id    uuid REFERENCES pump_orders(id),                        -- the booked order it fulfils, wholly or in part
  machine     text CHECK (machine IS NULL OR char_length(btrim(machine)) BETWEEN 1 AND 60),        -- the machine or generator filled at the site
  received_by text CHECK (received_by IS NULL OR char_length(btrim(received_by)) BETWEEN 1 AND 80), -- who signed for it: the delivery proof
  item_id     uuid NOT NULL REFERENCES items(id),
  litres      numeric(14,3) NOT NULL CHECK (litres > 0),
  rate        numeric(12,2) NOT NULL CHECK (rate > 0),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  invoice_id  uuid UNIQUE REFERENCES sales_invoices(id),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  UNIQUE (branch_id, slip_no)
);

-- The litres sold out of each tank; their sum per product equals the litres sold by meter.
CREATE TABLE pump_tank_allocations (
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  tank_id     uuid NOT NULL,
  litres      numeric(14,3) NOT NULL CHECK (litres >= 0),
  PRIMARY KEY (shift_id, tank_id),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id)
);

CREATE TABLE pump_tenders (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  mode        text NOT NULL CHECK (mode IN ('cash', 'upi', 'card', 'fleet', 'credit')),  -- fleet: an oil company's fleet card
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  reference   text CHECK (reference IS NULL OR char_length(reference) <= 60),
  salesman    text CHECK (salesman IS NULL OR char_length(salesman) BETWEEN 1 AND 60),  -- who handed it in, as named on the readings
  payment_id  uuid UNIQUE REFERENCES payments(id),  -- the receipt a cash, UPI or card tender posted as
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  CHECK (payment_id IS NULL OR mode <> 'credit')
);

-- Cash in and out of the drawer besides sales: a collection from a customer in; expenses, payments
-- to an employee, returns, transfers out and a salesman's shortage out. Each names who or what it
-- is for, and posts when the shift closes: a collection as a receipt from the customer, a payment
-- to or shortage of an employee to Salary advances, the others to their account, all against the
-- branch's cash account.
CREATE TABLE pump_cash_lines (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  shift_id    uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('collection', 'expense', 'employee_payment', 'return', 'transfer_out', 'shortage', 'excess')),  -- excess: cash over what the shift expects, in
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  note        text NOT NULL CHECK (char_length(btrim(note)) BETWEEN 1 AND 120),
  customer_id uuid REFERENCES customers(id),   -- collection
  employee_id uuid REFERENCES employees(id),   -- employee payment, shortage
  account_id  uuid REFERENCES accounts(id),    -- expense, return, transfer out
  payment_id  uuid UNIQUE REFERENCES payments(id),  -- the receipt a collection posted as
  proposed_by uuid REFERENCES users(id),  -- who entered it
  approved_by uuid REFERENCES users(id),  -- a salesman's shortage: approved by someone other than who entered it
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  CHECK ((kind = 'collection') = (customer_id IS NOT NULL)),
  CHECK ((kind IN ('employee_payment', 'shortage')) = (employee_id IS NOT NULL)),
  CHECK ((kind IN ('expense', 'return', 'transfer_out', 'excess')) = (account_id IS NOT NULL)),
  CHECK (payment_id IS NULL OR kind = 'collection')
);

-- Cash handed over, and taken: a salesman's cash to the shift manager while the shift is open, and
-- the closed shift's cash from the shift manager to the day manager. The receiver counts it; what
-- they counted against what was handed over is the difference, explained when it is not nil.
CREATE TABLE pump_cash_handovers (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  shift_id     uuid NOT NULL,
  stage        text NOT NULL CHECK (stage IN ('salesman', 'day')),
  from_name    text NOT NULL CHECK (char_length(btrim(from_name)) BETWEEN 1 AND 80),  -- the salesman, or the shift manager's name
  from_user    uuid REFERENCES users(id),           -- the shift manager handing over to the day
  to_user      uuid NOT NULL REFERENCES users(id),  -- who takes the cash
  amount       numeric(14,2) NOT NULL CHECK (amount >= 0),  -- handed over
  handed_at    timestamptz NOT NULL DEFAULT now(),
  counted      numeric(14,2) CHECK (counted >= 0),  -- what the receiver counted, once accepted
  accepted_at  timestamptz,
  difference   numeric(14,2) GENERATED ALWAYS AS (counted - amount) STORED,
  note         text CHECK (note IS NULL OR char_length(btrim(note)) BETWEEN 1 AND 200),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE,
  CHECK ((counted IS NULL) = (accepted_at IS NULL)),
  CHECK (stage = 'salesman' OR (from_user IS NOT NULL AND from_user <> to_user)),
  CHECK (counted IS NULL OR counted = amount OR note IS NOT NULL)
);
CREATE UNIQUE INDEX pump_cash_handovers_one ON pump_cash_handovers (shift_id, stage, lower(from_name));

CREATE TABLE pump_dips (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  tank_id      uuid NOT NULL,
  measured_at  timestamptz NOT NULL,
  measured     numeric(14,3) NOT NULL CHECK (measured >= 0),
  dip_mm       numeric(8,1) CHECK (dip_mm IS NULL OR dip_mm >= 0),  -- the rod reading, when given in millimetres
  water_mm     numeric(6,1) CHECK (water_mm IS NULL OR water_mm >= 0),  -- water at the bottom, by water-finding paste
  book         numeric(14,3) NOT NULL,
  status       text NOT NULL CHECK (status IN ('matched', 'pending', 'approved', 'rejected')),
  reason       text CHECK (reason IS NULL OR char_length(reason) <= 200),
  measured_by  uuid REFERENCES users(id),
  checked_by   uuid REFERENCES users(id),
  checked_at   timestamptz,
  adjustment_id uuid UNIQUE REFERENCES stock_docs(id),  -- the stock adjustment an approved difference posted as
  -- Why an approved difference arose: fuel lost to the air or heat (evaporation, temperature), fuel
  -- gone short (a leak, a theft), more than the book (excess), or a wrong reading (measuring error).
  cause        text CHECK (cause IS NULL OR cause IN ('evaporation', 'temperature', 'shortage', 'excess', 'measuring_error')),
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id),
  CHECK (checked_by IS NULL OR checked_by <> measured_by),
  CHECK (status <> 'approved' OR cause IS NOT NULL)
);

-- Tanker receipts: an approved purchase bill line unloaded into a tank. The dips before and after
-- unloading give the litres the tank took; with the density on the challan and the one measured,
-- they are the evidence. Litres short of (or over) the bill, or a density off the challan by more
-- than 3 kg/m3, wait for a second person; an approved difference posts as a stock adjustment. A bill
-- line is unloaded once.
CREATE TABLE pump_receipts (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id        uuid NOT NULL,
  branch_id         uuid NOT NULL,
  tank_id           uuid NOT NULL,
  bill_id           uuid,               -- a tanker on a purchase bill line,
  line_no           int,
  transfer_id       uuid,               -- or a bowser filled by a received stock transfer line
  transfer_line     int,
  vehicle           text NOT NULL CHECK (char_length(btrim(vehicle)) BETWEEN 1 AND 20),
  received_at       timestamptz NOT NULL,
  billed            numeric(14,3) NOT NULL CHECK (billed > 0),
  dip_before        numeric(14,3) NOT NULL CHECK (dip_before >= 0),
  dip_after         numeric(14,3) NOT NULL CHECK (dip_after > dip_before),
  before_mm         numeric(8,1) CHECK (before_mm IS NULL OR before_mm >= 0),  -- the rod readings, when given in millimetres
  after_mm          numeric(8,1) CHECK (after_mm IS NULL OR after_mm >= 0),
  density_challan   numeric(7,1) NOT NULL CHECK (density_challan BETWEEN 600 AND 1000),
  density_measured  numeric(7,1) NOT NULL CHECK (density_measured BETWEEN 600 AND 1000),
  temperature       numeric(4,1) CHECK (temperature BETWEEN -10 AND 60),
  status            text NOT NULL CHECK (status IN ('matched', 'pending', 'approved', 'rejected')),
  reason            text CHECK (reason IS NULL OR char_length(reason) <= 200),
  recorded_by       uuid REFERENCES users(id),
  checked_by        uuid REFERENCES users(id),
  checked_at        timestamptz,
  adjustment_id     uuid UNIQUE REFERENCES stock_docs(id),  -- the stock adjustment an approved difference posted as
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id),
  FOREIGN KEY (bill_id, line_no) REFERENCES purchase_bill_lines (bill_id, line_no),
  FOREIGN KEY (transfer_id, transfer_line) REFERENCES stock_doc_lines (doc_id, line_no),
  UNIQUE (bill_id, line_no),
  UNIQUE (transfer_id, transfer_line),
  CHECK ((bill_id IS NOT NULL AND line_no IS NOT NULL AND transfer_id IS NULL AND transfer_line IS NULL)
      OR (bill_id IS NULL AND line_no IS NULL AND transfer_id IS NOT NULL AND transfer_line IS NOT NULL)),
  CHECK (checked_by IS NULL OR checked_by <> recorded_by)
);
CREATE INDEX ON pump_receipts (tank_id, received_at);

-- The daily density register: a tank's density observed with its temperature, and at 15 °C from
-- the conversion table, one record a tank a day. off_challan marks one more than 3 kg/m3 from the
-- density on the tank's last tanker receipt.
CREATE TABLE pump_densities (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  branch_id    uuid NOT NULL,
  tank_id      uuid NOT NULL,
  day          date NOT NULL,
  observed     numeric(7,1) NOT NULL CHECK (observed BETWEEN 600 AND 1000),
  temperature  numeric(4,1) NOT NULL CHECK (temperature BETWEEN -10 AND 60),
  at15         numeric(7,1) NOT NULL CHECK (at15 BETWEEN 600 AND 1000),
  off_challan  boolean NOT NULL DEFAULT false,
  note         text CHECK (note IS NULL OR char_length(note) <= 200),
  recorded_by  uuid REFERENCES users(id),
  recorded_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id),
  UNIQUE (tank_id, day)
);

-- A nozzle's 5-litre measure check: what the measure read when the nozzle delivered 5 litres. One
-- off by more than 25 ml fails; a nozzle whose latest check failed pumps nothing in a closing shift.
CREATE TABLE pump_measure_checks (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  branch_id    uuid NOT NULL,
  nozzle_id    uuid NOT NULL REFERENCES pump_nozzles(id),
  measured_ml  int NOT NULL CHECK (measured_ml BETWEEN 4000 AND 6000),
  passed       boolean NOT NULL,
  note         text CHECK (note IS NULL OR char_length(note) <= 200),
  checked_by   uuid REFERENCES users(id),
  checked_at   timestamptz NOT NULL DEFAULT clock_timestamp(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX ON pump_measure_checks (nozzle_id, checked_at DESC);

-- A Fuel On Call trip: the bowser shift's driver and the vehicle's km at the start and end.
CREATE TABLE pump_trips (
  shift_id    uuid PRIMARY KEY,
  company_id  uuid NOT NULL,
  driver      text NOT NULL CHECK (char_length(btrim(driver)) BETWEEN 1 AND 80),
  helper      text CHECK (helper IS NULL OR char_length(btrim(helper)) BETWEEN 1 AND 80),
  km_start    numeric(10,1) NOT NULL CHECK (km_start >= 0),
  km_end      numeric(10,1) CHECK (km_end IS NULL OR km_end >= km_start),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);

-- A closed shift's cash movements post under their own source.
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation','sales.delivery_challan','pump.shift','pump.settlement','pump.claim'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['pump_tanks', 'pump_tank_charts', 'pump_branches', 'pump_loss_limits', 'pump_customer_vehicles', 'pump_compliance', 'pump_counter_sales', 'pump_settlements', 'pump_customer_discounts', 'pump_complaints', 'pump_nozzles', 'pump_nozzle_tanks', 'pump_rates', 'pump_days', 'pump_shifts', 'pump_readings', 'pump_rate_readings',
                           'pump_shift_bills', 'pump_orders', 'pump_credit_slips', 'pump_resolutions', 'pump_tank_allocations', 'pump_tenders', 'pump_cash_lines', 'pump_dips', 'pump_receipts', 'pump_densities', 'pump_trips', 'pump_measure_checks', 'pump_delivery_attempts', 'pump_order_amendments', 'pump_reading_handovers', 'pump_cash_handovers'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd
-- Branch-limited people see only their branches' days and setup.
CREATE POLICY branch_limit ON pump_days AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_tanks AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_branches AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_nozzles AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_complaints AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_settlements AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_compliance AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_loss_limits AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_measure_checks AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_densities AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_orders AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_receipts AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- A claim against the oil company or the transporter for a tanker that unloaded short, once its
-- difference is approved. Money recovered posts a journal; a claim given up keeps why.
CREATE TABLE pump_claims (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id           uuid NOT NULL,
  branch_id            uuid NOT NULL,
  receipt_id           uuid NOT NULL UNIQUE REFERENCES pump_receipts(id),
  against              text NOT NULL CHECK (char_length(btrim(against)) BETWEEN 1 AND 80),
  litres               numeric(14,3) NOT NULL CHECK (litres > 0),
  amount               numeric(14,2) NOT NULL CHECK (amount > 0),
  reference            text CHECK (reference IS NULL OR char_length(reference) <= 60),
  status               text NOT NULL CHECK (status IN ('raised', 'recovered', 'dropped')),
  recovered            numeric(14,2) CHECK (recovered IS NULL OR recovered > 0),
  recovered_on         date,
  account_id           uuid REFERENCES accounts(id),
  recovery_account_id  uuid REFERENCES accounts(id),
  drop_reason          text CHECK (drop_reason IS NULL OR char_length(drop_reason) <= 200),
  created_by           uuid NOT NULL REFERENCES users(id),
  created_at           timestamptz NOT NULL DEFAULT now(),
  closed_by            uuid REFERENCES users(id),
  closed_at            timestamptz,
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK ((status = 'recovered') = (recovered IS NOT NULL AND recovered_on IS NOT NULL AND account_id IS NOT NULL AND recovery_account_id IS NOT NULL)),
  CHECK ((status = 'dropped') = (drop_reason IS NOT NULL))
);
ALTER TABLE pump_claims ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_claims FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_claims
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pump_claims AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- +goose Down
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation','sales.delivery_challan'));
DROP TABLE pump_claims, pump_cash_handovers, pump_reading_handovers, pump_delivery_attempts, pump_order_amendments, pump_measure_checks, pump_trips, pump_densities, pump_receipts, pump_dips, pump_cash_lines, pump_tenders, pump_tank_allocations, pump_resolutions, pump_credit_slips, pump_orders, pump_shift_bills,
  pump_rate_readings, pump_readings, pump_shifts, pump_counter_sales, pump_settlements, pump_customer_discounts, pump_complaints, pump_days, pump_compliance, pump_customer_vehicles, pump_loss_limits, pump_branches, pump_rates, pump_nozzle_tanks, pump_nozzles, pump_tank_charts, pump_tanks;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'pump.%');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'pump.%');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'pump.%');
DELETE FROM resources WHERE code LIKE 'pump.%';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'pump');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'pump');
DELETE FROM modules WHERE code = 'pump';
