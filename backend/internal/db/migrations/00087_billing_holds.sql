-- DUET-FIX 14: the explicit billing switches of the Product-to-billing correction.
--   * Product Stop Billing: holds new billing of one product group-wide, for every company item
--     made from it. It is temporary and changes nothing else about the product.
--   * Company All Billing and Branch All Billing (Enable/Disable): a disabled company holds billing
--     in all its branches; a disabled branch holds it only there.
-- A hold stops new bills and changes to unposted bills on the server (sales invoices and counter
-- sales); approved bills stay readable and unchanged. Cancelling, linked documents, the company's
-- other voucher categories, per-branch category switches and stock rules are not decided here.
-- +goose Up
ALTER TABLE products ADD COLUMN stop_billing boolean NOT NULL DEFAULT false,
                     ADD COLUMN stop_billing_reason text;
ALTER TABLE companies ADD COLUMN billing_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE branches ADD COLUMN billing_enabled boolean NOT NULL DEFAULT true;

-- The hold that applies to a bill at the branch with these company items, or NULL. Billing blocks
-- win over every stock setting; the company comes first, then the branch, then the products.
-- +goose StatementBegin
CREATE FUNCTION billing_hold(p_company uuid, p_branch uuid, p_items uuid[]) RETURNS text LANGUAGE sql STABLE AS $f$
  SELECT COALESCE(
    (SELECT 'Billing is turned off for ' || c.short_name || ', so no bill can be made or changed in any of its branches.'
       FROM companies c WHERE c.id = p_company AND NOT c.billing_enabled),
    (SELECT 'Billing is turned off at ' || b.name || ', so no bill can be made or changed there.'
       FROM branches b WHERE b.id = p_branch AND b.company_id = p_company AND NOT b.billing_enabled),
    (SELECT string_agg(DISTINCT p.name, ', ') || ': billing of this product is stopped for the whole group.'
       FROM items i JOIN products p ON p.id = i.product_id
      WHERE i.company_id = p_company AND i.id = ANY(p_items) AND p.stop_billing))
$f$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION billing_hold(uuid, uuid, uuid[]);
ALTER TABLE branches DROP COLUMN billing_enabled;
ALTER TABLE companies DROP COLUMN billing_enabled;
ALTER TABLE products DROP COLUMN stop_billing_reason, DROP COLUMN stop_billing;
