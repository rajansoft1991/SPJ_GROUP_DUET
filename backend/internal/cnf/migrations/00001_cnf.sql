-- Duet (local draft, not pushed): Warehouse (CNF), a plug-in business module (Rajan, 29 Dec 2026). A
-- C&F (clearing and forwarding) agent keeps a principal's goods in its godowns and sends them to the
-- principal's parties against the principal's sale orders. The goods stay the principal's: they never
-- enter the agent's own stock or ledger. Each godown keeps two stocks: the book (virtual) stock, taken
-- down by the lifting certificate that tells the principal the goods went, and the physical stock,
-- taken down by the packing slip when the goods are loaded. Their difference is traced gate pass by
-- gate pass. The agent's handling fee is billed to the principal as a GST sales invoice through the
-- shared engines. Its own schema, tracked in its own version table; no table shared with H&T.
-- +goose Up
INSERT INTO modules (code, name, sort_order) VALUES ('cnf', 'Warehouse (CNF)', 31) ON CONFLICT (code) DO NOTHING;
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, r.code, r.name, r.ord FROM modules m,
  (VALUES ('cnf.setup', 'Warehouse masters: principals, godowns, products, parties and fee agreements', 1),
          ('cnf.order', 'Principal''s sale orders and gate passes', 2),
          ('cnf.stock', 'Stock receipts, lifting certificates, packing slips and stock adjustments', 3),
          ('cnf.bill', 'Handling fee bills to principals', 4)) AS r(code, name, ord)
 WHERE m.code = 'cnf';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code LIKE 'cnf.%' AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'APPROVE');

