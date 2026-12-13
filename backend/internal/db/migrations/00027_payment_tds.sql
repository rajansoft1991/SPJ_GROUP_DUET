-- +goose Up
-- Tax deducted at source on payments to suppliers. A payment's amount is what it settles with the
-- supplier; the TDS part of it is kept back and owed to the government, so only amount - tds_amount
-- leaves the bank. Suppliers get a PAN, which the TDS register and returns need; it is the middle
-- of the GSTIN for a registered supplier.

ALTER TABLE suppliers ADD COLUMN pan text CHECK (pan ~ '^[A-Z]{5}[0-9]{4}[A-Z]$');
UPDATE suppliers SET pan = substring(gstin FROM 3 FOR 10)
 WHERE gstin IS NOT NULL AND substring(gstin FROM 3 FOR 10) ~ '^[A-Z]{5}[0-9]{4}[A-Z]$';

ALTER TABLE payments
  ADD COLUMN tds_section text CHECK (tds_section IN ('194C', '194J_tech', '194J_prof', '194H', '194I_plant', '194I_land', '194Q')),
  ADD COLUMN tds_rate    numeric(5,2) NOT NULL DEFAULT 0 CHECK (tds_rate >= 0 AND tds_rate <= 30),
  ADD COLUMN tds_base    numeric(18,2) NOT NULL DEFAULT 0 CHECK (tds_base >= 0),
  ADD COLUMN tds_amount  numeric(18,2) NOT NULL DEFAULT 0 CHECK (tds_amount >= 0),
  ADD COLUMN party_pan   text,
  ADD CONSTRAINT payments_tds_check CHECK (
    (tds_section IS NULL AND tds_amount = 0) OR
    (tds_section IS NOT NULL AND kind = 'payment' AND tds_amount > 0 AND tds_amount < amount));

CREATE INDEX payments_tds ON payments (company_id, payment_date) WHERE tds_amount > 0;

-- The account now holds TDS on supplier payments as well as on salaries; renamed where no one renamed it.
UPDATE accounts SET name = 'TDS payable' WHERE system_key = 'tds_payable' AND name = 'TDS on salaries payable';

-- +goose Down
UPDATE accounts SET name = 'TDS on salaries payable' WHERE system_key = 'tds_payable' AND name = 'TDS payable';
DROP INDEX payments_tds;
ALTER TABLE payments DROP CONSTRAINT payments_tds_check, DROP COLUMN party_pan, DROP COLUMN tds_amount,
  DROP COLUMN tds_base, DROP COLUMN tds_rate, DROP COLUMN tds_section;
ALTER TABLE suppliers DROP COLUMN pan;
