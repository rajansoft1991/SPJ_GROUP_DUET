-- Stock moves keep the manufacturer and pack of the line that wrote them.
-- Older moves stay unnamed. Branch and godown totals stay the sum of every move.
-- Packed and loose quantities are kept for each manufacturer and pack at the branch.
-- +goose Up
ALTER TABLE stock_moves ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id);
ALTER TABLE stock_moves ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);

ALTER TABLE pack_buckets DROP CONSTRAINT pack_buckets_pkey;
ALTER TABLE pack_buckets ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id);
ALTER TABLE pack_buckets ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);
CREATE UNIQUE INDEX pack_buckets_identity ON pack_buckets (company_id, branch_id, item_id, manufacturer_id, packing_size_id) NULLS NOT DISTINCT;

ALTER TABLE pack_conversions ADD COLUMN manufacturer_id uuid REFERENCES manufacturers(id);
ALTER TABLE pack_conversions ADD COLUMN packing_size_id uuid REFERENCES packing_sizes(id);

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pack_bucket_refresh(p_company uuid, p_branch uuid, p_item uuid, p_maker uuid, p_pack uuid) RETURNS void
LANGUAGE plpgsql AS $$
DECLARE stock numeric(18,3);
DECLARE size numeric(18,6);
DECLARE packed numeric(18,6);
BEGIN
  SELECT pack_size, packed_packs INTO size, packed
    FROM pack_buckets
   WHERE company_id = p_company AND branch_id = p_branch AND item_id = p_item
     AND manufacturer_id IS NOT DISTINCT FROM p_maker
     AND packing_size_id IS NOT DISTINCT FROM p_pack
   FOR UPDATE;
  IF NOT FOUND THEN
    RETURN;
  END IF;
  SELECT COALESCE(sum(qty), 0) INTO stock
    FROM stock_moves
   WHERE company_id = p_company AND branch_id = p_branch AND item_id = p_item
     AND manufacturer_id IS NOT DISTINCT FROM p_maker
     AND packing_size_id IS NOT DISTINCT FROM p_pack;
  IF packed * size > stock THEN
    packed := trunc(stock / size, 6);
    IF packed < 0 THEN
      packed := 0;
    END IF;
  END IF;
  UPDATE pack_buckets
     SET packed_packs = packed,
         loose_qty = stock - packed * size
   WHERE company_id = p_company AND branch_id = p_branch AND item_id = p_item
     AND manufacturer_id IS NOT DISTINCT FROM p_maker
     AND packing_size_id IS NOT DISTINCT FROM p_pack;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pack_bucket_follow_stock() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF TG_OP = 'UPDATE' THEN
    PERFORM pack_bucket_refresh(OLD.company_id, OLD.branch_id, OLD.item_id, OLD.manufacturer_id, OLD.packing_size_id);
  END IF;
  PERFORM pack_bucket_refresh(NEW.company_id, NEW.branch_id, NEW.item_id, NEW.manufacturer_id, NEW.packing_size_id);
  RETURN NEW;
END
$$;
-- +goose StatementEnd

DROP TRIGGER pack_buckets_follow_stock ON stock_moves;
CREATE TRIGGER pack_buckets_follow_stock
  AFTER INSERT OR UPDATE OF manufacturer_id, packing_size_id ON stock_moves
  FOR EACH ROW EXECUTE FUNCTION pack_bucket_follow_stock();

CREATE OR REPLACE FUNCTION d24_maker_stock(p_branch uuid, p_as_of date)
RETURNS TABLE (item_id uuid, manufacturer_id uuid, packing_size_id uuid, quantity numeric)
LANGUAGE sql STABLE AS $f$
  SELECT m.item_id, m.manufacturer_id, m.packing_size_id, sum(m.qty)
    FROM stock_moves m
   WHERE m.branch_id = p_branch AND m.move_date <= p_as_of
   GROUP BY m.item_id, m.manufacturer_id, m.packing_size_id
  HAVING sum(m.qty) <> 0
$f$;

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION pack_bucket_follow_stock() RETURNS trigger
LANGUAGE plpgsql AS $$
DECLARE stock numeric(18,3);
DECLARE size numeric(18,6);
DECLARE packed numeric(18,6);
BEGIN
  SELECT pack_size, packed_packs INTO size, packed
    FROM pack_buckets
   WHERE company_id = NEW.company_id AND branch_id = NEW.branch_id AND item_id = NEW.item_id
   FOR UPDATE;
  IF NOT FOUND THEN
    RETURN NEW;
  END IF;
  SELECT COALESCE(sum(qty), 0) INTO stock
    FROM stock_moves
   WHERE company_id = NEW.company_id AND branch_id = NEW.branch_id AND item_id = NEW.item_id;
  IF packed * size > stock THEN
    packed := trunc(stock / size, 6);
    IF packed < 0 THEN
      packed := 0;
    END IF;
  END IF;
  UPDATE pack_buckets
     SET packed_packs = packed,
         loose_qty = stock - packed * size
   WHERE company_id = NEW.company_id AND branch_id = NEW.branch_id AND item_id = NEW.item_id;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION d24_maker_stock(p_branch uuid, p_as_of date)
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

DROP TRIGGER pack_buckets_follow_stock ON stock_moves;
CREATE TRIGGER pack_buckets_follow_stock
  AFTER INSERT ON stock_moves
  FOR EACH ROW EXECUTE FUNCTION pack_bucket_follow_stock();
DROP FUNCTION pack_bucket_refresh(uuid, uuid, uuid, uuid, uuid);

DROP INDEX pack_buckets_identity;
ALTER TABLE pack_conversions DROP COLUMN packing_size_id;
ALTER TABLE pack_conversions DROP COLUMN manufacturer_id;
ALTER TABLE pack_buckets DROP COLUMN packing_size_id;
ALTER TABLE pack_buckets DROP COLUMN manufacturer_id;
ALTER TABLE pack_buckets ADD PRIMARY KEY (company_id, branch_id, item_id);
ALTER TABLE stock_moves DROP COLUMN packing_size_id;
ALTER TABLE stock_moves DROP COLUMN manufacturer_id;
