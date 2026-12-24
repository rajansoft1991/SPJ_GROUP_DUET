-- PM-04: other codes of a group product: barcodes and the codes others use for it (a supplier's,
-- an oil company's, the fertiliser MFMS code). MASTER_REGISTER MR-PRD-11: "a code belongs to one item
-- in a group ... a duplicate code is refused".
--
-- An active code is unique in the group for its type (codes are kept in capitals) and belongs to
-- exactly one product. A code made inactive by mistake on the wrong product can then be added to the
-- right one. It may name the unit a scan or an import means (the product's unit or one of its PM-03
-- other units); blank means the product's own unit. The code text never changes; a wrong code is made
-- inactive and stays recorded. Rows are never deleted.
--
-- A master only: POS, purchase import and documents do not read it yet. Nothing here changes a saved
-- document, quantity, price or posting.

-- +goose Up
CREATE TABLE product_codes (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id    uuid NOT NULL,
  product_id  uuid NOT NULL,
  code_type   text NOT NULL CHECK (code_type IN ('barcode', 'supplier', 'oil_company', 'mfms', 'other')),
  code        text NOT NULL CHECK (code ~ '^[A-Z0-9][A-Z0-9./_-]{0,39}$'),
  unit_code   text,
  source      text CHECK (source IS NULL OR (char_length(source) BETWEEN 1 AND 60 AND source = btrim(source))),
  is_active   boolean NOT NULL DEFAULT true,
  version     int NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_by  uuid REFERENCES users(id),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz,
  FOREIGN KEY (group_id, product_id) REFERENCES products (group_id, id),
  FOREIGN KEY (group_id, unit_code) REFERENCES units_of_measure (group_id, code)
);
CREATE UNIQUE INDEX product_codes_key ON product_codes (group_id, code_type, code) WHERE is_active;
CREATE INDEX product_codes_product ON product_codes (product_id);

ALTER TABLE product_codes ENABLE ROW LEVEL SECURITY;
CREATE POLICY group_isolation ON product_codes
  USING (group_id IN (SELECT c.group_id FROM companies c
                       WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])))
  WITH CHECK (group_id IN (SELECT c.group_id FROM companies c
                            WHERE c.id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[])));
GRANT SELECT, INSERT, UPDATE ON product_codes TO erp_app;

-- The code itself and the product it belongs to never change.
-- +goose StatementBegin
CREATE FUNCTION pm04_code_fixed() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.code IS DISTINCT FROM OLD.code OR NEW.code_type IS DISTINCT FROM OLD.code_type
     OR NEW.product_id IS DISTINCT FROM OLD.product_id OR NEW.group_id IS DISTINCT FROM OLD.group_id THEN
    RAISE EXCEPTION 'product_codes: a code, its type and its product cannot change' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER pm04_code_fixed BEFORE UPDATE ON product_codes FOR EACH ROW EXECUTE FUNCTION pm04_code_fixed();

-- +goose Down
DROP TABLE product_codes;
DROP FUNCTION pm04_code_fixed();
