-- +goose Up
-- T40 (MASTER-03): effective-dated GST and TDS references of a group. Nothing is seeded: until a
-- rule is entered from an approved source, the fixed GST slabs and TDS sections apply as before.
-- A rule only guides new and edited documents; saved lines and deductions keep their own values.
CREATE TABLE tax_reference_rules (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id       uuid NOT NULL REFERENCES company_groups(id),
  kind           text NOT NULL CHECK (kind IN ('gst_rate', 'gst_hsn', 'tds_section')),
  code           text NOT NULL CHECK (char_length(code) BETWEEN 1 AND 30),
  entry_id       uuid,
  rate           numeric(5,2) NOT NULL CHECK (rate >= 0 AND rate <= 100),
  threshold      text CHECK (threshold IS NULL OR char_length(threshold) BETWEEN 1 AND 120),
  effective_from date NOT NULL,
  effective_to   date CHECK (effective_to IS NULL OR effective_to >= effective_from),
  source         text NOT NULL CHECK (char_length(source) BETWEEN 3 AND 200),
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'withdrawn')),
  version        int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by     uuid NOT NULL REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_by     uuid REFERENCES users(id),
  updated_at     timestamptz,
  FOREIGN KEY (group_id, entry_id) REFERENCES reference_entries (group_id, id),
  CHECK ((kind = 'gst_rate') = (entry_id IS NULL)),
  CHECK (kind = 'tds_section' OR threshold IS NULL),
  CHECK (kind <> 'tds_section' OR (rate > 0 AND rate <= 30))
);
CREATE INDEX tax_reference_rules_key ON tax_reference_rules (group_id, kind, code, effective_from) WHERE status = 'active';

-- +goose StatementBegin
CREATE FUNCTION tax_reference_rule_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' AND (NEW.group_id <> OLD.group_id OR NEW.kind <> OLD.kind OR NEW.code <> OLD.code
      OR NEW.entry_id IS DISTINCT FROM OLD.entry_id OR NEW.rate <> OLD.rate OR NEW.threshold IS DISTINCT FROM OLD.threshold
      OR NEW.effective_from <> OLD.effective_from OR NEW.source <> OLD.source OR OLD.status = 'withdrawn') THEN
    RAISE EXCEPTION 'tax_reference_rules: a saved rule is only ended or withdrawn' USING ERRCODE = '23514';
  END IF;
  IF NEW.status = 'active' THEN
    PERFORM pg_advisory_xact_lock(hashtextextended('tax_reference_rules:' || NEW.group_id::text, 0));
    IF EXISTS (SELECT 1 FROM tax_reference_rules o
                WHERE o.group_id = NEW.group_id AND o.kind = NEW.kind AND o.code = NEW.code AND o.id <> NEW.id
                  AND o.status = 'active'
                  AND daterange(o.effective_from, o.effective_to, '[]') && daterange(NEW.effective_from, NEW.effective_to, '[]')) THEN
      RAISE EXCEPTION 'tax_reference_rules: overlapping rule' USING ERRCODE = '23P01', CONSTRAINT = 'tax_reference_rules_overlap';
    END IF;
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER tax_reference_rule_guard BEFORE INSERT OR UPDATE ON tax_reference_rules FOR EACH ROW EXECUTE FUNCTION tax_reference_rule_guard();

ALTER TABLE tax_reference_rules ENABLE ROW LEVEL SECURITY;
ALTER TABLE tax_reference_rules FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON tax_reference_rules
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON tax_reference_rules TO erp_app;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM tax_reference_rules) THEN
    RAISE EXCEPTION 'preserve dated tax references and restore the backup taken before this migration';
  END IF;
END $$;
-- +goose StatementEnd
DROP TABLE tax_reference_rules;
DROP FUNCTION tax_reference_rule_guard();
