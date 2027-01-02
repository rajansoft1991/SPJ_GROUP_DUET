-- CNF-13: a Post request is bound to the preview it was made from. The bill keeps that preview's
-- token and a fingerprint of the request (branch, principal, dates, token), so the same request key
-- sent with another preview is refused as a conflict instead of answering the first bill, and a status
-- check can say what that request posted. Bills made before this migration keep both empty and are
-- answered as before. Forward only; nothing is rewritten.

-- +goose Up
ALTER TABLE cnf_bills ADD COLUMN preview_token text, ADD COLUMN payload_hash text;

-- +goose Down
ALTER TABLE cnf_bills DROP COLUMN IF EXISTS payload_hash, DROP COLUMN IF EXISTS preview_token;
