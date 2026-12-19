-- F24 (B05): a business type narrows a grant inside its place (G1, Rajan 2026-12-14; access policy
-- approved 2026-12-17). A company or branch grant with rows here applies only at the active
-- branches of that place that are mapped to one of the listed types, while the company still has
-- that type and it is not in the recycle bin. A grant with no rows here keeps its whole place, as
-- before. A narrowed grant is never company-wide and gives no administration rights. Empty for
-- every existing database: no grant changes reach (no backfill).

-- +goose Up
CREATE TABLE role_assignment_types (
  assignment_id    uuid NOT NULL REFERENCES role_assignments(id) ON DELETE CASCADE,
  business_type_id uuid NOT NULL REFERENCES business_types(id),
  PRIMARY KEY (assignment_id, business_type_id)
);
CREATE INDEX role_assignment_types_type ON role_assignment_types (business_type_id);

-- Only a company or branch grant can be narrowed, and only by a type the company has.
-- +goose StatementBegin
CREATE FUNCTION role_assignment_types_check() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM role_assignments ra
      LEFT JOIN branches b ON b.id = ra.branch_id
      JOIN company_business_types cbt
        ON cbt.company_id = COALESCE(ra.company_id, b.company_id) AND cbt.business_type_id = NEW.business_type_id
     WHERE ra.id = NEW.assignment_id AND (ra.company_id IS NOT NULL OR ra.branch_id IS NOT NULL)) THEN
    RAISE EXCEPTION 'a business type narrows only a company or branch grant, with a type of that company'
      USING ERRCODE = 'check_violation';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER role_assignment_types_check BEFORE INSERT OR UPDATE ON role_assignment_types
  FOR EACH ROW EXECUTE FUNCTION role_assignment_types_check();

-- +goose Down
DROP TABLE role_assignment_types;
DROP FUNCTION role_assignment_types_check();
