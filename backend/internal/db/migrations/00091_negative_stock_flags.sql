-- Sales and counter sales may go below zero only when the group product, the company and the
-- branch all allow it. Missing flags and items not linked to a product stay No. Existing rows
-- keep No. D2 branch and Type exemptions stay, and they apply only after these three flags.
-- +goose Up
ALTER TABLE products ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false;
ALTER TABLE companies ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false;
ALTER TABLE branches ADD COLUMN allow_negative_stock boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE branches DROP COLUMN allow_negative_stock;
ALTER TABLE companies DROP COLUMN allow_negative_stock;
ALTER TABLE products DROP COLUMN allow_negative_stock;
