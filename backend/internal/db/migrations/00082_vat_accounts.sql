-- +goose Up
-- 25 December 2026: Rajan. Documents dated before 1 July 2017 are VAT (CST across states).
-- GST applies from that day. Existing companies get the VAT and CST accounts postings use.
CREATE TABLE vat_regime (
  started_on date PRIMARY KEY
);
INSERT INTO vat_regime (started_on) VALUES (DATE '2017-07-01');

INSERT INTO accounts (id, company_id, code, name, group_code, nature, system_key)
SELECT gen_random_uuid(), c.id, v.code, v.name, v.group_code, v.nature, v.system_key
  FROM companies c
  CROSS JOIN (VALUES
    ('1403', 'Input VAT', 'tax_assets', 'asset', 'input_vat'),
    ('1404', 'Input CST', 'tax_assets', 'asset', 'input_cst'),
    ('2203', 'Output VAT', 'tax_liabilities', 'liability', 'output_vat'),
    ('2204', 'Output CST', 'tax_liabilities', 'liability', 'output_cst')
  ) AS v(code, name, group_code, nature, system_key)
 WHERE NOT EXISTS (
   SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.system_key = v.system_key
 )
   AND NOT EXISTS (
   SELECT 1 FROM accounts a WHERE a.company_id = c.id AND a.code = v.code
 );

-- +goose Down
DROP TABLE vat_regime;
DELETE FROM accounts
 WHERE system_key IN ('input_vat', 'input_cst', 'output_vat', 'output_cst')
   AND NOT EXISTS (SELECT 1 FROM journal_lines l WHERE l.account_id = accounts.id);
