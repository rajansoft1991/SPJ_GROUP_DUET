-- Moving Pump stage 4 (Rajan's prompt of 31 Dec 2026): shift close with posting and Correction Mode.
-- Every document a shift's close posts through the shared engines (sales invoices, stock adjustments,
-- the shift journal) is kept with the round it belongs to, so a correction reverses exactly what that
-- round posted and the reclose posts afresh. Unit stock moves of the close carry the same round.
-- +goose Up
CREATE TABLE mpump_postings (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  shift_id    uuid NOT NULL,
  round       int NOT NULL CHECK (round >= 0),
  kind        text NOT NULL CHECK (kind IN ('invoice', 'adjustment', 'journal', 'reclass')),
  doc_id      uuid NOT NULL,
  doc_no      text,
  source_id   uuid,
  what        text NOT NULL CHECK (char_length(what) BETWEEN 1 AND 250),
  amount      numeric(14,2),
  reversed_at timestamptz,
  reversed_by uuid REFERENCES users(id),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, shift_id) REFERENCES mpump_shifts (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX mpump_postings_shift ON mpump_postings (shift_id, round);

CREATE TABLE mpump_corrections (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  level       text NOT NULL CHECK (level IN ('day', 'shift')),
  record_id   uuid NOT NULL,
  round       int NOT NULL CHECK (round > 0),
  reason      text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 250),
  opened_by   uuid REFERENCES users(id),
  opened_at   timestamptz NOT NULL DEFAULT now(),
  reversed    jsonb NOT NULL DEFAULT '{}',
  reclosed_by uuid REFERENCES users(id),
  reclosed_at timestamptz,
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  UNIQUE (level, record_id, round)
);

ALTER TABLE mpump_unit_moves ADD COLUMN round int NOT NULL DEFAULT 0;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['mpump_postings', 'mpump_corrections'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- The shift journal's source, added to Common's list of journal sources.
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  SELECT array_agg(m[1]) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m;
  IF NOT 'mpump.shift' = ANY (vals) THEN
    vals := vals || ARRAY['mpump.shift'];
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
  IF EXISTS (SELECT 1 FROM journal_entries WHERE source = 'mpump.shift') THEN
    RAISE EXCEPTION 'Moving Pump shift journals exist; schema 4 is kept';
  END IF;
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  SELECT array_agg(m[1]) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m WHERE m[1] <> 'mpump.shift';
  EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
  EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
END $$;
-- +goose StatementEnd
ALTER TABLE mpump_unit_moves DROP COLUMN round;
DROP TABLE mpump_corrections, mpump_postings;
