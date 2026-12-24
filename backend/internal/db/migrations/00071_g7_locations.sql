-- G7-01: company-owned locations (Rajan's decision G7, 2026-12-14; design docs/G7_LOCATIONS_DESIGN.md,
-- Option A, approved 2026-12-17; build go-ahead 2026-12-24 in the COMMON-00 thread).
--
-- Every company owns its own location rows. A location used by one company becomes that company's,
-- with the same id. A location used by several companies is split: each company gets a new row with
-- today's code, name and address and original_location_id pointing to the old row, which is kept,
-- marked retired, as history. A location with no branch stays unassigned (company_id NULL) for an
-- administrator. Branch ids never change; only branches.location_id is repointed, and only for the
-- branches of a split location. Documents, journals, stock, number series, grants, head offices and
-- audit rows are not touched.
--
-- Nothing is guessed (design section 6). A branch whose code, name or address differs from its
-- location (drift) is converted with today's values on both sides and listed for review. A deleted
-- location that branches still use, and a location used by a company of another group, are left
-- exactly as they are and listed. Every review entry is in g7_review.
--
-- Codes (design section 5): unique per company among its open and closed locations; rows without a
-- company keep the group rule. The check_new_code trigger (00045) already scopes a location with a
-- company to that company and lets a split copy keep its original's code.
--
-- Down reverses exactly, as the rehearsal's Reverse does (TestG7Rehearsal), and refuses with nothing
-- changed once a company copy, a moved branch or a retired original has changed (see Down).

-- +goose Up
ALTER TABLE locations
  ADD COLUMN company_id uuid REFERENCES companies(id),
  ADD COLUMN original_location_id uuid REFERENCES locations(id),
  ADD COLUMN retired_at timestamptz;

CREATE TABLE g7_conversions (
  group_id     uuid PRIMARY KEY REFERENCES company_groups(id),
  converted_at timestamptz NOT NULL DEFAULT now(),
  actor        text NOT NULL,
  report       jsonb NOT NULL
);
CREATE TABLE g7_splits (
  new_location_id      uuid PRIMARY KEY,
  original_location_id uuid NOT NULL,
  group_id             uuid NOT NULL,
  company_id           uuid NOT NULL,
  code                 text NOT NULL,
  name                 text NOT NULL,
  address              jsonb NOT NULL
);
CREATE TABLE g7_branch_moves (
  branch_id        uuid PRIMARY KEY,
  group_id         uuid NOT NULL,
  from_location_id uuid NOT NULL,
  to_location_id   uuid NOT NULL
);
CREATE TABLE g7_owned (location_id uuid PRIMARY KEY, group_id uuid NOT NULL);
CREATE TABLE g7_review (group_id uuid NOT NULL, location_id uuid, kind text NOT NULL, detail text NOT NULL);

DROP INDEX locations_group_id_code_name_key;
CREATE UNIQUE INDEX g7_locations_company_code ON locations (company_id, code)
  WHERE company_id IS NOT NULL AND deleted_at IS NULL;
CREATE UNIQUE INDEX g7_locations_group_code_name ON locations (group_id, code, name)
  WHERE company_id IS NULL AND retired_at IS NULL AND deleted_at IS NULL;

-- +goose StatementBegin
DO $$
DECLARE
  g record;
  l record;
  co uuid;
  nid uuid;
  news text[];
  n_owned int;
  n_shared int;
  n_unlinked int;
  n_new int;
  n_left int;
  bad int;
