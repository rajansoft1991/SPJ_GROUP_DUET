-- +goose Up
-- Rack Movement party pickers read a party's code, PAN, mobile, email and place from the group's Party
-- master (Rajan, 29 Dec): an H&T party may point to one approved group Party. Nothing is copied: the
-- picker reads the Party, its current address (State, District, Block, PIN from the geography
-- catalogue) and its main contact as they stand. A challan keeps the name and address it saved.
ALTER TABLE handling_parties ADD COLUMN party_id uuid REFERENCES parties(id);
-- One H&T party per group Party in a company, so a picker never shows the same firm twice.
CREATE UNIQUE INDEX handling_parties_party_key ON handling_parties (company_id, party_id) WHERE party_id IS NOT NULL;

-- +goose Down
DROP INDEX handling_parties_party_key;
ALTER TABLE handling_parties DROP COLUMN party_id;
