-- PM-06: a separate master approver approves each group product (Rajan, 2026-12-21: "Party/Item/
-- Ledger approval by a separate master approver, not group admin").
--
-- A new product starts Pending. A user holding master.product APPROVE given at the group approves
-- or rejects it, and never one they submitted themselves (maker and checker are different people).
-- A change to the name, kind, HSN, GST rate or unit of a product that no item is linked to yet sends
-- it back to Pending; classification and status changes do not. A rejected product goes back to
-- Pending when it is changed or submitted again. Only an approved product can be linked to an item
-- or have an item made from it; the database refuses a new link to any other.
--
-- Products that exist before this migration stay approved. No document, stock, price or posting
-- logic changes.

-- +goose Up
ALTER TABLE products
  ADD COLUMN approval_status  text NOT NULL DEFAULT 'approved' CHECK (approval_status IN ('pending', 'approved', 'rejected')),
  ADD COLUMN submitted_by     uuid REFERENCES users(id),
  ADD COLUMN submitted_at     timestamptz,
  ADD COLUMN approved_by      uuid REFERENCES users(id),
  ADD COLUMN approved_at      timestamptz,
  ADD COLUMN rejection_reason text CHECK (rejection_reason IS NULL OR char_length(rejection_reason) BETWEEN 3 AND 200);
ALTER TABLE products ALTER COLUMN approval_status SET DEFAULT 'pending';
ALTER TABLE products ADD CONSTRAINT products_checker_not_maker
  CHECK (approval_status <> 'approved' OR approved_by IS NULL OR submitted_by IS NULL OR approved_by <> submitted_by);

-- A new link from an item needs an approved product. Links made before stay.
-- +goose StatementBegin
CREATE FUNCTION pm06_item_product_approved() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.product_id IS NOT NULL AND (TG_OP = 'INSERT' OR NEW.product_id IS DISTINCT FROM OLD.product_id)
     AND NOT EXISTS (SELECT 1 FROM products p WHERE p.id = NEW.product_id AND p.approval_status = 'approved') THEN
    RAISE EXCEPTION 'items: the group product is not approved' USING ERRCODE = '23514';
  END IF;
  RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER pm06_item_product_approved BEFORE INSERT OR UPDATE OF product_id ON items
  FOR EACH ROW EXECUTE FUNCTION pm06_item_product_approved();

INSERT INTO resource_actions (resource_id, action_id)
SELECT r.id, a.id FROM resources r CROSS JOIN actions a
 WHERE r.code = 'master.product' AND a.code = 'APPROVE';

-- +goose Down
DELETE FROM role_permissions
 WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.product')
   AND action_id = (SELECT id FROM actions WHERE code = 'APPROVE');
DELETE FROM resource_actions
 WHERE resource_id = (SELECT id FROM resources WHERE code = 'master.product')
   AND action_id = (SELECT id FROM actions WHERE code = 'APPROVE');
DROP TRIGGER pm06_item_product_approved ON items;
DROP FUNCTION pm06_item_product_approved();
ALTER TABLE products DROP CONSTRAINT products_checker_not_maker;
ALTER TABLE products DROP COLUMN rejection_reason, DROP COLUMN approved_at, DROP COLUMN approved_by,
  DROP COLUMN submitted_at, DROP COLUMN submitted_by, DROP COLUMN approval_status;