BEGIN
  FOR g IN SELECT id FROM company_groups ORDER BY id LOOP
    n_owned := 0; n_shared := 0; n_unlinked := 0; n_new := 0; n_left := 0;
    FOR l IN
      SELECT x.id, x.code, x.name, x.address, x.deleted_at IS NOT NULL AS deleted,
             COALESCE(array_agg(DISTINCT b.company_id ORDER BY b.company_id) FILTER (WHERE b.id IS NOT NULL), '{}') AS companies,
             COALESCE(bool_or(c.group_id IS DISTINCT FROM x.group_id) FILTER (WHERE b.id IS NOT NULL), false) AS other_group
        FROM locations x
        LEFT JOIN branches b ON b.location_id = x.id
        LEFT JOIN companies c ON c.id = b.company_id
       WHERE x.group_id = g.id
       GROUP BY x.id ORDER BY x.code, x.name, x.id
    LOOP
      IF l.other_group THEN
        n_left := n_left + 1;
        INSERT INTO g7_review (group_id, location_id, kind, detail)
        VALUES (g.id, l.id, 'left_other_group', 'a company of another group has a branch here; left as it was');
      ELSIF l.deleted THEN
        IF cardinality(l.companies) > 0 THEN
          n_left := n_left + 1;
          INSERT INTO g7_review (group_id, location_id, kind, detail)
          VALUES (g.id, l.id, 'left_deleted_in_use', 'the location is in the recycle bin but branches still use it; left as it was');
        END IF;
      ELSIF cardinality(l.companies) = 0 THEN
        n_unlinked := n_unlinked + 1;
        INSERT INTO g7_review (group_id, location_id, kind, detail)
        VALUES (g.id, l.id, 'unlinked', 'no branch uses this location; it stays unassigned for an administrator to decide');
      ELSIF cardinality(l.companies) = 1 THEN
        n_owned := n_owned + 1;
        UPDATE locations SET company_id = l.companies[1] WHERE id = l.id;
        INSERT INTO g7_owned (location_id, group_id) VALUES (l.id, g.id);
      ELSE
        n_shared := n_shared + 1;
        news := '{}';
        FOREACH co IN ARRAY l.companies LOOP
          nid := gen_random_uuid();
          INSERT INTO locations (id, group_id, code, name, address, company_id, original_location_id)
          VALUES (nid, g.id, l.code, l.name, l.address, co, l.id);
          INSERT INTO g7_splits (new_location_id, original_location_id, group_id, company_id, code, name, address)
          VALUES (nid, l.id, g.id, co, l.code, l.name, l.address);
          INSERT INTO g7_branch_moves (branch_id, group_id, from_location_id, to_location_id)
          SELECT b.id, g.id, l.id, nid FROM branches b WHERE b.location_id = l.id AND b.company_id = co;
          UPDATE branches SET location_id = nid WHERE location_id = l.id AND company_id = co;
          news := news || nid::text;
          n_new := n_new + 1;
        END LOOP;
        UPDATE locations SET retired_at = now() WHERE id = l.id;
        INSERT INTO g7_review (group_id, location_id, kind, detail)
        VALUES (g.id, l.id, 'shared_split', 'split into ' || array_to_string(news, ', ') ||
                '; today''s address may come from the 00035 merge, so check each company''s copy');
        INSERT INTO audit_log (action, entity, entity_id, details)
        VALUES ('g7.location_split', 'location', l.id::text,
                jsonb_build_object('code', l.code, 'companies', cardinality(l.companies), 'newLocations', to_jsonb(news),
                                   'actor', 'migration 00071'));
      END IF;
    END LOOP;
    -- Drift is listed, never fixed.
    INSERT INTO g7_review (group_id, location_id, kind, detail)
    SELECT g.id, x.id, 'drift', format('branch %s (%s) of %s differs from its location in code, name or address', b.code, b.name, c.short_name)
      FROM branches b JOIN locations x ON x.id = b.location_id JOIN companies c ON c.id = b.company_id
     WHERE x.group_id = g.id AND x.company_id IS NOT NULL
       AND (b.code <> x.code OR b.name <> x.name OR COALESCE(b.address, '{}') <> x.address);
    INSERT INTO g7_conversions (group_id, actor, report)
    VALUES (g.id, 'migration 00071', jsonb_build_object('owned', n_owned, 'shared', n_shared, 'unlinked', n_unlinked,
                                                        'newLocations', n_new, 'leftAsItWas', n_left));
    INSERT INTO audit_log (action, entity, entity_id, details)
    VALUES ('g7.conversion', 'group', g.id::text,
            jsonb_build_object('owned', n_owned, 'shared', n_shared, 'unlinked', n_unlinked, 'newLocations', n_new,
                               'leftAsItWas', n_left, 'actor', 'migration 00071'));
  END LOOP;

  -- Every branch on a company-owned location is on its own company's, and none is on a retired row.
  SELECT count(*) INTO bad FROM branches b JOIN locations x ON x.id = b.location_id
   WHERE x.retired_at IS NOT NULL OR (x.company_id IS NOT NULL AND x.company_id <> b.company_id);
  IF bad > 0 THEN
    RAISE EXCEPTION 'g7 conversion check failed: % branch(es) on a retired or another company''s location', bad;
  END IF;
