-- +goose Up
-- The four Rack Receive popups (Rajan's screens, 29 Dec 2026): Admin Charge, Wagon Entry,
-- Distribution and Delivery Challan (Local Movement to a warehouse's godown, Rack Movement to the
-- vendor's party). A wagon entry is a handling_wagons row with its Direct and Indirect unloading
-- (handling_unloads), so the vendor's bill and the gangs' wages work as before; an active challan
-- is one or two handling_loads rows (Direct goods off the wagons first, then the platform), so the
-- close checks and the goods' position work as before.

-- A godown belongs to a warehouse (M/S Chetna Enterprises: Bazar Samiti, Chainpur...).
ALTER TABLE handling_sites ADD COLUMN parent_id uuid REFERENCES handling_sites(id),
  ADD CONSTRAINT handling_sites_parent CHECK (parent_id IS NULL OR kind = 'godown');

-- Admin Charge: a rack-level charge, a particular from the charge master and its amount. Recorded on
-- the rake only; it posts to no ledger.
CREATE TABLE handling_admin_charges (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  job_id      uuid NOT NULL REFERENCES handling_jobs(id),
  lookup_id   uuid NOT NULL REFERENCES handling_rake_lookups(id),
  amount      numeric(14,2) NOT NULL CHECK (amount > 0),
  remarks     text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX handling_admin_charges_job ON handling_admin_charges (job_id);

-- Wagon Entry: the wagon's product, its quantity by the RR (packs), shortage and excess found, the
-- gang that unloaded it and remarks. rr_qty and rr_bags then hold what was handled (RR less shortage
-- plus excess), which the Direct and Indirect unloading clear.
ALTER TABLE handling_wagons
  ADD COLUMN product_id uuid REFERENCES handling_rake_products(id),
  ADD COLUMN unit_qty   numeric(16,3) CHECK (unit_qty IS NULL OR unit_qty > 0),
  ADD COLUMN shortage   numeric(16,3) NOT NULL DEFAULT 0 CHECK (shortage >= 0),
  ADD COLUMN excess     numeric(16,3) NOT NULL DEFAULT 0 CHECK (excess >= 0),
  ADD COLUMN gang_id    uuid REFERENCES handling_gangs(id),
  ADD COLUMN remarks    text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200);

-- Distribution: how the rake's goods are shared out among transporters and their warehouses; Transfer
-- splits one line's net quantity by godown (handling_distribution_godowns). Warehouse and godown are
-- destinations and handover evidence only: what a warehouse then holds is the Warehouse (CNF) module.
CREATE TABLE handling_distributions (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id     uuid NOT NULL REFERENCES companies(id),
  job_id         uuid NOT NULL REFERENCES handling_jobs(id),
  product_id     uuid NOT NULL REFERENCES handling_rake_products(id),
  wagons         int NOT NULL CHECK (wagons BETWEEN 0 AND 99),
  quantity       numeric(16,3) NOT NULL CHECK (quantity > 0),
  alt_quantity   numeric(16,3),
  shortage       numeric(16,3) NOT NULL DEFAULT 0 CHECK (shortage >= 0),
  excess         numeric(16,3) NOT NULL DEFAULT 0 CHECK (excess >= 0),
  transporter_id uuid NOT NULL REFERENCES handling_transporters(id),
  warehouse_id   uuid NOT NULL REFERENCES handling_sites(id),
  remarks        text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  created_by     uuid REFERENCES users(id),
  created_at     timestamptz NOT NULL DEFAULT now(),
  version        int NOT NULL DEFAULT 1
);
CREATE INDEX handling_distributions_job ON handling_distributions (job_id);

CREATE TABLE handling_distribution_godowns (
  distribution_id uuid NOT NULL REFERENCES handling_distributions(id) ON DELETE CASCADE,
  company_id      uuid NOT NULL REFERENCES companies(id),
  warehouse_id    uuid NOT NULL REFERENCES handling_sites(id),
  godown_id       uuid NOT NULL REFERENCES handling_sites(id),
  quantity        numeric(16,3) NOT NULL CHECK (quantity > 0),
  PRIMARY KEY (distribution_id, godown_id)
);

-- The vendor's parties a rake's goods go to, kept in the H&T masters: each may act as warehousing
-- party, consignee (bill to) and consignor (ship to).
CREATE TABLE handling_parties (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 120),
  address     text CHECK (address IS NULL OR char_length(btrim(address)) BETWEEN 1 AND 300),
  gstin       text CHECK (gstin IS NULL OR gstin ~ '^[0-9]{2}[A-Z0-9]{13}$'),
  is_warehousing boolean NOT NULL DEFAULT false,
  is_consignee   boolean NOT NULL DEFAULT false,
  is_consignor   boolean NOT NULL DEFAULT false,
  CHECK (is_warehousing OR is_consignee OR is_consignor),
  is_active   boolean NOT NULL DEFAULT true,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX handling_parties_name_key ON handling_parties (company_id, lower(btrim(name)));

-- Delivery Challan: Local Movement (LMV) to a warehouse's godown, Rack Movement (RMV) to the vendor's
-- party. A cancelled challan stays listed and counts for nothing; Activate puts it back.
CREATE TABLE handling_challans (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id       uuid NOT NULL REFERENCES companies(id),
  job_id           uuid NOT NULL REFERENCES handling_jobs(id),
  movement         text NOT NULL CHECK (movement IN ('local', 'rack')),
  challan_no       text NOT NULL CHECK (challan_no ~ '^[LR]MV[0-9]{2,4}$'),
  manual_no        text NOT NULL CHECK (char_length(btrim(manual_no)) BETWEEN 1 AND 30),
  challan_date     date NOT NULL,
  product_id       uuid NOT NULL REFERENCES handling_rake_products(id),
  quantity         numeric(16,3) NOT NULL CHECK (quantity > 0),
  alt_quantity     numeric(16,3),
  vehicle_id       uuid REFERENCES handling_vehicles(id),
  truck_no         text NOT NULL CHECK (char_length(btrim(truck_no)) BETWEEN 1 AND 20),
  transporter_id   uuid NOT NULL REFERENCES handling_transporters(id),
  warehouse_id     uuid NOT NULL REFERENCES handling_sites(id),
  godown_id        uuid NOT NULL REFERENCES handling_sites(id),
  shortage         numeric(16,3) NOT NULL DEFAULT 0 CHECK (shortage >= 0),
  excess           numeric(16,3) NOT NULL DEFAULT 0 CHECK (excess >= 0),
  gang_id          uuid REFERENCES handling_gangs(id),
  remarks          text CHECK (remarks IS NULL OR char_length(btrim(remarks)) BETWEEN 1 AND 200),
  wh_party_id      uuid REFERENCES handling_parties(id),
  consignee_id     uuid REFERENCES handling_parties(id),
  consignor_id     uuid REFERENCES handling_parties(id),
  CHECK (movement = 'local' OR (wh_party_id IS NOT NULL AND consignee_id IS NOT NULL AND consignor_id IS NOT NULL)),
  -- The parties as they stood on the challan (name and address), kept with it.
  parties_snapshot jsonb,
  status           text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
  wagon_load_id    uuid REFERENCES handling_loads(id),
  platform_load_id uuid REFERENCES handling_loads(id),
  CHECK (status = 'active' OR (wagon_load_id IS NULL AND platform_load_id IS NULL)),
  created_by       uuid REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  version          int NOT NULL DEFAULT 1,
  UNIQUE (job_id, challan_no)
);

-- Match: which wagons a challan's quantity was loaded from (packs). One challan may draw on several
-- wagons and one wagon may feed several challans; an active challan's matches hold the wagon's
-- quantity, a cancelled challan's release it.
CREATE TABLE handling_challan_wagons (
  challan_id  uuid NOT NULL REFERENCES handling_challans(id) ON DELETE CASCADE,
  company_id  uuid NOT NULL REFERENCES companies(id),
  wagon_id    uuid NOT NULL REFERENCES handling_wagons(id),
  quantity    numeric(16,3) NOT NULL CHECK (quantity > 0),
  PRIMARY KEY (challan_id, wagon_id)
);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['handling_admin_charges', 'handling_distributions', 'handling_distribution_godowns', 'handling_parties', 'handling_challans', 'handling_challan_wagons'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- An issued challan keeps its number for good: cancelled, it stays listed; the app may never delete one,
-- so a number is never freed for reuse (Rajan, 29 Dec).
REVOKE DELETE ON handling_challans FROM erp_app;

-- +goose Down
DROP TABLE handling_challan_wagons, handling_challans, handling_parties, handling_distribution_godowns, handling_distributions, handling_admin_charges;
ALTER TABLE handling_wagons DROP COLUMN product_id, DROP COLUMN unit_qty, DROP COLUMN shortage, DROP COLUMN excess, DROP COLUMN gang_id, DROP COLUMN remarks;
ALTER TABLE handling_sites DROP CONSTRAINT handling_sites_parent, DROP COLUMN parent_id;
