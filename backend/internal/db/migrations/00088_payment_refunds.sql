-- +goose Up
-- DUET-FIX 03 correction (Rajan, 26 Dec 2026): what approved refund vouchers have paid back of a
-- receipt or payment counts every such refund at any branch of the advance's company, also for a
-- user whose branch rights hide that refund. journal_entries and journal_lines are limited by
-- branch, so the sum runs with the branch limit lifted for this one query.
--
-- The advance is checked first, with the caller's own limits: it must be a payment of one of the
-- session's companies and, when the session is limited to branches, of one of them. The sum then
-- reads only that payment's company. The checks are written out, not left to row-level security,
-- because a function runs as its owner: a superuser owner (as in a test database) bypasses the
-- policies, while a non-superuser owner (as in production) is held by them; both answer the same.
-- It answers only an amount and a count, never which refunds or where.
-- +goose StatementBegin
CREATE FUNCTION payment_refunds(p_payment uuid, OUT refunded numeric, OUT refunds integer)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  session_companies uuid[] := NULLIF(current_setting('app.company_ids', true), '')::uuid[];
  session_branches  text   := current_setting('app.branch_ids', true);
  pay_company       uuid;
BEGIN
  IF session_companies IS NULL THEN
    RAISE EXCEPTION 'payment_refunds: no company in the session' USING ERRCODE = '42501';
  END IF;
  SELECT p.company_id INTO pay_company
    FROM payments p
   WHERE p.id = p_payment AND p.company_id = ANY (session_companies)
     AND (NULLIF(session_branches, '') IS NULL OR p.branch_id = ANY (NULLIF(session_branches, '')::uuid[]));
  IF pay_company IS NULL THEN
    RAISE EXCEPTION 'payment_refunds: the receipt or payment is outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.branch_ids', '', true);
  SELECT COALESCE(sum(l.debit + l.credit), 0), count(DISTINCT e.id)::integer INTO refunded, refunds
    FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
   WHERE e.refund_payment_id = p_payment AND e.company_id = pay_company AND l.company_id = pay_company
     AND e.status = 'posted' AND e.deleted_at IS NULL AND l.party_type IS NOT NULL;
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payment_refunds(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION payment_refunds(uuid) TO erp_app;

-- +goose Down
DROP FUNCTION payment_refunds(uuid);
