-- PM-01: Product Master core (Rajan, 2026-12-24).
--
-- A product is one group-wide identity of something the group buys, makes or sells: its code, name,
-- kind (goods or service), HSN/SAC, GST rate and unit are fixed at the Group of Companies, with its
-- classification from the UM-01 masters (product group and sub-group, category, manufacturer,
-- packing size). Rajan, 2026-12-21: "Item/Ledger: name and GST fixed at group, company may change
-- only rate" ("Sirf dar badle").
--
-- Each company's own items (00005) stay as they are, with their codes, prices, stock and documents.
-- An item may be linked to a product of its company's group (items.product_id). Linking is done one
-- item at a time by a person, from a review list; nothing is linked by a name match. On linking, the
-- item's kind, HSN, GST rate and unit must already equal the product's, and its name takes the
-- product's name (audited). After that the company may change the item's prices and other company
-- fields, but not its name, kind, HSN, GST rate or unit (enforced by a trigger). A company links at
-- most one item to each product (enforced by a unique index). A product's name, kind, HSN, GST rate and unit
-- lock once any item is linked to it, so no linked item's tax ever changes from here.
--
-- No stock, posting, pricing or billing logic changes. Rows are never deleted: a product is made
-- inactive. The code is locked after creation (the UM-01 trigger function).

-- +goose Up
-- The classification masters get a (group_id, id) key, so a product can point only inside its own group.
ALTER TABLE product_sub_groups ADD CONSTRAINT product_sub_groups_group_id_key UNIQUE (group_id, id);
ALTER TABLE product_categories ADD CONSTRAINT product_categories_group_id_key UNIQUE (group_id, id);
ALTER TABLE manufacturers ADD CONSTRAINT manufacturers_group_id_key UNIQUE (group_id, id);
ALTER TABLE packing_sizes ADD CONSTRAINT packing_sizes_group_id_key UNIQUE (group_id, id);

CREATE TABLE products (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id             uuid NOT NULL REFERENCES company_groups(id),
  code                 text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name                 text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 120 AND name = btrim(name)),
  kind                 text NOT NULL CHECK (kind IN ('goods', 'service')),
  hsn_code             text NOT NULL CHECK (hsn_code ~ '^[0-9]{4}([0-9]{2}){0,2}$'),
  gst_rate             numeric(5,2) NOT NULL CHECK (gst_rate >= 0),
  unit_code            text NOT NULL,
  product_group_id     uuid,
  product_sub_group_id uuid,
  category_id          uuid,
  manufacturer_id      uuid,
  packing_size_id      uuid,
  is_active            boolean NOT NULL DEFAULT true,
  version              int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by           uuid REFERENCES users(id),
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_by           uuid REFERENCES users(id),
  updated_at           timestamptz,
  UNIQUE (group_id, id),
  CHECK ((kind = 'service') = (hsn_code LIKE '99%')),
  CHECK (product_sub_group_id IS NULL OR product_group_id IS NOT NULL),
  FOREIGN KEY (group_id, unit_code) REFERENCES units_of_measure (group_id, code),
  FOREIGN KEY (group_id, product_group_id) REFERENCES product_groups (group_id, id),
  FOREIGN KEY (group_id, product_sub_group_id) REFERENCES product_sub_groups (group_id, id),
  FOREIGN KEY (group_id, category_id) REFERENCES product_categories (group_id, id),
  FOREIGN KEY (group_id, manufacturer_id) REFERENCES manufacturers (group_id, id),
  FOREIGN KEY (group_id, packing_size_id) REFERENCES packing_sizes (group_id, id)
);
CREATE UNIQUE INDEX products_code_key ON products (group_id, upper(code));
CREATE UNIQUE INDEX products_name_key ON products (group_id, lower(name));

ALTER TABLE products ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON products
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON products TO erp_app;
CREATE TRIGGER um01_code_locked BEFORE UPDATE OF code ON products FOR EACH ROW
  WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION um01_refuse_code_change();

