-- A company may have no head office, or one open head office, never two (ORG-01, owner rule of
-- 15 December 2026). The application already refused a second one; this index makes the
-- database refuse it too, also when two requests race.
--
-- No record is changed here. If a company already has two open head offices, the migration
-- stops with their names and leaves everything as it was: the owner decides which one stays head
-- office and makes the others ordinary branches, then the server is started again.

-- +goose Up
-- +goose StatementBegin
DO $$
DECLARE
  clash text;
BEGIN
  SELECT string_agg(format('%s (%s)', c.short_name, x.names), '; ' ORDER BY c.short_name)
    INTO clash
    FROM (SELECT company_id, string_agg(code || ' ' || name, ', ' ORDER BY code) AS names
            FROM branches WHERE kind = 'head_office' AND is_active
           GROUP BY company_id HAVING count(*) > 1) x
    JOIN companies c ON c.id = x.company_id;
  IF clash IS NOT NULL THEN
    RAISE EXCEPTION 'ORG-01: these companies have more than one open head office: %. Nothing was changed. Keep one head office per company, make the others ordinary branches, then start again.', clash;
  END IF;
END
$$;
-- +goose StatementEnd

CREATE UNIQUE INDEX branches_one_active_head_office ON branches (company_id) WHERE kind = 'head_office' AND is_active;

-- +goose Down
DROP INDEX branches_one_active_head_office;
