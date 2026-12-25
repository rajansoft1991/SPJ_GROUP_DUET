-- WA-07: company-owned locations get row-level security for the restricted runtime role
-- erp_app. G7-01 (00071) made each location belong to one company; this policy keeps a
-- restricted session from reading or writing another company's rows. Application checks stay.

-- +goose Up
ALTER TABLE locations ENABLE ROW LEVEL SECURITY;
ALTER TABLE locations FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON locations
  USING (
    (company_id IS NOT NULL AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
    OR (company_id IS NULL AND group_id IN (
          SELECT c.group_id FROM companies c
           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  )
  WITH CHECK (
    (company_id IS NOT NULL AND company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
    OR (company_id IS NULL AND group_id IN (
          SELECT c.group_id FROM companies c
           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  );

-- +goose Down
DROP POLICY IF EXISTS company_isolation ON locations;
ALTER TABLE locations NO FORCE ROW LEVEL SECURITY;
ALTER TABLE locations DISABLE ROW LEVEL SECURITY;
