-- UM-02: unit dimension, exact base factor and precision (Rajan, 2026-12-24).
--
-- A unit of measure (00039) may now say what it measures and how much of that dimension's base one
-- unit is, so that two quantities in different units can be compared exactly later:
--
--   dimension    mass, volume, length, area or count; NULL means unknown.
--   base_factor  how many of the dimension's base one unit is: mass in kilograms, volume in litres,
--                length in metres, area in square metres, count in single items (NOS). Exact decimal,
--                never a float. Set together with the dimension, or both NULL.
--   decimals     how many decimal places a quantity in this unit may have (0 to 3); NULL means not
--                set, which keeps today's limit of three decimals.
--
-- Nothing is inferred from a code, a name, a pack label or a GST UQC. Only the units this project
-- itself seeds (00039) get a dimension here, and only where the group still has the seeded name
-- unchanged: KGS, GMS, TON, QTL, LTR, MLT, MTR, CMS, SQM, SQF, NOS and DOZ. Everything else stays
-- unknown: PCS (kept apart from NOS, owner decision), BAG, BOX, BTL, PAC, CTN, ROL, SET, PRS, UNT,
-- JOB, OTH and every code a group added itself. Someone with the right to edit units at the group
-- can set the dimension of an unknown unit later; that change is audited.
--
-- No item, stock movement, document or packing size quantity changes. Stock stays in each item's own
-- unit. The dimension of a unit that a packing size uses can no longer change (it can still be set
-- once, from unknown); that rule is in the application, which locks the unit row while it checks.

-- +goose Up
ALTER TABLE units_of_measure
  ADD COLUMN dimension text CHECK (dimension IN ('mass', 'volume', 'length', 'area', 'count')),
  ADD COLUMN base_factor numeric(30, 12) CHECK (base_factor > 0),
  ADD COLUMN decimals smallint CHECK (decimals BETWEEN 0 AND 3),
  -- Who set the dimension, and when. NULL with a dimension means the project's standard definition.
  ADD COLUMN dimension_set_by uuid REFERENCES users(id),
  ADD COLUMN dimension_set_at timestamptz,
  ADD CONSTRAINT units_dimension_with_factor CHECK ((dimension IS NULL) = (base_factor IS NULL));

-- +goose StatementBegin
-- The standard definitions, for one group. A unit gets one only if it still has the seeded code and
-- name and no dimension yet, so a unit a group renamed or defined itself is never guessed.
CREATE FUNCTION um02_seed_unit_dimensions(g uuid) RETURNS void LANGUAGE sql AS $f$
  UPDATE units_of_measure u
     SET dimension = v.dimension, base_factor = v.factor
    FROM (VALUES
      ('KGS', 'Kilograms', 'mass', 1::numeric), ('GMS', 'Grams', 'mass', 0.001), ('TON', 'Tonnes', 'mass', 1000),
      ('QTL', 'Quintals', 'mass', 100), ('LTR', 'Litres', 'volume', 1), ('MLT', 'Millilitres', 'volume', 0.001),
      ('MTR', 'Metres', 'length', 1), ('CMS', 'Centimetres', 'length', 0.01), ('SQM', 'Square metres', 'area', 1),
      ('SQF', 'Square feet', 'area', 0.09290304), ('NOS', 'Numbers', 'count', 1), ('DOZ', 'Dozens', 'count', 12))
      AS v(code, name, dimension, factor)
   WHERE u.group_id = g AND u.code = v.code AND u.name = v.name AND u.dimension IS NULL;
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
-- A new group gets the standard units (00039) and, with this change, their standard definitions.
CREATE OR REPLACE FUNCTION seed_units_of_new_group() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  PERFORM seed_units_of_measure(NEW.id);
  PERFORM um02_seed_unit_dimensions(NEW.id);
  RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE g uuid;
BEGIN
  FOR g IN SELECT id FROM company_groups LOOP
    PERFORM um02_seed_unit_dimensions(g);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION seed_units_of_new_group() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  PERFORM seed_units_of_measure(NEW.id);
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
DROP FUNCTION um02_seed_unit_dimensions(uuid);
ALTER TABLE units_of_measure
  DROP CONSTRAINT units_dimension_with_factor,
  DROP COLUMN dimension_set_at,
  DROP COLUMN dimension_set_by,
  DROP COLUMN decimals,
  DROP COLUMN base_factor,
  DROP COLUMN dimension;
