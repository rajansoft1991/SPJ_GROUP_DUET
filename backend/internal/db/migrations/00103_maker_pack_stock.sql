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

-- +goose Down
-- Two manufacturer or pack balances cannot collapse into the old one-row-per-item bucket
-- without losing data. Restore the safety backup taken before this migration instead.
-- +goose StatementBegin
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM stock_moves WHERE manufacturer_id IS NOT NULL OR packing_size_id IS NOT NULL)
     OR EXISTS (SELECT 1 FROM pack_buckets WHERE manufacturer_id IS NOT NULL OR packing_size_id IS NOT NULL)
     OR EXISTS (SELECT 1 FROM pack_conversions WHERE manufacturer_id IS NOT NULL OR packing_size_id IS NOT NULL) THEN
    RAISE EXCEPTION 'preserve manufacturer and pack stock and restore the backup taken before this migration';
  END IF;
END $$;
-- +goose StatementEnd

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
