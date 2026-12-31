-- Day-level Correction Mode (Rajan's yes of 31 Dec 2026 to review Day Start, Tank Position, Meter
-- Reading and the Daily MIS the same way as the shift screens). Forward only.
--
--   * A closed day can be reopened for correction (status correction) with a reason: its Day Start
--     header, tank position, MIS narration and its latest shift can then be corrected, and it closes
--     again with the usual day-close checks. Each round keeps its reason, who and when, and the day's
--     header, rates, tank position, meters, MIS and shifts before and after.

-- +goose Up
ALTER TABLE pump_days DROP CONSTRAINT pump_days_status_check;
ALTER TABLE pump_days ADD CONSTRAINT pump_days_status_check CHECK (status IN ('open', 'closed', 'correction'));
ALTER TABLE pump_days ADD COLUMN correction_round int NOT NULL DEFAULT 0 CHECK (correction_round >= 0);

CREATE TABLE pump_day_corrections (
  id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
  company_id uuid NOT NULL REFERENCES companies(id),
  day_id     uuid NOT NULL REFERENCES pump_days(id),
  round      int NOT NULL CHECK (round > 0),
  reason     text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 250),
  before     jsonb NOT NULL,
  after      jsonb,
  opened_by  uuid NOT NULL REFERENCES users(id),
  opened_at  timestamptz NOT NULL DEFAULT now(),
  closed_by  uuid REFERENCES users(id),
  closed_at  timestamptz,
  UNIQUE (day_id, round),
  CHECK ((closed_at IS NULL) = (closed_by IS NULL) AND (closed_at IS NULL) = (after IS NULL))
);
ALTER TABLE pump_day_corrections ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_day_corrections FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_day_corrections
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON pump_day_corrections TO erp_app;

-- +goose Down
UPDATE pump_days SET status = 'closed' WHERE status = 'correction';
DROP TABLE IF EXISTS pump_day_corrections;
ALTER TABLE pump_days DROP COLUMN IF EXISTS correction_round;
ALTER TABLE pump_days DROP CONSTRAINT pump_days_status_check;
ALTER TABLE pump_days ADD CONSTRAINT pump_days_status_check CHECK (status IN ('open', 'closed'));
