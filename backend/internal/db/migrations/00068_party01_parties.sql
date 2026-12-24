-- PARTY-01: the group Party identity (Rajan's decisions of 21 December 2026, COMMON-00/COMMON-01).
--
-- A party is one verified identity in the Group of Companies: a business or person the group buys
-- from or sells to. It holds the legal name, an optional trade name, the PAN and the GST
-- registrations. Customer and supplier roles and each company's own account come later (PARTY-02);
-- today's customers and suppliers tables are not touched.
--
-- Rajan's rules built here:
-- * One group party per PAN: the same PAN with another GSTIN is the same party (a second
--   registration), never a second party. PAN is unique in the group.
-- * A GSTIN needs the party's PAN, and the GSTIN must carry that PAN (characters 3 to 12). The
--   application also checks the PAN and GSTIN formats and the GSTIN check character.
-- * An unregistered party with no GSTIN and no PAN may be created.
-- * Parties are never merged by name.
-- * Party GST status history: a registration keeps its own valid-from date (the evidenced
--   effective date, inclusive) and, once cancelled, its cancelled-from date (exclusive end). Dates
--   are never rewritten; a wrong registration is made inactive and a correct one added.
-- * Approval by a separate master approver, not the group admin: a new party, or a new PAN or
--   registration, waits for a user holding master.party APPROVE at the group who did not submit it.
--
-- Rows are never deleted. No document, posting, stock or price logic reads parties yet.

-- +goose Up
CREATE TABLE parties (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id         uuid NOT NULL REFERENCES company_groups(id),
  code             text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  legal_name       text NOT NULL CHECK (char_length(legal_name) BETWEEN 2 AND 120 AND legal_name = btrim(legal_name)),
  trade_name       text CHECK (trade_name IS NULL OR (char_length(trade_name) BETWEEN 2 AND 120 AND trade_name = btrim(trade_name))),
  pan              text CHECK (pan IS NULL OR pan ~ '^[A-Z]{3}[ABCEFGHJLPT][A-Z][0-9]{4}[A-Z]$'),
  is_active        boolean NOT NULL DEFAULT true,
  version          int NOT NULL DEFAULT 1 CHECK (version >= 1),
  approval_status  text NOT NULL DEFAULT 'pending' CHECK (approval_status IN ('pending', 'approved', 'rejected')),
  submitted_by     uuid REFERENCES users(id),
  submitted_at     timestamptz,
  approved_by      uuid REFERENCES users(id),
  approved_at      timestamptz,
  rejection_reason text CHECK (rejection_reason IS NULL OR char_length(rejection_reason) BETWEEN 3 AND 200),
  created_by       uuid REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid REFERENCES users(id),
  updated_at       timestamptz,
  UNIQUE (group_id, id),
  CHECK (approval_status <> 'approved' OR approved_by IS NULL OR submitted_by IS NULL OR approved_by <> submitted_by)
);
CREATE UNIQUE INDEX parties_code_key ON parties (group_id, upper(code));
CREATE UNIQUE INDEX parties_pan_key ON parties (group_id, pan) WHERE pan IS NOT NULL;
CREATE INDEX parties_name ON parties (group_id, lower(legal_name));
CREATE TRIGGER um01_code_locked BEFORE UPDATE OF code ON parties FOR EACH ROW
  WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION um01_refuse_code_change();

CREATE TABLE party_gstins (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id        uuid NOT NULL,
  party_id        uuid NOT NULL,
  gstin           text NOT NULL CHECK (gstin ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$'),
  state_code      text NOT NULL CHECK (state_code = substr(gstin, 1, 2)),
  valid_from      date NOT NULL,
  cancelled_from  date CHECK (cancelled_from IS NULL OR cancelled_from > valid_from),
  is_active       boolean NOT NULL DEFAULT true,
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz,
  FOREIGN KEY (group_id, party_id) REFERENCES parties (group_id, id)
);
-- An active GSTIN belongs to one party of the group.
CREATE UNIQUE INDEX party_gstins_key ON party_gstins (group_id, gstin) WHERE is_active;
CREATE INDEX party_gstins_party ON party_gstins (party_id);

-- A GSTIN must carry its party's PAN.
-- +goose StatementBegin
CREATE FUNCTION party01_gstin_matches_pan() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM parties p WHERE p.id = NEW.party_id AND p.pan = substr(NEW.gstin, 3, 10)) THEN
    RAISE EXCEPTION 'party_gstins: % does not carry the party''s PAN', NEW.gstin USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
CREATE FUNCTION party01_dates_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.gstin IS DISTINCT FROM OLD.gstin OR NEW.party_id IS DISTINCT FROM OLD.party_id OR NEW.valid_from IS DISTINCT FROM OLD.valid_from
     OR (OLD.cancelled_from IS NOT NULL AND NEW.cancelled_from IS DISTINCT FROM OLD.cancelled_from) THEN
    RAISE EXCEPTION 'party_gstins: a registration, its party and its dates are never rewritten' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- A party's PAN cannot change while it has a registration.
CREATE FUNCTION party01_pan_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.pan IS DISTINCT FROM OLD.pan AND EXISTS (SELECT 1 FROM party_gstins g WHERE g.party_id = NEW.id) THEN
    RAISE EXCEPTION 'parties: the PAN of a party with a GST registration cannot change' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER party01_gstin_matches_pan BEFORE INSERT ON party_gstins FOR EACH ROW EXECUTE FUNCTION party01_gstin_matches_pan();
CREATE TRIGGER party01_dates_fixed BEFORE UPDATE ON party_gstins FOR EACH ROW EXECUTE FUNCTION party01_dates_fixed();
CREATE TRIGGER party01_pan_fixed BEFORE UPDATE OF pan ON parties FOR EACH ROW EXECUTE FUNCTION party01_pan_fixed();

ALTER TABLE parties ENABLE ROW LEVEL SECURITY;
ALTER TABLE party_gstins ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON parties
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
CREATE POLICY group_isolation ON party_gstins
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON parties, party_gstins TO erp_app;

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'master.party', 'Parties (group master)', 27 FROM modules m WHERE m.code = 'admin';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code = 'master.party' AND a.code IN ('VIEW', 'CREATE', 'EDIT', 'APPROVE');

-- +goose Down
DELETE FROM role_permissions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.party');
DELETE FROM user_permission_overrides WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.party');
DELETE FROM resources WHERE code = 'master.party';
DROP TABLE party_gstins;
DROP TABLE parties;
DROP FUNCTION party01_pan_fixed();
DROP FUNCTION party01_dates_fixed();
DROP FUNCTION party01_gstin_matches_pan();
