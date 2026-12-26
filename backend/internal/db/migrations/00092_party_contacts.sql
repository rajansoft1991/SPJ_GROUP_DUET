-- +goose Up
-- Duet D2.3 (UAT assignment of 26 December 2026): a group Party's addresses, contacts, identity
-- extras and private attachments. Everything here belongs to the Party in its Group of Companies;
-- company accounts, terms and balances stay where they are. A document keeps the address it printed
-- (its own snapshot); changing an address here never rewrites a saved document.

-- Website (company, vendor or shared Party) and TAN, plus the state of an outside check of the PAN,
-- kept apart from the format check: a PAN is never shown as verified without evidence.
ALTER TABLE parties
  ADD COLUMN website text CHECK (website IS NULL OR (char_length(website) BETWEEN 4 AND 200 AND website ~ '^https?://[a-z0-9.-]+(:[0-9]{1,5})?(/.*)?$')),
  ADD COLUMN tan text CHECK (tan IS NULL OR tan ~ '^[A-Z]{4}[0-9]{5}[A-Z]$'),
  ADD COLUMN pan_check text NOT NULL DEFAULT 'not_checked' CHECK (pan_check IN ('not_checked', 'verified', 'failed')),
  ADD COLUMN pan_check_source text CHECK (pan_check_source IS NULL OR char_length(pan_check_source) BETWEEN 2 AND 80),
  ADD COLUMN pan_check_date date,
  ADD CONSTRAINT parties_pan_check_evidence CHECK (pan_check = 'not_checked' OR (pan_check_source IS NOT NULL AND pan_check_date IS NOT NULL));

ALTER TABLE party_gstins
  ADD COLUMN gstin_check text NOT NULL DEFAULT 'not_checked' CHECK (gstin_check IN ('not_checked', 'verified', 'failed')),
  ADD COLUMN gstin_check_source text CHECK (gstin_check_source IS NULL OR char_length(gstin_check_source) BETWEEN 2 AND 80),
  ADD COLUMN gstin_check_date date,
  ADD CONSTRAINT party_gstins_check_evidence CHECK (gstin_check = 'not_checked' OR (gstin_check_source IS NOT NULL AND gstin_check_date IS NOT NULL));

CREATE TABLE party_addresses (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id         uuid NOT NULL,
  party_id         uuid NOT NULL,
  purpose          text NOT NULL CHECK (purpose IN ('billing', 'delivery', 'office', 'registered', 'other')),
  label            text CHECK (label IS NULL OR char_length(label) BETWEEN 1 AND 60),
  line1            text NOT NULL CHECK (char_length(line1) BETWEEN 1 AND 120),
  line2            text CHECK (line2 IS NULL OR char_length(line2) BETWEEN 1 AND 120),
  line3            text CHECK (line3 IS NULL OR char_length(line3) BETWEEN 1 AND 120),
  area             text NOT NULL DEFAULT 'urban' CHECK (area IN ('urban', 'rural')),
  -- The most specific place chosen (village or town) and the levels around it, all from the
  -- group's geography catalogue (00091). A free-text place stays possible where a level is missing.
  geo_id           uuid,
  state_id         uuid,
  district_id      uuid,
  sub_district_id  uuid,
  block_id         uuid,
  police_station_id uuid,
  post_office_id   uuid,
  pin              text CHECK (pin IS NULL OR pin ~ '^[1-9][0-9]{5}$'),
  gstin_id         uuid,
  valid_from       date NOT NULL DEFAULT (now() AT TIME ZONE 'Asia/Kolkata')::date,
  valid_to         date CHECK (valid_to IS NULL OR valid_to >= valid_from),
  version          int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by       uuid REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_by       uuid REFERENCES users(id),
  updated_at       timestamptz,
  FOREIGN KEY (group_id, party_id) REFERENCES parties (group_id, id),
  FOREIGN KEY (group_id, geo_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, state_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, district_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, sub_district_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, block_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, police_station_id) REFERENCES reference_entries (group_id, id),
  FOREIGN KEY (group_id, post_office_id) REFERENCES reference_entries (group_id, id)
);
CREATE INDEX party_addresses_party ON party_addresses (party_id, purpose);

