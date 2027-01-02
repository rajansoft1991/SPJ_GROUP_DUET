-- An item may be counted in one alternate unit. 1 alternate unit = alt_factor of the item's unit.
-- Sales invoice lines keep quantity in the item unit; the alternate quantity is only for entry.
-- +goose Up
ALTER TABLE items
  ADD COLUMN alt_unit text,
  ADD COLUMN alt_factor numeric(18,6);

ALTER TABLE items
  ADD CONSTRAINT items_alt_unit_pair CHECK (
    (alt_unit IS NULL AND alt_factor IS NULL)
    OR (alt_unit IS NOT NULL AND alt_factor IS NOT NULL AND alt_factor > 0 AND alt_unit <> unit AND alt_unit ~ '^[A-Z]{2,8}$')
  );

-- +goose Down
ALTER TABLE items DROP CONSTRAINT items_alt_unit_pair;
ALTER TABLE items DROP COLUMN alt_factor;
ALTER TABLE items DROP COLUMN alt_unit;
