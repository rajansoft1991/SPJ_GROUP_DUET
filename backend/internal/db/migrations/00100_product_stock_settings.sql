-- Duet D2.4: Product settings for stock and selection (final UAT assignment, D2 part 4).
--   * A product's base unit may be left unset until it is confirmed; a product without one cannot
--     get a company item. Once items use it, it is locked as before.
--   * Allow Negative Stock (product, company and branch) and Allow Loose Sale are the stock
--     contract's own columns (00091 and 00095, #122, docs/DUET_UAT_CONTRACT.md); this migration
--     adds neither and changes no saved value. They are set only through the contract's endpoints.
--   * Manufacturer Required is an explicit switch, off by default, changed with a reason.
--   * A product may name several manufacturers, each with the packs it is sold in. The issuing
--     company is never a manufacturer by default.
--   * Voucher lines (sales invoice, purchase bill, stock document, delivery challan, godown
--     transfer) may name the approved
--     manufacturer and pack they were picked with. Both are optional columns; a line that names
--     them must match the product's approved manufacturers and packs. A product with Manufacturer
--     Required needs a manufacturer on a line saved or approved from now on; posted lines stay as
--     they are.
-- +goose Up
ALTER TABLE products ALTER COLUMN unit_code DROP NOT NULL;
ALTER TABLE products ADD COLUMN IF NOT EXISTS manufacturer_required boolean NOT NULL DEFAULT false;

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

-- Lines name the manufacturer and pack they were picked with (Duet D2.4, Rajan 27 Dec 2026).
ALTER TABLE sales_invoice_lines  ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id), ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);
ALTER TABLE purchase_bill_lines  ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id), ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);
ALTER TABLE stock_doc_lines      ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id), ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);
-- Delivery challan and godown transfer lines (Cursor's 00097, Rajan 27 Dec 2026 09:51 IST): the
-- same pair, so an invoice made from a challan line carries it. Existing lines stay NULL.
ALTER TABLE delivery_challan_lines ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id), ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);
ALTER TABLE godown_transfer_lines  ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id), ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);

-- What is wrong with a line's item, manufacturer and pack, or NULL. Read by the save and approve
-- checks (a clear 4xx) and by the guard trigger below (the last line of defence).
-- +goose StatementBegin
CREATE FUNCTION d24_line_maker_problem(p_item uuid, p_maker uuid, p_pack uuid) RETURNS text
LANGUAGE plpgsql STABLE AS $f$
DECLARE
  v_product uuid;
  v_required boolean;
BEGIN
  IF p_pack IS NOT NULL AND p_maker IS NULL THEN
    RETURN 'Choose the manufacturer of this pack.';
  END IF;
  IF p_item IS NULL THEN
    RETURN CASE WHEN p_maker IS NULL THEN NULL ELSE 'Only an item linked to a product can name a manufacturer.' END;
  END IF;
  SELECT i.product_id, COALESCE(p.manufacturer_required, false) INTO v_product, v_required
    FROM items i LEFT JOIN products p ON p.id = i.product_id WHERE i.id = p_item;
  IF p_maker IS NULL THEN
    RETURN CASE WHEN v_required THEN 'This product needs its manufacturer. Choose one of its approved manufacturers.' END;
  END IF;
  IF v_product IS NULL THEN
    RETURN 'Only an item linked to a product can name a manufacturer.';
  END IF;
  IF NOT EXISTS (SELECT 1 FROM product_manufacturers pm JOIN manufacturers m ON m.id = pm.manufacturer_id
                  WHERE pm.product_id = v_product AND pm.manufacturer_id = p_maker AND pm.is_active AND m.is_active) THEN
    RETURN 'This manufacturer is not approved for the product.';
  END IF;
  IF p_pack IS NOT NULL AND NOT EXISTS (
       SELECT 1 FROM product_manufacturer_packs pp JOIN packing_sizes s ON s.id = pp.packing_size_id
        WHERE pp.product_id = v_product AND pp.manufacturer_id = p_maker AND pp.packing_size_id = p_pack AND s.is_active) THEN
    RETURN 'This pack is not approved for that manufacturer.';
  END IF;
  RETURN NULL;
