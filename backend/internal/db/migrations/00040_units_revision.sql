-- MASTER-02 correction round 1: a revision number on each unit, so two people (in two companies
-- or two windows) can no longer overwrite each other's change without seeing it. A change names
-- the revision it was made from; a change made from an older revision is refused and the screen
-- shows the current values. A save that changes nothing writes nothing.
--
-- It also adds, to each group's list, any unit code an item of the group uses that the list does
-- not have yet (the same rule as 00039). This covers databases where the demo data added items
-- with such a code (PKT) after the list was seeded. Existing items and documents are not changed.

-- +goose Up
ALTER TABLE units_of_measure ADD COLUMN version int NOT NULL DEFAULT 1 CHECK (version >= 1);

-- +goose StatementBegin
DO $$
BEGIN
  PERFORM set_config('app.company_ids', COALESCE((SELECT '{' || string_agg(id::text, ',') || '}' FROM companies), ''), true);
  INSERT INTO units_of_measure (group_id, code, name, sort_order)
  SELECT c.group_id, i.unit, i.unit, 100
    FROM items i JOIN companies c ON c.id = i.company_id
   WHERE i.unit ~ '^[A-Z]{2,8}$'
   GROUP BY c.group_id, i.unit
  ON CONFLICT (group_id, code) DO NOTHING;
  PERFORM set_config('app.company_ids', '', true);
END
$$;
-- +goose StatementEnd

-- +goose Down
ALTER TABLE units_of_measure DROP COLUMN version;
