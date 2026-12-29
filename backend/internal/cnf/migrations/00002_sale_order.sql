-- Duet (local draft, not pushed): the Warehouse Sale Order and its child screens (Rajan's acceptance list,
-- 29 Dec 2026). A sale order now has a header (the warehouse it was received for, our receipt number and
-- date, the type of order, whether it is reconciled, the principal's order and invoice references, the
-- consignee with a snapshot of name and address, and a copy of the order) and one or more product lines
-- (product, batch date, godown, quantity). A gate pass is issued on one line, with the principal's GP
-- number, transport details and an optional issue charge (recorded only; nothing posts). A lifting
-- certificate carries the principal's LC number and transport details. A delivery challan (new) is the
-- dispatch paper of a gate pass with its three parties; it moves no stock (the packing slip took the
-- physical stock out). Existing orders become one-line orders.
-- +goose Up

-- Party details the pickers show and filter by.
ALTER TABLE cnf_parties
  ADD COLUMN party_type text NOT NULL DEFAULT 'registered_firm' CHECK (party_type IN ('registered_firm', 'warehouse_party', 'distribution_party')),
  ADD COLUMN address    text CHECK (address IS NULL OR char_length(btrim(address)) BETWEEN 1 AND 200),
  ADD COLUMN email      text CHECK (email IS NULL OR email ~ '^[^@\s]+@[^@\s]+\.[^@\s]+$'),
  ADD COLUMN mobile     text CHECK (mobile IS NULL OR mobile ~ '^[6-9][0-9]{9}$'),
  ADD COLUMN state      text CHECK (state IS NULL OR char_length(btrim(state)) BETWEEN 1 AND 60),
  ADD COLUMN district   text CHECK (district IS NULL OR char_length(btrim(district)) BETWEEN 1 AND 60),
  ADD COLUMN block      text CHECK (block IS NULL OR char_length(btrim(block)) BETWEEN 1 AND 60),
  ADD COLUMN fo_area    text CHECK (fo_area IS NULL OR char_length(btrim(fo_area)) BETWEEN 1 AND 60);

-- The ledgers a gate pass issue charge may be taken in at a godown (Cash and Credit modes).
ALTER TABLE cnf_godowns
  ADD COLUMN cash_account_id   uuid REFERENCES accounts(id),
  ADD COLUMN credit_account_id uuid REFERENCES accounts(id);

