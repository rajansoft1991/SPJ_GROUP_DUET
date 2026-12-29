-- +goose Up
-- Rack Receive (Rajan's screens, 29 Dec 2026): the rake's railway papers and charges as his Rack
-- Details screen keeps them, the Rack Received Products lines, and the attached CRR copy. A rake is
-- still one handling_jobs row: R.R. No is rr_no, arrival is placed_at and departure is released_at.

-- Rake types (01-21 Wagon, 22-42 Wagon...), demurrage types (Round O Clock DC...) and admin charge
-- particulars the company keeps for its rakes.
CREATE TABLE handling_rake_lookups (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  kind        text NOT NULL CHECK (kind IN ('rake_type', 'demurrage_type', 'admin_charge')),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX handling_rake_lookups_name_key ON handling_rake_lookups (company_id, kind, lower(btrim(name)));

ALTER TABLE handling_jobs
  -- Rack Receive Reference No: the company's own number for the rake, RR and 8 digits.
  ADD COLUMN ref_no           text CHECK (ref_no IS NULL OR ref_no ~ '^RR[0-9]{8}$'),
  ADD COLUMN rake_date        date,
  ADD COLUMN da_no            text CHECK (da_no IS NULL OR char_length(btrim(da_no)) BETWEEN 1 AND 40),
  ADD COLUMN da_date          date,
  ADD COLUMN rr_date          date,
  ADD COLUMN crr_no           text CHECK (crr_no IS NULL OR char_length(btrim(crr_no)) BETWEEN 1 AND 40),
  ADD COLUMN crr_date         date,
  ADD COLUMN wagon_count      int CHECK (wagon_count IS NULL OR wagon_count BETWEEN 1 AND 99),
  ADD COLUMN rake_type_id     uuid REFERENCES handling_rake_lookups(id),
  ADD COLUMN demurrage_type_id uuid REFERENCES handling_rake_lookups(id),
  -- As the railway's CRR shows them; the money posts through Railway charges as before.
  ADD COLUMN demurrage_hours  numeric(8,2) NOT NULL DEFAULT 0 CHECK (demurrage_hours >= 0),
  ADD COLUMN wharfage_hours   numeric(8,2) NOT NULL DEFAULT 0 CHECK (wharfage_hours >= 0),
  ADD COLUMN demurrage_amount numeric(14,2) NOT NULL DEFAULT 0 CHECK (demurrage_amount >= 0),
  ADD COLUMN wharfage_amount  numeric(14,2) NOT NULL DEFAULT 0 CHECK (wharfage_amount >= 0),
  -- Who last changed the rake's entries, and when (the Rack Record register).
  ADD COLUMN updated_by       uuid REFERENCES users(id),
  ADD COLUMN updated_at       timestamptz;
CREATE UNIQUE INDEX handling_jobs_ref_key ON handling_jobs (company_id, ref_no) WHERE ref_no IS NOT NULL;

-- More railway paper sets of one rake: each a D.A., R.R. and C.R.R. number and date (the + on the
-- Receive screen). The first set stays on handling_jobs (rr_no, da_no, crr_no...). An R.R. number is
-- one live rake company-wide, here as on handling_jobs (checked when saved).
CREATE TABLE handling_rake_papers (
  job_id      uuid NOT NULL REFERENCES handling_jobs(id),
  company_id  uuid NOT NULL REFERENCES companies(id),
  line_no     int NOT NULL CHECK (line_no BETWEEN 2 AND 20),
  da_no       text CHECK (da_no IS NULL OR char_length(btrim(da_no)) BETWEEN 1 AND 40),
  da_date     date,
  rr_no       text NOT NULL CHECK (char_length(btrim(rr_no)) BETWEEN 1 AND 40),
  rr_date     date,
  crr_no      text CHECK (crr_no IS NULL OR char_length(btrim(crr_no)) BETWEEN 1 AND 40),
  crr_date    date,
  PRIMARY KEY (job_id, line_no),
  UNIQUE (job_id, rr_no)
);

-- The rake's attached CRR copy: one PDF of up to 100 KB.
CREATE TABLE handling_job_files (
  job_id       uuid NOT NULL REFERENCES handling_jobs(id),
  company_id   uuid NOT NULL REFERENCES companies(id),
  kind         text NOT NULL CHECK (kind = 'crr'),
  file_name    text NOT NULL CHECK (char_length(file_name) BETWEEN 1 AND 120),
  content_type text NOT NULL CHECK (content_type = 'application/pdf'),
  body         bytea NOT NULL CHECK (octet_length(body) BETWEEN 1 AND 102400),
  uploaded_by  uuid REFERENCES users(id),
  uploaded_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (job_id, kind)
);

-- Rack Received Products: what the rake carried, item by item. Quantity is in packs (bags) of the
-- picked pack; the alternate quantity (MT) is worked out from the pack's weight when it has one.
CREATE TABLE handling_rake_products (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id      uuid NOT NULL REFERENCES companies(id),
  job_id          uuid NOT NULL REFERENCES handling_jobs(id),
  item_id         uuid NOT NULL REFERENCES items(id),
  manufacturer_id uuid REFERENCES manufacturers(id),
  packing_size_id uuid REFERENCES packing_sizes(id),
  batch_date      date NOT NULL,
  quantity        numeric(16,3) NOT NULL CHECK (quantity > 0),
  alt_quantity    numeric(16,3) CHECK (alt_quantity IS NULL OR alt_quantity > 0),
  wagons          int NOT NULL CHECK (wagons BETWEEN 0 AND 99),
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  version         int NOT NULL DEFAULT 1
);
CREATE INDEX handling_rake_products_job ON handling_rake_products (job_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_rake_lookups', 'handling_job_files', 'handling_rake_products', 'handling_rake_papers'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE handling_rake_products, handling_job_files, handling_rake_papers;
DROP INDEX handling_jobs_ref_key;
ALTER TABLE handling_jobs DROP COLUMN ref_no, DROP COLUMN rake_date, DROP COLUMN da_no, DROP COLUMN da_date, DROP COLUMN rr_date,
  DROP COLUMN crr_no, DROP COLUMN crr_date, DROP COLUMN wagon_count, DROP COLUMN rake_type_id, DROP COLUMN demurrage_type_id,
  DROP COLUMN demurrage_hours, DROP COLUMN wharfage_hours, DROP COLUMN demurrage_amount, DROP COLUMN wharfage_amount, DROP COLUMN updated_by, DROP COLUMN updated_at;
DROP TABLE handling_rake_lookups;
