-- +goose Up
-- Inventory: what an item is (goods carry stock, services do not), the stock ledger every approved
-- document writes to, and the two documents of the store itself: stock adjustments and transfers.
-- Stock is kept per branch; a branch is the location.

ALTER TABLE items
  ADD COLUMN kind          text NOT NULL DEFAULT 'goods' CHECK (kind IN ('goods','service')),
  ADD COLUMN reorder_level numeric(18,3) NOT NULL DEFAULT 0 CHECK (reorder_level >= 0),
  ADD COLUMN created_by    uuid REFERENCES users(id),
  ADD COLUMN updated_by    uuid REFERENCES users(id),
  ADD COLUMN updated_at    timestamptz;
-- SAC codes, used for services, all start with 99.
UPDATE items SET kind = 'service' WHERE hsn_code LIKE '99%';

-- The stock ledger. A row per item line of an approved document; cancelling the document adds
-- the opposite rows (reversal), so the ledger is never edited and balances at any date add up.
CREATE TABLE stock_moves (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  seq         bigint GENERATED ALWAYS AS IDENTITY,       -- order of writing, for running balances
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES branches(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  move_date   date NOT NULL,                              -- the document's date
  doc_type    text NOT NULL CHECK (doc_type IN ('sales.invoice','purchase.bill',
                                                'inventory.stock_adjustment','inventory.stock_transfer')),
  doc_id      uuid NOT NULL,
  doc_no      text NOT NULL,
  line_no     int NOT NULL,
  qty         numeric(18,3) NOT NULL CHECK (qty <> 0),   -- in the item's unit; + in, - out
  rate        numeric(18,2) NOT NULL DEFAULT 0,          -- the document's rate per unit, for reference
  narration   text NOT NULL DEFAULT '',                  -- customer, supplier, other branch or reason
  reversal    boolean NOT NULL DEFAULT false,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX ON stock_moves (company_id, item_id, branch_id, move_date, seq);
CREATE INDEX ON stock_moves (company_id, branch_id, move_date);
CREATE INDEX ON stock_moves (doc_type, doc_id);

-- Stock adjustments (counts, damage, opening stock) and transfers between branches share one shape.
CREATE TABLE stock_docs (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  kind             text NOT NULL CHECK (kind IN ('adjustment','transfer')),
  branch_id        uuid NOT NULL REFERENCES branches(id),  -- where stock is adjusted, or sent from
  to_branch_id     uuid REFERENCES branches(id),           -- transfers: where it is sent to
  doc_no           text,                                   -- given on approval: BHW/SA/2627/0001, BHW/ST/2627/0001
  doc_date         date NOT NULL,
  reason           text CHECK (reason IN ('opening','count','damage','expiry','loss','other')),
  reference        text,
  notes            text,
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
  UNIQUE (company_id, doc_no),
  CHECK ((kind = 'adjustment' AND to_branch_id IS NULL AND reason IS NOT NULL)
      OR (kind = 'transfer' AND to_branch_id IS NOT NULL AND to_branch_id <> branch_id AND reason IS NULL))
);
CREATE INDEX ON stock_docs (company_id, kind, branch_id, doc_date DESC);
CREATE UNIQUE INDEX ON stock_docs (company_id, idempotency_key) WHERE idempotency_key IS NOT NULL;

CREATE TABLE stock_doc_lines (
  doc_id      uuid NOT NULL REFERENCES stock_docs(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(18,3) NOT NULL CHECK (qty <> 0),   -- adjustments: + adds, - removes; transfers: > 0
  rate        numeric(18,2) NOT NULL DEFAULT 0 CHECK (rate >= 0),
  value       numeric(18,2) NOT NULL DEFAULT 0,
  note        text,
  PRIMARY KEY (doc_id, line_no)
);

-- Stock moves for the invoices and bills approved before this migration. Written before
-- row-level security is switched on, since a migration has no company context.
INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, created_by, created_at)
SELECT d.company_id, d.branch_id, l.item_id, d.invoice_date, 'sales.invoice', d.id, d.invoice_no, l.line_no,
       -l.quantity, round(l.taxable / l.quantity, 2), COALESCE(d.customer->>'name', ''), d.posted_by, COALESCE(d.posted_at, now())
  FROM sales_invoices d
  JOIN sales_invoice_lines l ON l.invoice_id = d.id
  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
 WHERE d.status = 'posted' AND d.deleted_at IS NULL;

INSERT INTO stock_moves (company_id, branch_id, item_id, move_date, doc_type, doc_id, doc_no, line_no, qty, rate, narration, created_by, created_at)
SELECT d.company_id, d.branch_id, l.item_id, d.bill_date, 'purchase.bill', d.id, d.bill_no, l.line_no,
       l.quantity, round(l.taxable / l.quantity, 2), COALESCE(d.supplier->>'name', ''), d.posted_by, COALESCE(d.posted_at, now())
  FROM purchase_bills d
  JOIN purchase_bill_lines l ON l.bill_id = d.id
  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
 WHERE d.status = 'posted' AND d.deleted_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['stock_moves','stock_docs','stock_doc_lines'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- A branch-limited user reads the moves of their branches only. Writing is not limited here:
-- approving a transfer writes the receiving branch's moves too, and the API checks the right
-- to approve at the sending branch.
CREATE POLICY branch_limit ON stock_moves AS RESTRICTIVE FOR SELECT
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

-- Either end of a transfer may see it.
CREATE POLICY branch_limit ON stock_docs AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[])
         OR to_branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON stock_moves, stock_docs, stock_doc_lines TO erp_app;
GRANT USAGE ON SEQUENCE stock_moves_seq_seq TO erp_app;

-- +goose Down
DROP TABLE stock_doc_lines;
DROP TABLE stock_docs;
DROP TABLE stock_moves;
ALTER TABLE items DROP COLUMN kind, DROP COLUMN reorder_level, DROP COLUMN created_by, DROP COLUMN updated_by, DROP COLUMN updated_at;