CREATE TABLE party_contacts (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL,
  party_id    uuid NOT NULL,
  purpose     text NOT NULL DEFAULT 'main' CHECK (purpose IN ('main', 'accounts', 'sales', 'purchase', 'dispatch', 'other')),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  designation text CHECK (designation IS NULL OR char_length(designation) BETWEEN 1 AND 60),
  -- Phones are kept as entered digits: an Indian mobile is 10 digits from 6 to 9; another country or
  -- a landline says so explicitly with its country code.
  mobile1     text NOT NULL CHECK (char_length(mobile1) BETWEEN 6 AND 20),
  mobile2     text CHECK (mobile2 IS NULL OR char_length(mobile2) BETWEEN 6 AND 20),
  mobile3     text CHECK (mobile3 IS NULL OR char_length(mobile3) BETWEEN 6 AND 20),
  mobile4     text CHECK (mobile4 IS NULL OR char_length(mobile4) BETWEEN 6 AND 20),
  whatsapp    text CHECK (whatsapp IS NULL OR char_length(whatsapp) BETWEEN 6 AND 20),
  landline    text CHECK (landline IS NULL OR char_length(landline) BETWEEN 6 AND 20),
  country_code text NOT NULL DEFAULT '91' CHECK (country_code ~ '^[1-9][0-9]{0,3}$'),
  email       text CHECK (email IS NULL OR (char_length(email) BETWEEN 3 AND 254 AND email ~ '^[^@\s]+@[a-z0-9.-]+\.[a-z]{2,}$')),
  valid_from  date NOT NULL DEFAULT (now() AT TIME ZONE 'Asia/Kolkata')::date,
  valid_to    date CHECK (valid_to IS NULL OR valid_to >= valid_from),
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  FOREIGN KEY (group_id, party_id) REFERENCES parties (group_id, id)
);
CREATE INDEX party_contacts_party ON party_contacts (party_id, purpose);

-- Photos and documents of a Party: private, at most 100 KB each, content type checked from the
-- bytes, a masked reference shown in lists. Raw Aadhaar is not collected.
CREATE TABLE party_attachments (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL,
  party_id    uuid NOT NULL,
  kind        text NOT NULL CHECK (kind IN ('photo', 'pan_card', 'gst_certificate', 'cancelled_cheque', 'trade_licence', 'agreement', 'other')),
  title       text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 80),
  reference   text CHECK (reference IS NULL OR char_length(reference) BETWEEN 1 AND 40),
  mime        text NOT NULL CHECK (mime IN ('image/jpeg', 'image/png', 'image/webp', 'application/pdf')),
  size_bytes  int NOT NULL CHECK (size_bytes BETWEEN 1 AND 102400),
  sha256      text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
  content     bytea NOT NULL,
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  removed_at  timestamptz,
  removed_by  uuid REFERENCES users(id),
  FOREIGN KEY (group_id, party_id) REFERENCES parties (group_id, id)
);
CREATE INDEX party_attachments_party ON party_attachments (party_id) WHERE removed_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['party_addresses', 'party_contacts', 'party_attachments'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY group_isolation ON %I
      USING (group_id IN (SELECT c.group_id FROM companies c
                           WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
      WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                                WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE ON %I TO erp_app', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- Opening a Party's private documents is its own right.
INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a WHERE r.code = 'master.party' AND a.code = 'DOWNLOAD'
ON CONFLICT DO NOTHING;

-- +goose Down
DELETE FROM role_permissions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.party')
  AND action_id = (SELECT id FROM actions WHERE code = 'DOWNLOAD');
DELETE FROM resource_actions WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.party')
  AND action_id = (SELECT id FROM actions WHERE code = 'DOWNLOAD');
DROP TABLE party_attachments;
DROP TABLE party_contacts;
DROP TABLE party_addresses;
ALTER TABLE party_gstins DROP CONSTRAINT party_gstins_check_evidence, DROP COLUMN gstin_check_date, DROP COLUMN gstin_check_source, DROP COLUMN gstin_check;
ALTER TABLE parties DROP CONSTRAINT parties_pan_check_evidence, DROP COLUMN pan_check_date, DROP COLUMN pan_check_source, DROP COLUMN pan_check,
  DROP COLUMN tan, DROP COLUMN website;
