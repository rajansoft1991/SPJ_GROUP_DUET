-- +goose Up
-- T50: every Common document keeps the party contacts and addresses it was saved with. The
-- company customer's or supplier's own details stay in the document's snapshot; the linked group
-- Party's addresses and contacts are copied beside them under "partySnapshot". Payments, delivery
-- challans and POS sales gain a snapshot of their own. Rows saved before this migration are left
-- as they are: nothing is back-filled from today's masters.

-- Only the addresses and contacts valid on the document's own date are taken, both ends included.
-- +goose StatementBegin
CREATE FUNCTION document_group_party(p_company uuid, p_party uuid, p_role text, p_date date) RETURNS jsonb
LANGUAGE plpgsql STABLE AS $$
DECLARE
  g uuid;
  pcode text;
  addrs jsonb;
  conts jsonb;
BEGIN
  IF p_party IS NULL THEN
    RETURN jsonb_build_object('status', 'not_linked');
  END IF;
  SELECT c.group_id INTO g FROM companies c WHERE c.id = p_company;
  SELECT p.code INTO pcode FROM parties p WHERE p.id = p_party AND p.group_id = g;
  IF pcode IS NULL THEN
    RETURN jsonb_build_object('status', 'not_linked');
  END IF;
  SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
           'id', a.id, 'purpose', a.purpose, 'label', a.label, 'line1', a.line1, 'line2', a.line2, 'line3', a.line3,
           'place', (SELECT e.name FROM reference_entries e WHERE e.group_id = g AND e.id = a.geo_id),
           'district', (SELECT e.name FROM reference_entries e WHERE e.group_id = g AND e.id = a.district_id),
           'state', (SELECT e.name FROM reference_entries e WHERE e.group_id = g AND e.id = a.state_id),
           'postOffice', (SELECT e.name FROM reference_entries e WHERE e.group_id = g AND e.id = a.post_office_id),
           'pin', a.pin)) ORDER BY a.purpose, a.created_at, a.id), '[]'::jsonb)
    INTO addrs
    FROM party_addresses a
   WHERE a.group_id = g AND a.party_id = p_party
     AND a.valid_from <= p_date AND (a.valid_to IS NULL OR a.valid_to >= p_date);
  SELECT COALESCE(jsonb_agg(jsonb_strip_nulls(jsonb_build_object(
           'id', k.id, 'purpose', k.purpose, 'name', k.name, 'designation', k.designation,
           'countryCode', k.country_code, 'mobile', k.mobile1, 'mobile2', k.mobile2, 'mobile3', k.mobile3, 'mobile4', k.mobile4, 'whatsapp', k.whatsapp,
           'landline', k.landline, 'email', k.email)) ORDER BY k.purpose, k.created_at, k.id), '[]'::jsonb)
    INTO conts
    FROM party_contacts k
   WHERE k.group_id = g AND k.party_id = p_party
     AND k.valid_from <= p_date AND (k.valid_to IS NULL OR k.valid_to >= p_date);
  RETURN jsonb_build_object('status', 'captured', 'partyId', p_party, 'partyCode', pcode,
                            'addresses', addrs, 'contacts', conts);
END
$$;
-- +goose StatementEnd

-- The company account's own details, read only inside the document's company.
-- +goose StatementBegin
CREATE FUNCTION document_account_party(p_company uuid, p_role text, p_account uuid, p_date date) RETURNS jsonb
LANGUAGE plpgsql STABLE AS $$
DECLARE out jsonb;
BEGIN
  IF p_role = 'customer' THEN
    SELECT jsonb_build_object('id', c.id, 'code', c.code, 'name', c.name, 'gstin', COALESCE(c.gstin, ''),
             'stateCode', c.state_code, 'address', jsonb_build_object('line1', COALESCE(c.address->>'line1', ''), 'line2', COALESCE(c.address->>'line2', ''),
               'city', COALESCE(c.address->>'city', ''), 'postalCode', COALESCE(c.address->>'postalCode', '')), 'email', COALESCE(c.email, ''), 'phone', COALESCE(c.phone, ''),
             'partySnapshot', document_group_party(p_company, c.party_id, 'customer', p_date))
      INTO out FROM customers c WHERE c.id = p_account AND c.company_id = p_company;
  ELSE
    SELECT jsonb_build_object('id', s.id, 'code', s.code, 'name', s.name, 'gstin', COALESCE(s.gstin, ''),
             'stateCode', s.state_code, 'address', jsonb_build_object('line1', COALESCE(s.address->>'line1', ''), 'line2', COALESCE(s.address->>'line2', ''),
               'city', COALESCE(s.address->>'city', ''), 'postalCode', COALESCE(s.address->>'postalCode', '')), 'email', COALESCE(s.email, ''), 'phone', COALESCE(s.phone, ''),
             'partySnapshot', document_group_party(p_company, s.party_id, 'supplier', p_date))
      INTO out FROM suppliers s WHERE s.id = p_account AND s.company_id = p_company;
  END IF;
  RETURN out;
