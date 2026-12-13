-- +goose Up
-- A location (Palamu, Ranchi, a warehouse) is kept once for the whole group and can be used by
-- several companies. Each company still has its own branch row there, so its stock, document
-- numbers, GSTIN, kind (head office or branch) and users stay its own. The branch row copies the
-- location's code, name and address, and the application keeps those copies the same.
CREATE TABLE locations (
  id         uuid PRIMARY KEY,
  group_id   uuid NOT NULL REFERENCES company_groups(id),
  code       text NOT NULL,
  name       text NOT NULL,
  address    jsonb NOT NULL DEFAULT '{}',
  created_at timestamptz NOT NULL DEFAULT now(),
  -- New codes are kept unique in the group by the application. Older head offices may share a
  -- code (every company's head office was HO), so the database only rules out exact repeats.
  UNIQUE (group_id, code, name)
);

ALTER TABLE branches ADD COLUMN location_id uuid REFERENCES locations(id);

-- One location for each code and name already in use in a group: branches of different
-- companies with the same code and name become one shared location.
INSERT INTO locations (id, group_id, code, name, address)
SELECT DISTINCT ON (c.group_id, b.code, b.name)
       gen_random_uuid(), c.group_id, b.code, b.name, COALESCE(b.address, '{}')
  FROM branches b JOIN companies c ON c.id = b.company_id
 ORDER BY c.group_id, b.code, b.name, b.is_active DESC, b.id;

UPDATE branches b SET location_id = l.id
  FROM companies c, locations l
 WHERE c.id = b.company_id AND l.group_id = c.group_id AND l.code = b.code AND l.name = b.name;

-- Branches that share a location also share its address.
UPDATE branches b SET address = l.address FROM locations l WHERE l.id = b.location_id;

ALTER TABLE branches ALTER COLUMN location_id SET NOT NULL;
ALTER TABLE branches ADD CONSTRAINT branches_company_location_key UNIQUE (company_id, location_id);
CREATE INDEX branches_location_idx ON branches (location_id);

GRANT SELECT, INSERT, UPDATE, DELETE ON locations TO erp_app;

-- +goose Down
ALTER TABLE branches DROP CONSTRAINT branches_company_location_key;
ALTER TABLE branches DROP COLUMN location_id;
DROP TABLE locations;
