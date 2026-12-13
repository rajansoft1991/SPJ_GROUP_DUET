-- +goose Up
-- Point of sale: business buyers, buyers from other states, and goods brought back to the counter.
--
-- A counter sale may now carry the buyer's GSTIN. The place of supply is then the buyer's state
-- (the first two digits of the GSTIN); for a buyer without a GSTIN it is the store's state unless
-- the cashier picks the state the goods go to. When that state is not the store's, the sale is
-- inter-state and carries IGST in place of CGST and SGST.
--
-- A counter return takes goods of an earlier sale back at the same store, in an open cash session
-- of the person taking them back: the goods come back into stock at the cost the sale took them
-- out at, the sale's GST and the posting are reversed for the part returned, and the money goes
-- back in cash, by UPI or to the card. A return is a credit note for GST. Cash paid back comes out
-- of the drawer, so it lowers the cash expected when the session closes. While the session is
-- open, a return can be cancelled.

ALTER TABLE pos_sales ADD COLUMN customer_gstin text NOT NULL DEFAULT '',
  ADD COLUMN igst numeric(18,2) NOT NULL DEFAULT 0;
ALTER TABLE pos_sale_lines ADD COLUMN igst numeric(18,2) NOT NULL DEFAULT 0;

CREATE TABLE pos_returns (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  session_id       uuid NOT NULL REFERENCES pos_sessions(id),  -- the session the money went back from
  sale_id          uuid NOT NULL REFERENCES pos_sales(id),
  return_no        text NOT NULL,                              -- AND/PRT/2627/0001
  return_date      date NOT NULL,
  place_of_supply  char(2) NOT NULL,                           -- as on the sale
  customer_gstin   text NOT NULL DEFAULT '',
  customer_name    text NOT NULL DEFAULT '',
  customer_phone   text NOT NULL DEFAULT '',
  reason           text NOT NULL,
  subtotal         numeric(18,2) NOT NULL,
  cgst             numeric(18,2) NOT NULL,
  sgst             numeric(18,2) NOT NULL,
  igst             numeric(18,2) NOT NULL,
  round_off        numeric(18,2) NOT NULL,
  total            numeric(18,2) NOT NULL,
  cash             numeric(18,2) NOT NULL DEFAULT 0 CHECK (cash >= 0),
  upi              numeric(18,2) NOT NULL DEFAULT 0 CHECK (upi >= 0),
  card             numeric(18,2) NOT NULL DEFAULT 0 CHECK (card >= 0),
  payment_ref      text NOT NULL DEFAULT '',
  status           text NOT NULL DEFAULT 'posted' CHECK (status IN ('posted','cancelled')),
  idempotency_key  uuid,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  cancelled_by     uuid REFERENCES users(id),
  cancelled_at     timestamptz,
  cancel_reason    text,
  UNIQUE (company_id, return_no),
  CHECK (cash + upi + card = total)
);
CREATE INDEX ON pos_returns (company_id, branch_id, return_date DESC);
CREATE INDEX ON pos_returns (session_id);
CREATE INDEX ON pos_returns (sale_id);
CREATE UNIQUE INDEX ON pos_returns (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE pos_return_lines (
  return_id     uuid NOT NULL REFERENCES pos_returns(id) ON DELETE CASCADE,
  line_no       int NOT NULL,
  company_id    uuid NOT NULL REFERENCES companies(id),
  sale_line_no  int NOT NULL,
  item_id       uuid NOT NULL REFERENCES items(id),
  description   text NOT NULL,
  hsn_code      text NOT NULL,
  quantity      numeric(18,3) NOT NULL CHECK (quantity > 0),
  unit          text NOT NULL,
  price         numeric(18,2) NOT NULL,
  discount_pct  numeric(5,2) NOT NULL DEFAULT 0,
  gst_rate      numeric(5,2) NOT NULL,
  taxable       numeric(18,2) NOT NULL,
  cgst          numeric(18,2) NOT NULL,
  sgst          numeric(18,2) NOT NULL,
  igst          numeric(18,2) NOT NULL,
  total         numeric(18,2) NOT NULL,
  PRIMARY KEY (return_id, line_no)
);

ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order','pos.sale','pos.return'));

ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order',
  'pos.sale','pos.session','inventory.stock_transfer_receipt','pos.return'));

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['pos_returns','pos_return_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
  EXECUTE $p$CREATE POLICY branch_limit ON pos_returns AS RESTRICTIVE
    USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
           OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$;
END
$$;
-- +goose StatementEnd

GRANT SELECT, INSERT, UPDATE, DELETE ON pos_returns, pos_return_lines TO erp_app;

-- +goose Down
DELETE FROM journal_lines WHERE entry_id IN (SELECT id FROM journal_entries WHERE source = 'pos.return');
DELETE FROM journal_entries WHERE source = 'pos.return' AND reversal_of IS NOT NULL;
DELETE FROM journal_entries WHERE source = 'pos.return';
DELETE FROM stock_moves WHERE doc_type = 'pos.return';
ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check;
ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source IN ('manual','sales.invoice',
  'purchase.bill','inventory.stock_adjustment','inventory.stock_transfer','finance.payment','finance.closing',
  'sales.credit_note','purchase.debit_note','purchase.goods_receipt','payroll.run','manufacturing.production_order',
  'pos.sale','pos.session','inventory.stock_transfer_receipt'));
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_doc_type_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_doc_type_check CHECK (doc_type IN ('sales.invoice','purchase.bill',
  'inventory.stock_adjustment','inventory.stock_transfer','sales.credit_note','purchase.debit_note','purchase.goods_receipt',
  'manufacturing.production_order','pos.sale'));
DROP TABLE pos_return_lines, pos_returns;
ALTER TABLE pos_sale_lines DROP COLUMN igst;
ALTER TABLE pos_sales DROP COLUMN customer_gstin, DROP COLUMN igst;
