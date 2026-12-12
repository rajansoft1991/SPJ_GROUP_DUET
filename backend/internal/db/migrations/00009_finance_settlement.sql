-- +goose Up
-- Payments and receipts, bank reconciliation and year-end closing.
--
-- A receipt from a customer or a payment to a supplier is a document like the others: a draft
-- until approved, numbered from its branch's series (HO/RV/2627/0001, HO/PV/2627/0001), cancelled
-- only by a reversing entry. On approval it posts Dr Bank / Cr Trade receivables (a receipt) or
-- Dr Trade payables / Cr Bank (a payment), and settles the invoices or bills it is allocated to.
-- Whatever is not allocated stays on the party's account as an advance.

CREATE TABLE payments (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  kind             text NOT NULL CHECK (kind IN ('receipt','payment')),
  party_type       text NOT NULL CHECK (party_type IN ('customer','supplier')),
  party_id         uuid NOT NULL,
  party_name       text NOT NULL,
  account_id       uuid NOT NULL REFERENCES accounts(id),   -- the cash or bank account
  payment_no       text,
  payment_date     date NOT NULL,
  amount           numeric(18,2) NOT NULL CHECK (amount > 0),
  mode             text NOT NULL CHECK (mode IN ('cash','cheque','transfer','upi','card')),
  instrument_no    text,          -- cheque number, UTR or card reference
  instrument_date  date,          -- cheque date
  reference        text,
  narration        text NOT NULL DEFAULT '',
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','posted','cancelled')),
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
  UNIQUE (company_id, payment_no),
  CHECK ((kind = 'receipt') = (party_type = 'customer'))
);
CREATE INDEX ON payments (company_id, payment_date DESC);
CREATE INDEX ON payments (company_id, party_id);
CREATE UNIQUE INDEX ON payments (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

-- Which invoices (receipts) or bills (payments) a payment settles. Settled amounts count only
-- once the payment is approved; they are kept on the documents as amount_paid.
CREATE TABLE payment_allocations (
  payment_id  uuid NOT NULL REFERENCES payments(id) ON DELETE CASCADE,
  company_id  uuid NOT NULL REFERENCES companies(id),
  doc_type    text NOT NULL CHECK (doc_type IN ('sales.invoice','purchase.bill')),
  doc_id      uuid NOT NULL,
  amount      numeric(18,2) NOT NULL CHECK (amount > 0),
  PRIMARY KEY (payment_id, doc_id)
);
CREATE INDEX ON payment_allocations (doc_id);

ALTER TABLE sales_invoices ADD COLUMN amount_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (amount_paid >= 0);
ALTER TABLE purchase_bills ADD COLUMN amount_paid numeric(18,2) NOT NULL DEFAULT 0 CHECK (amount_paid >= 0);

-- Bank reconciliation: the day the bank cleared a line of a bank account, and the statements
-- reconciled so far.
CREATE TABLE bank_clearances (
  entry_id    uuid NOT NULL,
  line_no     int  NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  account_id  uuid NOT NULL REFERENCES accounts(id),
  cleared_on  date NOT NULL,
  cleared_by  uuid NOT NULL REFERENCES users(id),
  cleared_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (entry_id, line_no),
  FOREIGN KEY (entry_id, line_no) REFERENCES journal_lines (entry_id, line_no) ON DELETE CASCADE
);
CREATE INDEX ON bank_clearances (account_id, cleared_on);

CREATE TABLE bank_reconciliations (
  id                  uuid PRIMARY KEY,
  company_id          uuid NOT NULL REFERENCES companies(id),
  account_id          uuid NOT NULL REFERENCES accounts(id),
  statement_date      date NOT NULL,
  statement_balance   numeric(18,2) NOT NULL,
  book_balance        numeric(18,2) NOT NULL,
  uncleared_receipts  numeric(18,2) NOT NULL,
  uncleared_payments  numeric(18,2) NOT NULL,
  created_by          uuid NOT NULL REFERENCES users(id),
  created_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (account_id, statement_date)
);

-- Year-end closing. Closing a financial year moves each branch's income and expenses for the
-- year to Reserves and surplus, and locks the books up to its last day. Reopening the latest
-- closed year reverses its closing entries and lifts the lock.
CREATE TABLE fiscal_closings (
  id             uuid PRIMARY KEY,
  company_id     uuid NOT NULL REFERENCES companies(id),
  fiscal_year    text NOT NULL,            -- 2526 for April 2025 to March 2026
  start_date     date NOT NULL,
  end_date       date NOT NULL,
  profit         numeric(18,2) NOT NULL,   -- net profit (negative: loss) moved to reserves
  closed_by      uuid NOT NULL REFERENCES users(id),
  closed_at      timestamptz NOT NULL DEFAULT now(),
  reopened_by    uuid REFERENCES users(id),
  reopened_at    timestamptz,
  reopen_reason  text
);
CREATE UNIQUE INDEX fiscal_closings_open ON fiscal_closings (company_id, fiscal_year) WHERE reopened_at IS NULL;

-- Payments and closings post journal entries too. A closing posts one entry per branch, all
-- with the closing as their source, so the one-posting-per-document rule leaves closings out.
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing'));
DROP INDEX journal_entries_posting;
CREATE UNIQUE INDEX journal_entries_posting ON journal_entries (source_id)
  WHERE source_id IS NOT NULL AND reversal_of IS NULL AND source <> 'finance.closing';

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['payments','payment_allocations','bank_clearances','bank_reconciliations','fiscal_closings'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- A branch-limited user sees only their branches' payments.
CREATE POLICY branch_limit ON payments AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE ON payments, bank_reconciliations, fiscal_closings TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON payment_allocations, bank_clearances TO erp_app;

-- Two new screens. Every role gets on them what it already holds on their nearest neighbour,
-- as a wildcard grant would have given it: year-end closing follows journal entries, GST returns
-- follow the financial statements.
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, v.code, v.name, v.ord
  FROM (VALUES ('finance', 'finance.period', 'Year-end closing', 5),
               ('reports', 'reports.gst',    'GST returns',      5)) AS v(module, code, name, ord)
  JOIN modules m ON m.code = v.module;

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE (r.code = 'finance.period' AND a.code IN ('VIEW','READ','APPROVE','DELETE','DOWNLOAD','PRINT'))
    OR (r.code = 'reports.gst' AND a.code IN ('VIEW','READ','DOWNLOAD','PRINT'));

INSERT INTO role_permissions (role_id, resource_id, action_id, scope)
SELECT rp.role_id, nr.id, rp.action_id, rp.scope
  FROM role_permissions rp
  JOIN resources src ON src.id = rp.resource_id
  JOIN resources nr  ON (src.code, nr.code) IN (('finance.journal','finance.period'), ('reports.finance','reports.gst'))
  JOIN resource_actions ra ON ra.resource_id = nr.id AND ra.action_id = rp.action_id
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('finance.period','reports.gst'));
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code IN ('finance.period','reports.gst'));
DELETE FROM resources WHERE code IN ('finance.period','reports.gst');
-- The entries of receipts, payments and closings go with them: reversals first, for their reference.
DELETE FROM journal_entries WHERE source IN ('finance.payment','finance.closing') AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source IN ('finance.payment','finance.closing');
DROP INDEX journal_entries_posting;
CREATE UNIQUE INDEX journal_entries_posting ON journal_entries (source_id) WHERE source_id IS NOT NULL AND reversal_of IS NULL;
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer'));
DROP TABLE fiscal_closings;
DROP TABLE bank_reconciliations;
DROP TABLE bank_clearances;
ALTER TABLE purchase_bills DROP COLUMN amount_paid;
ALTER TABLE sales_invoices DROP COLUMN amount_paid;
DROP TABLE payment_allocations;
DROP TABLE payments;
