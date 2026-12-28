-- Duet (local demo, not pushed): Handling & Transporting (H&T), a plug-in business module (Rajan, 28 Dec). A
-- vendor's goods arrive by rake, each wagon with its own goods. Labour gangs unload them: Direct,
-- wagon straight into trucks; Indirect, wagon dumped on the railway platform and later loaded into
-- trucks (the labour costs more). Loaded trucks go to a local godown or straight to the vendor's
-- party. The goods stay the vendor's: the business is only their custodian, so they never enter its
-- own stock; this module keeps the custody register (wagon, platform, godown). The services are
-- billed to the vendor as an approved sales invoice through the shared engines, and gang wages post
-- as a journal through the shared ledger. Its own schema, tracked in its own version table.
-- +goose Up
INSERT INTO modules (code, name, sort_order) VALUES ('handling', 'Handling & Transporting (H&T)', 30) ON CONFLICT (code) DO NOTHING;
INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, r.code, r.name, r.ord FROM modules m,
  (VALUES ('handling.setup', 'Handling masters: sites, gangs, labour charges, vehicles, distances, services and contracts', 1), ('handling.job', 'Rakes, unloading, truck loading and custody', 2),
          ('handling.bill', 'Client billing of handling jobs', 3), ('handling.labour', 'Gang wages', 4)) AS r(code, name, ord)
 WHERE m.code = 'handling';
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code LIKE 'handling.%' AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'APPROVE');

-- A service the business sells, billed through a service item of the company (SAC and GST come from
-- the item). kind is the work: Direct or Indirect unloading, transport by truck, or another service.
-- What a unit is (MT, bag, MT-km, trip) differs from place to place, so each contract rate says it.
CREATE TABLE handling_services (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  kind        text NOT NULL CHECK (kind IN ('direct', 'indirect', 'transport', 'other')),
  item_id     uuid NOT NULL REFERENCES items(id),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id)
);
CREATE UNIQUE INDEX handling_services_code_key ON handling_services (company_id, upper(code));

