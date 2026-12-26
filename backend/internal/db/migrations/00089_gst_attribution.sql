-- +goose Up
-- DUET-FIX 07 correction (Rajan, 26 Dec 2026): a GST return is worked out from the GSTIN each
-- taxable document recorded when it was posted, at every branch of the company. The GST page runs
-- with the user's branch limit, which hides other branches' documents, yet it must know which
-- branches a GSTIN's return covers (to refuse a part of a return) and whether any document of the
-- period has no proper GSTIN (to hold the company's final files), also where such a document sits
-- at a branch the user cannot open.
--
-- gst_attribution answers that for one company of the session and one period: per recorded GSTIN
-- and branch, how many documents, and whether the GSTIN is unresolved (blank or not shaped like a
-- GSTIN). It names no document. An outward document counts at its branch on its date (a transfer
-- by the GSTIN saved as its sender, from_gstin); an inward
-- transfer at the receiving branch on its receipt date, under the destination GSTIN. Only the
-- branch limit is lifted; the company is checked and written into every query.
-- +goose StatementBegin
CREATE FUNCTION gst_attribution(p_company uuid, p_from date, p_to date)
RETURNS TABLE (reg text, branch uuid, docs integer, unresolved boolean)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  session_companies uuid[] := NULLIF(current_setting('app.company_ids', true), '')::uuid[];
  session_branches  text   := current_setting('app.branch_ids', true);
BEGIN
  IF session_companies IS NULL OR NOT (p_company = ANY (session_companies)) THEN
    RAISE EXCEPTION 'gst_attribution: the company is outside the session' USING ERRCODE = '42501';
  END IF;
  PERFORM set_config('app.branch_ids', '', true);
  RETURN QUERY
    SELECT x.g, x.b, count(*)::integer, NOT (x.g ~ '^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$')
      FROM (
        SELECT COALESCE(i.gstin, '') AS g, i.branch_id AS b FROM sales_invoices i
         WHERE i.company_id = p_company AND i.status IN ('posted','cancelled') AND i.deleted_at IS NULL AND i.invoice_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(p.gstin, ''), p.branch_id FROM purchase_bills p
         WHERE p.company_id = p_company AND p.status = 'posted' AND p.deleted_at IS NULL AND p.bill_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(s.gstin, ''), s.branch_id FROM pos_sales s
         WHERE s.company_id = p_company AND s.sale_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(r.gstin, ''), r.branch_id FROM pos_returns r
         WHERE r.company_id = p_company AND r.return_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(n.gstin, ''), n.branch_id FROM notes n
         WHERE n.company_id = p_company AND n.status IN ('posted','cancelled') AND n.deleted_at IS NULL AND n.note_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(t.from_gstin, ''), t.branch_id FROM stock_docs t
         WHERE t.company_id = p_company AND t.kind = 'transfer' AND t.supply_type = 'inter' AND t.status IN ('posted','cancelled')
           AND t.deleted_at IS NULL AND t.doc_date BETWEEN p_from AND p_to
        UNION ALL SELECT COALESCE(t.to_gstin, ''), t.to_branch_id FROM stock_docs t
         WHERE t.company_id = p_company AND t.kind = 'transfer' AND t.supply_type = 'inter' AND t.status = 'posted'
           AND t.deleted_at IS NULL AND t.received_date BETWEEN p_from AND p_to
      ) x
     GROUP BY x.g, x.b;
  PERFORM set_config('app.branch_ids', COALESCE(session_branches, ''), true);
  RETURN;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION gst_attribution(uuid, date, date) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION gst_attribution(uuid, date, date) TO erp_app;

-- +goose Down
DROP FUNCTION gst_attribution(uuid, date, date);
