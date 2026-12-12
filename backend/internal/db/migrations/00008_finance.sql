-- +goose Up
-- Finance: the chart of accounts and the general ledger. Every journal entry balances (debits =
-- credits). Approved sales invoices, purchase bills, stock adjustments and stock transfers post
-- their entries in the same transaction as their approval, through package ledger; people post
-- manual journal vouchers, which are drafts until approved. Nothing posted is edited: cancelling
-- adds a reversing entry, dated like the original. Inventory is perpetual: goods bought go to
-- Stock in hand and their cost leaves it when they are sold.

-- An account's group fixes its nature, which decides where it appears in the statements and
-- which side its balance normally sits on (assets and expenses: debit).
CREATE TABLE accounts (
  id           uuid PRIMARY KEY,
  company_id   uuid NOT NULL REFERENCES companies(id),
  code         text NOT NULL,
  name         text NOT NULL,
  group_code   text NOT NULL CHECK (group_code IN ('fixed_assets','cash_bank','receivables','stock','tax_assets',
                 'current_assets','capital','loans','payables','tax_liabilities','current_liabilities',
                 'sales','other_income','direct_expenses','indirect_expenses')),
  nature       text NOT NULL,
  system_key   text,              -- set on the accounts postings use: receivables, sales_goods, ...
  description  text,
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz,
  UNIQUE (company_id, code),
  UNIQUE (company_id, system_key),
  CHECK (nature = CASE
    WHEN group_code IN ('fixed_assets','cash_bank','receivables','stock','tax_assets','current_assets') THEN 'asset'
    WHEN group_code = 'capital' THEN 'equity'
    WHEN group_code IN ('loans','payables','tax_liabilities','current_liabilities') THEN 'liability'
    WHEN group_code IN ('sales','other_income') THEN 'income'
    ELSE 'expense' END)
);

-- A journal entry: a manual voucher, or the posting of a document (source). A posting carries the
-- document's number; a manual voucher gets BR/JV/2627/0001 on approval.
CREATE TABLE journal_entries (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),  -- where it is booked; a transfer's sending branch
  to_branch_id     uuid REFERENCES branches(id),           -- a transfer's receiving branch, so either end sees it
  source           text NOT NULL CHECK (source IN ('manual','sales.invoice','purchase.bill',
                                                   'inventory.stock_adjustment','inventory.stock_transfer')),
  source_id        uuid,                                   -- the document posted; NULL for manual vouchers
  entry_no         text,
  entry_date       date NOT NULL,
  narration        text NOT NULL DEFAULT '',
  reference        text,
  total            numeric(18,2) NOT NULL DEFAULT 0,       -- the sum of the debits
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
  reversal_of      uuid REFERENCES journal_entries(id),    -- set on the entry that reverses another
  print_count      int NOT NULL DEFAULT 0,
  version          int NOT NULL DEFAULT 1,
  idempotency_key  uuid,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid REFERENCES users(id),
  updated_at       timestamptz,
  posted_by        uuid REFERENCES users(id),
  posted_at        timestamptz,
  cancelled_by     uuid REFERENCES users(id),
  cancelled_at     timestamptz,
  cancel_reason    text,
  deleted_at       timestamptz,
  CHECK ((source = 'manual') = (source_id IS NULL))
);
CREATE INDEX ON journal_entries (company_id, entry_date DESC);
CREATE INDEX ON journal_entries (source, source_id);
CREATE UNIQUE INDEX journal_entries_number ON journal_entries (company_id, entry_no)
  WHERE source = 'manual' AND reversal_of IS NULL AND entry_no IS NOT NULL;
CREATE UNIQUE INDEX journal_entries_idempotency ON journal_entries (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;
-- A document is posted once, and reversed at most once.
CREATE UNIQUE INDEX journal_entries_posting ON journal_entries (source_id) WHERE source_id IS NOT NULL AND reversal_of IS NULL;
CREATE UNIQUE INDEX journal_entries_reversal ON journal_entries (reversal_of) WHERE reversal_of IS NOT NULL;

-- One side per line. Customer and supplier balances are kept on the receivables and payables
-- accounts, with the party on each line.
CREATE TABLE journal_lines (
  entry_id    uuid NOT NULL REFERENCES journal_entries(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES branches(id),
  account_id  uuid NOT NULL REFERENCES accounts(id),
  party_type  text CHECK (party_type IN ('customer','supplier')),
  party_id    uuid,
  debit       numeric(18,2) NOT NULL DEFAULT 0 CHECK (debit >= 0),
  credit      numeric(18,2) NOT NULL DEFAULT 0 CHECK (credit >= 0),
  narration   text,
  PRIMARY KEY (entry_id, line_no),
  CHECK ((debit > 0) <> (credit > 0)),
  CHECK ((party_type IS NULL) = (party_id IS NULL))
);
CREATE INDEX ON journal_lines (company_id, account_id, branch_id);
CREATE INDEX ON journal_lines (party_id) WHERE party_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['accounts','journal_entries','journal_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- A branch-limited user reads the lines of their branches only. Writing is not limited here:
-- approving a transfer posts the receiving branch's lines too, and the API checks the right to
-- approve at the sending branch.
CREATE POLICY branch_limit ON journal_lines AS RESTRICTIVE FOR SELECT
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

CREATE POLICY branch_limit ON journal_entries AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[])
         OR to_branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE ON accounts, journal_entries TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON journal_lines TO erp_app;

-- +goose Down
DROP TABLE journal_lines;
DROP TABLE journal_entries;
DROP TABLE accounts;
