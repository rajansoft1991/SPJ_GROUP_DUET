-- Accounting vouchers, inventory vouchers and adjustment entries can be turned off for a
-- company or one branch. New rows stay enabled. A company disable holds every branch.
-- +goose Up
ALTER TABLE companies
  ADD COLUMN accounting_vouchers_enabled boolean NOT NULL DEFAULT true,
  ADD COLUMN inventory_vouchers_enabled boolean NOT NULL DEFAULT true,
  ADD COLUMN adjustment_entries_enabled boolean NOT NULL DEFAULT true;
ALTER TABLE branches
  ADD COLUMN accounting_vouchers_enabled boolean NOT NULL DEFAULT true,
  ADD COLUMN inventory_vouchers_enabled boolean NOT NULL DEFAULT true,
  ADD COLUMN adjustment_entries_enabled boolean NOT NULL DEFAULT true;

-- +goose StatementBegin
CREATE FUNCTION category_hold(p_company uuid, p_branch uuid, p_category text) RETURNS text LANGUAGE sql STABLE AS $f$
  SELECT COALESCE(
    (SELECT CASE p_category
       WHEN 'accounting' THEN 'Accounting vouchers are turned off for ' || c.short_name || '.'
       WHEN 'inventory' THEN 'Inventory vouchers are turned off for ' || c.short_name || '.'
       ELSE 'Adjustment entries are turned off for ' || c.short_name || '.'
     END
       FROM companies c
      WHERE c.id = p_company AND (
        (p_category = 'accounting' AND NOT c.accounting_vouchers_enabled) OR
        (p_category = 'inventory' AND NOT c.inventory_vouchers_enabled) OR
        (p_category = 'adjustment' AND NOT c.adjustment_entries_enabled))),
    (SELECT CASE p_category
       WHEN 'accounting' THEN 'Accounting vouchers are turned off at ' || b.name || '.'
       WHEN 'inventory' THEN 'Inventory vouchers are turned off at ' || b.name || '.'
       ELSE 'Adjustment entries are turned off at ' || b.name || '.'
     END
       FROM branches b
      WHERE b.id = p_branch AND b.company_id = p_company AND (
        (p_category = 'accounting' AND NOT b.accounting_vouchers_enabled) OR
        (p_category = 'inventory' AND NOT b.inventory_vouchers_enabled) OR
        (p_category = 'adjustment' AND NOT b.adjustment_entries_enabled))))
$f$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION category_hold(uuid, uuid, text);
ALTER TABLE branches
  DROP COLUMN accounting_vouchers_enabled,
  DROP COLUMN inventory_vouchers_enabled,
  DROP COLUMN adjustment_entries_enabled;
ALTER TABLE companies
  DROP COLUMN accounting_vouchers_enabled,
  DROP COLUMN inventory_vouchers_enabled,
  DROP COLUMN adjustment_entries_enabled;