-- The gate pass issue rate of a product at a godown from a date (a unit of the product: a bag, or a
-- tonne for goods without a bag weight).
CREATE TABLE cnf_gp_rates (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  godown_id   uuid NOT NULL,
  product_id  uuid NOT NULL REFERENCES cnf_products(id),
  valid_from  date NOT NULL,
  rate        numeric(12,2) NOT NULL CHECK (rate >= 0),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (godown_id, product_id, valid_from),
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- The warehouse's transporters and their trucks (the Warehouse Transport choice). Warehouse (CNF) shares
-- no table with H&T, so H&T's transporter master is not read here.
CREATE TABLE cnf_transporters (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  mobile      text CHECK (mobile IS NULL OR mobile ~ '^[6-9][0-9]{9}$'),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_transporters_code_key ON cnf_transporters (branch_id, upper(code));

CREATE TABLE cnf_trucks (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  transporter_id uuid NOT NULL,
  truck_no       text NOT NULL CHECK (truck_no ~ '^[A-Z]{2}[0-9]{1,2}[A-Z]{0,3}[0-9]{1,4}$'),
  is_active      boolean NOT NULL DEFAULT true,
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (transporter_id, branch_id) REFERENCES cnf_transporters (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_trucks_no_key ON cnf_trucks (branch_id, truck_no);

-- The sale order header.
ALTER TABLE cnf_orders
  ADD COLUMN ref_no           text,
  ADD COLUMN receipt_no       text,
  ADD COLUMN godown_id        uuid REFERENCES cnf_godowns(id),
  ADD COLUMN received_date    date,
  ADD COLUMN order_type       text CHECK (order_type IN ('manual_release', 'delivery_order', 'stock_transfer')),
  ADD COLUMN recon_applicable boolean,
  ADD COLUMN invoice_no       text CHECK (invoice_no IS NULL OR char_length(btrim(invoice_no)) BETWEEN 1 AND 40),
  ADD COLUMN invoice_date     date,
  ADD COLUMN party_name       text,
  ADD COLUMN party_address    text,
  ADD COLUMN attachment       bytea,
  ADD COLUMN attachment_name  text,
  ADD COLUMN attachment_size  int,
  ADD COLUMN updated_by       uuid REFERENCES users(id),
  ADD COLUMN updated_at       timestamptz,
  ADD CONSTRAINT cnf_orders_invoice_pair CHECK ((invoice_no IS NULL) = (invoice_date IS NULL)),
  ADD CONSTRAINT cnf_orders_attachment_size CHECK (attachment IS NULL OR octet_length(attachment) <= 102400);
ALTER TABLE cnf_orders ALTER COLUMN product_id DROP NOT NULL;
ALTER TABLE cnf_orders DROP CONSTRAINT cnf_orders_quantity_check;
ALTER TABLE cnf_orders ADD CONSTRAINT cnf_orders_quantity_check CHECK (quantity >= 0);

-- Existing orders: a reference and receipt number in order of entry, received on their order date, a
-- delivery order (reconciled), with the party's name as the snapshot; their gate passes keep picking the godown.
WITH n AS (SELECT id, row_number() OVER (PARTITION BY company_id ORDER BY created_at, id) AS k FROM cnf_orders)
UPDATE cnf_orders o SET ref_no = 'SOR' || lpad(n.k::text, 8, '0'), receipt_no = 'SR-' || lpad(n.k::text, 6, '0'),
  received_date = o.order_date, order_type = 'delivery_order', recon_applicable = true,
  party_name = (SELECT name FROM cnf_parties WHERE id = o.party_id),
  godown_id = NULL
  FROM n WHERE n.id = o.id;
ALTER TABLE cnf_orders ALTER COLUMN ref_no SET NOT NULL, ALTER COLUMN receipt_no SET NOT NULL, ALTER COLUMN received_date SET NOT NULL,
  ALTER COLUMN order_type SET NOT NULL, ALTER COLUMN recon_applicable SET NOT NULL, ALTER COLUMN party_name SET NOT NULL;
CREATE UNIQUE INDEX cnf_orders_ref_key ON cnf_orders (company_id, ref_no);
CREATE UNIQUE INDEX cnf_orders_receipt_key ON cnf_orders (company_id, receipt_no);

-- A product line of a sale order: what the principal asks for, from one godown.
CREATE TABLE cnf_order_lines (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  order_id    uuid NOT NULL REFERENCES cnf_orders(id),
  product_id  uuid NOT NULL REFERENCES cnf_products(id),
  batch_date  date,
  godown_id   uuid,            -- empty on an order entered before lines: its gate passes pick the godown
  quantity    numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags        int CHECK (bags IS NULL OR bags > 0),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  FOREIGN KEY (godown_id, branch_id) REFERENCES cnf_godowns (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX cnf_order_lines_order ON cnf_order_lines (order_id);
INSERT INTO cnf_order_lines (company_id, branch_id, order_id, product_id, batch_date, godown_id, quantity, bags, created_by, created_at)
SELECT o.company_id, o.branch_id, o.id, o.product_id, o.order_date, NULL, o.quantity, o.bags, o.created_by, o.created_at
  FROM cnf_orders o WHERE o.product_id IS NOT NULL AND o.quantity > 0;

-- Gate pass: its order line and product, the principal's GP number, remarks, transport and issue charge.
ALTER TABLE cnf_gate_passes
  ADD COLUMN line_id        uuid REFERENCES cnf_order_lines(id),
  ADD COLUMN product_id     uuid REFERENCES cnf_products(id),
  ADD COLUMN doc_no         text CHECK (doc_no IS NULL OR char_length(btrim(doc_no)) BETWEEN 1 AND 40),
  ADD COLUMN remarks        text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  ADD COLUMN transport      jsonb CHECK (transport IS NULL OR jsonb_typeof(transport) = 'object'),
  ADD COLUMN issue_mode     text CHECK (issue_mode IN ('cash', 'credit')),
  ADD COLUMN issue_account_id uuid REFERENCES accounts(id),
  ADD COLUMN issue_date     date,
  ADD COLUMN gp_rate        numeric(12,2) CHECK (gp_rate >= 0),
  ADD COLUMN gp_amount      numeric(14,2) CHECK (gp_amount >= 0),
  ADD COLUMN mail_receipt   numeric(14,2) CHECK (mail_receipt >= 0),
  ADD COLUMN eway_receipt   numeric(14,2) CHECK (eway_receipt >= 0),
  ADD COLUMN discount       numeric(14,2) CHECK (discount >= 0),
  ADD COLUMN total_receipt  numeric(14,2) CHECK (total_receipt >= 0),
  ADD COLUMN charge_remarks text CHECK (charge_remarks IS NULL OR char_length(btrim(charge_remarks)) BETWEEN 1 AND 200),
  ADD COLUMN updated_by     uuid REFERENCES users(id),
  ADD COLUMN updated_at     timestamptz;
UPDATE cnf_gate_passes gp SET product_id = o.product_id,
  line_id = (SELECT id FROM cnf_order_lines l WHERE l.order_id = o.id ORDER BY created_at LIMIT 1)
  FROM cnf_orders o WHERE o.id = gp.order_id;
ALTER TABLE cnf_gate_passes ALTER COLUMN product_id SET NOT NULL;
CREATE UNIQUE INDEX cnf_gate_passes_doc_key ON cnf_gate_passes (company_id, upper(doc_no)) WHERE status <> 'cancelled' AND doc_no IS NOT NULL;
CREATE INDEX cnf_gate_passes_line ON cnf_gate_passes (line_id);

-- Lifting certificate: the principal's LC number, remarks and transport.
ALTER TABLE cnf_liftings
  ADD COLUMN doc_no     text CHECK (doc_no IS NULL OR char_length(btrim(doc_no)) BETWEEN 1 AND 40),
  ADD COLUMN remarks    text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  ADD COLUMN transport  jsonb CHECK (transport IS NULL OR jsonb_typeof(transport) = 'object'),
  ADD COLUMN updated_by uuid REFERENCES users(id),
  ADD COLUMN updated_at timestamptz;
CREATE UNIQUE INDEX cnf_liftings_doc_key ON cnf_liftings (company_id, upper(doc_no)) WHERE cancelled_at IS NULL AND doc_no IS NOT NULL;

-- Delivery challan: the dispatch paper of a gate pass, with the warehousing party (the order's party),
-- the consignee and the consignor, each kept as it was chosen. It moves no stock.
CREATE TABLE cnf_challans (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id        uuid NOT NULL REFERENCES companies(id),
  branch_id         uuid NOT NULL,
  dc_no             text NOT NULL,
  doc_no            text NOT NULL CHECK (char_length(btrim(doc_no)) BETWEEN 1 AND 40),
  gate_pass_id      uuid NOT NULL REFERENCES cnf_gate_passes(id),
  dc_date           date NOT NULL,
  quantity          numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags              int CHECK (bags IS NULL OR bags > 0),
  wh_party_id       uuid NOT NULL REFERENCES cnf_parties(id),
  wh_party_name     text NOT NULL,
  wh_party_address  text,
  consignee_id      uuid NOT NULL REFERENCES cnf_parties(id),
  consignee_name    text NOT NULL,
  consignee_address text,
  consignor_id      uuid NOT NULL REFERENCES cnf_parties(id),
  consignor_name    text NOT NULL,
  consignor_address text,
  remarks           text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  transport         jsonb CHECK (transport IS NULL OR jsonb_typeof(transport) = 'object'),
  cancelled_at      timestamptz,
  cancelled_by      uuid REFERENCES users(id),
  cancel_reason     text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by        uuid REFERENCES users(id),
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_by        uuid REFERENCES users(id),
  updated_at        timestamptz,
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX cnf_challans_no_key ON cnf_challans (company_id, dc_no);
CREATE UNIQUE INDEX cnf_challans_doc_key ON cnf_challans (company_id, upper(doc_no)) WHERE cancelled_at IS NULL;
CREATE INDEX cnf_challans_gp ON cnf_challans (gate_pass_id);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['cnf_gp_rates', 'cnf_transporters', 'cnf_trucks', 'cnf_order_lines', 'cnf_challans'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE cnf_challans, cnf_trucks, cnf_transporters, cnf_gp_rates;
DROP INDEX cnf_liftings_doc_key;
ALTER TABLE cnf_liftings DROP COLUMN doc_no, DROP COLUMN remarks, DROP COLUMN transport, DROP COLUMN updated_by, DROP COLUMN updated_at;
DROP INDEX cnf_gate_passes_doc_key, cnf_gate_passes_line;
ALTER TABLE cnf_gate_passes DROP COLUMN line_id, DROP COLUMN product_id, DROP COLUMN doc_no, DROP COLUMN remarks, DROP COLUMN transport, DROP COLUMN issue_mode,
  DROP COLUMN issue_account_id, DROP COLUMN issue_date, DROP COLUMN gp_rate, DROP COLUMN gp_amount, DROP COLUMN mail_receipt, DROP COLUMN eway_receipt,
  DROP COLUMN discount, DROP COLUMN total_receipt, DROP COLUMN charge_remarks, DROP COLUMN updated_by, DROP COLUMN updated_at;
-- Back to one product an order: an order with several lines keeps its first line's product and the total.
UPDATE cnf_orders o SET product_id = (SELECT product_id FROM cnf_order_lines WHERE order_id = o.id ORDER BY created_at LIMIT 1)
 WHERE o.product_id IS NULL;
DELETE FROM cnf_orders o WHERE o.product_id IS NULL AND o.quantity = 0;
DROP TABLE cnf_order_lines;
DROP INDEX cnf_orders_ref_key, cnf_orders_receipt_key;
ALTER TABLE cnf_orders DROP CONSTRAINT cnf_orders_quantity_check;
ALTER TABLE cnf_orders ADD CONSTRAINT cnf_orders_quantity_check CHECK (quantity > 0);
ALTER TABLE cnf_orders ALTER COLUMN product_id SET NOT NULL;
ALTER TABLE cnf_orders DROP CONSTRAINT cnf_orders_invoice_pair, DROP CONSTRAINT cnf_orders_attachment_size,
  DROP COLUMN ref_no, DROP COLUMN receipt_no, DROP COLUMN godown_id, DROP COLUMN received_date, DROP COLUMN order_type, DROP COLUMN recon_applicable,
  DROP COLUMN invoice_no, DROP COLUMN invoice_date, DROP COLUMN party_name, DROP COLUMN party_address, DROP COLUMN attachment, DROP COLUMN attachment_name,
  DROP COLUMN attachment_size, DROP COLUMN updated_by, DROP COLUMN updated_at;
ALTER TABLE cnf_godowns DROP COLUMN cash_account_id, DROP COLUMN credit_account_id;
ALTER TABLE cnf_parties DROP COLUMN party_type, DROP COLUMN address, DROP COLUMN email, DROP COLUMN mobile, DROP COLUMN state, DROP COLUMN district,
  DROP COLUMN block, DROP COLUMN fo_area;
