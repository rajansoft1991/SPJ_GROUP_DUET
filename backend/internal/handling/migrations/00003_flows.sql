-- +goose Up
-- The remaining H&T flows (Rajan, 29 Dec 2026): own-truck trip costs, shortage claims, warehouse
-- billing (loading out of a warehouse and its transport to the vendor's party) and the services it
-- bills. Gang weekly settlement needs no table: it is one Common payment allocated to several gang
-- bills. Demurrage stays a railway charge (handling_railway_charges).

-- Own-truck trip costs: diesel, driver, toll, repair or another cost of one trip (a load carried by a
-- truck of our own), posted like any other rake cost and shown under Own trucks in Rake Profit.
ALTER TABLE handling_job_expenses
  ADD COLUMN load_id   uuid REFERENCES handling_loads(id),
  ADD COLUMN cost_kind text CHECK (cost_kind IS NULL OR cost_kind IN ('diesel', 'driver', 'toll', 'repair', 'other')),
  ADD CONSTRAINT handling_job_expenses_trip CHECK ((load_id IS NULL) = (cost_kind IS NULL));
CREATE INDEX handling_job_expenses_load ON handling_job_expenses (load_id) WHERE load_id IS NOT NULL;

-- Warehouse services a contract may rate: loading a vendor's goods out of a warehouse or godown, and
-- carrying them from there to the vendor's party.
ALTER TABLE handling_services DROP CONSTRAINT handling_services_kind_check;
ALTER TABLE handling_services ADD CONSTRAINT handling_services_kind_check
  CHECK (kind IN ('direct', 'indirect', 'transport', 'storage', 'other', 'wh_loading', 'wh_transport'));

-- A warehouse bill: the warehouse loading, or the warehouse-to-party transport, of a vendor's deliveries
-- in a period, each on its own GST sales invoice. Each delivery is billed once for each
-- (handling_godown_issues.loading_bill_id, transport_bill_id).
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

-- What we did on a delivery out of a warehouse: loaded the truck (wh_loading), and carried it to the
-- party in our transport (wh_transport, over the km of the Distance Master route or given). Billed
-- only where the vendor's contract rates that service.
ALTER TABLE handling_godown_issues
  ADD COLUMN wh_loading   boolean NOT NULL DEFAULT false,
  ADD COLUMN wh_transport boolean NOT NULL DEFAULT false,
  ADD COLUMN km           numeric(8,1) CHECK (km IS NULL OR km > 0),
  ADD COLUMN loading_bill_id   uuid REFERENCES handling_wh_bills(id),
  ADD COLUMN transport_bill_id uuid REFERENCES handling_wh_bills(id),
  ADD CONSTRAINT handling_godown_issues_wh_km CHECK (NOT wh_transport OR km IS NOT NULL),
  ADD CONSTRAINT handling_godown_issues_wh_billed CHECK ((wh_loading OR loading_bill_id IS NULL) AND (wh_transport OR transport_bill_id IS NULL));

-- A shortage claim: goods short in transit (a truck received less than loaded) or in our custody (a
-- shortage found at a godown check). The vendor's claim on us and our recovery from the transporter
-- are kept apart. Approval posts both to the ledger (source handling.claim) against the entry the
-- shortage came from; a cancel reverses it on the cancel date.
CREATE TABLE handling_claims (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id      uuid NOT NULL REFERENCES companies(id),
  branch_id       uuid NOT NULL,
  claim_no        text NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('transit', 'custody')),
  customer_id     uuid NOT NULL REFERENCES customers(id),  -- the vendor whose goods are short
  job_id          uuid REFERENCES handling_jobs(id),
  load_id         uuid REFERENCES handling_loads(id),
  move_id         uuid REFERENCES handling_custody_moves(id),
  CHECK ((kind = 'transit' AND load_id IS NOT NULL AND job_id IS NOT NULL AND move_id IS NULL)
      OR (kind = 'custody' AND move_id IS NOT NULL AND load_id IS NULL)),
  goods           text NOT NULL,
  claim_date      date NOT NULL,
  quantity        numeric(14,3) NOT NULL CHECK (quantity > 0),          -- MT short
  value_rate      numeric(12,2) NOT NULL CHECK (value_rate > 0),        -- the goods' value a tonne
  vendor_amount   numeric(14,2) NOT NULL CHECK (vendor_amount >= 0),    -- owed to the vendor
  transporter_id  uuid REFERENCES handling_transporters(id),
  recovery_amount numeric(14,2) NOT NULL DEFAULT 0 CHECK (recovery_amount >= 0),  -- to recover from the transporter
  CHECK (recovery_amount = 0 OR transporter_id IS NOT NULL),
  CHECK (vendor_amount + recovery_amount > 0),
  evidence        text NOT NULL CHECK (char_length(btrim(evidence)) BETWEEN 3 AND 300),
  status          text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'approved', 'cancelled')),
  approved_by     uuid REFERENCES users(id),
  approved_at     timestamptz,
  CHECK ((status = 'draft') = (approved_at IS NULL) OR status = 'cancelled'),
  recovered_on    date,
  recovered_note  text CHECK (recovered_note IS NULL OR char_length(btrim(recovered_note)) BETWEEN 3 AND 200),
  CHECK (recovered_on IS NULL OR recovery_amount > 0),
  cancelled_at    timestamptz,
  cancelled_by    uuid REFERENCES users(id),
  cancel_reason   text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL) AND (cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_claims_no_key ON handling_claims (company_id, claim_no);
-- One live claim for one shortage.
CREATE UNIQUE INDEX handling_claims_load_key ON handling_claims (load_id) WHERE status <> 'cancelled' AND load_id IS NOT NULL;
CREATE UNIQUE INDEX handling_claims_move_key ON handling_claims (move_id) WHERE status <> 'cancelled' AND move_id IS NOT NULL;

-- +goose StatementBegin
DO $$
DECLARE t text; def text; vals text[];
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_wh_bills', 'handling_claims'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
  -- The ledger's list of journal sources gains the claim (the plug-in widening its own source, as the
  -- Fuel station module does; proposed for Cursor: a source registry in place of the list).
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  -- The list reads either as IN ('a', 'b') or, once a module rewrote it, as = ANY ('{a,b}'::text[]).
  SELECT array_agg(DISTINCT btrim(v, '"')) INTO vals
    FROM regexp_matches(def, '''\{?([^''{}]+)\}?''', 'g') AS m, regexp_split_to_table(m[1], ',') AS v;
  IF NOT 'handling.claim' = ANY (vals) THEN
    vals := vals || ARRAY['handling.claim'];
    EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
    EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
  END IF;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  IF EXISTS (SELECT 1 FROM journal_entries WHERE source = 'handling.claim') THEN
    RAISE EXCEPTION 'H&T downgrade stopped: shortage claims are posted to the ledger; nothing was changed.';
  END IF;
  IF EXISTS (SELECT 1 FROM handling_services WHERE kind IN ('wh_loading', 'wh_transport')) THEN
    RAISE EXCEPTION 'H&T downgrade stopped: warehouse services are in use; nothing was changed.';
  END IF;
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  -- The list reads either as IN ('a', 'b') or, once a module rewrote it, as = ANY ('{a,b}'::text[]).
  SELECT array_agg(DISTINCT btrim(v, '"')) INTO vals
    FROM regexp_matches(def, '''\{?([^''{}]+)\}?''', 'g') AS m, regexp_split_to_table(m[1], ',') AS v;
  IF 'handling.claim' = ANY (vals) THEN
    vals := array_remove(vals, 'handling.claim');
    EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
    EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
  END IF;
END $$;
-- +goose StatementEnd
DROP TABLE handling_claims;
ALTER TABLE handling_godown_issues DROP CONSTRAINT handling_godown_issues_wh_km, DROP CONSTRAINT handling_godown_issues_wh_billed, DROP COLUMN loading_bill_id, DROP COLUMN transport_bill_id, DROP COLUMN km, DROP COLUMN wh_transport, DROP COLUMN wh_loading;
DROP TABLE handling_wh_bills;
ALTER TABLE handling_services DROP CONSTRAINT handling_services_kind_check;
ALTER TABLE handling_services ADD CONSTRAINT handling_services_kind_check CHECK (kind IN ('direct', 'indirect', 'transport', 'storage', 'other'));
ALTER TABLE handling_job_expenses DROP CONSTRAINT handling_job_expenses_trip, DROP COLUMN cost_kind, DROP COLUMN load_id;
