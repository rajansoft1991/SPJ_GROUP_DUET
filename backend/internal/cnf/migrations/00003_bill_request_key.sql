-- +goose Up
-- CNF-10: a fee bill remembers the request that posted it, so an unanswered Post can be settled by
-- asking the server for that very request: posted (with its invoice) or not posted. Older bills have
-- none. One request posts one bill.
ALTER TABLE cnf_bills ADD COLUMN request_key uuid;
CREATE UNIQUE INDEX cnf_bills_request_key ON cnf_bills (company_id, request_key) WHERE request_key IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS cnf_bills_request_key;
ALTER TABLE cnf_bills DROP COLUMN IF EXISTS request_key;
