-- DUET-FIX 09: one rule for when a party's registration counts, judged on the Indian calendar day
-- instead of the database server's date. The automatic party link (PARTY-03, 00070) and the
-- application's review list both use party_gstin_in_effect, so the rule is written once.
-- Only the trigger function changes; accounts linked before keep their links.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION party_gstin_in_effect(active boolean, valid_from date, cancelled_from date) RETURNS boolean
LANGUAGE sql STABLE AS $f$
  SELECT active AND valid_from <= (now() AT TIME ZONE 'Asia/Kolkata')::date
     AND (cancelled_from IS NULL OR cancelled_from > (now() AT TIME ZONE 'Asia/Kolkata')::date)
$f$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION party03_auto_link() RETURNS trigger LANGUAGE plpgsql AS $f$
BEGIN
  IF NEW.party_id IS NULL AND NEW.gstin IS NOT NULL THEN
    SELECT p.id INTO NEW.party_id
      FROM party_gstins g
      JOIN parties p ON p.id = g.party_id
      JOIN companies c ON c.group_id = p.group_id AND c.id = NEW.company_id
     WHERE g.gstin = upper(NEW.gstin) AND party_gstin_in_effect(g.is_active, g.valid_from, g.cancelled_from)
       AND p.is_active AND p.approval_status = 'approved';
  END IF;
  RETURN NEW;
END
$f$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION party03_auto_link() RETURNS trigger LANGUAGE plpgsql AS $f$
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
DROP FUNCTION party_gstin_in_effect(boolean, date, date);
