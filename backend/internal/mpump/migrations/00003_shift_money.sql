-- Moving Pump stage 3 (Rajan's prompt of 31 Dec 2026): the shift's money vouchers and their masters.
-- Transaction modes (Sales By MOP), expense heads with particulars, fleet cards (customers' and the
-- business's own), and one table of shift entries: Sales By MOP, Fleet Sale Customer, Fleet Sale Own
-- Party, Apna Card Reconcile, DSM Shortage, Shift Expenses, Credit Receipt, Payment Made and Net
-- Loading. An entry moves no stock: the fuel leaves by the tanker's Net Sale Qty lines. The branch's
-- posting accounts follow Rajan's six rules (31 Dec 2026); a preview lists what each shift will post
-- at its close (stage 4).
-- +goose Up
ALTER TABLE mpump_branches
  ADD COLUMN fleet_account_id     uuid REFERENCES accounts(id),
  ADD COLUMN own_card_account_id  uuid REFERENCES accounts(id),
  ADD COLUMN rate_diff_account_id uuid REFERENCES accounts(id),
  ADD COLUMN shortage_account_id  uuid REFERENCES accounts(id),
  ADD COLUMN excess_account_id    uuid REFERENCES accounts(id),
  ADD COLUMN flush_account_id     uuid REFERENCES accounts(id),
  ADD COLUMN tds_account_id       uuid REFERENCES accounts(id);

CREATE TABLE mpump_mops (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  name        text NOT NULL CHECK (char_length(btrim(name)) BETWEEN 1 AND 60),
  kind        text NOT NULL CHECK (kind IN ('cash', 'upi', 'card', 'fleet', 'account', 'adjustment', 'allocation')),
  source      text CHECK (source IS NULL OR source IN ('credit', 'fleet_customer', 'fleet_own', 'shortage', 'expense', 'payable', 'cash_loading')),
  account_id  uuid REFERENCES accounts(id),
  receipt     boolean NOT NULL DEFAULT false,
  payment     boolean NOT NULL DEFAULT false,
  active      boolean NOT NULL DEFAULT true,
  sort        int NOT NULL DEFAULT 0,
  updated_by  uuid REFERENCES users(id),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (company_id, id),
  CHECK ((kind = 'allocation') = (source IS NOT NULL)),
  CHECK (kind NOT IN ('allocation', 'adjustment') OR (NOT receipt AND NOT payment)),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX mpump_mops_name_key ON mpump_mops (branch_id, lower(name));

CREATE TABLE mpump_expense_items (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  head        text NOT NULL CHECK (char_length(btrim(head)) BETWEEN 1 AND 60),
  particular  text NOT NULL CHECK (char_length(btrim(particular)) BETWEEN 1 AND 80),
  account_id  uuid REFERENCES accounts(id),
  active      boolean NOT NULL DEFAULT true,
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX mpump_expense_items_key ON mpump_expense_items (branch_id, lower(head), lower(particular));

CREATE TABLE mpump_fleet_cards (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id  uuid NOT NULL REFERENCES companies(id),
  branch_id   uuid NOT NULL,
  card_no     text NOT NULL CHECK (char_length(btrim(card_no)) BETWEEN 1 AND 20),
  card_name   text NOT NULL CHECK (char_length(btrim(card_name)) BETWEEN 1 AND 50),
  own         boolean NOT NULL DEFAULT false,
  customer_id uuid REFERENCES customers(id),
  active      boolean NOT NULL DEFAULT true,
  UNIQUE (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id)
);
CREATE UNIQUE INDEX mpump_fleet_cards_key ON mpump_fleet_cards (branch_id, upper(card_no));

CREATE TABLE mpump_entries (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  company_id      uuid NOT NULL,
  branch_id       uuid NOT NULL,
  shift_id        uuid NOT NULL,
  kind            text NOT NULL CHECK (kind IN ('mop', 'fleet_customer', 'fleet_own', 'apna', 'dsm_shortage', 'expense', 'credit_receipt', 'payment', 'net_loading')),
  amount          numeric(14,2) NOT NULL CHECK (amount > 0),
  mop_id          uuid,
  card_id         uuid,
  card_no         text CHECK (card_no IS NULL OR char_length(btrim(card_no)) BETWEEN 1 AND 20),
  card_name       text CHECK (card_name IS NULL OR char_length(btrim(card_name)) BETWEEN 1 AND 50),
  vehicle_no      text CHECK (vehicle_no IS NULL OR char_length(btrim(vehicle_no)) BETWEEN 1 AND 15),
  item_id         uuid REFERENCES items(id),
  rate_type       text CHECK (rate_type IS NULL OR rate_type IN ('day', 'up', 'down', 'manual')),
  rate            numeric(14,2),
  qty             numeric(14,3),
  category        text CHECK (category IS NULL OR category IN ('customer', 'mode', 'day_manager', 'supervisor', 'dsm', 'driver', 'employee')),
  customer_id     uuid REFERENCES customers(id),
  employee_id     uuid REFERENCES employees(id),
  party_mop_id    uuid,
  expense_item_id uuid,
  source_entry_id uuid,
  delivery_line_id uuid,
  challan         text CHECK (challan IS NULL OR char_length(challan) <= 50),
  remarks         text CHECK (remarks IS NULL OR char_length(remarks) <= 250),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'cancelled')),
  cancel_reason   text CHECK (cancel_reason IS NULL OR char_length(btrim(cancel_reason)) BETWEEN 3 AND 250),
  created_by      uuid REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  cancelled_by    uuid REFERENCES users(id),
  cancelled_at    timestamptz,
  UNIQUE (company_id, id),
  FOREIGN KEY (company_id, shift_id) REFERENCES mpump_shifts (company_id, id),
  FOREIGN KEY (company_id, mop_id) REFERENCES mpump_mops (company_id, id),
  FOREIGN KEY (company_id, party_mop_id) REFERENCES mpump_mops (company_id, id),
  FOREIGN KEY (company_id, card_id) REFERENCES mpump_fleet_cards (company_id, id),
  FOREIGN KEY (company_id, expense_item_id) REFERENCES mpump_expense_items (company_id, id),
  FOREIGN KEY (company_id, source_entry_id) REFERENCES mpump_entries (company_id, id),
  FOREIGN KEY (company_id, delivery_line_id) REFERENCES mpump_lines (company_id, id),
  FOREIGN KEY (branch_id, company_id) REFERENCES branches (id, company_id),
  CHECK ((status = 'cancelled') = (cancel_reason IS NOT NULL)),
  CHECK (kind NOT IN ('mop', 'credit_receipt', 'payment', 'net_loading') OR mop_id IS NOT NULL),
  CHECK (kind NOT IN ('fleet_customer', 'fleet_own', 'net_loading') OR (card_no IS NOT NULL AND card_name IS NOT NULL)),
  CHECK (kind NOT IN ('fleet_customer', 'fleet_own', 'apna') OR (vehicle_no IS NOT NULL AND item_id IS NOT NULL AND rate_type IS NOT NULL AND rate > 0 AND qty > 0)),
  CHECK (kind NOT IN ('apna', 'dsm_shortage', 'credit_receipt', 'payment') OR category IS NOT NULL),
  CHECK (kind <> 'apna' OR source_entry_id IS NOT NULL),
  CHECK (kind <> 'expense' OR expense_item_id IS NOT NULL),
  CHECK (category IS NULL OR (category = 'customer') = (customer_id IS NOT NULL)),
  CHECK (category IS NULL OR (category = 'mode') = (party_mop_id IS NOT NULL)),
  CHECK (category IS NULL OR (category IN ('customer', 'mode')) = (employee_id IS NULL))
);
CREATE INDEX mpump_entries_shift ON mpump_entries (shift_id, kind);

-- +goose StatementBegin
DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['mpump_mops', 'mpump_expense_items', 'mpump_fleet_cards', 'mpump_entries'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format($p$CREATE POLICY company_isolation ON %I
      USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
      WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))$p$, t);
    EXECUTE format('GRANT SELECT, INSERT, UPDATE, DELETE ON %I TO erp_app', t);
    EXECUTE format($p$CREATE POLICY branch_limit ON %I AS RESTRICTIVE
      USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]))$p$, t);
  END LOOP;
END $$;
-- +goose StatementEnd

-- +goose Down
DROP TABLE mpump_entries, mpump_fleet_cards, mpump_expense_items, mpump_mops;
ALTER TABLE mpump_branches DROP COLUMN fleet_account_id, DROP COLUMN own_card_account_id, DROP COLUMN rate_diff_account_id, DROP COLUMN shortage_account_id,
  DROP COLUMN excess_account_id, DROP COLUMN flush_account_id, DROP COLUMN tds_account_id;
