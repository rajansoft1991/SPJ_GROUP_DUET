-- +goose Up
-- A reorder level for one branch, overriding the item's own level there. The item's level applies
-- at every branch that has no row here; a row with level 0 means stock is not watched at that branch.
CREATE TABLE item_branch_levels (
  company_id     uuid NOT NULL REFERENCES companies(id),
  item_id        uuid NOT NULL REFERENCES items(id) ON DELETE CASCADE,
  branch_id      uuid NOT NULL REFERENCES branches(id),
  reorder_level  numeric(18,3) NOT NULL CHECK (reorder_level >= 0),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (item_id, branch_id)
);
CREATE INDEX item_branch_levels_company ON item_branch_levels (company_id);

ALTER TABLE item_branch_levels ENABLE ROW LEVEL SECURITY;
ALTER TABLE item_branch_levels FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON item_branch_levels
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON item_branch_levels TO erp_app;

-- +goose Down
DROP TABLE item_branch_levels;
