-- +goose Up
-- 00123 left a company without TDS receivable when code 1410 was already used.
-- Keep that existing account. Give the company a usable TDS receivable on 1410-S.
INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
SELECT gen_random_uuid(), c.id,
       CASE WHEN EXISTS (SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.code = '1410')
            THEN '1410-S' ELSE '1410' END,
       'TDS receivable', 'tax_assets', 'asset', 'tds_receivable'
  FROM companies c
 WHERE NOT EXISTS (SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.system_key = 'tds_receivable')
   AND NOT EXISTS (
     SELECT 1 FROM accounts a
      WHERE a.company_id = c.id
        AND a.code = CASE WHEN EXISTS (SELECT 1 FROM accounts x WHERE x.company_id = c.id AND x.code = '1410')
                          THEN '1410-S' ELSE '1410' END
   );

-- +goose StatementBegin
CREATE FUNCTION tds_receivable_ready() RETURNS boolean
LANGUAGE sql IMMUTABLE AS $$ SELECT true $$;
-- +goose StatementEnd

-- +goose Down
DROP FUNCTION IF EXISTS tds_receivable_ready();
DELETE FROM accounts
 WHERE system_key = 'tds_receivable' AND code = '1410-S'
   AND NOT EXISTS (SELECT 1 FROM journal_lines l WHERE l.account_id = accounts.id);