END
$$;
-- +goose StatementEnd

CREATE INDEX locations_company_id_idx ON locations (company_id) WHERE company_id IS NOT NULL;
GRANT SELECT ON g7_conversions, g7_splits, g7_branch_moves, g7_owned, g7_review TO erp_app;

-- +goose Down
-- Down gives the group-shared model back. It refuses, with nothing changed, when a company copy, a
-- moved branch or a retired original changed after the conversion, because reversing would lose that
-- change. A location a company added after the conversion becomes a group location again, which is
-- what it would have been; where two companies added the same code and name with the same address
-- (the old model's one shared row), the later rows are folded into the earliest and their branches
-- repointed. The same code and name with different addresses is refused, because folding would lose
-- an address.
-- +goose StatementBegin
DO $$
DECLARE
  n int;
BEGIN
  SELECT count(*) INTO n FROM (
    SELECT 1 FROM g7_splits s LEFT JOIN locations x ON x.id = s.new_location_id
     WHERE x.id IS NULL OR (x.code, x.name, x.address, x.company_id, x.deleted_at IS NULL)
           IS DISTINCT FROM (s.code, s.name, s.address, s.company_id, true)
    UNION ALL
    SELECT 1 FROM g7_splits s LEFT JOIN locations o ON o.id = s.original_location_id
     WHERE o.id IS NULL OR o.deleted_at IS NOT NULL OR o.retired_at IS NULL OR o.company_id IS NOT NULL
        OR (o.code, o.name, o.address, o.group_id) IS DISTINCT FROM (s.code, s.name, s.address, s.group_id)
    UNION ALL
    SELECT 1 FROM g7_branch_moves m LEFT JOIN branches b ON b.id = m.branch_id
     WHERE b.id IS NULL OR b.location_id <> m.to_location_id
    UNION ALL
    SELECT 1 FROM branches b JOIN g7_splits s ON s.new_location_id = b.location_id
     WHERE NOT EXISTS (SELECT 1 FROM g7_branch_moves m WHERE m.branch_id = b.id)
  ) changed;
  IF n > 0 THEN
    RAISE EXCEPTION 'g7 reversal refused, nothing was changed: % location(s) or branch(es) changed after the conversion', n;
  END IF;
  DROP INDEX g7_locations_company_code;
  DROP INDEX g7_locations_group_code_name;
  UPDATE branches b SET location_id = m.from_location_id FROM g7_branch_moves m WHERE m.branch_id = b.id;
  DELETE FROM locations x USING g7_splits s WHERE s.new_location_id = x.id;
  UPDATE locations SET retired_at = NULL, company_id = NULL WHERE retired_at IS NOT NULL OR company_id IS NOT NULL;
  -- Fold identical later rows into the earliest of each (group, code, name).
  SELECT count(*) INTO n FROM (
    SELECT group_id, code, name FROM locations WHERE deleted_at IS NULL
     GROUP BY group_id, code, name HAVING count(DISTINCT address) > 1) d;
  IF n > 0 THEN
    RAISE EXCEPTION 'g7 reversal refused, nothing was changed: % code and name pair(s) are held by companies at different addresses', n;
  END IF;
  CREATE TEMP TABLE g7_fold ON COMMIT DROP AS
    SELECT id, first_value(id) OVER (PARTITION BY group_id, code, name ORDER BY created_at, id) AS keep
      FROM locations WHERE deleted_at IS NULL;
  DELETE FROM g7_fold WHERE id = keep;
  UPDATE branches b SET location_id = f.keep FROM g7_fold f WHERE b.location_id = f.id;
  DELETE FROM locations x USING g7_fold f WHERE x.id = f.id;
  INSERT INTO audit_log (action, entity, details)
  VALUES ('g7.reversal', 'group', jsonb_build_object('groups', (SELECT count(*) FROM g7_conversions),
          'folded', (SELECT count(*) FROM g7_fold), 'actor', 'migration 00071 down'));
END
$$;
-- +goose StatementEnd
DROP INDEX locations_company_id_idx;
DROP TABLE g7_conversions, g7_splits, g7_branch_moves, g7_owned, g7_review;
ALTER TABLE locations DROP COLUMN company_id, DROP COLUMN original_location_id, DROP COLUMN retired_at;
CREATE UNIQUE INDEX locations_group_id_code_name_key ON locations (group_id, code, name) WHERE deleted_at IS NULL;
