-- Duet D2.4: Product settings for stock and selection (final UAT assignment, D2 part 4).
--   * A product's base unit may be left unset until it is confirmed; a product without one cannot
--     get a company item. Once items use it, it is locked as before.
--   * Allow Negative Stock (product, company and branch), Allow Loose Sale and Manufacturer Required
--     are explicit switches, all off by default. Every change keeps a reason in the audit log.
--     They are settings only: the stock check at posting is Cursor's contract and reads them there.
--   * A product may name several manufacturers, each with the packs it is sold in. The issuing
--     company is never a manufacturer by default.
-- +goose Up
ALTER TABLE products ALTER COLUMN unit_code DROP NOT NULL;
ALTER TABLE products ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false,
                     ADD COLUMN allow_loose_sale boolean NOT NULL DEFAULT false,
                     ADD COLUMN manufacturer_required boolean NOT NULL DEFAULT false;
ALTER TABLE companies ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false;
ALTER TABLE branches ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false;

CREATE TABLE product_manufacturers (
  group_id        uuid NOT NULL REFERENCES company_groups(id),
  product_id      uuid NOT NULL,
  manufacturer_id uuid NOT NULL,
  is_active       boolean NOT NULL DEFAULT true,
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz,
  PRIMARY KEY (product_id, manufacturer_id),
  FOREIGN KEY (group_id, product_id) REFERENCES products (group_id, id),
  FOREIGN KEY (group_id, manufacturer_id) REFERENCES manufacturers (group_id, id)
);
CREATE INDEX product_manufacturers_maker_idx ON product_manufacturers (manufacturer_id);

CREATE TABLE product_manufacturer_packs (
  group_id        uuid NOT NULL REFERENCES company_groups(id),
  product_id      uuid NOT NULL,
  manufacturer_id uuid NOT NULL,
  packing_size_id uuid NOT NULL,
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, manufacturer_id, packing_size_id),
  FOREIGN KEY (product_id, manufacturer_id) REFERENCES product_manufacturers (product_id, manufacturer_id) ON DELETE CASCADE,
  FOREIGN KEY (group_id, packing_size_id) REFERENCES packing_sizes (group_id, id)
);

ALTER TABLE product_manufacturers ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_manufacturers FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON product_manufacturers
  USING (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
ALTER TABLE product_manufacturer_packs ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_manufacturer_packs FORCE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON product_manufacturer_packs
  USING (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON product_manufacturers TO erp_app;
GRANT SELECT, INSERT, DELETE ON product_manufacturer_packs TO erp_app;

-- Today's single manufacturer and pack of each product become its first manufacturer entry.
INSERT INTO product_manufacturers (group_id, product_id, manufacturer_id)
SELECT group_id, id, manufacturer_id FROM products WHERE manufacturer_id IS NOT NULL;
INSERT INTO product_manufacturer_packs (group_id, product_id, manufacturer_id, packing_size_id)
SELECT group_id, id, manufacturer_id, packing_size_id FROM products WHERE manufacturer_id IS NOT NULL AND packing_size_id IS NOT NULL;

-- A set base unit never goes back to unset.
-- +goose StatementBegin
CREATE FUNCTION d24_refuse_unit_unset() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  IF OLD.unit_code IS NOT NULL AND NEW.unit_code IS NULL THEN
    RAISE EXCEPTION 'a product''s base unit cannot be removed once set' USING ERRCODE = 'check_violation', CONSTRAINT = 'product_base_unit_kept';
  END IF;
  RETURN NEW;
END $f$;
-- +goose StatementEnd
CREATE TRIGGER d24_unit_kept BEFORE UPDATE OF unit_code ON products FOR EACH ROW EXECUTE FUNCTION d24_refuse_unit_unset();

-- +goose Down
DROP TRIGGER d24_unit_kept ON products;
DROP FUNCTION d24_refuse_unit_unset();
DROP TABLE product_manufacturer_packs;
DROP TABLE product_manufacturers;
ALTER TABLE branches DROP COLUMN allow_negative_stock;
ALTER TABLE companies DROP COLUMN allow_negative_stock;
ALTER TABLE products DROP COLUMN manufacturer_required, DROP COLUMN allow_loose_sale, DROP COLUMN allow_negative_stock;
ALTER TABLE products ALTER COLUMN unit_code SET NOT NULL;
