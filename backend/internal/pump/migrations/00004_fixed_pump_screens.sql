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

-- +goose Down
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
