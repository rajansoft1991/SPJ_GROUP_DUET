-- PM-03: other units of a group product (Rajan, 2026-12-24: "Start PM02 ... go for the next work").
--
-- A product has one unit (00063, products.unit_code). It may also be counted in other units of the
-- group, each with an exact conversion stated as "1 <other unit> = quantity <product unit>", for
-- example 1 BAG = 50 KGS, or 1 BAG = 0.045 MT (COMMON-04, Rajan 2026-12-22: conversion ratio exact,
-- the base may be a bag). The quantity has at most 6 decimals and is greater than zero.
--
-- Two units of the same known dimension (UM-02, for example KGS and MT) already convert by their
-- base factors, so a product conversion between them is refused by the application rather than
-- stored twice. This table is a master only: no document, stock quantity, price or posting reads it
-- yet, and nothing here changes any saved quantity.
--
-- The quantity may change until any item of the group is linked to the product (the same moment its
-- unit locks, PM-01); after that it is fixed, and a wrong entry is made inactive. Rows are never deleted.

-- +goose Up
CREATE TABLE product_units (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL,
  product_id  uuid NOT NULL,
  unit_code   text NOT NULL,
  quantity    numeric(18,6) NOT NULL CHECK (quantity > 0),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  UNIQUE (product_id, unit_code),
  FOREIGN KEY (group_id, product_id) REFERENCES products (group_id, id),
  FOREIGN KEY (group_id, unit_code) REFERENCES units_of_measure (group_id, code)
);

ALTER TABLE product_units ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON product_units
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON product_units TO erp_app;

-- The other unit is never the product's own unit.
-- +goose StatementBegin
CREATE FUNCTION pm03_unit_not_product_unit() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM products p WHERE p.id = NEW.product_id AND p.unit_code = NEW.unit_code) THEN
    RAISE EXCEPTION 'product_units: % is the product''s own unit', NEW.unit_code USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER pm03_unit_not_product_unit BEFORE INSERT OR UPDATE OF unit_code, product_id ON product_units
  FOR EACH ROW EXECUTE FUNCTION pm03_unit_not_product_unit();

-- +goose Down
DROP TABLE product_units;
DROP FUNCTION pm03_unit_not_product_unit();
