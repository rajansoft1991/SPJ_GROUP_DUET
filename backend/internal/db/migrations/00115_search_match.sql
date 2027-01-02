-- Digit queries search digit fields. Letter queries search letter fields.
-- A mixed query still matches code, name and the extra fields.
-- +goose Up
-- +goose StatementBegin
CREATE FUNCTION search_digits_only(q text) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT btrim(coalesce(q, '')) ~ '^[0-9]+$'
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION search_letters_only(q text) RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT btrim(coalesce(q, '')) <> '' AND btrim(q) !~ '[0-9]'
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION search_match(q text, code text, name text, digits text DEFAULT '', letters text DEFAULT '') RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$
  SELECT CASE
    WHEN btrim(coalesce(q, '')) = '' THEN true
    WHEN search_digits_only(q) THEN
      regexp_replace(coalesce(code, '') || coalesce(digits, ''), '[^0-9]', '', 'g') LIKE '%' || btrim(q) || '%'
    WHEN search_letters_only(q) THEN
      coalesce(name, '') ILIKE '%' || btrim(q) || '%'
      OR coalesce(letters, '') ILIKE '%' || btrim(q) || '%'
      OR regexp_replace(coalesce(code, ''), '[0-9]', '', 'g') ILIKE '%' || btrim(q) || '%'
    ELSE
      coalesce(code, '') ILIKE '%' || btrim(q) || '%'
      OR coalesce(name, '') ILIKE '%' || btrim(q) || '%'
      OR coalesce(digits, '') ILIKE '%' || btrim(q) || '%'
      OR coalesce(letters, '') ILIKE '%' || btrim(q) || '%'
  END
$$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION search_match(text, text, text, text, text);
DROP FUNCTION search_letters_only(text);
DROP FUNCTION search_digits_only(text);
