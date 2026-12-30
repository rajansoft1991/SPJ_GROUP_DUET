-- +goose Up
-- T21: reviewed aliases of a group Party. An alias is only another name to search by. It never
-- merges parties, never moves a PAN or GSTIN and never rewrites a document. A group alias
-- (company_id NULL) serves every company of the group; a company alias serves that company only.
CREATE TABLE party_aliases (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id         uuid NOT NULL,
  party_id         uuid NOT NULL,
  company_id       uuid REFERENCES companies(id),
  alias            text NOT NULL CHECK (char_length(alias) BETWEEN 2 AND 120 AND alias = btrim(alias)),
  alias_key        text NOT NULL CHECK (alias_key <> ''),
  note             text CHECK (note IS NULL OR char_length(note) BETWEEN 1 AND 200),
  status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'approved', 'rejected', 'retired')),
  proposed_by      uuid NOT NULL REFERENCES users(id),
  proposed_at      timestamptz NOT NULL DEFAULT now(),
  decided_by       uuid REFERENCES users(id),
  decided_at       timestamptz,
  rejection_reason text CHECK (rejection_reason IS NULL OR char_length(rejection_reason) BETWEEN 3 AND 200),
  retired_by       uuid REFERENCES users(id),
  retired_at       timestamptz,
  version          int NOT NULL DEFAULT 1 CHECK (version >= 1),
  FOREIGN KEY (group_id, party_id) REFERENCES parties (group_id, id),
  CHECK (decided_by IS NULL OR decided_by <> proposed_by),
  CHECK (status = 'pending' OR (decided_by IS NOT NULL AND decided_at IS NOT NULL)),
  CHECK ((status = 'rejected') = (rejection_reason IS NOT NULL)),
  CHECK ((status = 'retired') = (retired_at IS NOT NULL))
);
CREATE UNIQUE INDEX party_aliases_group_key ON party_aliases (group_id, alias_key)
  WHERE company_id IS NULL AND status IN ('pending', 'approved');
CREATE UNIQUE INDEX party_aliases_company_key ON party_aliases (company_id, alias_key)
  WHERE company_id IS NOT NULL AND status IN ('pending', 'approved');
CREATE INDEX party_aliases_party ON party_aliases (party_id) WHERE status = 'approved';

-- +goose StatementBegin
CREATE FUNCTION party_alias_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'INSERT' THEN
    IF NEW.company_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM companies c WHERE c.id = NEW.company_id AND c.group_id = NEW.group_id) THEN
      RAISE EXCEPTION 'party_aliases: the company is not in this group' USING ERRCODE = '23514';
    END IF;
    RETURN NEW;
  END IF;
  IF NEW.group_id <> OLD.group_id OR NEW.party_id <> OLD.party_id OR NEW.company_id IS DISTINCT FROM OLD.company_id
     OR NEW.alias <> OLD.alias OR NEW.alias_key <> OLD.alias_key OR NEW.proposed_by <> OLD.proposed_by THEN
    RAISE EXCEPTION 'party_aliases: an alias, its party and its scope are never rewritten' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER party_alias_guard BEFORE INSERT OR UPDATE ON party_aliases FOR EACH ROW EXECUTE FUNCTION party_alias_guard();

ALTER TABLE party_aliases ENABLE ROW LEVEL SECURITY;
ALTER TABLE party_aliases FORCE ROW LEVEL SECURITY;
CREATE POLICY alias_scope ON party_aliases
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
         AND (company_id IS NULL OR company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
              AND (company_id IS NULL OR company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON party_aliases TO erp_app;

-- Whether a party has an approved alias matching a search in one company. Only group aliases and
-- that company's own count; the company's own alias of a name wins over a group alias of it.
-- +goose StatementBegin
CREATE FUNCTION party_alias_matches(p_party uuid, p_company uuid, p_search text) RETURNS boolean
LANGUAGE sql STABLE AS $$
  SELECT p_party IS NOT NULL AND EXISTS (
    SELECT 1 FROM party_aliases a
     WHERE a.party_id = p_party AND a.status = 'approved' AND a.alias ILIKE '%' || p_search || '%'
       AND (a.company_id = p_company OR (a.company_id IS NULL AND NOT EXISTS (
             SELECT 1 FROM party_aliases own
              WHERE own.company_id = p_company AND own.alias_key = a.alias_key AND own.status = 'approved'))))
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION party_alias_matches(uuid, uuid, text) TO erp_app;

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM party_aliases) THEN
    RAISE EXCEPTION 'preserve party alias reviews and restore the backup taken before this migration';
  END IF;
END $$;
-- +goose StatementEnd
DROP FUNCTION party_alias_matches(uuid, uuid, text);
DROP TABLE party_aliases;
DROP FUNCTION party_alias_guard();