END
$$;
-- +goose StatementEnd

-- Adds the group Party part to a snapshot the application wrote.
-- +goose StatementBegin
CREATE FUNCTION document_with_group_party(p_snap jsonb, p_company uuid, p_role text, p_account uuid, p_date date) RETURNS jsonb
LANGUAGE plpgsql STABLE AS $$
DECLARE pid uuid;
BEGIN
  IF p_snap IS NULL OR jsonb_typeof(p_snap) <> 'object' OR p_snap ? 'partySnapshot' THEN
    RETURN p_snap;
  END IF;
  IF p_role = 'customer' THEN
    SELECT c.party_id INTO pid FROM customers c WHERE c.id = p_account AND c.company_id = p_company;
  ELSE
    SELECT s.party_id INTO pid FROM suppliers s WHERE s.id = p_account AND s.company_id = p_company;
  END IF;
  RETURN p_snap || jsonb_build_object('partySnapshot', document_group_party(p_company, pid, p_role, p_date));
END
$$;
-- +goose StatementEnd

GRANT EXECUTE ON FUNCTION document_group_party(uuid, uuid, text, date) TO erp_app;
GRANT EXECUTE ON FUNCTION document_account_party(uuid, text, uuid, date) TO erp_app;
GRANT EXECUTE ON FUNCTION document_with_group_party(jsonb, uuid, text, uuid, date) TO erp_app;

-- A draft made from another document keeps that document's snapshot while it is edited for the
-- same account under the same GST registration.
-- +goose StatementBegin
CREATE FUNCTION document_same_party(p_old jsonb, p_new jsonb) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT COALESCE(p_old->>'gstin', '') = COALESCE(p_new->>'gstin', '')
     AND COALESCE(p_old->>'stateCode', '') = COALESCE(p_new->>'stateCode', '')
$$;
-- +goose StatementEnd
GRANT EXECUTE ON FUNCTION document_same_party(jsonb, jsonb) TO erp_app;

ALTER TABLE payments ADD COLUMN party_snapshot jsonb;
ALTER TABLE delivery_challans ADD COLUMN customer jsonb;
ALTER TABLE pos_sales ADD COLUMN customer_snapshot jsonb;

