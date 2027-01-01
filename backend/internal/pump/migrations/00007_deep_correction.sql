-- Fixed Pump deep correction (Rajan's review of 31 Dec 2026). Forward only.
--
--   * Net Loading: the TDS the oil company keeps back from a fleet sale before crediting the pump's
--     ledger, as a percent of the gross (Rajan: 0.10%). A branch may set another percent; the shift
--     shows each fleet sale's gross, the TDS, the credit expected and the credit the oil company
--     confirmed, and what is still pending. Nothing posts from it: settlement stays the fleet card
--     settlement against the clearing account.

-- +goose Up
ALTER TABLE pump_branches ADD COLUMN net_loading_tds numeric(5,3) NOT NULL DEFAULT 0.100 CHECK (net_loading_tds BETWEEN 0 AND 10);

-- +goose Down
ALTER TABLE pump_branches DROP COLUMN IF EXISTS net_loading_tds;
