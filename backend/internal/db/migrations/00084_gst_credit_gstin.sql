-- +goose Up
-- Opening GST credit stays on the existing state row. A later row can name one GSTIN
-- when a state has more than one registration. Existing rows keep gstin ''.
ALTER TABLE gst_credit_opening ADD COLUMN gstin text NOT NULL DEFAULT '';
ALTER TABLE gst_credit_opening DROP CONSTRAINT gst_credit_opening_pkey;
ALTER TABLE gst_credit_opening ADD PRIMARY KEY (company_id, state_code, gstin);

-- +goose Down
DELETE FROM gst_credit_opening WHERE gstin <> '';
ALTER TABLE gst_credit_opening DROP CONSTRAINT gst_credit_opening_pkey;
ALTER TABLE gst_credit_opening DROP COLUMN gstin;
ALTER TABLE gst_credit_opening ADD PRIMARY KEY (company_id, state_code);
