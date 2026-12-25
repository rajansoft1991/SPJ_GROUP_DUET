-- +goose Up
-- 25 December 2026: Rajan. No cut-over date. Issued numbers on a four-character branch
-- are rewritten to the 16-character format. The old number stays in voucher_number_rewrites
-- so a printed or filed reference can still be found. A branch whose code is not four
-- characters, and company-common CO, keep the number already issued.
-- Filed GST snapshots are not edited.

CREATE TABLE voucher_number_rewrites (
  company_id uuid NOT NULL REFERENCES companies(id),
  old_no     text NOT NULL,
  new_no     text NOT NULL,
  PRIMARY KEY (company_id, old_no),
  UNIQUE (company_id, new_no)
);
CREATE INDEX voucher_number_rewrites_new ON voucher_number_rewrites (company_id, new_no);
ALTER TABLE voucher_number_rewrites ENABLE ROW LEVEL SECURITY;
ALTER TABLE voucher_number_rewrites FORCE ROW LEVEL SECURITY;
CREATE POLICY company_isolation ON voucher_number_rewrites
  USING (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]))
  WITH CHECK (company_id = ANY (NULLIF(current_setting('app.company_ids', true), '')::uuid[]));
GRANT SELECT ON voucher_number_rewrites TO erp_app;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION rewrite_voucher_no(old text) RETURNS text LANGUAGE plpgsql IMMUTABLE AS $$
DECLARE
  m text[];
  typ text;
  serial int;
BEGIN
  IF old IS NULL OR old = '' THEN
    RETURN old;
  END IF;
  old := upper(btrim(old));
  IF old ~ '^[A-Z0-9]{4}[A-Z]{2}[0-9]{10}$' THEN
    RETURN old;
  END IF;
  m := regexp_match(old, '^([A-Z0-9]{4})/([0-9]{4})/([0-9]+)$');
  IF m IS NOT NULL THEN
    typ := 'SI';
  ELSE
    m := regexp_match(old, '^([A-Z0-9]{4})/([CRS])([0-9]{4})/([0-9]+)$');
    IF m IS NOT NULL THEN
      typ := CASE m[2] WHEN 'C' THEN 'PS' WHEN 'R' THEN 'PR' ELSE 'SE' END;
      serial := m[4]::int;
      IF serial < 1 OR serial > 999999 THEN
        RETURN old;
      END IF;
      RETURN m[1] || typ || m[3] || lpad(serial::text, 6, '0');
    END IF;
    m := regexp_match(old, '^([A-Z0-9]{4})/YE/([0-9]{4})$');
    IF m IS NOT NULL THEN
      RETURN m[1] || 'YE' || m[2] || '000001';
    END IF;
    m := regexp_match(old, '^([A-Z0-9]{4})/([A-Z]{2,3})/([0-9]{4})/([0-9]+)$');
    IF m IS NULL THEN
      RETURN old;
    END IF;
    typ := CASE m[2]
      WHEN 'PB' THEN 'PI' WHEN 'GRN' THEN 'GR' WHEN 'PRD' THEN 'PD' WHEN 'PAY' THEN 'PL'
      WHEN 'RV' THEN 'RC' WHEN 'PV' THEN 'PY'
      WHEN 'CN' THEN 'CN' WHEN 'DN' THEN 'DN' WHEN 'ST' THEN 'ST' WHEN 'TI' THEN 'TI'
      WHEN 'SA' THEN 'SA' WHEN 'QT' THEN 'QT' WHEN 'SO' THEN 'SO' WHEN 'PO' THEN 'PO'
      WHEN 'JV' THEN 'JV' WHEN 'CT' THEN 'CT' WHEN 'RF' THEN 'RF'
      ELSE NULL END;
    IF typ IS NULL THEN
      RETURN old;
    END IF;
    serial := m[4]::int;
    IF serial < 1 OR serial > 999999 THEN
      RETURN old;
    END IF;
    RETURN m[1] || typ || m[3] || lpad(serial::text, 6, '0');
  END IF;
  serial := m[3]::int;
  IF serial < 1 OR serial > 999999 THEN
    RETURN old;
  END IF;
  RETURN m[1] || typ || m[2] || lpad(serial::text, 6, '0');
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  r record;
  neu text;