END $f$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION d24_line_maker_problem(uuid, uuid, uuid) TO erp_app;

-- +goose StatementBegin
CREATE FUNCTION d24_line_maker_guard() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
  v_problem text := d24_line_maker_problem(NEW.item_id, NEW.manufacturer_id, NEW.packing_size_id);
BEGIN
  IF v_problem IS NOT NULL THEN
    RAISE EXCEPTION '%', v_problem USING ERRCODE = 'check_violation', CONSTRAINT = 'line_manufacturer_pack';
  END IF;
  RETURN NEW;
END $f$;
-- +goose StatementEnd
-- A sales invoice line that bills a challan line dispatched with a manufacturer and pack keeps
-- that pair even if the manufacturer or pack was made inactive or unapproved later: the dispatch
-- is billed as it went out. Any other line follows d24_line_maker_problem.
-- +goose StatementBegin
CREATE FUNCTION d24_sales_line_problem(p_invoice uuid, p_challan_line int, p_item uuid, p_maker uuid, p_pack uuid) RETURNS text
LANGUAGE sql STABLE AS $f$
  SELECT CASE WHEN p_maker IS NOT NULL AND p_challan_line IS NOT NULL AND EXISTS (
           SELECT 1 FROM sales_invoices i JOIN delivery_challan_lines c ON c.challan_id = i.challan_id
            WHERE i.id = p_invoice AND c.line_no = p_challan_line AND c.item_id = p_item
              AND c.manufacturer_id = p_maker AND c.packing_size_id IS NOT DISTINCT FROM p_pack)
         THEN NULL ELSE d24_line_maker_problem(p_item, p_maker, p_pack) END
$f$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION d24_sales_line_problem(uuid, int, uuid, uuid, uuid) TO erp_app;
-- +goose StatementBegin
CREATE FUNCTION d24_sales_line_maker_guard() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE
  v_problem text := d24_sales_line_problem(NEW.invoice_id, NEW.challan_line_no, NEW.item_id, NEW.manufacturer_id, NEW.packing_size_id);
BEGIN
  IF v_problem IS NOT NULL THEN
    RAISE EXCEPTION '%', v_problem USING ERRCODE = 'check_violation', CONSTRAINT = 'line_manufacturer_pack';
  END IF;
  RETURN NEW;
END $f$;
-- +goose StatementEnd
CREATE TRIGGER d24_line_maker BEFORE INSERT OR UPDATE OF item_id, manufacturer_id, packing_size_id, challan_line_no ON sales_invoice_lines
  FOR EACH ROW WHEN (NEW.manufacturer_id IS NOT NULL OR NEW.packing_size_id IS NOT NULL) EXECUTE FUNCTION d24_sales_line_maker_guard();
CREATE TRIGGER d24_line_maker BEFORE INSERT OR UPDATE OF item_id, manufacturer_id, packing_size_id ON purchase_bill_lines
  FOR EACH ROW WHEN (NEW.manufacturer_id IS NOT NULL OR NEW.packing_size_id IS NOT NULL) EXECUTE FUNCTION d24_line_maker_guard();
CREATE TRIGGER d24_line_maker BEFORE INSERT OR UPDATE OF item_id, manufacturer_id, packing_size_id ON stock_doc_lines
  FOR EACH ROW WHEN (NEW.manufacturer_id IS NOT NULL OR NEW.packing_size_id IS NOT NULL) EXECUTE FUNCTION d24_line_maker_guard();
CREATE TRIGGER d24_line_maker BEFORE INSERT OR UPDATE OF item_id, manufacturer_id, packing_size_id ON delivery_challan_lines
  FOR EACH ROW WHEN (NEW.manufacturer_id IS NOT NULL OR NEW.packing_size_id IS NOT NULL) EXECUTE FUNCTION d24_line_maker_guard();
CREATE TRIGGER d24_line_maker BEFORE INSERT OR UPDATE OF item_id, manufacturer_id, packing_size_id ON godown_transfer_lines
  FOR EACH ROW WHEN (NEW.manufacturer_id IS NOT NULL OR NEW.packing_size_id IS NOT NULL) EXECUTE FUNCTION d24_line_maker_guard();

