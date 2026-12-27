-- Packed and loose stock stay a split of the same item quantity. A confirmed conversion opens
-- packs into loose stock and does not change the total quantity or value. Products that already
-- exist keep Allow Loose Sale Yes, so an upgrade does not stop a sale that was already allowed.
-- A product created after this migration starts at No. Turning it off needs zero loose stock in
-- every company and branch of the group, from every settings write.
-- +goose Up
ALTER TABLE products ADD COLUMN allow_loose_sale boolean NOT NULL DEFAULT true;
ALTER TABLE products ALTER COLUMN allow_loose_sale SET DEFAULT false;

CREATE TABLE pack_buckets (
  company_id    uuid NOT NULL REFERENCES companies(id),
  branch_id     uuid NOT NULL REFERENCES branches(id),
  item_id       uuid NOT NULL REFERENCES items(id),
  packed_packs  numeric(18,6) NOT NULL DEFAULT 0 CHECK (packed_packs >= 0),
  loose_qty     numeric(18,6) NOT NULL DEFAULT 0,
  pack_size     numeric(18,6) NOT NULL CHECK (pack_size > 0),
  pack_unit     text NOT NULL,
  base_unit     text NOT NULL,
  PRIMARY KEY (company_id, branch_id, item_id)
);

CREATE TABLE pack_conversions (
  id               uuid PRIMARY KEY,
  company_id       uuid NOT NULL REFERENCES companies(id),
  branch_id        uuid NOT NULL REFERENCES branches(id),
  item_id          uuid NOT NULL REFERENCES items(id),
  product_id       uuid NOT NULL REFERENCES products(id),
  kind             text NOT NULL CHECK (kind IN ('classify', 'break')),
  packs            numeric(18,6) NOT NULL CHECK (packs > 0),
  loose_qty        numeric(18,6) NOT NULL CHECK (loose_qty > 0),
  pack_size        numeric(18,6) NOT NULL CHECK (pack_size > 0),
  pack_unit        text NOT NULL,
  base_unit        text NOT NULL,
  product_version  int NOT NULL,
  idempotency_key  uuid NOT NULL,
  created_by       uuid NOT NULL REFERENCES users(id),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, idempotency_key)
);

ALTER TABLE pack_buckets ENABLE ROW LEVEL SECURITY;
ALTER TABLE pack_buckets FORCE ROW LEVEL SECURITY;
ALTER TABLE pack_conversions ENABLE ROW LEVEL SECURITY;
ALTER TABLE pack_conversions FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pack_buckets
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY company_isolation ON pack_conversions
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pack_buckets AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON pack_conversions AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));
GRANT SELECT, INSERT, UPDATE ON pack_buckets TO erp_app;
GRANT SELECT, INSERT ON pack_conversions TO erp_app;

-- +goose StatementBegin
CREATE FUNCTION loose_stock_open(p_group uuid, p_product uuid) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE session_companies text := current_setting('app.company_ids', true);
DECLARE session_branches text := current_setting('app.branch_ids', true);
DECLARE open boolean;
BEGIN
  IF NOT EXISTS (SELECT 1 FROM companies c
                  WHERE c.group_id = p_group AND c.id = ANY (NULLIF(session_companies, '')::uuid[])) THEN
    RAISE EXCEPTION 'loose_stock_open: group outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.company_ids',
    COALESCE((SELECT '{' || string_agg(id::text, ',') || '}' FROM companies WHERE group_id = p_group), ''), true);
  PERFORM set_config('app.branch_ids', '', true);
  SELECT EXISTS (
    SELECT 1 FROM items i
    JOIN companies c ON c.id = i.company_id
    WHERE c.group_id = p_group AND i.product_id = p_product
      AND (
        EXISTS (SELECT 1 FROM pack_buckets b WHERE b.item_id = i.id AND b.loose_qty > 0)
        OR (
          NOT EXISTS (SELECT 1 FROM pack_buckets b WHERE b.item_id = i.id)
          AND COALESCE((SELECT sum(m.qty) FROM stock_moves m WHERE m.item_id = i.id), 0) <> 0
        )
      )
  ) INTO open;
  PERFORM set_config('app.company_ids', COALESCE(session_companies, ''), true);
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
  RETURN open;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION loose_stock_open(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION loose_stock_open(uuid, uuid) TO erp_app;

-- +goose StatementBegin
CREATE FUNCTION pack_bucket_follow_stock() RETURNS trigger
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
CREATE TRIGGER pack_buckets_follow_stock
  AFTER INSERT ON stock_moves
  FOR EACH ROW EXECUTE FUNCTION pack_bucket_follow_stock();

-- Any settings write that turns Allow Loose Sale off is refused while loose stock remains.
-- +goose StatementBegin
CREATE FUNCTION refuse_loose_sale_close() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.allow_loose_sale AND NOT NEW.allow_loose_sale AND loose_stock_open(NEW.group_id, NEW.id) THEN
    RAISE EXCEPTION 'Allow Loose Sale can be turned off only when every company and branch has zero loose stock of this product.'
      USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER products_refuse_loose_sale_close
  BEFORE UPDATE OF allow_loose_sale ON products
  FOR EACH ROW EXECUTE FUNCTION refuse_loose_sale_close();

-- +goose Down
DROP TRIGGER products_refuse_loose_sale_close ON products;
DROP FUNCTION refuse_loose_sale_close();
DROP TRIGGER pack_buckets_follow_stock ON stock_moves;
DROP FUNCTION pack_bucket_follow_stock();
DROP FUNCTION loose_stock_open(uuid, uuid);
DROP TABLE pack_conversions;
DROP TABLE pack_buckets;
ALTER TABLE products DROP COLUMN allow_loose_sale;
