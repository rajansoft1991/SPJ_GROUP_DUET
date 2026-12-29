-- +goose Up
-- An issued Delivery Challan keeps its number for good (Rajan, 29 Dec): cancelled, it stays in the register
-- and counts for nothing; the application role may never delete one, so a number is never freed for reuse.
-- Its own forward step, so installations already at 00006 take it on upgrade.
REVOKE DELETE ON handling_challans FROM erp_app;

-- +goose Down
GRANT DELETE ON handling_challans TO erp_app;
