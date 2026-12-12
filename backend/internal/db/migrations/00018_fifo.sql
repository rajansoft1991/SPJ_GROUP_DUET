-- +goose Up
-- FIFO costing, chosen per company beside weighted average. stock_costs still keeps the running
-- quantity and value of each item at each branch; with FIFO, stock_layers also keeps what that
-- stock is made of: one layer per receipt, oldest first, so goods leave at the cost of the oldest
-- receipts still on hand. The layers of a position always add up to its quantity and value.
ALTER TABLE companies ADD COLUMN costing_method text NOT NULL DEFAULT 'weighted_average'
  CHECK (costing_method IN ('weighted_average', 'fifo'));

CREATE TABLE stock_layers (
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL REFERENCES branches(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  seq         integer NOT NULL,              -- order of receipt within the position, oldest first
  received_on date NOT NULL,
  qty         numeric(18,3) NOT NULL CHECK (qty > 0),
  value       numeric(18,2) NOT NULL,
  PRIMARY KEY (company_id, branch_id, item_id, seq)
);

ALTER TABLE stock_layers ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_layers FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON stock_layers
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON stock_layers TO erp_app;

-- +goose Down
DROP TABLE stock_layers;
ALTER TABLE companies DROP COLUMN costing_method;
