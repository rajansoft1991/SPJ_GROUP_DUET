-- +goose Up
-- H&T and Warehouse are two businesses (Rajan, 29 Dec 2026): H&T handles the rake and carries the goods
-- to the vendor's party or to the local warehouse or godown, and its work ends with the warehouse's
-- signed receipt. What the warehouse then holds, stores, delivers and bills is the Warehouse (CNF)
-- module, with its own records. This takes the warehouse part out of H&T: deliveries out of a godown,
-- custody moves and checks, storage and warehouse bills, warehouse room, custody claims and the
-- storage and warehouse service kinds. A database still holding any of them stops here, lists what it
-- found and changes nothing; reset the demo (synthetic data) and run it again.
-- +goose StatementBegin
DO $$
DECLARE
  found text;
BEGIN
  SELECT string_agg(x, ', ') INTO found FROM (
    SELECT count(*) || ' deliveries out of a godown' AS x FROM handling_godown_issues HAVING count(*) > 0
    UNION ALL SELECT count(*) || ' custody moves or checks' FROM handling_custody_moves HAVING count(*) > 0
    UNION ALL SELECT count(*) || ' storage bills' FROM handling_storage_bills HAVING count(*) > 0
    UNION ALL SELECT count(*) || ' warehouse bills' FROM handling_wh_bills HAVING count(*) > 0
    UNION ALL SELECT count(*) || ' custody shortage claims' FROM handling_claims WHERE kind = 'custody' HAVING count(*) > 0
    UNION ALL SELECT count(*) || ' storage or warehouse services' FROM handling_services WHERE kind IN ('storage', 'wh_loading', 'wh_transport') HAVING count(*) > 0) t;
  IF found IS NOT NULL THEN
    RAISE EXCEPTION 'H&T upgrade stopped: this database holds warehouse records, which now belong to the Warehouse (CNF) module: %. Nothing was changed; reset the demo and run the release again.', found;
  END IF;
END $$;
-- +goose StatementEnd
ALTER TABLE handling_claims DROP COLUMN move_id;
ALTER TABLE handling_claims DROP CONSTRAINT handling_claims_kind_check;
ALTER TABLE handling_claims ADD CONSTRAINT handling_claims_kind_check CHECK (kind = 'transit');
ALTER TABLE handling_claims ADD CONSTRAINT handling_claims_transit CHECK (load_id IS NOT NULL AND job_id IS NOT NULL);
DROP TABLE handling_godown_issues, handling_wh_bills, handling_custody_moves, handling_storage_bills;
DROP FUNCTION handling_storage_no_overlap();
ALTER TABLE handling_sites DROP COLUMN capacity_mt;
ALTER TABLE handling_services DROP CONSTRAINT handling_services_kind_check;
ALTER TABLE handling_services ADD CONSTRAINT handling_services_kind_check CHECK (kind IN ('direct', 'indirect', 'transport', 'other'));

-- +goose Down
-- Back to schema 3: the warehouse tables return empty.
ALTER TABLE handling_services DROP CONSTRAINT handling_services_kind_check;
ALTER TABLE handling_services ADD CONSTRAINT handling_services_kind_check
  CHECK (kind IN ('direct', 'indirect', 'transport', 'storage', 'other', 'wh_loading', 'wh_transport'));
