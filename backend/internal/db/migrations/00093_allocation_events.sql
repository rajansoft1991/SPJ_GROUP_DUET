-- Dated allocation history so an earlier receivable or payable as-on date is not changed by a
-- later payment, reallocation, refund or cancellation. Existing posted allocations are recorded
-- on the payment date. A cancelled payment also records the reversal on its cancellation date.
-- +goose Up
CREATE TABLE payment_allocation_events (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id    uuid NOT NULL REFERENCES companies(id),
  payment_id    uuid NOT NULL REFERENCES payments(id),
  doc_type      text NOT NULL CHECK (doc_type IN ('sales.invoice','purchase.bill')),
  doc_id        uuid NOT NULL,
  amount        numeric(18,2) NOT NULL CHECK (amount > 0),
  direction     smallint NOT NULL CHECK (direction IN (1, -1)),
  effective_on  date NOT NULL,
  created_by    uuid REFERENCES users(id),
  created_at    timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX payment_allocation_events_doc ON payment_allocation_events (doc_id, effective_on);
CREATE INDEX payment_allocation_events_payment ON payment_allocation_events (payment_id, effective_on);

ALTER TABLE payment_allocation_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE payment_allocation_events FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON payment_allocation_events
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON payment_allocation_events TO erp_app;

INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
SELECT a.company_id, a.payment_id, a.doc_type, a.doc_id, a.amount, 1, p.payment_date, p.posted_by
  FROM payment_allocations a
  JOIN payments p ON p.id = a.payment_id
 WHERE p.status IN ('posted', 'cancelled') AND p.deleted_at IS NULL;

INSERT INTO payment_allocation_events (company_id, payment_id, doc_type, doc_id, amount, direction, effective_on, created_by)
SELECT a.company_id, a.payment_id, a.doc_type, a.doc_id, a.amount, -1, COALESCE(p.cancel_effective_on, p.payment_date), p.cancelled_by
  FROM payment_allocations a
  JOIN payments p ON p.id = a.payment_id
 WHERE p.status = 'cancelled' AND p.deleted_at IS NULL;

-- +goose StatementBegin
CREATE FUNCTION payment_refunds_on(p_payment uuid, p_on date, OUT refunded numeric)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  session_companies uuid[] := NULLIF(current_setting('app.company_ids', true), '')::uuid[];
  session_branches  text   := current_setting('app.branch_ids', true);
  pay_company       uuid;
BEGIN
  IF session_companies IS NULL THEN
    RAISE EXCEPTION 'payment_refunds_on: no company in the session' USING ERRCODE = '42501';
  END IF;
  SELECT p.company_id INTO pay_company
    FROM payments p
   WHERE p.id = p_payment AND p.company_id = ANY (session_companies)
     AND (NULLIF(session_branches, '') IS NULL OR p.branch_id = ANY (NULLIF(session_branches, '')::uuid[]));
  IF pay_company IS NULL THEN
    RAISE EXCEPTION 'payment_refunds_on: the receipt or payment is outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.branch_ids', '', true);
  SELECT COALESCE(sum(l.debit + l.credit), 0) INTO refunded
    FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
   WHERE e.refund_payment_id = p_payment AND e.company_id = pay_company AND l.company_id = pay_company
     AND e.status = 'posted' AND e.deleted_at IS NULL AND l.party_type IS NOT NULL
     AND e.entry_date <= p_on;
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payment_refunds_on(uuid, date) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION payment_refunds_on(uuid, date) TO erp_app;

-- +goose Down
DROP FUNCTION payment_refunds_on(uuid, date);
DROP TABLE payment_allocation_events;