BEGIN
  -- Migration owner bypasses row security and posted-document triggers for this rewrite only.
  PERFORM set_config('row_security', 'off', true);

  ALTER TABLE sales_invoices DISABLE TRIGGER USER;
  ALTER TABLE purchase_bills DISABLE TRIGGER USER;
  ALTER TABLE notes DISABLE TRIGGER USER;
  ALTER TABLE payments DISABLE TRIGGER USER;
  ALTER TABLE journal_entries DISABLE TRIGGER USER;
  ALTER TABLE stock_docs DISABLE TRIGGER USER;
  ALTER TABLE pos_sales DISABLE TRIGGER USER;
  ALTER TABLE pos_returns DISABLE TRIGGER USER;
  ALTER TABLE pos_sessions DISABLE TRIGGER USER;
  ALTER TABLE orders DISABLE TRIGGER USER;
  ALTER TABLE goods_receipts DISABLE TRIGGER USER;
  ALTER TABLE production_orders DISABLE TRIGGER USER;
  ALTER TABLE payroll_runs DISABLE TRIGGER USER;
  ALTER TABLE stock_moves DISABLE TRIGGER USER;
  ALTER TABLE einvoices DISABLE TRIGGER USER;
  ALTER TABLE ewaybills DISABLE TRIGGER USER;

  FOR r IN
    SELECT company_id, invoice_no AS old_no FROM sales_invoices WHERE invoice_no IS NOT NULL
    UNION SELECT company_id, bill_no FROM purchase_bills WHERE bill_no IS NOT NULL
    UNION SELECT company_id, note_no FROM notes WHERE note_no IS NOT NULL
    UNION SELECT company_id, payment_no FROM payments WHERE payment_no IS NOT NULL
    UNION SELECT company_id, entry_no FROM journal_entries WHERE entry_no IS NOT NULL
    UNION SELECT company_id, doc_no FROM stock_docs WHERE doc_no IS NOT NULL
    UNION SELECT company_id, sale_no FROM pos_sales
    UNION SELECT company_id, return_no FROM pos_returns
    UNION SELECT company_id, session_no FROM pos_sessions
    UNION SELECT company_id, order_no FROM orders WHERE order_no IS NOT NULL
    UNION SELECT company_id, receipt_no FROM goods_receipts WHERE receipt_no IS NOT NULL
    UNION SELECT company_id, order_no FROM production_orders WHERE order_no IS NOT NULL
    UNION SELECT company_id, run_no FROM payroll_runs WHERE run_no IS NOT NULL
  LOOP
    neu := rewrite_voucher_no(r.old_no);
    IF neu IS DISTINCT FROM r.old_no THEN
      INSERT INTO voucher_number_rewrites (company_id, old_no, new_no)
      VALUES (r.company_id, r.old_no, neu)
      ON CONFLICT DO NOTHING;
    END IF;
  END LOOP;

  IF EXISTS (
    SELECT 1 FROM voucher_number_rewrites a
    JOIN voucher_number_rewrites b ON a.company_id = b.company_id AND a.new_no = b.new_no AND a.old_no <> b.old_no
  ) THEN
    RAISE EXCEPTION 'voucher rewrite would collide';
  END IF;

  UPDATE sales_invoices i SET invoice_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.invoice_no = w.old_no;
  UPDATE purchase_bills i SET bill_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.bill_no = w.old_no;
  UPDATE notes i SET note_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.note_no = w.old_no;
  UPDATE payments i SET payment_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.payment_no = w.old_no;
  UPDATE journal_entries i SET entry_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.entry_no = w.old_no;
  UPDATE stock_docs i SET doc_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.old_no;
  UPDATE stock_moves i SET doc_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.old_no;
  UPDATE pos_sales i SET sale_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.sale_no = w.old_no;
  UPDATE pos_returns i SET return_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.return_no = w.old_no;
  UPDATE pos_sessions i SET session_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.session_no = w.old_no;
  UPDATE orders i SET order_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.order_no = w.old_no;
  UPDATE goods_receipts i SET receipt_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.receipt_no = w.old_no;
  UPDATE production_orders i SET order_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.order_no = w.old_no;
  UPDATE payroll_runs i SET run_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.run_no = w.old_no;
  UPDATE einvoices i SET doc_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.old_no;
  UPDATE ewaybills i SET doc_no = w.new_no
    FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.old_no;

  ALTER TABLE sales_invoices ENABLE TRIGGER USER;
  ALTER TABLE purchase_bills ENABLE TRIGGER USER;
  ALTER TABLE notes ENABLE TRIGGER USER;
  ALTER TABLE payments ENABLE TRIGGER USER;
  ALTER TABLE journal_entries ENABLE TRIGGER USER;
  ALTER TABLE stock_docs ENABLE TRIGGER USER;
  ALTER TABLE pos_sales ENABLE TRIGGER USER;
  ALTER TABLE pos_returns ENABLE TRIGGER USER;
  ALTER TABLE pos_sessions ENABLE TRIGGER USER;
  ALTER TABLE orders ENABLE TRIGGER USER;
  ALTER TABLE goods_receipts ENABLE TRIGGER USER;
  ALTER TABLE production_orders ENABLE TRIGGER USER;
  ALTER TABLE payroll_runs ENABLE TRIGGER USER;
  ALTER TABLE stock_moves ENABLE TRIGGER USER;
  ALTER TABLE einvoices ENABLE TRIGGER USER;
  ALTER TABLE ewaybills ENABLE TRIGGER USER;
END
$$;
-- +goose StatementEnd

-- +goose Down
UPDATE sales_invoices i SET invoice_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.invoice_no = w.new_no;
UPDATE purchase_bills i SET bill_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.bill_no = w.new_no;
UPDATE notes i SET note_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.note_no = w.new_no;
UPDATE payments i SET payment_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.payment_no = w.new_no;
UPDATE journal_entries i SET entry_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.entry_no = w.new_no;
UPDATE stock_docs i SET doc_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.new_no;
UPDATE stock_moves i SET doc_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.new_no;
UPDATE pos_sales i SET sale_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.sale_no = w.new_no;
UPDATE pos_returns i SET return_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.return_no = w.new_no;
UPDATE pos_sessions i SET session_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.session_no = w.new_no;
UPDATE orders i SET order_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.order_no = w.new_no;
UPDATE goods_receipts i SET receipt_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.receipt_no = w.new_no;
UPDATE production_orders i SET order_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.order_no = w.new_no;
UPDATE payroll_runs i SET run_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.run_no = w.new_no;
UPDATE einvoices i SET doc_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.new_no;
UPDATE ewaybills i SET doc_no = w.old_no FROM voucher_number_rewrites w WHERE i.company_id = w.company_id AND i.doc_no = w.new_no;
DROP FUNCTION rewrite_voucher_no(text);
DROP TABLE voucher_number_rewrites;
