-- +goose Up
-- DUET-FIX 03 correction (Rajan, 26 Dec 2026): what approved refund vouchers have paid back of a
-- receipt or payment counts every such refund, at any branch of the company, also for a user whose
-- branch rights hide that refund. journal_entries and journal_lines are limited by branch, so the
-- sum runs here with the branch limit lifted for this one query; the company limit stays. It
-- answers only an amount and a count, never which refunds or where.
-- +goose StatementBegin
CREATE FUNCTION payment_refunds(p_payment uuid, OUT refunded numeric, OUT refunds integer)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE session_branches text := current_setting('app.branch_ids', true);
BEGIN
  PERFORM set_config('app.branch_ids', '', true);
  SELECT COALESCE(sum(l.debit + l.credit), 0), count(DISTINCT e.id)::integer INTO refunded, refunds
    FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
   WHERE e.refund_payment_id = p_payment AND e.status = 'posted' AND e.deleted_at IS NULL AND l.party_type IS NOT NULL;
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION payment_refunds(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION payment_refunds(uuid) TO erp_app;

-- +goose Down
DROP FUNCTION payment_refunds(uuid);