-- Stock by manufacturer and pack (Rajan, 27 Dec 2026 10:49 IST): read from Cursor's stock moves,
-- each joined to its own document line by doc_type, doc_id and line_no, the same join the stock
-- engine uses for cost. A move whose line names no manufacturer (older stock, counter sales,
-- goods receipts) is counted with NULLs: stock that exists but is not named. Reversals carry
-- their document's line, so a cancel nets out. Read only; nothing posts through it.
-- +goose StatementBegin
CREATE FUNCTION d24_maker_stock(p_branch uuid, p_as_of date)
RETURNS TABLE (item_id uuid, manufacturer_id uuid, packing_size_id uuid, quantity numeric)
LANGUAGE sql STABLE AS $f$
  SELECT m.item_id, l.mk, l.pk, sum(m.qty)
    FROM stock_moves m
    LEFT JOIN LATERAL (
      SELECT x.manufacturer_id AS mk, x.packing_size_id AS pk FROM sales_invoice_lines x
       WHERE m.doc_type = 'sales.invoice' AND x.invoice_id = m.doc_id AND x.line_no = m.line_no
      UNION ALL
      SELECT x.manufacturer_id, x.packing_size_id FROM purchase_bill_lines x
       WHERE m.doc_type = 'purchase.bill' AND x.bill_id = m.doc_id AND x.line_no = m.line_no
      UNION ALL
      SELECT x.manufacturer_id, x.packing_size_id FROM stock_doc_lines x
       WHERE m.doc_type IN ('inventory.stock_adjustment', 'inventory.stock_transfer') AND x.doc_id = m.doc_id AND x.line_no = m.line_no
      UNION ALL
      SELECT x.manufacturer_id, x.packing_size_id FROM delivery_challan_lines x
       WHERE m.doc_type = 'sales.delivery_challan' AND x.challan_id = m.doc_id AND x.line_no = m.line_no
      UNION ALL
      SELECT x.manufacturer_id, x.packing_size_id FROM godown_transfer_lines x
       WHERE m.doc_type = 'inventory.godown_transfer' AND x.transfer_id = m.doc_id AND x.line_no = m.line_no
      LIMIT 1) l ON true
   WHERE m.branch_id = p_branch AND m.move_date <= p_as_of
   GROUP BY m.item_id, l.mk, l.pk
  HAVING sum(m.qty) <> 0
$f$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION d24_maker_stock(uuid, date) TO erp_app;

-- +goose Down
DROP FUNCTION d24_maker_stock(uuid, date);
DROP TRIGGER d24_line_maker ON godown_transfer_lines;
DROP TRIGGER d24_line_maker ON delivery_challan_lines;
DROP TRIGGER d24_line_maker ON stock_doc_lines;
DROP TRIGGER d24_line_maker ON purchase_bill_lines;
DROP TRIGGER d24_line_maker ON sales_invoice_lines;
DROP FUNCTION d24_sales_line_maker_guard();
DROP FUNCTION d24_sales_line_problem(uuid, int, uuid, uuid, uuid);
DROP FUNCTION d24_line_maker_guard();
DROP FUNCTION d24_line_maker_problem(uuid, uuid, uuid);
ALTER TABLE godown_transfer_lines DROP COLUMN packing_size_id, DROP COLUMN manufacturer_id;
ALTER TABLE delivery_challan_lines DROP COLUMN packing_size_id, DROP COLUMN manufacturer_id;
ALTER TABLE stock_doc_lines DROP COLUMN packing_size_id, DROP COLUMN manufacturer_id;
ALTER TABLE purchase_bill_lines DROP COLUMN packing_size_id, DROP COLUMN manufacturer_id;
ALTER TABLE sales_invoice_lines DROP COLUMN packing_size_id, DROP COLUMN manufacturer_id;
DROP TRIGGER d24_unit_kept ON products;
DROP FUNCTION d24_refuse_unit_unset();
DROP TABLE product_manufacturer_packs;
DROP TABLE product_manufacturers;
ALTER TABLE products DROP COLUMN manufacturer_required;
ALTER TABLE products ALTER COLUMN unit_code SET NOT NULL;