-- Where the work and the custody are: a railway rake point (with its platform), a warehouse or a
-- godown. Goods trucked to a warehouse or godown stay in custody there.
CREATE TABLE handling_sites (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  kind        text NOT NULL CHECK (kind IN ('rake_point', 'warehouse', 'godown')),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_sites_code_key ON handling_sites (branch_id, upper(code));

-- A labour gang group type (unloading gang, loading gang, stacking gang...): labour charges are set
-- by gang type.
CREATE TABLE handling_gang_types (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX handling_gang_types_code_key ON handling_gang_types (company_id, upper(code));

-- A labour gang, its group type and who leads it; paid by the piece at the Labour Charges Master.
CREATE TABLE handling_gangs (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  gang_type_id uuid NOT NULL REFERENCES handling_gang_types(id),
  leader      text CHECK (leader IS NULL OR char_length(btrim(leader)) BETWEEN 1 AND 80),
  headcount   int NOT NULL DEFAULT 0 CHECK (headcount BETWEEN 0 AND 500),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_gangs_code_key ON handling_gangs (branch_id, upper(code));

-- Labour Charges Master: what a gang of a type earns for an operation at a rake point (or every rake
-- point of the branch), a tonne or a bag as the place pays, from a date. The rate of the rake point
-- beats the branch's; the latest on or before the work date applies. Indirect pays more: the gang dumps on
-- the platform and loads the trucks from it.
CREATE TABLE handling_labour_rates (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  gang_type_id  uuid NOT NULL REFERENCES handling_gang_types(id),
  operation     text NOT NULL CHECK (operation IN ('direct', 'indirect')),
  site_id       uuid,                                     -- one rake point; none: every rake point of the branch
  basis         text NOT NULL CHECK (basis IN ('MT', 'BAG')),
  rate          numeric(12,2) NOT NULL CHECK (rate > 0),  -- a tonne or a bag
  valid_from    date NOT NULL,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (site_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_labour_rates_key ON handling_labour_rates
  (branch_id, COALESCE(site_id, '00000000-0000-0000-0000-000000000000'::uuid), gang_type_id, operation, valid_from);

-- Vehicle Master: trucks that carry the goods, own, hired or the vendor's.
CREATE TABLE handling_vehicles (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  vehicle_no   text NOT NULL CHECK (vehicle_no ~ '^[A-Z0-9][A-Z0-9 -]{3,19}$'),
  kind         text NOT NULL CHECK (kind IN ('own', 'hired', 'vendor')),
  owner        text CHECK (owner IS NULL OR char_length(btrim(owner)) BETWEEN 1 AND 80),
  capacity     numeric(8,3) CHECK (capacity IS NULL OR capacity > 0),  -- MT
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_vehicles_no_key ON handling_vehicles (branch_id, upper(vehicle_no));

-- Distance Master: km from a rake point to a warehouse or godown of the branch, or to a place where
-- the vendor's parties are. Transport is billed on tonnes times these km.
CREATE TABLE handling_distances (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  from_site_id uuid NOT NULL,
  to_site_id   uuid,
  to_place     text CHECK (to_place IS NULL OR char_length(btrim(to_place)) BETWEEN 1 AND 80),
  km           numeric(8,1) NOT NULL CHECK (km > 0 AND km <= 2000),
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK ((to_site_id IS NULL) <> (to_place IS NULL)),
  FOREIGN KEY (from_site_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (to_site_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_distances_site_key ON handling_distances (from_site_id, to_site_id) WHERE to_site_id IS NOT NULL;
CREATE UNIQUE INDEX handling_distances_place_key ON handling_distances (from_site_id, upper(to_place)) WHERE to_place IS NOT NULL;

-- A vendor's rate contract at a branch, for a period. free_hours: how long a rake may stand at the
-- siding before its release counts as late (shown on the rake and in the turnaround report).
CREATE TABLE handling_contracts (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  customer_id  uuid NOT NULL REFERENCES customers(id),
  code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name         text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  valid_from   date NOT NULL,
  valid_to     date,
  free_hours   int NOT NULL DEFAULT 9 CHECK (free_hours BETWEEN 0 AND 240),
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (valid_to IS NULL OR valid_to >= valid_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_contracts_code_key ON handling_contracts (branch_id, upper(code));

-- The contract's rate for a service: what the vendor pays a unit before GST, and what a unit is.
-- Unloading is billed a tonne or a bag; transport a tonne, a tonne-km (Distance Master), a bag or a
-- trip (one truck).
CREATE TABLE handling_contract_rates (
  contract_id  uuid NOT NULL REFERENCES handling_contracts(id) ON DELETE CASCADE,
  service_id   uuid NOT NULL REFERENCES handling_services(id),
  company_id   uuid NOT NULL,
  basis        text NOT NULL CHECK (basis IN ('MT', 'BAG', 'MTKM', 'TRIP')),
  client_rate  numeric(12,2) NOT NULL CHECK (client_rate > 0),
  PRIMARY KEY (contract_id, service_id)
);

-- A branch's handling settings: where gang wages are booked.
CREATE TABLE handling_branches (
  branch_id           uuid PRIMARY KEY,
  company_id          uuid NOT NULL,
  labour_account_id   uuid NOT NULL REFERENCES accounts(id),  -- the expense: handling labour
  payable_account_id  uuid NOT NULL REFERENCES accounts(id),  -- what the gangs are owed until paid
  updated_by          uuid REFERENCES users(id),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- A rake of a vendor at a rake point, under the vendor's contract.
CREATE TABLE handling_jobs (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  job_no        int NOT NULL,
  contract_id   uuid NOT NULL REFERENCES handling_contracts(id),
  site_id       uuid NOT NULL,
  rr_no         text NOT NULL CHECK (char_length(btrim(rr_no)) BETWEEN 1 AND 40),  -- the railway receipt
  placed_at     timestamptz NOT NULL,   -- placed at the siding
  released_at   timestamptz,            -- released to the railway
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'billed', 'cancelled')),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  invoice_id    uuid UNIQUE REFERENCES sales_invoices(id),
  closed_by     uuid REFERENCES users(id),
  closed_at     timestamptz,
  billed_by     uuid REFERENCES users(id),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  version       int NOT NULL DEFAULT 1,
  UNIQUE (company_id, id),
  UNIQUE (branch_id, job_no),
  CHECK (released_at IS NULL OR released_at >= placed_at),
  CHECK ((status = 'billed') = (invoice_id IS NOT NULL)),
  FOREIGN KEY (site_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- A wagon of the rake: its number, the goods in it and the quantity the railway receipt gives.
CREATE TABLE handling_wagons (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL,
  job_id      uuid NOT NULL,
  wagon_no    text NOT NULL CHECK (char_length(btrim(wagon_no)) BETWEEN 1 AND 20),
  goods       text NOT NULL CHECK (char_length(btrim(goods)) BETWEEN 1 AND 60),
  rr_qty      numeric(14,3) NOT NULL CHECK (rr_qty > 0),   -- MT
  rr_bags     int CHECK (rr_bags IS NULL OR rr_bags > 0),
  UNIQUE (job_id, wagon_no),
  FOREIGN KEY (company_id, job_id) REFERENCES handling_jobs (company_id, id) ON DELETE CASCADE
);

-- Gang wages for a period, posted as one journal (handling.labour).
CREATE TABLE handling_labour_bills (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  gang_id      uuid NOT NULL REFERENCES handling_gangs(id),
  period_from  date NOT NULL,
  period_to    date NOT NULL,
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  entry_no     text,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (period_to >= period_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Unloading of a wagon by a gang: Direct (into trucks) or Indirect (dumped on the platform).
CREATE TABLE handling_unloads (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  job_id       uuid NOT NULL,
  wagon_id     uuid NOT NULL REFERENCES handling_wagons(id) ON DELETE CASCADE,
  work_date    date NOT NULL,
  gang_id      uuid NOT NULL REFERENCES handling_gangs(id),
  operation    text NOT NULL CHECK (operation IN ('direct', 'indirect')),
  quantity     numeric(14,3) NOT NULL CHECK (quantity > 0),  -- MT
  bags         int CHECK (bags IS NULL OR bags > 0),
  labour_id    uuid REFERENCES handling_labour_bills(id),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, job_id) REFERENCES handling_jobs (company_id, id) ON DELETE CASCADE
);
CREATE INDEX handling_unloads_job_idx ON handling_unloads (job_id);
CREATE INDEX handling_unloads_gang_idx ON handling_unloads (gang_id, work_date);

-- A truck loaded at the rake: straight from a wagon (Direct) or from the platform, and where it
-- goes: a warehouse or godown of the branch (the goods stay in custody there) or the vendor's party.
-- The route is a Distance Master row; its km are kept on the load for the transport bill.
CREATE TABLE handling_loads (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  job_id       uuid NOT NULL,
  load_date    date NOT NULL,
  truck_no     text NOT NULL CHECK (char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  vehicle_id   uuid REFERENCES handling_vehicles(id),
  goods        text NOT NULL CHECK (char_length(btrim(goods)) BETWEEN 1 AND 60),
  source       text NOT NULL CHECK (source IN ('wagon', 'platform')),
  quantity     numeric(14,3) NOT NULL CHECK (quantity > 0),  -- MT
  bags         int CHECK (bags IS NULL OR bags > 0),
  to_kind      text NOT NULL CHECK (to_kind IN ('godown', 'party')),
  godown_id    uuid REFERENCES handling_sites(id),
  party        text CHECK (party IS NULL OR char_length(btrim(party)) BETWEEN 1 AND 80),
  transport    boolean NOT NULL DEFAULT true,  -- carried by this business, billed as transport
  distance_id  uuid REFERENCES handling_distances(id),
  km           numeric(8,1) CHECK (km IS NULL OR km > 0),
  CHECK (NOT transport OR (distance_id IS NOT NULL AND km IS NOT NULL)),
  CHECK (NOT transport OR vehicle_id IS NOT NULL),
  challan_no   text CHECK (challan_no IS NULL OR char_length(btrim(challan_no)) BETWEEN 1 AND 30),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK ((to_kind = 'godown') = (godown_id IS NOT NULL) AND (to_kind = 'party') = (party IS NOT NULL)),
  FOREIGN KEY (company_id, job_id) REFERENCES handling_jobs (company_id, id) ON DELETE CASCADE
);
CREATE INDEX handling_loads_job_idx ON handling_loads (job_id);

-- Goods of a vendor delivered out of a godown to the vendor's party (custody goes out).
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
  vendor_order text CHECK (vendor_order IS NULL OR char_length(btrim(vendor_order)) BETWEEN 1 AND 40),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (godown_id, branch_id) REFERENCES handling_sites (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Gang wages post under their own journal source.
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  -- The check is written either as ARRAY['a'::text, ...] or as '{a,b}'::text[]; read both.
  SELECT array_agg(DISTINCT v) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m,
    LATERAL unnest(CASE WHEN m[1] LIKE '{%' THEN string_to_array(btrim(m[1], '{}'), ',') ELSE ARRAY[m[1]] END) AS v;
  IF NOT 'handling.labour' = ANY (vals) THEN
    vals := vals || 'handling.labour'::text;
    EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
    EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
  END IF;
END $$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_services', 'handling_sites', 'handling_gang_types', 'handling_gangs', 'handling_labour_rates', 'handling_vehicles', 'handling_distances', 'handling_contracts', 'handling_contract_rates', 'handling_branches',
                           'handling_jobs', 'handling_wagons', 'handling_labour_bills', 'handling_unloads', 'handling_loads', 'handling_godown_issues'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['handling_sites', 'handling_gangs', 'handling_labour_rates', 'handling_vehicles', 'handling_distances', 'handling_contracts', 'handling_branches', 'handling_jobs', 'handling_labour_bills', 'handling_godown_issues'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE def text; vals text[];
BEGIN
  IF EXISTS (SELECT 1 FROM journal_entries WHERE source = 'handling.labour') THEN
    RAISE EXCEPTION 'Handling gang wage journals exist; the Handling schema is kept';
  END IF;
  SELECT pg_get_constraintdef(oid) INTO def FROM pg_constraint WHERE conname = 'journal_entries_source_check' AND conrelid = 'journal_entries'::regclass;
  SELECT array_agg(DISTINCT v) INTO vals FROM regexp_matches(def, '''([^'']+)''', 'g') AS m,
    LATERAL unnest(CASE WHEN m[1] LIKE '{%' THEN string_to_array(btrim(m[1], '{}'), ',') ELSE ARRAY[m[1]] END) AS v
   WHERE v <> 'handling.labour';
  EXECUTE 'ALTER TABLE journal_entries DROP CONSTRAINT journal_entries_source_check';
  EXECUTE format('ALTER TABLE journal_entries ADD CONSTRAINT journal_entries_source_check CHECK (source = ANY (%L::text[]))', vals);
END $$;
-- +goose StatementEnd
DROP TABLE handling_godown_issues, handling_loads, handling_unloads, handling_labour_bills, handling_wagons, handling_jobs, handling_branches, handling_contract_rates, handling_contracts, handling_distances, handling_vehicles, handling_labour_rates, handling_gangs, handling_gang_types, handling_sites, handling_services;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM resources WHERE code LIKE 'handling.%';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'handling');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'handling');
DELETE FROM modules WHERE code = 'handling';
