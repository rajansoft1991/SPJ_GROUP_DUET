-- Duet D3 (demo branch), Fuel station schema 2, from the second review of PR #126. A new migration,
-- so a database that applied schema 1 keeps it as it is and adds only this.
--   * Cash a day manager counted differently from what was handed over: who is responsible, and the
--     approved resolution (recovered from the person, written off, or taken as income) with the
--     journal it posted. A day closes only once every difference is resolved.
--   * A closed shift taken back: its status, who and why, and the shift that corrects it.
--   * Fuel a returned delivery brought back to the pump, linked once to the tank receipt of the
--     Common stock transfer that carried it.
--   * Opening stock of a product held in several tanks: each tank's share, backed by an accepted
--     dip, proposed by one person and approved by another.
-- +goose Up
ALTER TABLE pump_cash_handovers
  ADD COLUMN responsible_name        text CHECK (responsible_name IS NULL OR char_length(btrim(responsible_name)) BETWEEN 1 AND 80),
  ADD COLUMN responsible_employee_id uuid REFERENCES employees(id),
  ADD COLUMN resolution              text CHECK (resolution IN ('recover', 'write_off', 'excess_income')),
  ADD COLUMN resolution_account_id   uuid REFERENCES accounts(id),
  ADD COLUMN resolution_note         text CHECK (resolution_note IS NULL OR char_length(btrim(resolution_note)) BETWEEN 3 AND 200),
  ADD COLUMN resolved_by             uuid REFERENCES users(id),
  ADD COLUMN resolved_at             timestamptz,
  ADD CONSTRAINT pump_cash_handovers_resolved CHECK ((resolution IS NULL) = (resolved_at IS NULL) AND (resolution IS NULL) = (resolved_by IS NULL));

ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed', 'reversed'));
ALTER TABLE pump_shifts
  ADD COLUMN reversed_by       uuid REFERENCES users(id),
  ADD COLUMN reversed_at       timestamptz,
  ADD COLUMN reverse_reason    text CHECK (reverse_reason IS NULL OR char_length(btrim(reverse_reason)) BETWEEN 3 AND 200),
  ADD COLUMN corrects_shift_id uuid UNIQUE REFERENCES pump_shifts(id),
  ADD CONSTRAINT pump_shifts_reversed CHECK ((status = 'reversed') = (reversed_at IS NOT NULL));

CREATE TABLE pump_return_links (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  attempt_id  uuid NOT NULL UNIQUE REFERENCES pump_delivery_attempts(id),
  receipt_id  uuid NOT NULL REFERENCES pump_receipts(id),
  litres      numeric(14,3) NOT NULL CHECK (litres > 0),
  linked_by   uuid REFERENCES users(id),
  linked_at   timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON pump_return_links (receipt_id);

CREATE TABLE pump_opening_allocations (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  branch_id    uuid NOT NULL,
  item_id      uuid NOT NULL REFERENCES items(id),
  tank_id      uuid NOT NULL,
  litres       numeric(14,3) NOT NULL CHECK (litres >= 0),
  dip_id       uuid NOT NULL REFERENCES pump_dips(id),  -- the accepted dip that shows the tank held it
  book_litres  numeric(14,3) NOT NULL,                   -- the product's stock at the branch when proposed
  status       text NOT NULL CHECK (status IN ('proposed', 'approved', 'rejected')),
  proposed_by  uuid NOT NULL REFERENCES users(id),
  proposed_at  timestamptz NOT NULL DEFAULT now(),
  checked_by   uuid REFERENCES users(id),
  checked_at   timestamptz,
  FOREIGN KEY (company_id, tank_id) REFERENCES pump_tanks (company_id, id),
  CHECK ((status = 'proposed') = (checked_at IS NULL)),
  CHECK (checked_by IS NULL OR checked_by <> proposed_by)
);
CREATE UNIQUE INDEX pump_opening_allocations_live ON pump_opening_allocations (tank_id) WHERE status <> 'rejected';
-- A first dip accepted by an approved opening allocation carries the cause "opening".
ALTER TABLE pump_dips DROP CONSTRAINT pump_dips_cause_check;
ALTER TABLE pump_dips ADD CONSTRAINT pump_dips_cause_check CHECK (cause IS NULL OR cause IN ('evaporation', 'temperature', 'shortage', 'excess', 'measuring_error', 'opening'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['pump_return_links', 'pump_opening_allocations'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd
CREATE POLICY branch_limit ON pump_opening_allocations AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- The cash difference journal's source, added to whatever sources the database allows now (Common
-- may have added its own since schema 1), never replacing them.
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  SELECT array_agg(m[1]) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m;
  IF NOT 'pump.cashdiff' = ANY (vals) THEN
    vals := vals || ARRAY['pump.cashdiff'];
    EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
    EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  IF EXISTS (SELECT 1 FROM journal_entries WHERE source = 'pump.cashdiff') THEN
    RAISE EXCEPTION 'Fuel station cash difference vouchers exist; schema 2 is kept';
  END IF;
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  SELECT array_agg(m[1]) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m WHERE m[1] <> 'pump.cashdiff';
  EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
  EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
END $$;
-- +goose StatementEnd
DROP TABLE pump_opening_allocations, pump_return_links;
UPDATE pump_dips SET cause = 'measuring_error' WHERE cause = 'opening';
ALTER TABLE pump_dips DROP CONSTRAINT pump_dips_cause_check;
ALTER TABLE pump_dips ADD CONSTRAINT pump_dips_cause_check CHECK (cause IS NULL OR cause IN ('evaporation', 'temperature', 'shortage', 'excess', 'measuring_error'));
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_reversed;
ALTER TABLE pump_shifts DROP COLUMN corrects_shift_id, DROP COLUMN reverse_reason, DROP COLUMN reversed_at, DROP COLUMN reversed_by;
ALTER TABLE pump_shifts DROP CONSTRAINT pump_shifts_status_check;
ALTER TABLE pump_shifts ADD CONSTRAINT pump_shifts_status_check CHECK (status IN ('open', 'closed'));
ALTER TABLE pump_cash_handovers DROP CONSTRAINT pump_cash_handovers_resolved;
ALTER TABLE pump_cash_handovers DROP COLUMN resolved_at, DROP COLUMN resolved_by, DROP COLUMN resolution_note,
  DROP COLUMN resolution_account_id, DROP COLUMN resolution, DROP COLUMN responsible_employee_id, DROP COLUMN responsible_name;
