-- Fixed Pump FP-26 (Rajan's Round 5 review, 2 Jan 2027). A salesman's cash handover is saved with
-- the request that sent it. An exact retry of that request (its answer lost) returns what it saved,
-- or says a newer handover has replaced it, and never writes again. A deliberate correction names
-- the handover it replaces. Forward only; earlier handovers have no request and stay as they are.

-- +goose Up
CREATE TABLE pump_handover_requests (
  company_id   uuid NOT NULL REFERENCES companies(id),
  shift_id     uuid NOT NULL,
  request_key  uuid NOT NULL,
  handover_id  uuid NOT NULL,
  salesman     text NOT NULL,
  amount       numeric(14,2) NOT NULL,
  counted      numeric(14,2) NOT NULL,
  note         text,
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (shift_id, request_key),
  FOREIGN KEY (company_id, shift_id) REFERENCES pump_shifts (company_id, id) ON DELETE CASCADE
);
ALTER TABLE pump_handover_requests ENABLE ROW LEVEL SECURITY;
ALTER TABLE pump_handover_requests FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON pump_handover_requests
  USING      (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT, INSERT ON pump_handover_requests TO erp_app;

-- +goose Down
DROP TABLE pump_handover_requests;