-- A principal (the company whose goods we keep): its party ledger is a Common customer, billed our fee.
CREATE TABLE cnf_principals (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  customer_id uuid NOT NULL REFERENCES customers(id),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX cnf_principals_code_key ON cnf_principals (company_id, upper(code));

-- A godown of the branch where principals' goods are kept.
CREATE TABLE cnf_godowns (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  capacity_mt numeric(14,3) CHECK (capacity_mt IS NULL OR capacity_mt > 0),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_godowns_code_key ON cnf_godowns (branch_id, upper(code));

-- Staff assigned to a godown. A warehouse manager (the right to edit the masters at the branch) works every
-- godown there; anyone else works only the godowns assigned to them.
CREATE TABLE cnf_godown_staff (
  godown_id  uuid NOT NULL REFERENCES cnf_godowns(id),
  user_id    uuid NOT NULL REFERENCES users(id),
  company_id uuid NOT NULL REFERENCES companies(id),
  branch_id  uuid NOT NULL,
  created_by uuid REFERENCES users(id),
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (godown_id, user_id),
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id)
);

-- A principal's product as the principal names it, with its bag weight.
CREATE TABLE cnf_products (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  principal_id uuid NOT NULL REFERENCES cnf_principals(id),
  code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name         text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  bag_kg       numeric(8,3) CHECK (bag_kg IS NULL OR bag_kg > 0),
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX cnf_products_code_key ON cnf_products (principal_id, upper(code));

-- A principal's party (dealer) the goods are sent to.
CREATE TABLE cnf_parties (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  principal_id uuid NOT NULL REFERENCES cnf_principals(id),
  code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name         text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  gstin        text CHECK (gstin IS NULL OR gstin ~ '^[0-9]{2}[A-Z0-9]{13}$'),
  place        text CHECK (place IS NULL OR char_length(btrim(place)) BETWEEN 1 AND 80),
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX cnf_parties_code_key ON cnf_parties (principal_id, upper(code));

-- Our handling fee from a principal at a branch, from a date: a tonne received and a tonne dispatched
-- (on lifting certificates), billed as the service item (its SAC and GST).
CREATE TABLE cnf_agreements (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  principal_id  uuid NOT NULL REFERENCES cnf_principals(id),
  valid_from    date NOT NULL,
  receipt_rate  numeric(12,2) NOT NULL CHECK (receipt_rate >= 0),
  dispatch_rate numeric(12,2) NOT NULL CHECK (dispatch_rate >= 0),
  CHECK (receipt_rate + dispatch_rate > 0),
  item_id       uuid NOT NULL REFERENCES items(id),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (branch_id, principal_id, valid_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- A fee bill to a principal for a period, on its own GST sales invoice.
CREATE TABLE cnf_bills (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  principal_id uuid NOT NULL REFERENCES cnf_principals(id),
  period_from  date NOT NULL,
  period_to    date NOT NULL,
  receipt_mt   numeric(16,3) NOT NULL,
  dispatch_mt  numeric(16,3) NOT NULL,
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  invoice_id   uuid NOT NULL UNIQUE REFERENCES sales_invoices(id),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (period_to >= period_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Stock in: goods of a principal received into a godown (both stocks go up).
CREATE TABLE cnf_receipts (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  receipt_no    text NOT NULL,
  principal_id  uuid NOT NULL REFERENCES cnf_principals(id),
  godown_id     uuid NOT NULL,
  product_id    uuid NOT NULL REFERENCES cnf_products(id),
  receipt_date  date NOT NULL,
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  damaged_bags  int NOT NULL DEFAULT 0 CHECK (damaged_bags >= 0),
  source        text NOT NULL CHECK (char_length(btrim(source)) BETWEEN 3 AND 120),  -- where it came from: H&T rake and challan, the principal's transfer note
  source_doc    text CHECK (source_doc IS NULL OR char_length(btrim(source_doc)) BETWEEN 1 AND 40),
  truck_no      text CHECK (truck_no IS NULL OR char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  received_by   text NOT NULL CHECK (char_length(btrim(received_by)) BETWEEN 2 AND 80),
  bill_id       uuid REFERENCES cnf_bills(id),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_receipts_no_key ON cnf_receipts (company_id, receipt_no);
-- One live receipt of a principal on one document (an H&T challan, the principal's transfer note).
CREATE UNIQUE INDEX cnf_receipts_doc_key ON cnf_receipts (principal_id, upper(source_doc)) WHERE cancelled_at IS NULL AND source_doc IS NOT NULL;

-- The principal's sale order (delivery order): goods to go to its party.
CREATE TABLE cnf_orders (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  principal_id  uuid NOT NULL REFERENCES cnf_principals(id),
  order_no      text NOT NULL CHECK (char_length(btrim(order_no)) BETWEEN 1 AND 40),
  order_date    date NOT NULL,
  party_id      uuid NOT NULL REFERENCES cnf_parties(id),
  product_id    uuid NOT NULL REFERENCES cnf_products(id),
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  valid_till    date,
  CHECK (valid_till IS NULL OR valid_till >= order_date),
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled')),
  close_reason  text CHECK (close_reason IS NULL OR char_length(btrim(close_reason)) BETWEEN 3 AND 200),
  CHECK ((status = 'open') = (close_reason IS NULL)),
  closed_by     uuid REFERENCES users(id),
  closed_at     timestamptz,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
-- One principal's order number once.
CREATE UNIQUE INDEX cnf_orders_no_key ON cnf_orders (principal_id, upper(order_no)) WHERE status <> 'cancelled';

-- A gate pass lets a truck into the godown against an order. It moves no stock.
CREATE TABLE cnf_gate_passes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  gp_no         text NOT NULL,
  order_id      uuid NOT NULL REFERENCES cnf_orders(id),
  godown_id     uuid NOT NULL,
  gp_date       date NOT NULL,
  truck_no      text NOT NULL CHECK (char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  driver        text CHECK (driver IS NULL OR char_length(btrim(driver)) BETWEEN 1 AND 80),
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  -- open; done (lifting certificates and packing slips both reached the quantity); closed short (both
  -- equal, below the quantity: the rest goes back to the order); cancelled (nothing lifted).
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'done', 'short', 'cancelled')),
  close_reason  text CHECK (close_reason IS NULL OR char_length(btrim(close_reason)) BETWEEN 3 AND 200),
  CHECK ((status IN ('short', 'cancelled')) = (close_reason IS NOT NULL)),
  closed_by     uuid REFERENCES users(id),
  closed_at     timestamptz,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_gate_passes_no_key ON cnf_gate_passes (company_id, gp_no);
CREATE INDEX cnf_gate_passes_order ON cnf_gate_passes (order_id);

-- A lifting certificate: the principal is told the goods went to its party; its books, and our book
-- (virtual) stock, take them out.
CREATE TABLE cnf_liftings (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  lc_no         text NOT NULL,
  gate_pass_id  uuid NOT NULL REFERENCES cnf_gate_passes(id),
  lc_date       date NOT NULL,
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  invoice_no    text CHECK (invoice_no IS NULL OR char_length(btrim(invoice_no)) BETWEEN 1 AND 40),  -- the principal's invoice to the party
  eway_bill_no  text CHECK (eway_bill_no IS NULL OR eway_bill_no ~ '^[0-9]{12}$'),
  bill_id       uuid REFERENCES cnf_bills(id),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_liftings_no_key ON cnf_liftings (company_id, lc_no);
CREATE INDEX cnf_liftings_gp ON cnf_liftings (gate_pass_id);

-- A packing slip: the goods physically loaded on the gate pass's truck; the godown's physical stock goes down.
CREATE TABLE cnf_packing_slips (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  ps_no         text NOT NULL,
  gate_pass_id  uuid NOT NULL REFERENCES cnf_gate_passes(id),
  ps_date       date NOT NULL,
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  loaded_by     text NOT NULL CHECK (char_length(btrim(loaded_by)) BETWEEN 2 AND 80),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_packing_slips_no_key ON cnf_packing_slips (company_id, ps_no);
CREATE INDEX cnf_packing_slips_gp ON cnf_packing_slips (gate_pass_id);

-- A stock adjustment: a physical count's shortage or excess (physical stock), or the principal's own
-- book correction (book stock). Approved on entry by the holder of the right, with a reason.
CREATE TABLE cnf_adjustments (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  adj_no        text NOT NULL,
  godown_id     uuid NOT NULL,
  principal_id  uuid NOT NULL REFERENCES cnf_principals(id),
  product_id    uuid NOT NULL REFERENCES cnf_products(id),
  adj_date      date NOT NULL,
  side          text NOT NULL CHECK (side IN ('physical', 'book')),
  kind          text NOT NULL CHECK (kind IN ('shortage', 'excess')),
  quantity      numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags          int CHECK (bags IS NULL OR bags > 0),
  reason        text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_adjustments_no_key ON cnf_adjustments (company_id, adj_no);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['cnf_principals', 'cnf_godowns', 'cnf_godown_staff', 'cnf_products', 'cnf_parties', 'cnf_agreements', 'cnf_bills', 'cnf_receipts', 'cnf_orders',
                           'cnf_gate_passes', 'cnf_liftings', 'cnf_packing_slips', 'cnf_adjustments'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['cnf_godowns', 'cnf_godown_staff', 'cnf_agreements', 'cnf_bills', 'cnf_receipts', 'cnf_orders', 'cnf_gate_passes', 'cnf_liftings', 'cnf_packing_slips', 'cnf_adjustments'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE cnf_godown_staff, cnf_adjustments, cnf_packing_slips, cnf_liftings, cnf_gate_passes, cnf_orders, cnf_receipts, cnf_bills, cnf_agreements, cnf_parties, cnf_products, cnf_godowns, cnf_principals;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'cnf.%');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'cnf.%');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'cnf.%');
DELETE FROM resources WHERE code LIKE 'cnf.%';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'cnf');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'cnf');
DELETE FROM modules WHERE code = 'cnf';
