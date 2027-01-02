-- +goose Up
-- Party credit hold (C-HOLD-1). A manual block, a configured credit limit, or an open bill
-- overdue by more than 60 days stops a new credit bill. One unused override with a reason
-- lets one bill through. Cash sales are not checked. Company, branch and item holds stay.
ALTER TABLE customers
  ADD COLUMN credit_limit numeric(18,2) CHECK (credit_limit IS NULL OR credit_limit >= 0),
  ADD COLUMN credit_blocked boolean NOT NULL DEFAULT false,
  ADD COLUMN credit_block_reason text CHECK (credit_block_reason IS NULL OR char_length(btrim(credit_block_reason)) BETWEEN 1 AND 200);

CREATE TABLE party_credit_overrides (
  id           uuid PRIMARY KEY,
  company_id   uuid NOT NULL REFERENCES companies(id),
  customer_id  uuid NOT NULL REFERENCES customers(id),
  reason       text NOT NULL CHECK (char_length(btrim(reason)) BETWEEN 3 AND 200),
  created_by   uuid NOT NULL REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  used_at      timestamptz,
  used_doc     uuid
);
CREATE UNIQUE INDEX party_credit_overrides_one_unused
  ON party_credit_overrides (company_id, customer_id) WHERE used_at IS NULL;
CREATE INDEX ON party_credit_overrides (company_id, customer_id, created_at DESC);
GRANT SELECT, INSERT, UPDATE ON party_credit_overrides TO erp_app;

-- One decision for every credit bill. Cash customers (0 credit days) are not held.
-- +goose StatementBegin
CREATE FUNCTION party_credit_hold(p_company uuid, p_customer uuid, p_on date, p_add numeric, p_doc uuid, p_consume boolean)
RETURNS text LANGUAGE plpgsql AS $f$
DECLARE
  blocked boolean;
  reason text;
  lim numeric;
  days int;
  hold text;
  open_amt numeric;
  override uuid;
BEGIN
  SELECT credit_blocked, credit_block_reason, credit_limit, credit_days
    INTO blocked, reason, lim, days
    FROM customers WHERE id = p_customer AND company_id = p_company FOR UPDATE;
  IF NOT FOUND OR days = 0 THEN
    RETURN NULL;
  END IF;
  IF blocked THEN
    hold := 'This customer is blocked from credit billing.';
    IF reason IS NOT NULL AND btrim(reason) <> '' THEN
      hold := hold || ' ' || reason;
    END IF;
  ELSIF EXISTS (
    SELECT 1 FROM sales_invoices
     WHERE company_id = p_company AND customer_id = p_customer AND status = 'posted' AND deleted_at IS NULL
       AND total - amount_paid - amount_credited > 0
       AND due_date < p_on - 60) THEN
    hold := 'This customer has a bill overdue by more than 60 days.';
  ELSIF lim IS NOT NULL THEN
    SELECT COALESCE(sum(total - amount_paid - amount_credited), 0) INTO open_amt
      FROM sales_invoices
     WHERE company_id = p_company AND customer_id = p_customer AND status = 'posted' AND deleted_at IS NULL
       AND total - amount_paid - amount_credited > 0;
    IF open_amt + COALESCE(p_add, 0) > lim THEN
      hold := 'This bill would take the customer over the credit limit of ' || lim::text || '.';
    END IF;
  END IF;
  IF hold IS NULL THEN
    RETURN NULL;
  END IF;
  IF p_doc IS NOT NULL AND EXISTS (
    SELECT 1 FROM party_credit_overrides
     WHERE company_id = p_company AND customer_id = p_customer AND used_doc = p_doc) THEN
    RETURN NULL;
  END IF;
  SELECT id INTO override FROM party_credit_overrides
   WHERE company_id = p_company AND customer_id = p_customer AND used_at IS NULL
   FOR UPDATE;
  IF override IS NULL THEN
    RETURN hold;
  END IF;
  IF p_consume THEN
    UPDATE party_credit_overrides SET used_at = now(), used_doc = p_doc WHERE id = override AND used_at IS NULL;
  END IF;
  RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS party_credit_hold(uuid, uuid, date, numeric, uuid, boolean);
DROP TABLE IF EXISTS party_credit_overrides;
ALTER TABLE customers DROP COLUMN IF EXISTS credit_block_reason, DROP COLUMN IF EXISTS credit_blocked, DROP COLUMN IF EXISTS credit_limit;
