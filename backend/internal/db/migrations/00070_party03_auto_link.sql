-- PARTY-03: a new customer or supplier account joins its group party by itself when its GSTIN is one
-- of that party's registrations (Rajan, 21 December 2026: "Pan & GSTIN Dono Match Kar Jaye To Auto
-- group party").
--
-- Only accounts created from now on are linked this way. Existing accounts stay as they are and are
-- linked one at a time by a person (PARTY-02; "Legacy records ... link only after confirmation").
-- The party must be approved and active, and the registration active and not cancelled on the day
-- the account is created. A PAN-only match is never linked by itself ("Pehle pushti"). Nothing is
-- linked by name. The trigger runs before party02's check (trigger names fire in order), so the same
-- PAN and group rules then hold.

-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION party03_auto_link() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  IF NEW.party_id IS NULL AND NEW.gstin IS NOT NULL THEN
    SELECT p.id INTO NEW.party_id
      FROM party_gstins g
      JOIN parties p ON p.id = g.party_id
      JOIN companies c ON c.group_id = p.group_id AND c.id = NEW.company_id
     WHERE g.gstin = upper(NEW.gstin) AND g.is_active AND g.valid_from <= current_date
       AND (g.cancelled_from IS NULL OR g.cancelled_from > current_date)
       AND p.is_active AND p.approval_status = 'approved';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd
CREATE TRIGGER party02_0_auto_customer BEFORE INSERT ON customers FOR EACH ROW EXECUTE FUNCTION party03_auto_link();
CREATE TRIGGER party02_0_auto_supplier BEFORE INSERT ON suppliers FOR EACH ROW EXECUTE FUNCTION party03_auto_link();

-- +goose Down
DROP TRIGGER party02_0_auto_supplier ON suppliers;
DROP TRIGGER party02_0_auto_customer ON customers;
DROP FUNCTION party03_auto_link();