-- An item's link to its group's product. NULL for every existing item. A company links at most one
-- item to each product, so one group product never splits into two items of the same company.
ALTER TABLE items ADD COLUMN product_id uuid REFERENCES products(id);
CREATE INDEX items_product ON items (product_id) WHERE product_id IS NOT NULL;
CREATE UNIQUE INDEX items_company_product_key ON items (company_id, product_id) WHERE product_id IS NOT NULL;

-- +goose StatementBegin
-- A linked item keeps the product's name, kind, HSN, GST rate and unit, whoever writes it. Linking
-- (product_id was NULL) may set the name; unlinking alone changes none of these fields.
CREATE FUNCTION pm01_linked_item_fixed() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  IF OLD.product_id IS NOT NULL AND (NEW.name IS DISTINCT FROM OLD.name OR NEW.kind IS DISTINCT FROM OLD.kind
      OR NEW.hsn_code IS DISTINCT FROM OLD.hsn_code OR NEW.gst_rate IS DISTINCT FROM OLD.gst_rate
      OR NEW.unit IS DISTINCT FROM OLD.unit) THEN
    RAISE EXCEPTION 'a linked item keeps its product''s name, kind, HSN, GST rate and unit'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'linked_item_fixed';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER pm01_linked_item_fixed BEFORE UPDATE OF name, kind, hsn_code, gst_rate, unit ON items
  FOR EACH ROW EXECUTE FUNCTION pm01_linked_item_fixed();

-- +goose StatementBegin
-- The link stays inside the item's own group, whoever writes it.
CREATE FUNCTION pm01_item_product_in_group() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  IF NEW.product_id IS NOT NULL AND NOT EXISTS (
      SELECT 1 FROM products p JOIN companies c ON c.group_id = p.group_id
       WHERE p.id = NEW.product_id AND c.id = NEW.company_id) THEN
    RAISE EXCEPTION 'an item can link only to a product of its own group'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'item_product_group';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER pm01_item_product_group BEFORE INSERT OR UPDATE OF product_id, company_id ON items
  FOR EACH ROW EXECUTE FUNCTION pm01_item_product_in_group();

-- pm01_product_items counts the items linked to a product in every company of its group (items are
-- row-secured per company). It answers only for a group of the session's own companies.
-- +goose StatementBegin
CREATE FUNCTION pm01_product_items(p_group uuid, p_product uuid) RETURNS bigint
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE session_companies text := current_setting('app.company_ids', true);
DECLARE n bigint;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM companies c
                  WHERE c.group_id = p_group AND c.id = ANY (NULLIF(session_companies, '')::uuid[])) THEN
    RAISE EXCEPTION 'pm01_product_items: group outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.company_ids',
    COALESCE((SELECT '{' || string_agg(id::text, ',') || '}' FROM companies WHERE group_id = p_group), ''), true);
  SELECT count(*) INTO n FROM items i JOIN companies c ON c.id = i.company_id
   WHERE c.group_id = p_group AND i.product_id = p_product;
  PERFORM set_config('app.company_ids', COALESCE(session_companies, ''), true);
  RETURN n;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION pm01_product_items(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION pm01_product_items(uuid, uuid) TO erp_app;

INSERT INTO resources (module_id, code, name, sort_order)
SELECT m.id, 'master.product', 'Products (group master)', 26 FROM modules m WHERE m.code = 'admin';

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code = 'master.product' AND a.code IN ('VIEW', 'CREATE', 'EDIT');

-- +goose Down
DELETE FROM resources WHERE code = 'master.product';
DROP FUNCTION pm01_product_items(uuid, uuid);
DROP TRIGGER pm01_item_product_group ON items;
DROP FUNCTION pm01_item_product_in_group();
DROP TRIGGER pm01_linked_item_fixed ON items;
DROP FUNCTION pm01_linked_item_fixed();
DROP INDEX items_company_product_key;
DROP INDEX items_product;
ALTER TABLE items DROP COLUMN product_id;
DROP TABLE products;
ALTER TABLE packing_sizes DROP CONSTRAINT packing_sizes_group_id_key;
ALTER TABLE manufacturers DROP CONSTRAINT manufacturers_group_id_key;
ALTER TABLE product_categories DROP CONSTRAINT product_categories_group_id_key;
ALTER TABLE product_sub_groups DROP CONSTRAINT product_sub_groups_group_id_key;
