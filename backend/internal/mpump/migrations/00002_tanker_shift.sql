-- Moving Pump stage 2 (Rajan's prompt of 31 Dec 2026): the shift, its Tanker Detail (each metered
-- unit's opening and closing meter and driver) and the four tanker vouchers: Pump Test, Transfer Qty,
-- Net Sale Qty (with the actual and the billed valuation kept apart) and Shortage/Excess. A line is
-- never deleted: a cancelled line keeps its reason. A transfer moves litres between two units at once
-- (two unit moves sharing its id); deliveries, flush and shortage/excess move unit stock when the
-- shift closes (stage 4), so an open shift's figures can still be corrected.
-- +goose Up
CREATE TABLE mpump_shifts (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  day_id        uuid NOT NULL,
  shift_no      int NOT NULL CHECK (shift_no BETWEEN 1 AND 5),
  ref_no        text NOT NULL,
  supervisor_id uuid NOT NULL REFERENCES employees(id),
  start_at      timestamptz NOT NULL,
  end_at        timestamptz NOT NULL CHECK (end_at > start_at),
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'correction')),
  correction_round int NOT NULL DEFAULT 0,
  version       int NOT NULL DEFAULT 1,
  opened_by     uuid REFERENCES users(id),
  opened_at     timestamptz NOT NULL DEFAULT now(),
  updated_by    uuid REFERENCES users(id),
  updated_at    timestamptz,
  closed_by     uuid REFERENCES users(id),
  closed_at     timestamptz,
  UNIQUE (company_id, id),
  UNIQUE (day_id, shift_no),
  UNIQUE (company_id, ref_no),
  FOREIGN KEY (company_id, day_id) REFERENCES mpump_days (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Tanker Detail: each metered unit's meters on the shift and the driver.
CREATE TABLE mpump_shift_meters (
  company_id uuid NOT NULL,
  shift_id   uuid NOT NULL,
  unit_id    uuid NOT NULL,
  item_id    uuid NOT NULL REFERENCES items(id),
  opening    numeric(14,3) NOT NULL CHECK (opening >= 0),
  closing    numeric(14,3) CHECK (closing IS NULL OR closing >= opening),
  driver_id  uuid REFERENCES employees(id),
  PRIMARY KEY (shift_id, unit_id),
  FOREIGN KEY (company_id, shift_id) REFERENCES mpump_shifts (company_id, id),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id)
);

-- The four tanker vouchers share one table: kind says which, and the columns each kind needs are checked.
CREATE TABLE mpump_lines (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL,
  branch_id     uuid NOT NULL,
  shift_id      uuid NOT NULL,
  unit_id       uuid NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('test', 'transfer', 'delivery', 'shortage', 'excess')),
  item_id       uuid NOT NULL REFERENCES items(id),
  -- the measured meter interval (tests, transfers, deliveries)
  opening       numeric(14,3) CHECK (opening IS NULL OR opening >= 0),
  closing       numeric(14,3),
  qty           numeric(14,3) NOT NULL CHECK (qty > 0),
  qty_reason    text CHECK (qty_reason IS NULL OR char_length(btrim(qty_reason)) BETWEEN 3 AND 250),
  -- a pump test: the fuel went back into the same unit (returned) or was used up (flush)
  disposal      text CHECK (disposal IS NULL OR disposal IN ('returned', 'flush')),
  -- a transfer: the receiving unit
  to_unit_id    uuid,
  -- a delivery: who and what, the actual valuation and the billed valuation
  category      text CHECK (category IS NULL OR category IN ('customer', 'day_manager', 'supervisor', 'dsm', 'driver', 'employee')),
  customer_id   uuid REFERENCES customers(id),
  employee_id   uuid REFERENCES employees(id),
  vehicle_no    text CHECK (vehicle_no IS NULL OR char_length(btrim(vehicle_no)) BETWEEN 1 AND 15),
  rate_type     text CHECK (rate_type IS NULL OR rate_type IN ('day', 'up', 'down', 'manual')),
  rate          numeric(14,2),
  amount        numeric(14,2),
  billed_rate_type text CHECK (billed_rate_type IS NULL OR billed_rate_type IN ('day', 'up', 'down', 'manual')),
  billed_rate   numeric(14,2),
  billed_qty    numeric(14,3),
  billed_amount numeric(14,2),
  difference    numeric(14,2),
  challan       text CHECK (challan IS NULL OR char_length(challan) <= 50),
  remarks       text CHECK (remarks IS NULL OR char_length(remarks) <= 250),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 250),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  cancelled_by  uuid REFERENCES users(id),
  cancelled_at  timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (company_id, shift_id) REFERENCES mpump_shifts (company_id, id),
  FOREIGN KEY (company_id, unit_id) REFERENCES mpump_units (company_id, id),
  FOREIGN KEY (company_id, to_unit_id) REFERENCES mpump_units (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
  CHECK (kind NOT IN ('test', 'transfer', 'delivery') OR (opening IS NOT NULL AND closing IS NOT NULL AND closing > opening)),
  CHECK ((kind = 'test') = (disposal IS NOT NULL)),
  CHECK ((kind = 'transfer') = (to_unit_id IS NOT NULL) AND (to_unit_id IS NULL OR to_unit_id <> unit_id)),
  CHECK ((kind = 'delivery') = (category IS NOT NULL)),
  CHECK (kind <> 'delivery' OR (vehicle_no IS NOT NULL AND rate_type IS NOT NULL AND rate > 0 AND amount > 0 AND billed_rate_type IS NOT NULL
                                AND billed_rate > 0 AND billed_qty > 0 AND billed_amount > 0 AND difference = amount - billed_amount
                                AND ((category = 'customer') = (customer_id IS NOT NULL)) AND ((category = 'customer') = (employee_id IS NULL)))),
  CHECK (kind NOT IN ('shortage', 'excess') OR (opening IS NULL AND to_unit_id IS NULL))
);
CREATE INDEX mpump_lines_shift ON mpump_lines (shift_id, unit_id, kind);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['mpump_shifts', 'mpump_shift_meters', 'mpump_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['mpump_shifts', 'mpump_lines'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE mpump_lines, mpump_shift_meters, mpump_shifts;
