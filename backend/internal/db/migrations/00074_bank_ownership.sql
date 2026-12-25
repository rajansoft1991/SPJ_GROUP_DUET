-- G6b: a cash or bank account is owned by the company, or by one branch, and may
-- list the users allowed to operate it. Existing accounts stay company-owned with
-- an empty operator list, so current payment rights keep working until operators
-- are assigned.

-- +goose Up
ALTER TABLE accounts ADD COLUMN owner_branch_id uuid REFERENCES branches(id);
ALTER TABLE accounts ADD CONSTRAINT accounts_owner_branch_cash_bank
  CHECK (owner_branch_id IS NULL OR group_code = 'cash_bank');

CREATE TABLE bank_account_operators (
  account_id uuid NOT NULL REFERENCES accounts(id) ON DELETE CASCADE,
  company_id uuid NOT NULL REFERENCES companies(id),
  user_id    uuid NOT NULL REFERENCES users(id),
  PRIMARY KEY (account_id, user_id)
);
CREATE INDEX bank_account_operators_user ON bank_account_operators (company_id, user_id);

ALTER TABLE bank_account_operators ENABLE ROW LEVEL SECURITY;
ALTER TABLE bank_account_operators FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON bank_account_operators
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, DELETE ON bank_account_operators TO erp_app;

-- +goose Down
DROP TABLE IF EXISTS bank_account_operators;
ALTER TABLE accounts DROP CONSTRAINT IF EXISTS accounts_owner_branch_cash_bank;
ALTER TABLE accounts DROP COLUMN IF EXISTS owner_branch_id;