-- +goose StatementBegin
CREATE FUNCTION document_party_snapshot() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  cu uuid;
BEGIN
  IF TG_OP = 'UPDATE' AND OLD.status <> 'draft' THEN
    CASE TG_TABLE_NAME
      WHEN 'sales_invoices', 'delivery_challans' THEN
        IF NEW.customer IS DISTINCT FROM OLD.customer THEN RAISE EXCEPTION 'posted party snapshot cannot be changed' USING ERRCODE = '23514', CONSTRAINT = 'document_party_snapshot_locked'; END IF;
      WHEN 'purchase_bills', 'goods_receipts' THEN
        IF NEW.supplier IS DISTINCT FROM OLD.supplier THEN RAISE EXCEPTION 'posted party snapshot cannot be changed' USING ERRCODE = '23514', CONSTRAINT = 'document_party_snapshot_locked'; END IF;
      WHEN 'orders', 'notes' THEN
        IF NEW.party IS DISTINCT FROM OLD.party THEN RAISE EXCEPTION 'posted party snapshot cannot be changed' USING ERRCODE = '23514', CONSTRAINT = 'document_party_snapshot_locked'; END IF;
      WHEN 'payments' THEN
        IF NEW.party_snapshot IS DISTINCT FROM OLD.party_snapshot THEN RAISE EXCEPTION 'posted party snapshot cannot be changed' USING ERRCODE = '23514', CONSTRAINT = 'document_party_snapshot_locked'; END IF;
      WHEN 'pos_sales' THEN
        IF NEW.customer_snapshot IS DISTINCT FROM OLD.customer_snapshot THEN RAISE EXCEPTION 'posted party snapshot cannot be changed' USING ERRCODE = '23514', CONSTRAINT = 'document_party_snapshot_locked'; END IF;
    END CASE;
    RETURN NEW;
  END IF;

  CASE TG_TABLE_NAME
    WHEN 'sales_invoices' THEN
      IF TG_OP = 'INSERT' THEN
        -- A conversion keeps its source's snapshot, legacy ones included.
        IF NEW.order_id IS NULL THEN
          NEW.customer := document_with_group_party(NEW.customer, NEW.company_id, 'customer', NEW.customer_id, NEW.invoice_date);
        END IF;
      ELSIF NEW.customer IS DISTINCT FROM OLD.customer THEN
        IF (OLD.order_id IS NOT NULL OR OLD.challan_id IS NOT NULL) AND NEW.customer_id = OLD.customer_id
           AND document_same_party(OLD.customer, NEW.customer) THEN
          NEW.customer := OLD.customer;
          RETURN NEW;
        END IF;
        NEW.customer := document_with_group_party(NEW.customer, NEW.company_id, 'customer', NEW.customer_id, NEW.invoice_date);
      END IF;
    WHEN 'purchase_bills' THEN
      IF TG_OP = 'INSERT' THEN
        IF NEW.order_id IS NULL AND NEW.receipt_id IS NULL THEN
          NEW.supplier := document_with_group_party(NEW.supplier, NEW.company_id, 'supplier', NEW.supplier_id, NEW.bill_date);
        END IF;
      ELSIF NEW.supplier IS DISTINCT FROM OLD.supplier THEN
        IF (OLD.order_id IS NOT NULL OR OLD.receipt_id IS NOT NULL) AND NEW.supplier_id = OLD.supplier_id
           AND document_same_party(OLD.supplier, NEW.supplier) THEN
          NEW.supplier := OLD.supplier;
          RETURN NEW;
        END IF;
        NEW.supplier := document_with_group_party(NEW.supplier, NEW.company_id, 'supplier', NEW.supplier_id, NEW.bill_date);
      END IF;
    WHEN 'orders' THEN
      IF TG_OP = 'UPDATE' AND OLD.source_id IS NOT NULL AND NEW.party IS DISTINCT FROM OLD.party
         AND NEW.customer_id IS NOT DISTINCT FROM OLD.customer_id AND NEW.supplier_id IS NOT DISTINCT FROM OLD.supplier_id
         AND document_same_party(OLD.party, NEW.party) THEN
        NEW.party := OLD.party;
        RETURN NEW;
      END IF;
      IF (TG_OP = 'INSERT' AND NEW.source_id IS NULL) OR (TG_OP = 'UPDATE' AND NEW.party IS DISTINCT FROM OLD.party) THEN
        IF NEW.supplier_id IS NOT NULL THEN
          NEW.party := document_with_group_party(NEW.party, NEW.company_id, 'supplier', NEW.supplier_id, NEW.order_date);
        ELSE
          NEW.party := document_with_group_party(NEW.party, NEW.company_id, 'customer', NEW.customer_id, NEW.order_date);
        END IF;
      END IF;
    WHEN 'payments' THEN
      IF TG_OP = 'INSERT' THEN
        NEW.party_snapshot := document_account_party(NEW.company_id, NEW.party_type, NEW.party_id, NEW.payment_date);
      END IF;
    WHEN 'delivery_challans' THEN
      IF TG_OP = 'INSERT' THEN
        NEW.customer := document_account_party(NEW.company_id, 'customer', NEW.customer_id, NEW.challan_date);
      END IF;
    WHEN 'pos_sales' THEN
      IF TG_OP = 'INSERT' AND NEW.customer_gstin <> '' THEN
        SELECT c.id INTO cu FROM customers c
         WHERE c.company_id = NEW.company_id AND upper(c.gstin) = upper(NEW.customer_gstin)
         ORDER BY c.is_active DESC, c.created_at LIMIT 1;
        NEW.customer_snapshot := COALESCE(document_account_party(NEW.company_id, 'customer', cu, NEW.sale_date),
                                          jsonb_build_object('partySnapshot', jsonb_build_object('status', 'not_linked')));
      END IF;
    ELSE
      NULL;
  END CASE;
  RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['sales_invoices', 'purchase_bills', 'orders', 'notes', 'goods_receipts', 'payments', 'delivery_challans', 'pos_sales'] LOOP
    EXECUTE format('CREATE TRIGGER a_document_party_snapshot BEFORE INSERT OR UPDATE ON %I FOR EACH ROW EXECUTE FUNCTION document_party_snapshot()', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  IF EXISTS (SELECT 1 FROM payments WHERE party_snapshot IS NOT NULL)
     OR EXISTS (SELECT 1 FROM delivery_challans WHERE customer IS NOT NULL)
     OR EXISTS (SELECT 1 FROM pos_sales WHERE customer_snapshot IS NOT NULL) THEN
    RAISE EXCEPTION 'preserve document party snapshots and restore the backup taken before this migration';
  END IF;
  FOREACH t IN ARRAY ARRAY['sales_invoices', 'purchase_bills', 'orders', 'notes', 'goods_receipts', 'payments', 'delivery_challans', 'pos_sales'] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS a_document_party_snapshot ON %I', t);
  END LOOP;
END $$;
-- +goose StatementEnd
DROP FUNCTION document_party_snapshot();
ALTER TABLE pos_sales DROP COLUMN customer_snapshot;
ALTER TABLE delivery_challans DROP COLUMN customer;
ALTER TABLE payments DROP COLUMN party_snapshot;
DROP FUNCTION document_same_party(jsonb, jsonb);
DROP FUNCTION document_with_group_party(jsonb, uuid, text, uuid, date);
DROP FUNCTION document_account_party(uuid, text, uuid, date);
DROP FUNCTION document_group_party(uuid, uuid, text, date);
