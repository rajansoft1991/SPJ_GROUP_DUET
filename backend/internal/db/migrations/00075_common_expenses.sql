-- G6a: a company common expense is booked once, at Head Office when one is active,
-- or at company level with no branch when the company has none. Allocation moves
-- attribution only. Residual paise stay in the unallocated common balance.

-- +goose Up
ALTER TABLE journal_entries ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE journal_lines ALTER COLUMN branch_id DROP NOT NULL;
ALTER TABLE journal_entries ADD COLUMN company_common boolean NOT NULL DEFAULT false;

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return','finance.allocation'));

CREATE TABLE company_number_series (
  company_id  uuid NOT NULL REFERENCES companies(id),
  doc_type    text NOT NULL,
  fiscal_year text NOT NULL,
  next_no     int NOT NULL DEFAULT 1,
  PRIMARY KEY (company_id, doc_type, fiscal_year)
);

CREATE TABLE expense_allocations (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  source_entry_id uuid NOT NULL REFERENCES journal_entries(id),
  journal_id      uuid REFERENCES journal_entries(id),
  method          text NOT NULL CHECK (method IN ('amount','percent','equal')),
  allocation_date date NOT NULL,
  status          text NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','reversed')),
  created_by      uuid NOT NULL REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  reversed_by     uuid REFERENCES users(id),
  reversed_at     timestamptz,
  reverse_reason  text
);
CREATE INDEX expense_allocations_source ON expense_allocations (source_entry_id, created_at);

CREATE TABLE expense_allocation_lines (
  allocation_id uuid NOT NULL REFERENCES expense_allocations(id) ON DELETE CASCADE,
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL REFERENCES branches(id),
  amount        numeric(18,2) NOT NULL CHECK (amount > 0),
  percent       numeric(7,4),
  PRIMARY KEY (allocation_id, branch_id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['company_number_series','expense_allocations','expense_allocation_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE ON company_number_series TO erp_app;
GRANT SELECT, INSERT, UPDATE ON expense_allocations TO erp_app;
GRANT SELECT, INSERT, DELETE ON expense_allocation_lines TO erp_app;

DROP POLICY branch_limit ON journal_entries;
CREATE POLICY branch_limit ON journal_entries AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[])
         OR to_branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

DROP POLICY branch_limit ON journal_lines;
CREATE POLICY branch_limit ON journal_lines AS RESTRICTIVE FOR SELECT
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- +goose Down
DROP TABLE IF EXISTS expense_allocation_lines;
DROP TABLE IF EXISTS expense_allocations;
DROP TABLE IF EXISTS company_number_series;
DELETE FROM journal_lines WHERE entry_id IN (SELECT id FROM journal_entries WHERE source = 'finance.allocation' OR company_common);
DELETE FROM journal_entries WHERE source = 'finance.allocation' AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source = 'finance.allocation' OR (company_common AND branch_id IS NULL);
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN (
  'manual','sales.invoice','purchase.bill','inventory.stock_adjustment','inventory.stock_transfer',
  'finance.payment','finance.closing','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'payroll.run','manufacturing.production_order','pos.sale','pos.session','inventory.stock_transfer_receipt',
  'pos.return'));
ALTER TABLE journal_entries DROP COLUMN IF EXISTS company_common;
ALTER TABLE journal_lines ALTER COLUMN branch_id SET NOT NULL;
ALTER TABLE journal_entries ALTER COLUMN branch_id SET NOT NULL;