ALTER TABLE handling_sites ADD COLUMN capacity_mt numeric(14,3) CHECK (capacity_mt IS NULL OR (capacity_mt > 0 AND kind <> 'rake_point'));
CREATE TABLE handling_storage_bills (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  customer_id  uuid NOT NULL REFERENCES customers(id),
  contract_id  uuid NOT NULL REFERENCES handling_contracts(id),
  period_from  date NOT NULL,
  period_to    date NOT NULL,
  mt_days      numeric(16,3) NOT NULL CHECK (mt_days > 0),
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  invoice_id   uuid NOT NULL UNIQUE REFERENCES sales_invoices(id),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (period_to >= period_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
-- +goose StatementBegin
CREATE FUNCTION handling_storage_no_overlap() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM handling_storage_bills b WHERE b.id <> NEW.id AND b.branch_id = NEW.branch_id AND b.customer_id = NEW.customer_id
             AND b.period_from <= NEW.period_to AND NEW.period_from <= b.period_to) THEN
    RAISE EXCEPTION 'storage period overlaps an earlier storage bill' USING ERRCODE = '23P01', CONSTRAINT = 'handling_storage_overlap';
  END IF;
  RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER handling_storage_no_overlap BEFORE INSERT OR UPDATE ON handling_storage_bills FOR EACH ROW EXECUTE FUNCTION handling_storage_no_overlap();

CREATE TABLE handling_godown_issues (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  godown_id    uuid NOT NULL,
  customer_id  uuid NOT NULL REFERENCES customers(id),  -- the vendor whose goods they are
  goods        text NOT NULL CHECK (char_length(btrim(goods)) BETWEEN 1 AND 60),
  issue_date   date NOT NULL,
  quantity     numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags         int CHECK (bags IS NULL OR bags > 0),
  truck_no     text NOT NULL CHECK (char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  party        text NOT NULL CHECK (char_length(btrim(party)) BETWEEN 1 AND 80),
  vendor_order text NOT NULL CHECK (char_length(btrim(vendor_order)) BETWEEN 1 AND 40),  -- the vendor's delivery order: we release only on it
  goods_value  numeric(16,2) CHECK (goods_value IS NULL OR goods_value > 0),
  eway_bill_no text CHECK (eway_bill_no IS NULL OR eway_bill_no ~ '^[0-9]{12}$'),
  consignee_gstin text CHECK (consignee_gstin IS NULL OR consignee_gstin ~ '^[0-9]{2}[A-Z0-9]{13}$'),
  -- When no goods value is given, why no e-way bill is needed (a demo list; the rule is the company's to confirm).
  eway_exempt  text CHECK (eway_exempt IS NULL OR eway_exempt IN ('annexure', 'non_motorised', 'customs', 'other')),
  eway_exempt_note text CHECK (eway_exempt_note IS NULL OR char_length(btrim(eway_exempt_note)) BETWEEN 3 AND 200),
  CHECK (eway_exempt IS DISTINCT FROM 'other' OR eway_exempt_note IS NOT NULL),
  -- Proof of delivery: the party's signed challan back. Our custody of these goods ends with it.
  pod_on       date,
  pod_by       text CHECK (pod_by IS NULL OR char_length(btrim(pod_by)) BETWEEN 2 AND 80),
  pod_note     text CHECK (pod_note IS NULL OR char_length(btrim(pod_note)) BETWEEN 1 AND 200),
  CHECK ((pod_on IS NULL) = (pod_by IS NULL)),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  -- A wrong delivery is cancelled with a reason, never edited or deleted.
  cancelled_at timestamptz,
  cancelled_by uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  FOREIGN KEY (godown_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE handling_custody_moves (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  customer_id    uuid NOT NULL REFERENCES customers(id),
  goods          text NOT NULL CHECK (char_length(btrim(goods)) BETWEEN 1 AND 60),
  kind           text NOT NULL CHECK (kind IN ('transfer', 'shortage', 'excess')),
  move_date      date NOT NULL,
  from_godown_id uuid,
  to_godown_id   uuid,
  quantity       numeric(14,3) NOT NULL CHECK (quantity > 0),
  bags           int CHECK (bags IS NULL OR bags > 0),
  truck_no       text CHECK (truck_no IS NULL OR char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  reason         text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  -- A transfer travels by truck: its e-way bill, and the signed receipt at the other end. Until the
  -- receipt the goods are in transit and count at neither place's balance.
  goods_value    numeric(16,2) CHECK (goods_value IS NULL OR goods_value > 0),
  eway_bill_no   text CHECK (eway_bill_no IS NULL OR eway_bill_no ~ '^[0-9]{12}$'),
  -- When no goods value is given, why no e-way bill is needed (a demo list; the rule is the company's to confirm).
  eway_exempt    text CHECK (eway_exempt IS NULL OR eway_exempt IN ('annexure', 'non_motorised', 'customs', 'other')),
  eway_exempt_note text CHECK (eway_exempt_note IS NULL OR char_length(btrim(eway_exempt_note)) BETWEEN 3 AND 200),
  CHECK (eway_exempt IS DISTINCT FROM 'other' OR eway_exempt_note IS NOT NULL),
  received_on    date,
  received_qty   numeric(14,3) CHECK (received_qty IS NULL OR (received_qty >= 0 AND received_qty <= quantity)),
  received_bags  int CHECK (received_bags IS NULL OR received_bags >= 0),
  received_by    text CHECK (received_by IS NULL OR char_length(btrim(received_by)) BETWEEN 2 AND 80),
  CHECK ((received_on IS NULL) = (received_qty IS NULL) AND (received_on IS NULL OR kind = 'transfer')),
  cancelled_at   timestamptz,
  cancelled_by   uuid REFERENCES users(id),
  cancel_reason  text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  CHECK ((kind = 'transfer' AND from_godown_id IS NOT NULL AND to_godown_id IS NOT NULL AND from_godown_id <> to_godown_id)
      OR (kind = 'shortage' AND from_godown_id IS NOT NULL AND to_godown_id IS NULL)
      OR (kind = 'excess' AND from_godown_id IS NULL AND to_godown_id IS NOT NULL)),
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (from_godown_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (to_godown_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

CREATE TABLE handling_wh_bills (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  customer_id  uuid NOT NULL REFERENCES customers(id),
  kind         text NOT NULL CHECK (kind IN ('wh_loading', 'wh_transport')),
  period_from  date NOT NULL,
  period_to    date NOT NULL,
  deliveries   int NOT NULL CHECK (deliveries > 0),
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  invoice_id   uuid NOT NULL UNIQUE REFERENCES sales_invoices(id),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (period_to >= period_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

ALTER TABLE handling_godown_issues
  ADD COLUMN wh_loading   boolean NOT NULL DEFAULT false,
  ADD COLUMN wh_transport boolean NOT NULL DEFAULT false,
  ADD COLUMN km           numeric(8,1) CHECK (km IS NULL OR km > 0),
  ADD COLUMN loading_bill_id   uuid REFERENCES handling_wh_bills(id),
  ADD COLUMN transport_bill_id uuid REFERENCES handling_wh_bills(id),
  ADD CONSTRAINT handling_godown_issues_wh_km CHECK (NOT wh_transport OR km IS NOT NULL),
  ADD CONSTRAINT handling_godown_issues_wh_billed CHECK ((wh_loading OR loading_bill_id IS NULL) AND (wh_transport OR transport_bill_id IS NULL));

ALTER TABLE handling_claims DROP CONSTRAINT handling_claims_transit;
ALTER TABLE handling_claims DROP CONSTRAINT handling_claims_kind_check;
ALTER TABLE handling_claims ADD CONSTRAINT handling_claims_kind_check CHECK (kind IN ('transit', 'custody'));
ALTER TABLE handling_claims ADD COLUMN move_id uuid REFERENCES handling_custody_moves(id);
CREATE UNIQUE INDEX handling_claims_move_key ON handling_claims (move_id) WHERE status <> 'cancelled' AND move_id IS NOT NULL;
ALTER TABLE handling_claims ADD CONSTRAINT handling_claims_check CHECK ((kind = 'transit' AND load_id IS NOT NULL AND job_id IS NOT NULL AND move_id IS NULL)
      OR (kind = 'custody' AND move_id IS NOT NULL AND load_id IS NULL));
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_storage_bills', 'handling_godown_issues', 'handling_custody_moves', 'handling_wh_bills'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['handling_godown_issues', 'handling_wh_bills'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd
