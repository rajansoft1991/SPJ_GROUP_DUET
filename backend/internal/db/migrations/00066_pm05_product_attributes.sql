-- PM-05: product attributes: grade, variety, specification and the like, as controlled lists, so no
-- product is copied per grade and reports can group by an attribute (MASTER_REGISTER MR-PRD-10:
-- "a value comes from its list; reports group by attribute; no item is copied per grade").
--
-- An attribute is defined once for the group with its list of values. It applies to every product,
-- or only to the products of one product category (UM-01). A product takes at most one value of each
-- attribute that applies to it. Attributes describe a product; they are not part of its tax identity,
-- so a product's values may change after items are linked (audited). Codes are locked; rows are never
-- deleted; an attribute or a value is made inactive.
--
-- No document, stock, price or posting reads attributes.

-- +goose Up
CREATE TABLE product_attributes (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id     uuid NOT NULL REFERENCES company_groups(id),
  code         text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9_-]{1,19}$'),
  name         text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 60 AND name = btrim(name)),
  category_id  uuid,
  is_active    boolean NOT NULL DEFAULT true,
  version      int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_by   uuid REFERENCES users(id),
  updated_at   timestamptz,
  UNIQUE (group_id, id),
  FOREIGN KEY (group_id, category_id) REFERENCES product_categories (group_id, id)
);
CREATE UNIQUE INDEX product_attributes_code_key ON product_attributes (group_id, upper(code));
CREATE UNIQUE INDEX product_attributes_name_key ON product_attributes (group_id, lower(name));

CREATE TABLE product_attribute_values (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id      uuid NOT NULL,
  attribute_id  uuid NOT NULL,
  value         text NOT NULL CHECK (char_length(value) BETWEEN 1 AND 60 AND value = btrim(value)),
  sort_order    int NOT NULL DEFAULT 0,
  is_active     boolean NOT NULL DEFAULT true,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz,
  UNIQUE (group_id, id),
  UNIQUE (attribute_id, id),
  FOREIGN KEY (group_id, attribute_id) REFERENCES product_attributes (group_id, id)
);
CREATE UNIQUE INDEX product_attribute_values_key ON product_attribute_values (attribute_id, lower(value));

-- One value of an attribute per product. The value must belong to the attribute (composite key).
CREATE TABLE product_attribute_choices (
  group_id      uuid NOT NULL,
  product_id    uuid NOT NULL,
  attribute_id  uuid NOT NULL,
  value_id      uuid NOT NULL,
  updated_by    uuid REFERENCES users(id),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (product_id, attribute_id),
  FOREIGN KEY (group_id, product_id) REFERENCES products (group_id, id),
  FOREIGN KEY (group_id, attribute_id) REFERENCES product_attributes (group_id, id),
  FOREIGN KEY (attribute_id, value_id) REFERENCES product_attribute_values (attribute_id, id)
);
CREATE INDEX product_attribute_choices_value ON product_attribute_choices (value_id);

ALTER TABLE product_attributes ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_attribute_values ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_attribute_choices ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON product_attributes
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
CREATE POLICY group_isolation ON product_attribute_values
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
CREATE POLICY group_isolation ON product_attribute_choices
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON product_attributes, product_attribute_values TO erp_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON product_attribute_choices TO erp_app;
CREATE TRIGGER um01_code_locked BEFORE UPDATE OF code ON product_attributes FOR EACH ROW
  WHEN (NEW.code IS DISTINCT FROM OLD.code) EXECUTE FUNCTION um01_refuse_code_change();

-- +goose Down
DROP TABLE product_attribute_choices;
DROP TABLE product_attribute_values;
DROP TABLE product_attributes;
