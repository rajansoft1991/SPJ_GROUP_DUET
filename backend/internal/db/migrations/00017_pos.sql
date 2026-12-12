-- +goose Up
-- Point of sale: cash sessions and counter sales at stores.
--
-- A cashier opens a cash session at a branch with the cash in the drawer (the float). Every sale is
-- billed inside the cashier's open session and is final the moment it is saved: it gets its number
-- (AND/POS/2627/0001), the goods leave the branch's stock at their average cost, and it posts to
-- Finance. Prices at the counter include GST, as on a price tag; the sale works the tax back out of
-- them. A sale is paid in cash, by UPI, by card, or a mix. While the session is open, a sale can be
-- cancelled, which puts the goods back and reverses its entry.
--
-- Closing the session counts the cash: expected is the float plus cash sales less the cash of
-- cancelled sales; any difference is booked as cash short or excess.

CREATE TABLE pos_sessions (
  id             uuid PRIMARY KEY,
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL REFERENCES branches(id),
  session_no     text NOT NULL,                              -- AND/SES/2627/0001
  session_date   date NOT NULL,                              -- the day it was opened; its sales are dated so
  opening_cash   numeric(18,2) NOT NULL CHECK (opening_cash >= 0),
  status         text NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  counted_cash   numeric(18,2),                              -- set on closing
  expected_cash  numeric(18,2),
  difference     numeric(18,2),
  close_notes    text NOT NULL DEFAULT '',
  version        int NOT NULL DEFAULT 1,
  opened_by      uuid NOT NULL REFERENCES users(id),
  opened_at      timestamptz NOT NULL DEFAULT now(),
  closed_by      uuid REFERENCES users(id),
  closed_at      timestamptz,
  UNIQUE (company_id, session_no)
);
CREATE INDEX ON pos_sessions (company_id, branch_id, opened_at DESC);
-- One open session per cashier at a branch.
CREATE UNIQUE INDEX ON pos_sessions (branch_id, opened_by) WHERE status = 'open';

CREATE TABLE pos_sales (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  session_id       uuid NOT NULL REFERENCES pos_sessions(id),
  sale_no          text NOT NULL,
  sale_date        date NOT NULL,
  place_of_supply  char(2) NOT NULL,                         -- the store's state: counter sales are intra-state
  customer_name    text NOT NULL DEFAULT '',
  customer_phone   text NOT NULL DEFAULT '',
  subtotal         numeric(18,2) NOT NULL,                   -- taxable value
  cgst             numeric(18,2) NOT NULL,
  sgst             numeric(18,2) NOT NULL,
  round_off        numeric(18,2) NOT NULL,
  total            numeric(18,2) NOT NULL,
  cash             numeric(18,2) NOT NULL DEFAULT 0 CHECK (cash >= 0),   -- kept, after change
  upi              numeric(18,2) NOT NULL DEFAULT 0 CHECK (upi >= 0),
  card             numeric(18,2) NOT NULL DEFAULT 0 CHECK (card >= 0),
  tendered         numeric(18,2) NOT NULL DEFAULT 0,          -- cash handed over
  change_due       numeric(18,2) NOT NULL DEFAULT 0,
  payment_ref      text NOT NULL DEFAULT '',                 -- UPI or card reference
  status           text NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
  print_count      int NOT NULL DEFAULT 0,
  idempotency_key  uuid,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  cancelled_by     uuid REFERENCES users(id),
  cancelled_at     timestamptz,
  cancel_reason    text,
  UNIQUE (company_id, sale_no),
  CHECK (cash + upi + card = total)
);
CREATE INDEX ON pos_sales (company_id, branch_id, sale_date DESC);
CREATE INDEX ON pos_sales (session_id);
CREATE UNIQUE INDEX ON pos_sales (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE pos_sale_lines (
  sale_id       uuid NOT NULL REFERENCES pos_sales(id) ON DELETE CASCADE,
  line_no       int NOT NULL,
  company_id    uuid NOT NULL REFERENCES companies(id),
  item_id       uuid NOT NULL REFERENCES items(id),
  description   text NOT NULL,
  hsn_code      text NOT NULL,
  quantity      numeric(18,3) NOT NULL CHECK (quantity > 0),
  unit          text NOT NULL,
  price         numeric(18,2) NOT NULL CHECK (price >= 0),  -- per unit, GST included
  discount_pct  numeric(5,2) NOT NULL DEFAULT 0 CHECK (discount_pct BETWEEN 0 AND 100),
  gst_rate      numeric(5,2) NOT NULL,
  taxable       numeric(18,2) NOT NULL,
  cgst          numeric(18,2) NOT NULL,
  sgst          numeric(18,2) NOT NULL,
  total         numeric(18,2) NOT NULL,                     -- quantity x price less discount
  PRIMARY KEY (sale_id, line_no)
);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order','pos.sale'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order',
  'pos.sale','pos.session'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['pos_sessions','pos_sales','pos_sale_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['pos_sessions','pos_sales'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
             OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON pos_sessions, pos_sales, pos_sale_lines TO erp_app;

-- +goose Down
DELETE FROM journal_lines WHERE entry_id IN (SELECT id FROM journal_entries WHERE source IN ('pos.sale','pos.session'));
DELETE FROM journal_entries WHERE source IN ('pos.sale','pos.session') AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source IN ('pos.sale','pos.session');
DELETE FROM stock_moves WHERE doc_type = 'pos.sale';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order'));
DROP TABLE pos_sale_lines, pos_sales, pos_sessions;
