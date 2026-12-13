-- +goose Up
-- The types of business a company runs at each of its branches (a fuel pump at Palamu, storage at
-- Daltonganj). A branch may only carry types its company has; when the company drops a type, its
-- branches drop it too.
ALTER TABLE branches ADD CONSTRAINT branches_id_company_key UNIQUE (id, company_id);
CREATE TABLE branch_business_types (
  branch_id        uuid NOT NULL,
  company_id       uuid NOT NULL,
  business_type_id uuid NOT NULL,
  PRIMARY KEY (branch_id, business_type_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id) ON DELETE CASCADE,
  FOREIGN KEY (company_id, business_type_id) REFERENCES company_business_types (company_id, business_type_id) ON DELETE CASCADE
);
CREATE INDEX branch_business_types_company_idx ON branch_business_types (company_id, business_type_id);
GRANT SELECT, INSERT, UPDATE, DELETE ON branch_business_types TO erp_app;
-- +goose Down
DROP TABLE branch_business_types;
ALTER TABLE branches DROP CONSTRAINT branches_id_company_key;
