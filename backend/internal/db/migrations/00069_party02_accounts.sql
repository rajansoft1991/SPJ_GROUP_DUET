-- PARTY-02: customer and supplier roles of a group party (Rajan's decisions of 21 December 2026,
-- COMMON-00/COMMON-01).
--
-- A party (PARTY-01) is the group's one identity of a business. Each company keeps its own customer
-- and supplier accounts (customers 00005, suppliers 00006) with their own codes, credit days,
-- balances and documents. PARTY-02 lets a company link its own account to the group party; a linked
-- customer account makes the party a customer of that company, a linked supplier account a supplier.
-- Company accounts stay separate and are never netted against each other.
--
-- Rajan's rules built here:
-- * Nothing is linked by a name match. An account is offered for a party only through its GSTIN.
-- * "Pan & GSTIN Dono Match Kar Jaye To Auto group party": the account's GSTIN is an active
--   registration of the party. For existing accounts this is still linked one at a time by a person
--   ("Legacy records ... link only after confirmation").
-- * PAN-only match (the account's GSTIN carries the party's PAN but is not one of its registrations):
--   joins only after authorised confirmation ("Pehle pushti"), by a master approver of parties.
-- * A linked account's GSTIN must keep carrying its party's PAN, whoever writes it (trigger).
--
-- No document, posting, balance, stock, price or billing logic changes. Rows are never deleted.

-- +goose Up
ALTER TABLE customers ADD COLUMN party_id uuid REFERENCES parties(id);
ALTER TABLE suppliers ADD COLUMN party_id uuid REFERENCES parties(id);
CREATE INDEX customers_party ON customers (party_id) WHERE party_id IS NOT NULL;
CREATE INDEX suppliers_party ON suppliers (party_id) WHERE party_id IS NOT NULL;

-- +goose StatementBegin
-- A linked account stays inside its company's group, has a GSTIN, and that GSTIN carries the
-- party's PAN.
CREATE FUNCTION party02_account_party() RETURNS trigger LANGUAGE plpgsql AS $f$
DECLARE party_pan text;
BEGIN
  IF NEW.party_id IS NULL THEN
    RETURN NEW;
  END IF;
  SELECT p.pan INTO party_pan FROM parties p JOIN companies c ON c.group_id = p.group_id
   WHERE p.id = NEW.party_id AND c.id = NEW.company_id;
  IF NOT FOUND THEN
    RAISE EXCEPTION 'an account can link only to a party of its own group'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'account_party_group';
  END IF;
  IF NEW.gstin IS NULL OR party_pan IS NULL OR upper(substr(NEW.gstin, 3, 10)) <> party_pan THEN
    RAISE EXCEPTION 'a linked account''s GSTIN must carry its party''s PAN'
      USING ERRCODE = 'check_violation', CONSTRAINT = 'account_party_pan';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER party02_customer_party BEFORE INSERT OR UPDATE OF party_id, gstin, company_id ON customers
  FOR EACH ROW EXECUTE FUNCTION party02_account_party();
CREATE TRIGGER party02_supplier_party BEFORE INSERT OR UPDATE OF party_id, gstin, company_id ON suppliers
  FOR EACH ROW EXECUTE FUNCTION party02_account_party();

-- party02_party_accounts lists the customer and supplier accounts linked to a party in every company
-- of its group (accounts are row-secured per company). It answers only for a group of the session's
-- own companies, and returns only codes and names, never balances.
-- +goose StatementBegin
CREATE FUNCTION party02_party_accounts(p_group uuid, p_party uuid)
RETURNS TABLE (company_id uuid, company_code text, company_name text, role text, account_id uuid, code text, name text, gstin text, active boolean)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE session_companies text := current_setting('app.company_ids', true);
BEGIN
  IF NOT EXISTS (SELECT 1 FROM companies c
                  WHERE c.group_id = p_group AND c.id = ANY (NULLIF(session_companies, '')::uuid[])) THEN
    RAISE EXCEPTION 'party02_party_accounts: group outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.company_ids',
    COALESCE((SELECT '{' || string_agg(id::text, ',') || '}' FROM companies WHERE group_id = p_group), ''), true);
  RETURN QUERY
    SELECT c.id, c.code, c.short_name, 'customer'::text, a.id, a.code, a.name, a.gstin, a.is_active
      FROM customers a JOIN companies c ON c.id = a.company_id
     WHERE c.group_id = p_group AND a.party_id = p_party
    UNION ALL
    SELECT c.id, c.code, c.short_name, 'supplier'::text, a.id, a.code, a.name, a.gstin, a.is_active
      FROM suppliers a JOIN companies c ON c.id = a.company_id
     WHERE c.group_id = p_group AND a.party_id = p_party
    ORDER BY 2, 4, 6;
  PERFORM set_config('app.company_ids', COALESCE(session_companies, ''), true);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION party02_party_accounts(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION party02_party_accounts(uuid, uuid) TO erp_app;

-- +goose Down
DROP FUNCTION party02_party_accounts(uuid, uuid);
DROP TRIGGER party02_supplier_party ON suppliers;
DROP TRIGGER party02_customer_party ON customers;
DROP FUNCTION party02_account_party();
DROP INDEX suppliers_party;
DROP INDEX customers_party;
ALTER TABLE suppliers DROP COLUMN party_id;
ALTER TABLE customers DROP COLUMN party_id;
