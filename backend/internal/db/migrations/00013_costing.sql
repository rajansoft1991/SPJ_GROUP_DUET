-- +goose Up
-- Weighted-average (moving average) costing. Every stock move now carries its value at cost, and
-- stock_costs keeps the running quantity and value of each item at each branch. Goods coming in
-- add their purchase value; goods going out leave at the average cost of what is on hand.
ALTER TABLE stock_moves ADD COLUMN value numeric(18,2); -- at cost, + in, - out; set by the API
-- A move may change only the value, such as a bill priced differently from its goods receipt.
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_qty_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_qty_check CHECK (qty <> 0 OR value IS NOT NULL);

CREATE TABLE stock_costs (
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES branches(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(18,3) NOT NULL DEFAULT 0,
  value       numeric(18,2) NOT NULL DEFAULT 0,
  last_rate   numeric(18,2) NOT NULL DEFAULT 0,  -- average cost per unit when stock was last above zero
  updated_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (company_id, branch_id, item_id)
);

-- Company isolation only: approving a transfer prices the goods at the sending branch and adds
-- them at the receiving one, and the API decides who may see which branch's figures.
ALTER TABLE stock_costs ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_costs FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON stock_costs
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON stock_costs TO erp_app;

-- +goose Down
DROP TABLE stock_costs;
DELETE FROM stock_moves WHERE qty = 0;
ALTER TABLE stock_moves DROP CONSTRAINT stock_moves_qty_check;
ALTER TABLE stock_moves ADD CONSTRAINT stock_moves_qty_check CHECK (qty <> 0);
ALTER TABLE stock_moves DROP COLUMN value;
