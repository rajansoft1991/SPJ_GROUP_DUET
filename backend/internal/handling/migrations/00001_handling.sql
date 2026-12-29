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
  kind        text NOT NULL CHECK (kind IN ('direct', 'indirect', 'transport', 'storage', 'other')),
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
  -- At a rake point: the railway's free time for unloading a rake, in hours, from its rules; hours
  -- past it are what demurrage is charged on.
  railway_free_hours int CHECK (railway_free_hours IS NULL OR railway_free_hours BETWEEN 0 AND 240),
  CHECK (railway_free_hours IS NULL OR kind = 'rake_point'),
  -- A warehouse's or godown's room in MT: trucks are not sent to it beyond what it can hold.
  capacity_mt numeric(14,3) CHECK (capacity_mt IS NULL OR (capacity_mt > 0 AND kind <> 'rake_point')),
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
-- supplier_id is the gang's party ledger: its wage bills are owed there until paid.
CREATE TABLE handling_gangs (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  gang_type_id uuid NOT NULL REFERENCES handling_gang_types(id),
  supplier_id uuid NOT NULL REFERENCES suppliers(id),
  leader      text CHECK (leader IS NULL OR char_length(btrim(leader)) BETWEEN 1 AND 80),
  headcount   int NOT NULL DEFAULT 0 CHECK (headcount BETWEEN 0 AND 500),
  -- The party's PAN, for TDS under section 194C on what we pay (none: 20% under section 206AA).
  pan         text CHECK (pan IS NULL OR pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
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

-- Transporters (local) who provide trucks at the rake point. The business is the vendor's
-- transporter either way and bills the transport; it pays the local transporter its hire by the
-- Truck Rate Master. supplier_id is the transporter's party ledger.
CREATE TABLE handling_transporters (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{0,19}$'),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 80),
  phone       text CHECK (phone IS NULL OR char_length(btrim(phone)) BETWEEN 5 AND 20),
  supplier_id uuid NOT NULL REFERENCES suppliers(id),
  -- The party's PAN, for TDS under section 194C on what we pay (none: 20% under section 206AA).
  pan         text CHECK (pan IS NULL OR pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$'),
  -- GST on its hire: 'none' (not a goods transport agency: no GST), 'rcm' (a GTA not charging GST: we
  -- pay 5% under reverse charge as a registered recipient), 'forward' (a GTA charging GST on its bill).
  gst_mode    text NOT NULL DEFAULT 'none' CHECK (gst_mode IN ('none', 'rcm', 'forward')),
  -- Its declaration under section 194C(6) that it owns ten goods carriages or fewer: no TDS, with its PAN.
  tds_declared_on date,
  CHECK (tds_declared_on IS NULL OR pan IS NOT NULL),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_transporters_code_key ON handling_transporters (branch_id, upper(code));

-- Vehicle Master: trucks that carry the goods. own: ours, no hire; transporter: provided by a local
-- transporter; direct: hired straight from the owner (supplier_id: the owner's party ledger);
-- vendor: the vendor's own truck, not our transport. Hire comes from the Truck Rate Master.
CREATE TABLE handling_vehicles (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  vehicle_no   text NOT NULL CHECK (vehicle_no ~ '^[A-Z0-9][A-Z0-9 -]{3,19}$'),
  kind         text NOT NULL CHECK (kind IN ('own', 'transporter', 'direct', 'vendor')),
  owner        text CHECK (owner IS NULL OR char_length(btrim(owner)) BETWEEN 1 AND 80),
  transporter_id uuid,
  supplier_id  uuid REFERENCES suppliers(id),
  CHECK ((kind = 'transporter') = (transporter_id IS NOT NULL)),
  CHECK ((kind = 'direct') = (supplier_id IS NOT NULL)),
  FOREIGN KEY (transporter_id, branch_id) REFERENCES handling_transporters (id, branch_id),
  capacity     numeric(8,3) CHECK (capacity IS NULL OR capacity > 0),  -- MT
  -- Papers a truck must carry: no truck is loaded on a day after one of them ran out.
  insurance_upto date,
  fitness_upto   date,
  permit_upto    date,
  puc_upto       date,
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_vehicles_no_key ON handling_vehicles (branch_id, upper(replace(vehicle_no, ' ', '')));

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

-- Truck Rate Master: the hire paid for a truck on a Distance Master route, a tonne, a bag or a trip,
-- from a date: for one local transporter's trucks, or (no transporter) for trucks hired direct and
-- any transporter without its own rate. The transporter's own rate beats the general one.
CREATE TABLE handling_truck_rates (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  distance_id    uuid NOT NULL REFERENCES handling_distances(id),
  transporter_id uuid,
  basis          text NOT NULL CHECK (basis IN ('MT', 'BAG', 'TRIP')),
  rate           numeric(12,2) NOT NULL CHECK (rate > 0),
  valid_from     date NOT NULL,
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (transporter_id, branch_id) REFERENCES handling_transporters (id, branch_id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_truck_rates_key ON handling_truck_rates
  (distance_id, COALESCE(transporter_id, '00000000-0000-0000-0000-000000000000'::uuid), valid_from);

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
  -- GST on transport: forward (charged on the bill at the transport item's rate, 18%) or rcm (a
  -- goods transport agency under reverse charge: the vendor pays 5% to the government, so the
  -- transport goes on its own bill with no tax and the RCM note).
  transport_gst text NOT NULL DEFAULT 'forward' CHECK (transport_gst IN ('forward', 'rcm')),
  -- GST exemptions the vendor's goods qualify for (Notification 12/2017-CT(Rate)): transport of
  -- food grains, agricultural produce or organic manure by a GTA (entry 21), and loading, unloading,
  -- storage or warehousing of agricultural produce (entry 54). Exempt lines carry no tax.
  transport_exempt boolean NOT NULL DEFAULT false,
  handling_exempt  boolean NOT NULL DEFAULT false,
  CHECK (NOT (transport_exempt AND transport_gst = 'rcm')),
  -- The vendor's work order or purchase order for this contract, quoted on every bill.
  work_order_no text CHECK (work_order_no IS NULL OR char_length(btrim(work_order_no)) BETWEEN 1 AND 40),
  is_active    boolean NOT NULL DEFAULT true,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (valid_to IS NULL OR valid_to >= valid_from),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX handling_contracts_code_key ON handling_contracts (branch_id, upper(code));

-- The contract's rate for a service: what the vendor pays a unit before GST, and what a unit is.
-- Unloading is billed a tonne or a bag; transport a tonne, a tonne-km (Distance Master), a bag or a
-- trip (one truck); storage in custody a tonne a day or a tonne a month (30 days); another service a
-- tonne, a bag, a trip or a unit (NOS).
CREATE TABLE handling_contract_rates (
  contract_id  uuid NOT NULL REFERENCES handling_contracts(id) ON DELETE CASCADE,
  service_id   uuid NOT NULL REFERENCES handling_services(id),
  company_id   uuid NOT NULL,
  basis        text NOT NULL CHECK (basis IN ('MT', 'BAG', 'MTKM', 'TRIP', 'NOS', 'MTDAY', 'MTMONTH')),
  client_rate  numeric(12,2) NOT NULL CHECK (client_rate > 0),
  PRIMARY KEY (contract_id, service_id)
);

-- A branch's H&T settings: the service items its expense bills use (their SAC and GST rate), and
-- the railway's party ledger for demurrage and wharfage.
CREATE TABLE handling_branches (
  branch_id           uuid PRIMARY KEY,
  company_id          uuid NOT NULL,
  labour_item_id      uuid REFERENCES items(id),      -- gang wages (labour charges)
  hire_item_id        uuid REFERENCES items(id),      -- truck hire (lorry hire)
  demurrage_item_id   uuid REFERENCES items(id),
  wharfage_item_id    uuid REFERENCES items(id),
  railway_supplier_id uuid REFERENCES suppliers(id),  -- the railway, as a party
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
  transport_invoice_id uuid UNIQUE REFERENCES sales_invoices(id),  -- the separate GTA bill under reverse charge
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

-- One live rake per railway receipt at a branch (a cancelled rake frees its RR number).
CREATE UNIQUE INDEX handling_jobs_rr_key ON handling_jobs (company_id, upper(rr_no)) WHERE status <> 'cancelled';  -- one railway receipt, one rake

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

-- The contract's rates as they stood when a rake closed: the rake is billed at these even if the
-- contract's rates change before the bill. Reopening the rake drops them.
CREATE TABLE handling_job_rates (
  job_id      uuid NOT NULL REFERENCES handling_jobs(id) ON DELETE CASCADE,
  service_id  uuid NOT NULL REFERENCES handling_services(id),
  company_id  uuid NOT NULL,
  basis       text NOT NULL,
  client_rate numeric(12,2) NOT NULL,
  PRIMARY KEY (job_id, service_id)
);

-- A gang's wages for a rake, made by itself when the rake closes: a posted purchase bill to the gang's
-- party ledger at the Labour Rate Master rates. Payment against the bill settles the ledger.
CREATE TABLE handling_labour_bills (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  job_id       uuid NOT NULL REFERENCES handling_jobs(id),
  gang_id      uuid NOT NULL REFERENCES handling_gangs(id),
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  entry_no     text NOT NULL,
  purchase_bill_id uuid NOT NULL REFERENCES purchase_bills(id),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  -- A wrong wage bill is cancelled, never edited: the purchase bill is reversed on the cancel date
  -- and its unloading waits for a new bill.
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Truck hire for a rake, to one local transporter or one directly hired truck's owner, made by itself
-- when the rake closes: a posted purchase bill to that party's ledger at the Truck Rate Master rates.
CREATE TABLE handling_hire_bills (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  branch_id      uuid NOT NULL,
  job_id         uuid NOT NULL REFERENCES handling_jobs(id),
  transporter_id uuid REFERENCES handling_transporters(id),
  vehicle_id     uuid REFERENCES handling_vehicles(id),
  amount         numeric(14,2) NOT NULL CHECK (amount > 0),
  entry_no       text NOT NULL,
  purchase_bill_id uuid NOT NULL REFERENCES purchase_bills(id),
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  cancelled_at   timestamptz,
  cancelled_by   uuid REFERENCES users(id),
  cancel_reason  text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  CHECK ((transporter_id IS NULL) <> (vehicle_id IS NULL)),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);

-- Railway charges the business pays for a rake and does not bill to the vendor: demurrage on
-- wagons held past the free time (wagons x hours x the circular's rate) and wharfage on goods left
-- on the platform past it (MT x days x rate). Each posts a purchase bill to the railway's party
-- ledger; paying the railway settles it.
CREATE TABLE handling_railway_charges (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL,
  job_id        uuid NOT NULL REFERENCES handling_jobs(id),
  kind          text NOT NULL CHECK (kind IN ('demurrage', 'wharfage')),
  charge_date   date NOT NULL,
  units         numeric(12,3) NOT NULL CHECK (units > 0),   -- wagons, or MT
  period        numeric(10,2) NOT NULL CHECK (period > 0),  -- hours, or days
  rate          numeric(12,2) NOT NULL CHECK (rate > 0),    -- the circular's rate a wagon-hour or an MT-day
  amount        numeric(14,2) NOT NULL CHECK (amount > 0),
  circular      text CHECK (circular IS NULL OR char_length(btrim(circular)) BETWEEN 1 AND 80),
  receipt_no    text CHECK (receipt_no IS NULL OR char_length(btrim(receipt_no)) BETWEEN 1 AND 40),
  entry_no      text NOT NULL,
  purchase_bill_id uuid NOT NULL REFERENCES purchase_bills(id),
  cancelled_at  timestamptz,
  cancelled_by  uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX handling_railway_charges_job ON handling_railway_charges (job_id);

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
  damaged_bags int NOT NULL DEFAULT 0 CHECK (damaged_bags >= 0 AND (bags IS NULL OR damaged_bags <= bags)),  -- torn, wet or burst, noted at unloading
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
  hire_basis   text CHECK (hire_basis IS NULL OR hire_basis IN ('MT', 'BAG', 'TRIP')),  -- the Truck Rate Master rate in force when loaded
  hire_rate    numeric(12,2),
  hire_amount  numeric(14,2) CHECK (hire_amount IS NULL OR hire_amount > 0),  -- owed for this truck
  CHECK ((hire_amount IS NULL) = (hire_rate IS NULL) AND (hire_rate IS NULL) = (hire_basis IS NULL)),
  hire_id      uuid REFERENCES handling_hire_bills(id),
  challan_no   text CHECK (challan_no IS NULL OR char_length(btrim(challan_no)) BETWEEN 1 AND 30),
  -- Weighbridge: gross and tare, both or neither; the net is the quantity.
  gross_wt     numeric(14,3),
  tare_wt      numeric(14,3),
  CHECK ((gross_wt IS NULL) = (tare_wt IS NULL) AND (gross_wt IS NULL OR (tare_wt > 0 AND gross_wt - tare_wt = quantity))),
  driver       text CHECK (driver IS NULL OR char_length(btrim(driver)) BETWEEN 1 AND 80),
  eway_bill_no text CHECK (eway_bill_no IS NULL OR eway_bill_no ~ '^[0-9]{12}$'),
  goods_value  numeric(16,2) CHECK (goods_value IS NULL OR goods_value > 0),  -- the vendor's value of the goods on the truck, for the e-way bill
  consignee_gstin text CHECK (consignee_gstin IS NULL OR consignee_gstin ~ '^[0-9]{2}[A-Z0-9]{13}$'),
  -- Receipt at the destination (the signed challan): what arrived; the rest is short in transit.
  received_on  date,
  received_qty numeric(14,3) CHECK (received_qty IS NULL OR (received_qty >= 0 AND received_qty <= quantity)),
  received_bags int CHECK (received_bags IS NULL OR received_bags >= 0),
  receipt_note text CHECK (receipt_note IS NULL OR char_length(btrim(receipt_note)) BETWEEN 1 AND 200),
  received_by  text CHECK (received_by IS NULL OR char_length(btrim(received_by)) BETWEEN 2 AND 80),  -- who signed the receipt
  CHECK ((received_on IS NULL) = (received_qty IS NULL)),
  -- When no goods value is given, why no e-way bill is needed (a demo list; the rule is the company's to confirm).
  eway_exempt  text CHECK (eway_exempt IS NULL OR eway_exempt IN ('annexure', 'non_motorised', 'customs', 'other')),
  eway_exempt_note text CHECK (eway_exempt_note IS NULL OR char_length(btrim(eway_exempt_note)) BETWEEN 3 AND 200),
  CHECK (eway_exempt IS DISTINCT FROM 'other' OR eway_exempt_note IS NOT NULL),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK ((to_kind = 'godown') = (godown_id IS NOT NULL) AND (to_kind = 'party') = (party IS NOT NULL)),
  FOREIGN KEY (company_id, job_id) REFERENCES handling_jobs (company_id, id) ON DELETE CASCADE
);
CREATE INDEX handling_loads_job_idx ON handling_loads (job_id);
CREATE UNIQUE INDEX handling_loads_challan_key ON handling_loads (job_id, upper(challan_no));

-- Another cost of a rake (loader or JCB hire, tarpaulins, sweeping, watch and ward): a posted
-- purchase bill to the party's ledger, at once.
CREATE TABLE handling_job_expenses (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL REFERENCES companies(id),
  branch_id    uuid NOT NULL,
  job_id       uuid NOT NULL REFERENCES handling_jobs(id),
  supplier_id  uuid NOT NULL REFERENCES suppliers(id),
  item_id      uuid NOT NULL REFERENCES items(id),
  expense_date date NOT NULL,
  description  text NOT NULL CHECK (char_length(btrim(description)) BETWEEN 1 AND 120),
  quantity     numeric(14,3) NOT NULL CHECK (quantity > 0),
  rate         numeric(12,2) NOT NULL CHECK (rate > 0),
  amount       numeric(14,2) NOT NULL CHECK (amount > 0),
  entry_no     text NOT NULL,
  purchase_bill_id uuid NOT NULL REFERENCES purchase_bills(id),
  cancelled_at timestamptz,
  cancelled_by uuid REFERENCES users(id),
  cancel_reason text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 200),
  CHECK ((cancelled_at IS NULL) = (cancel_reason IS NULL)),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE INDEX handling_job_expenses_job ON handling_job_expenses (job_id);

-- Another service done for the vendor on a rake (bag stitching, re-bagging, tarpaulin cover,
-- weighment): billed with the rake at the contract's rate for that service.
CREATE TABLE handling_job_extras (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id   uuid NOT NULL,
  job_id       uuid NOT NULL,
  service_id   uuid NOT NULL REFERENCES handling_services(id),
  quantity     numeric(14,3) NOT NULL CHECK (quantity > 0),
  note         text CHECK (note IS NULL OR char_length(btrim(note)) BETWEEN 1 AND 120),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (company_id, job_id) REFERENCES handling_jobs (company_id, id) ON DELETE CASCADE
);
CREATE INDEX handling_job_extras_job ON handling_job_extras (job_id);

-- Storage of a vendor's goods in custody for a period: tonne-days held in the branch's warehouses and
-- godowns, billed at the contract's storage rate on a GST sales invoice. Periods of one vendor at a
-- branch do not overlap.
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

-- A vendor's goods moved inside custody: shifted from one warehouse or godown to another (transfer),
-- or found short or in excess at a physical check (shortage, excess). A shortage in our custody is
-- our liability to the vendor.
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

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_services', 'handling_sites', 'handling_gang_types', 'handling_gangs', 'handling_labour_rates', 'handling_transporters', 'handling_truck_rates', 'handling_hire_bills', 'handling_vehicles', 'handling_distances', 'handling_railway_charges', 'handling_contracts', 'handling_contract_rates', 'handling_branches',
                           'handling_jobs', 'handling_wagons', 'handling_labour_bills', 'handling_unloads', 'handling_loads', 'handling_godown_issues',
                           'handling_job_expenses', 'handling_job_extras', 'handling_storage_bills', 'handling_custody_moves', 'handling_job_rates'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
  FOREACH t IN ARRAY ARRAY['handling_sites', 'handling_gangs', 'handling_labour_rates', 'handling_transporters', 'handling_truck_rates', 'handling_hire_bills', 'handling_vehicles', 'handling_distances', 'handling_railway_charges', 'handling_contracts', 'handling_branches', 'handling_jobs', 'handling_labour_bills', 'handling_godown_issues'] LOOP
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS handling_storage_no_overlap() CASCADE;
DROP TABLE handling_job_rates, handling_custody_moves, handling_storage_bills, handling_job_extras, handling_job_expenses, handling_godown_issues, handling_loads, handling_railway_charges, handling_unloads, handling_labour_bills, handling_wagons, handling_jobs, handling_branches, handling_contract_rates, handling_contracts, handling_truck_rates, handling_distances, handling_hire_bills, handling_vehicles, handling_transporters, handling_labour_rates, handling_gangs, handling_gang_types, handling_sites, handling_services;
DELETE FROM role_permissions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM user_permission_overrides WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code LIKE 'handling.%');
DELETE FROM resources WHERE code LIKE 'handling.%';
DELETE FROM business_category_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'handling');
DELETE FROM company_modules WHERE module_id = (SELECT id FROM modules WHERE code = 'handling');
DELETE FROM modules WHERE code = 'handling';
