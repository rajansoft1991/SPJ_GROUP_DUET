-- +goose Up
-- GST e-way bills. Goods moved by road, rail, air or ship need an e-way bill from the E-Way Bill
-- portal when the consignment is worth more than the limit (₹50,000 by default), whether sold on a
-- sales invoice or sent to another branch on a stock transfer. The portal answers with a 12-digit
-- e-way bill number and how long it is valid, which depends on the distance. Part A is the
-- document and the parties; Part B is the vehicle, which can change on the way.
--
-- ewaybill_settings holds each company's choice, like einvoice_settings: on or off, the value
-- limit, and sandbox or live through a GST Suvidha Provider. Passwords and client secrets come from
-- the server's environment, never from here.
--
-- ewaybills keeps every e-way bill made for a document, newest last: a cancelled one stays as
-- history, and a document can get a new one after a cancellation. At most one stands at a time.

CREATE TABLE ewaybill_settings (
  company_id      uuid PRIMARY KEY REFERENCES companies(id),
  enabled         boolean NOT NULL DEFAULT false,
  threshold       numeric(18,2) NOT NULL DEFAULT 50000 CHECK (threshold >= 0),
  mode            text NOT NULL DEFAULT 'sandbox' CHECK (mode IN ('sandbox', 'live')),
  provider        text NOT NULL DEFAULT '',
  api_url         text NOT NULL DEFAULT '',
  client_id       text NOT NULL DEFAULT '',
  username        text NOT NULL DEFAULT '',
  updated_by      uuid REFERENCES users(id),
  updated_at      timestamptz
);

CREATE TABLE ewaybills (
  id              uuid PRIMARY KEY,
  company_id      uuid NOT NULL REFERENCES companies(id),
  branch_id       uuid NOT NULL REFERENCES branches(id),  -- where the goods leave from
  doc_type        text NOT NULL CHECK (doc_type IN ('sales.invoice', 'inventory.stock_transfer')),
  doc_id          uuid NOT NULL,
  doc_no          text NOT NULL,
  doc_date        date NOT NULL,
  status          text NOT NULL CHECK (status IN ('generated', 'failed', 'cancelled')),
  mode            text NOT NULL CHECK (mode IN ('sandbox', 'live')),
  ewb_no          text,                       -- 12 digits
  ewb_at          timestamptz,
  valid_upto      timestamptz,                -- empty until a vehicle is given (Part B)
  distance_km     integer NOT NULL CHECK (distance_km BETWEEN 0 AND 4000),
  trans_mode      text NOT NULL CHECK (trans_mode IN ('1', '2', '3', '4')),  -- road, rail, air, ship
  vehicle_no      text,
  vehicle_type    text CHECK (vehicle_type IN ('R', 'O')),  -- regular or over-dimensional cargo
  transporter_id  text,
  transporter_name text,
  trans_doc_no    text,
  trans_doc_date  date,
  payload         jsonb NOT NULL,             -- the JSON sent, in the portal's schema
  vehicles        jsonb NOT NULL DEFAULT '[]', -- each Part B update: vehicle, reason, when, by whom
  error           text,
  cancel_reason   text CHECK (cancel_reason IN ('1', '2', '3', '4')),
  cancel_remark   text,
  cancelled_at    timestamptz,
  cancelled_by    uuid REFERENCES users(id),
  created_by      uuid NOT NULL REFERENCES users(id),
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz
);
CREATE INDEX ON ewaybills (company_id, doc_type, doc_id, created_at);
CREATE INDEX ON ewaybills (company_id, status, doc_date DESC);
CREATE UNIQUE INDEX ON ewaybills (company_id, doc_type, doc_id) WHERE status = 'generated';
CREATE UNIQUE INDEX ON ewaybills (company_id, ewb_no) WHERE ewb_no IS NOT NULL;

ALTER TABLE ewaybill_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE ewaybill_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON ewaybill_settings
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));

ALTER TABLE ewaybills ENABLE ROW LEVEL SECURITY;
ALTER TABLE ewaybills FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON ewaybills
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
CREATE POLICY branch_limit ON ewaybills AS RESTRICTIVE
  USING (NULLIF(current_setting('app.branch_ids', true), '') IS NULL
         OR branch_id = ANY (NULLIF(current_setting('app.branch_ids', true), '')::uuid[]));

GRANT SELECT, INSERT, UPDATE, DELETE ON ewaybill_settings, ewaybills TO erp_app;

-- +goose Down
DROP TABLE ewaybills;
DROP TABLE ewaybill_settings;
