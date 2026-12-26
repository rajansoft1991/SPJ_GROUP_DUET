-- +goose Up
-- Party creates before group_request_keys were saved on the company. A retry after that upgrade
-- must see those keys for every company of the same group. Row policy still hides another
-- company's request_keys from the session, so this read is a definer function limited to the
-- session's group. It writes nothing.
-- +goose StatementBegin
CREATE FUNCTION party_legacy_request_keys(p_group uuid, p_key uuid)
RETURNS TABLE (company_id uuid, payload_hash text, result text)
LANGUAGE plpgsql SECURITY DEFINER SET search_path = public AS $$
DECLARE
  session_companies uuid[] := NULLIF(current_setting('app.company_ids', true), '')::uuid[];
BEGIN
  IF session_companies IS NULL OR NOT EXISTS (
       SELECT 1 FROM companies c WHERE c.id = ANY (session_companies) AND c.group_id = p_group) THEN
    RAISE EXCEPTION 'party_legacy_request_keys: the group is outside the session' USING ERRCODE = '42501';
  END IF;
  RETURN QUERY
    SELECT k.company_id, k.payload_hash, COALESCE(k.result, '')
      FROM request_keys k
      JOIN companies c ON c.id = k.company_id
     WHERE c.group_id = p_group AND k.key = p_key;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION party_legacy_request_keys(uuid, uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION party_legacy_request_keys(uuid, uuid) TO erp_app;

-- +goose Down
DROP FUNCTION party_legacy_request_keys(uuid, uuid);
