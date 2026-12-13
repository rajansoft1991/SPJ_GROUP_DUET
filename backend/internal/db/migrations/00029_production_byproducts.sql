-- +goose Up
-- By-products and scrap of a production order: other goods that come out of making the finished
-- item (off-cuts, broken pieces, a second grade). Each is brought into the branch's stock at the
-- rate the order gives it, and that value comes off the cost of the finished goods, so the
-- components and overhead are still accounted for in full.

CREATE TABLE production_order_outputs (
  order_id    uuid NOT NULL REFERENCES production_orders(id) ON DELETE CASCADE,
  line_no     int NOT NULL,
  company_id  uuid NOT NULL REFERENCES companies(id),
  item_id     uuid NOT NULL REFERENCES items(id),
  qty         numeric(18,3) NOT NULL CHECK (qty > 0),
  rate        numeric(18,2) NOT NULL DEFAULT 0 CHECK (rate >= 0),  -- per unit
  value       numeric(18,2) NOT NULL DEFAULT 0,                    -- set on completion
  note        text NOT NULL DEFAULT '',
  PRIMARY KEY (order_id, line_no)
);

ALTER TABLE production_orders ADD COLUMN byproduct_value numeric(18,2) NOT NULL DEFAULT 0;

ALTER TABLE production_order_outputs ENABLE ROW LEVEL SECURITY;
ALTER TABLE production_order_outputs FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON production_order_outputs
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE, DELETE ON production_order_outputs TO erp_app;

-- +goose Down
ALTER TABLE production_orders DROP COLUMN byproduct_value;
DROP TABLE production_order_outputs;
