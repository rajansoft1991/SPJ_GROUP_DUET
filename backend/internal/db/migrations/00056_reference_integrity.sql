-- Group 02. Company, branch, party, voucher, header and line references must agree.
-- A transfer may use both its sending branch and its receiving branch; both belong to
-- the same company. Customers and suppliers stay company-specific links. A receipt
-- settles only a sales invoice of the same company, customer and branch. A supplier
-- payment settles only a purchase bill of the same company, supplier and branch.
-- The check is the final transaction state, so a multi-step rewrite may disagree
-- until commit. An allocation is judged by the row that still exists, not by a
-- version that a later statement replaced. Removing or rekeying an allocated
-- sales invoice or purchase bill is refused, and the allocations stay. This migration does not create a group
-- Party and does not rewrite existing rows. It stops if any existing row already
-- disagrees.

-- +goose Up
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_branch_ok(company uuid, branch uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT branch IS NULL OR EXISTS (SELECT 1 FROM branches b WHERE b.id = branch AND b.company_id = company)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_party_ok(company uuid, kind text, party uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT party IS NULL OR CASE kind
    WHEN 'customer' THEN EXISTS (SELECT 1 FROM customers c WHERE c.id = party AND c.company_id = company)
    WHEN 'supplier' THEN EXISTS (SELECT 1 FROM suppliers s WHERE s.id = party AND s.company_id = company)
    ELSE false
  END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_item_ok(company uuid, item uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT item IS NULL OR EXISTS (SELECT 1 FROM items i WHERE i.id = item AND i.company_id = company)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_account_ok(company uuid, account uuid) RETURNS boolean LANGUAGE sql STABLE AS $$
  SELECT account IS NULL OR EXISTS (SELECT 1 FROM accounts a WHERE a.id = account AND a.company_id = company)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_allocation_problem(payment uuid, company uuid, doc_type text, doc_id uuid)
RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  kind text;
  party uuid;
  branch uuid;
  pay_company uuid;
  doc_company uuid;
  doc_party uuid;
  doc_branch uuid;
BEGIN
  SELECT p.kind, p.party_id, p.branch_id, p.company_id
    INTO kind, party, branch, pay_company
    FROM payments p WHERE p.id = payment;
  IF pay_company IS NULL OR company IS DISTINCT FROM pay_company THEN
    RETURN 'payment_allocations company';
  END IF;
  IF doc_type = 'sales.invoice' THEN
    IF kind IS DISTINCT FROM 'receipt' THEN
      RETURN 'payment_allocations kind';
    END IF;
    SELECT i.company_id, i.customer_id, i.branch_id
      INTO doc_company, doc_party, doc_branch
      FROM sales_invoices i WHERE i.id = doc_id;
    IF doc_company IS NULL OR doc_company IS DISTINCT FROM company THEN
      RETURN 'payment_allocations invoice';
    END IF;
  ELSIF doc_type = 'purchase.bill' THEN
    IF kind IS DISTINCT FROM 'payment' THEN
      RETURN 'payment_allocations kind';
    END IF;
    SELECT b.company_id, b.supplier_id, b.branch_id
      INTO doc_company, doc_party, doc_branch
      FROM purchase_bills b WHERE b.id = doc_id;
    IF doc_company IS NULL OR doc_company IS DISTINCT FROM company THEN
      RETURN 'payment_allocations bill';
    END IF;
  ELSE
    RETURN 'payment_allocations kind';
  END IF;
  IF doc_party IS DISTINCT FROM party THEN
    RETURN 'payment_allocations party';
  END IF;
  IF doc_branch IS DISTINCT FROM branch THEN
    RETURN 'payment_allocations branch';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION lock_allocation_sides(payment uuid, doc_type text, doc_id uuid) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  -- Payment first, then the document. FOR NO KEY UPDATE waits for a concurrent
  -- parent edit and does not block the foreign-key share lock.
  PERFORM 1 FROM payments WHERE id = payment FOR NO KEY UPDATE;
  IF doc_type = 'sales.invoice' THEN
    PERFORM 1 FROM sales_invoices WHERE id = doc_id FOR NO KEY UPDATE;
  ELSIF doc_type = 'purchase.bill' THEN
    PERFORM 1 FROM purchase_bills WHERE id = doc_id FOR NO KEY UPDATE;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_problems() RETURNS TABLE(problem text) LANGUAGE sql STABLE AS $$
  SELECT 'sales_invoices branch' FROM sales_invoices d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'sales_invoices customer' FROM sales_invoices d WHERE NOT reference_party_ok(d.company_id, 'customer', d.customer_id)
  UNION ALL SELECT 'sales_invoice_lines company' FROM sales_invoice_lines l JOIN sales_invoices d ON d.id = l.invoice_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'sales_invoice_lines item' FROM sales_invoice_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'purchase_bills branch' FROM purchase_bills d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'purchase_bills supplier' FROM purchase_bills d WHERE NOT reference_party_ok(d.company_id, 'supplier', d.supplier_id)
  UNION ALL SELECT 'purchase_bills receipt' FROM purchase_bills d WHERE d.receipt_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM goods_receipts r WHERE r.id = d.receipt_id AND r.company_id = d.company_id)
  UNION ALL SELECT 'purchase_bill_lines company' FROM purchase_bill_lines l JOIN purchase_bills d ON d.id = l.bill_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'purchase_bill_lines item' FROM purchase_bill_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'stock_docs branch' FROM stock_docs d WHERE NOT reference_branch_ok(d.company_id, d.branch_id) OR NOT reference_branch_ok(d.company_id, d.to_branch_id)
  UNION ALL SELECT 'stock_doc_lines company' FROM stock_doc_lines l JOIN stock_docs d ON d.id = l.doc_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'stock_doc_lines item' FROM stock_doc_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'stock_moves branch' FROM stock_moves m WHERE NOT reference_branch_ok(m.company_id, m.branch_id)
  UNION ALL SELECT 'stock_moves item' FROM stock_moves m WHERE NOT reference_item_ok(m.company_id, m.item_id)
  UNION ALL SELECT 'payments branch' FROM payments d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'payments party' FROM payments d WHERE NOT reference_party_ok(d.company_id, d.party_type, d.party_id)
  UNION ALL SELECT 'payments account' FROM payments d WHERE NOT reference_account_ok(d.company_id, d.account_id)
  UNION ALL SELECT reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id)
    FROM payment_allocations a
    WHERE reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) IS NOT NULL
  UNION ALL SELECT 'notes branch' FROM notes d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'notes customer' FROM notes d WHERE NOT reference_party_ok(d.company_id, 'customer', d.customer_id)
  UNION ALL SELECT 'notes supplier' FROM notes d WHERE NOT reference_party_ok(d.company_id, 'supplier', d.supplier_id)
  UNION ALL SELECT 'notes invoice' FROM notes d WHERE d.invoice_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sales_invoices i WHERE i.id = d.invoice_id AND i.company_id = d.company_id)
  UNION ALL SELECT 'notes bill' FROM notes d WHERE d.bill_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM purchase_bills b WHERE b.id = d.bill_id AND b.company_id = d.company_id)
  UNION ALL SELECT 'note_lines company' FROM note_lines l JOIN notes d ON d.id = l.note_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'note_lines item' FROM note_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'orders branch' FROM orders d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'orders customer' FROM orders d WHERE NOT reference_party_ok(d.company_id, 'customer', d.customer_id)
  UNION ALL SELECT 'orders supplier' FROM orders d WHERE NOT reference_party_ok(d.company_id, 'supplier', d.supplier_id)
  UNION ALL SELECT 'orders source' FROM orders d WHERE d.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM orders s WHERE s.id = d.source_id AND s.company_id = d.company_id)
  UNION ALL SELECT 'order_lines company' FROM order_lines l JOIN orders d ON d.id = l.order_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'order_lines item' FROM order_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'goods_receipts branch' FROM goods_receipts d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'goods_receipts supplier' FROM goods_receipts d WHERE NOT reference_party_ok(d.company_id, 'supplier', d.supplier_id)
  UNION ALL SELECT 'goods_receipts order' FROM goods_receipts d WHERE NOT EXISTS (SELECT 1 FROM orders o WHERE o.id = d.order_id AND o.company_id = d.company_id)
  UNION ALL SELECT 'goods_receipt_lines company' FROM goods_receipt_lines l JOIN goods_receipts d ON d.id = l.receipt_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'goods_receipt_lines item' FROM goods_receipt_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'pos_sessions branch' FROM pos_sessions d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'pos_sales branch' FROM pos_sales d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'pos_sales session' FROM pos_sales d WHERE NOT EXISTS (SELECT 1 FROM pos_sessions s WHERE s.id = d.session_id AND s.company_id = d.company_id AND s.branch_id = d.branch_id)
  UNION ALL SELECT 'pos_sale_lines company' FROM pos_sale_lines l JOIN pos_sales d ON d.id = l.sale_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'pos_sale_lines item' FROM pos_sale_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'pos_returns branch' FROM pos_returns d WHERE NOT reference_branch_ok(d.company_id, d.branch_id)
  UNION ALL SELECT 'pos_returns sale' FROM pos_returns d WHERE NOT EXISTS (SELECT 1 FROM pos_sales s WHERE s.id = d.sale_id AND s.company_id = d.company_id)
  UNION ALL SELECT 'pos_returns session' FROM pos_returns d WHERE NOT EXISTS (SELECT 1 FROM pos_sessions s WHERE s.id = d.session_id AND s.company_id = d.company_id)
  UNION ALL SELECT 'pos_return_lines company' FROM pos_return_lines l JOIN pos_returns d ON d.id = l.return_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'pos_return_lines item' FROM pos_return_lines l WHERE NOT reference_item_ok(l.company_id, l.item_id)
  UNION ALL SELECT 'journal_entries branch' FROM journal_entries d WHERE NOT reference_branch_ok(d.company_id, d.branch_id) OR NOT reference_branch_ok(d.company_id, d.to_branch_id)
  UNION ALL SELECT 'journal_lines company' FROM journal_lines l JOIN journal_entries d ON d.id = l.entry_id WHERE l.company_id <> d.company_id
  UNION ALL SELECT 'journal_lines branch' FROM journal_lines l WHERE NOT reference_branch_ok(l.company_id, l.branch_id)
  UNION ALL SELECT 'journal_lines account' FROM journal_lines l WHERE NOT reference_account_ok(l.company_id, l.account_id)
  UNION ALL SELECT 'journal_lines party' FROM journal_lines l WHERE l.party_id IS NOT NULL AND NOT reference_party_ok(l.company_id, l.party_type, l.party_id)
  UNION ALL SELECT 'journal voucher sales' FROM journal_entries e WHERE e.source = 'sales.invoice' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sales_invoices d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher purchase' FROM journal_entries e WHERE e.source = 'purchase.bill' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM purchase_bills d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher stock' FROM journal_entries e WHERE e.source IN ('inventory.stock_adjustment', 'inventory.stock_transfer', 'inventory.stock_transfer_receipt') AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM stock_docs d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher payment' FROM journal_entries e WHERE e.source = 'finance.payment' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM payments d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher closing' FROM journal_entries e WHERE e.source = 'finance.closing' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM fiscal_closings d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher note' FROM journal_entries e WHERE e.source IN ('sales.credit_note', 'purchase.debit_note') AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM notes d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher receipt' FROM journal_entries e WHERE e.source = 'purchase.goods_receipt' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM goods_receipts d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher pos sale' FROM journal_entries e WHERE e.source = 'pos.sale' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_sales d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher pos session' FROM journal_entries e WHERE e.source = 'pos.session' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_sessions d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher pos return' FROM journal_entries e WHERE e.source = 'pos.return' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_returns d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher payroll' FROM journal_entries e WHERE e.source = 'payroll.run' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM payroll_runs d WHERE d.id = e.source_id AND d.company_id = e.company_id)
  UNION ALL SELECT 'journal voucher production' FROM journal_entries e WHERE e.source = 'manufacturing.production_order' AND e.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM production_orders d WHERE d.id = e.source_id AND d.company_id = e.company_id)
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  bad text;
BEGIN
  SELECT string_agg(problem, ', ') INTO bad FROM (SELECT DISTINCT problem FROM reference_problems() LIMIT 20) s;
  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'reference integrity preflight failed: %', bad;
  END IF;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION check_reference_integrity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE
  bad text;
  company uuid;
  branch uuid;
  other uuid;
  pay_id uuid;
  alloc_company uuid;
  alloc_type text;
  alloc_doc uuid;
BEGIN
  -- A removed or rekeyed invoice or bill must not leave its allocations behind.
  -- The decision uses the rows as they stand at commit, including the old identity.
  IF TG_TABLE_NAME IN ('sales_invoices', 'purchase_bills') AND TG_OP IN ('DELETE', 'UPDATE') THEN
    IF TG_OP = 'DELETE' OR OLD.id IS DISTINCT FROM NEW.id THEN
      PERFORM 1 FROM (
        SELECT lock_allocation_sides(a.payment_id, a.doc_type, a.doc_id)
        FROM payment_allocations a
        WHERE a.doc_id = OLD.id
          AND a.doc_type = CASE TG_TABLE_NAME WHEN 'sales_invoices' THEN 'sales.invoice' ELSE 'purchase.bill' END
        ORDER BY a.payment_id
      ) locked;
      IF EXISTS (
        SELECT 1 FROM payment_allocations a
        WHERE a.doc_id = OLD.id
          AND a.doc_type = CASE TG_TABLE_NAME WHEN 'sales_invoices' THEN 'sales.invoice' ELSE 'purchase.bill' END
      ) AND NOT EXISTS (
        SELECT 1 FROM sales_invoices i WHERE TG_TABLE_NAME = 'sales_invoices' AND i.id = OLD.id
        UNION ALL
        SELECT 1 FROM purchase_bills b WHERE TG_TABLE_NAME = 'purchase_bills' AND b.id = OLD.id
      ) THEN
        RAISE EXCEPTION 'reference mismatch: %', CASE TG_TABLE_NAME WHEN 'sales_invoices' THEN 'payment_allocations invoice' ELSE 'payment_allocations bill' END
          USING ERRCODE = 'check_violation', CONSTRAINT = 'reference_integrity';
      END IF;
    END IF;
  END IF;

  IF TG_OP = 'DELETE' THEN
    RETURN NULL;
  END IF;

  IF TG_TABLE_NAME IN ('sales_invoices', 'purchase_bills', 'payments', 'notes', 'orders', 'goods_receipts', 'pos_sessions', 'pos_sales', 'pos_returns', 'stock_moves') THEN
    company := NEW.company_id;
    branch := NEW.branch_id;
    IF NOT reference_branch_ok(company, branch) THEN bad := TG_TABLE_NAME || ' branch'; END IF;
  END IF;

  IF bad IS NULL AND TG_TABLE_NAME = 'sales_invoices' THEN
    IF NOT reference_party_ok(NEW.company_id, 'customer', NEW.customer_id) THEN bad := 'sales_invoices customer'; END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'purchase_bills' THEN
    IF NOT reference_party_ok(NEW.company_id, 'supplier', NEW.supplier_id) THEN bad := 'purchase_bills supplier';
    ELSIF NEW.receipt_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM goods_receipts r WHERE r.id = NEW.receipt_id AND r.company_id = NEW.company_id) THEN bad := 'purchase_bills receipt';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'payments' THEN
    IF NOT reference_party_ok(NEW.company_id, NEW.party_type, NEW.party_id) THEN bad := 'payments party';
    ELSIF NOT reference_account_ok(NEW.company_id, NEW.account_id) THEN bad := 'payments account';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'notes' THEN
    IF NOT reference_party_ok(NEW.company_id, 'customer', NEW.customer_id) OR NOT reference_party_ok(NEW.company_id, 'supplier', NEW.supplier_id) THEN bad := 'notes party';
    ELSIF NEW.invoice_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sales_invoices i WHERE i.id = NEW.invoice_id AND i.company_id = NEW.company_id) THEN bad := 'notes invoice';
    ELSIF NEW.bill_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM purchase_bills b WHERE b.id = NEW.bill_id AND b.company_id = NEW.company_id) THEN bad := 'notes bill';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'orders' THEN
    IF NOT reference_party_ok(NEW.company_id, 'customer', NEW.customer_id) OR NOT reference_party_ok(NEW.company_id, 'supplier', NEW.supplier_id) THEN bad := 'orders party';
    ELSIF NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM orders s WHERE s.id = NEW.source_id AND s.company_id = NEW.company_id) THEN bad := 'orders source';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'goods_receipts' THEN
    IF NOT reference_party_ok(NEW.company_id, 'supplier', NEW.supplier_id) THEN bad := 'goods_receipts supplier';
    ELSIF NOT EXISTS (SELECT 1 FROM orders o WHERE o.id = NEW.order_id AND o.company_id = NEW.company_id) THEN bad := 'goods_receipts order';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'pos_sales' THEN
    IF NOT EXISTS (SELECT 1 FROM pos_sessions s WHERE s.id = NEW.session_id AND s.company_id = NEW.company_id AND s.branch_id = NEW.branch_id) THEN bad := 'pos_sales session'; END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'pos_returns' THEN
    IF NOT EXISTS (SELECT 1 FROM pos_sales s WHERE s.id = NEW.sale_id AND s.company_id = NEW.company_id) THEN bad := 'pos_returns sale';
    ELSIF NOT EXISTS (SELECT 1 FROM pos_sessions s WHERE s.id = NEW.session_id AND s.company_id = NEW.company_id) THEN bad := 'pos_returns session';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'stock_moves' THEN
    IF NOT reference_item_ok(NEW.company_id, NEW.item_id) THEN bad := 'stock_moves item'; END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'stock_docs' THEN
    IF NOT reference_branch_ok(NEW.company_id, NEW.branch_id) OR NOT reference_branch_ok(NEW.company_id, NEW.to_branch_id) THEN bad := 'stock_docs branch'; END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'journal_entries' THEN
    IF NOT reference_branch_ok(NEW.company_id, NEW.branch_id) OR NOT reference_branch_ok(NEW.company_id, NEW.to_branch_id) THEN bad := 'journal_entries branch';
    ELSIF NEW.source = 'sales.invoice' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM sales_invoices d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher sales';
    ELSIF NEW.source = 'purchase.bill' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM purchase_bills d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher purchase';
    ELSIF NEW.source IN ('inventory.stock_adjustment', 'inventory.stock_transfer', 'inventory.stock_transfer_receipt') AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM stock_docs d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher stock';
    ELSIF NEW.source = 'finance.payment' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM payments d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher payment';
    ELSIF NEW.source = 'finance.closing' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM fiscal_closings d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher closing';
    ELSIF NEW.source IN ('sales.credit_note', 'purchase.debit_note') AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM notes d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher note';
    ELSIF NEW.source = 'purchase.goods_receipt' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM goods_receipts d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher receipt';
    ELSIF NEW.source = 'pos.sale' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_sales d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher pos sale';
    ELSIF NEW.source = 'pos.session' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_sessions d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher pos session';
    ELSIF NEW.source = 'pos.return' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM pos_returns d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher pos return';
    ELSIF NEW.source = 'payroll.run' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM payroll_runs d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher payroll';
    ELSIF NEW.source = 'manufacturing.production_order' AND NEW.source_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM production_orders d WHERE d.id = NEW.source_id AND d.company_id = NEW.company_id) THEN bad := 'journal voucher production';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'journal_lines' THEN
    SELECT e.company_id INTO company FROM journal_entries e WHERE e.id = NEW.entry_id;
    IF company IS NULL OR NEW.company_id <> company THEN bad := 'journal_lines company';
    ELSIF NOT reference_branch_ok(NEW.company_id, NEW.branch_id) THEN bad := 'journal_lines branch';
    ELSIF NOT reference_account_ok(NEW.company_id, NEW.account_id) THEN bad := 'journal_lines account';
    ELSIF NEW.party_id IS NOT NULL AND NOT reference_party_ok(NEW.company_id, NEW.party_type, NEW.party_id) THEN bad := 'journal_lines party';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME IN ('sales_invoice_lines', 'purchase_bill_lines', 'stock_doc_lines', 'note_lines', 'order_lines', 'goods_receipt_lines', 'pos_sale_lines', 'pos_return_lines') THEN
    IF TG_TABLE_NAME = 'sales_invoice_lines' THEN
      SELECT d.company_id INTO company FROM sales_invoices d WHERE d.id = NEW.invoice_id;
    ELSIF TG_TABLE_NAME = 'purchase_bill_lines' THEN
      SELECT d.company_id INTO company FROM purchase_bills d WHERE d.id = NEW.bill_id;
    ELSIF TG_TABLE_NAME = 'stock_doc_lines' THEN
      SELECT d.company_id INTO company FROM stock_docs d WHERE d.id = NEW.doc_id;
    ELSIF TG_TABLE_NAME = 'note_lines' THEN
      SELECT d.company_id INTO company FROM notes d WHERE d.id = NEW.note_id;
    ELSIF TG_TABLE_NAME = 'order_lines' THEN
      SELECT d.company_id INTO company FROM orders d WHERE d.id = NEW.order_id;
    ELSIF TG_TABLE_NAME = 'goods_receipt_lines' THEN
      SELECT d.company_id INTO company FROM goods_receipts d WHERE d.id = NEW.receipt_id;
    ELSIF TG_TABLE_NAME = 'pos_sale_lines' THEN
      SELECT d.company_id INTO company FROM pos_sales d WHERE d.id = NEW.sale_id;
    ELSE
      SELECT d.company_id INTO company FROM pos_returns d WHERE d.id = NEW.return_id;
    END IF;
    IF company IS NULL OR NEW.company_id <> company THEN bad := TG_TABLE_NAME || ' company';
    ELSIF NOT reference_item_ok(NEW.company_id, NEW.item_id) THEN bad := TG_TABLE_NAME || ' item';
    END IF;
  ELSIF bad IS NULL AND TG_TABLE_NAME = 'payment_allocations' THEN
    -- Deferred events keep the row as it was written. A later update or delete
    -- can replace that version before commit, so the check uses the row that
    -- still exists, with its current key and values. A removed row is not a
    -- surviving reference.
    SELECT a.payment_id, a.company_id, a.doc_type, a.doc_id
      INTO pay_id, alloc_company, alloc_type, alloc_doc
      FROM payment_allocations a
      WHERE a.payment_id = NEW.payment_id AND a.doc_id = NEW.doc_id;
    IF FOUND THEN
      PERFORM lock_allocation_sides(pay_id, alloc_type, alloc_doc);
      bad := reference_allocation_problem(pay_id, alloc_company, alloc_type, alloc_doc);
    END IF;
  END IF;

  IF bad IS NULL AND TG_OP <> 'DELETE' AND TG_TABLE_NAME = 'payments' THEN
    PERFORM 1 FROM (
      SELECT lock_allocation_sides(a.payment_id, a.doc_type, a.doc_id)
      FROM payment_allocations a WHERE a.payment_id = NEW.id ORDER BY a.doc_id
    ) locked;
  ELSIF bad IS NULL AND TG_OP <> 'DELETE' AND TG_TABLE_NAME = 'sales_invoices' THEN
    PERFORM 1 FROM (
      SELECT lock_allocation_sides(a.payment_id, a.doc_type, a.doc_id)
      FROM payment_allocations a WHERE a.doc_type = 'sales.invoice' AND a.doc_id = NEW.id ORDER BY a.payment_id
    ) locked;
  ELSIF bad IS NULL AND TG_OP <> 'DELETE' AND TG_TABLE_NAME = 'purchase_bills' THEN
    PERFORM 1 FROM (
      SELECT lock_allocation_sides(a.payment_id, a.doc_type, a.doc_id)
      FROM payment_allocations a WHERE a.doc_type = 'purchase.bill' AND a.doc_id = NEW.id ORDER BY a.payment_id
    ) locked;
  END IF;

  IF bad IS NULL AND TG_OP <> 'DELETE' AND TG_TABLE_NAME IN (
      'journal_entries', 'sales_invoices', 'purchase_bills', 'stock_docs', 'payments',
      'notes', 'orders', 'goods_receipts', 'pos_sales', 'pos_returns') THEN
    bad := reference_child_problem(TG_TABLE_NAME, NEW.id);
  END IF;

  IF bad IS NOT NULL THEN
    RAISE EXCEPTION 'reference mismatch: %', bad
      USING ERRCODE = 'check_violation', CONSTRAINT = 'reference_integrity';
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION reference_child_problem(tbl text, parent uuid) RETURNS text LANGUAGE plpgsql STABLE AS $$
DECLARE
  company uuid;
  problem text;
BEGIN
  IF tbl = 'journal_entries' THEN
    SELECT company_id INTO company FROM journal_entries WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM journal_lines l WHERE l.entry_id = parent AND l.company_id <> company) THEN
      RETURN 'journal_lines company';
    END IF;
  ELSIF tbl = 'sales_invoices' THEN
    SELECT company_id INTO company FROM sales_invoices WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM sales_invoice_lines l WHERE l.invoice_id = parent AND l.company_id <> company) THEN
      RETURN 'sales_invoice_lines company';
    END IF;
    SELECT reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) INTO problem
      FROM payment_allocations a
      WHERE a.doc_type = 'sales.invoice' AND a.doc_id = parent
        AND reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) IS NOT NULL
      LIMIT 1;
    IF FOUND THEN
      RETURN problem;
    END IF;
  ELSIF tbl = 'purchase_bills' THEN
    SELECT company_id INTO company FROM purchase_bills WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM purchase_bill_lines l WHERE l.bill_id = parent AND l.company_id <> company) THEN
      RETURN 'purchase_bill_lines company';
    END IF;
    SELECT reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) INTO problem
      FROM payment_allocations a
      WHERE a.doc_type = 'purchase.bill' AND a.doc_id = parent
        AND reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) IS NOT NULL
      LIMIT 1;
    IF FOUND THEN
      RETURN problem;
    END IF;
  ELSIF tbl = 'stock_docs' THEN
    SELECT company_id INTO company FROM stock_docs WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM stock_doc_lines l WHERE l.doc_id = parent AND l.company_id <> company) THEN
      RETURN 'stock_doc_lines company';
    END IF;
  ELSIF tbl = 'payments' THEN
    SELECT reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) INTO problem
      FROM payment_allocations a
      WHERE a.payment_id = parent
        AND reference_allocation_problem(a.payment_id, a.company_id, a.doc_type, a.doc_id) IS NOT NULL
      LIMIT 1;
    IF FOUND THEN
      RETURN problem;
    END IF;
  ELSIF tbl = 'notes' THEN
    SELECT company_id INTO company FROM notes WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM note_lines l WHERE l.note_id = parent AND l.company_id <> company) THEN
      RETURN 'note_lines company';
    END IF;
  ELSIF tbl = 'orders' THEN
    SELECT company_id INTO company FROM orders WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM order_lines l WHERE l.order_id = parent AND l.company_id <> company) THEN
      RETURN 'order_lines company';
    END IF;
  ELSIF tbl = 'goods_receipts' THEN
    SELECT company_id INTO company FROM goods_receipts WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM goods_receipt_lines l WHERE l.receipt_id = parent AND l.company_id <> company) THEN
      RETURN 'goods_receipt_lines company';
    END IF;
  ELSIF tbl = 'pos_sales' THEN
    SELECT company_id INTO company FROM pos_sales WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM pos_sale_lines l WHERE l.sale_id = parent AND l.company_id <> company) THEN
      RETURN 'pos_sale_lines company';
    END IF;
  ELSIF tbl = 'pos_returns' THEN
    SELECT company_id INTO company FROM pos_returns WHERE id = parent;
    IF company IS NOT NULL AND EXISTS (SELECT 1 FROM pos_return_lines l WHERE l.return_id = parent AND l.company_id <> company) THEN
      RETURN 'pos_return_lines company';
    END IF;
  END IF;
  RETURN NULL;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY[
    'sales_invoices', 'sales_invoice_lines', 'purchase_bills', 'purchase_bill_lines',
    'stock_docs', 'stock_doc_lines', 'stock_moves', 'payments', 'payment_allocations',
    'notes', 'note_lines', 'orders', 'order_lines', 'goods_receipts', 'goods_receipt_lines',
    'pos_sessions', 'pos_sales', 'pos_sale_lines', 'pos_returns', 'pos_return_lines',
    'journal_entries', 'journal_lines'
  ] LOOP
    EXECUTE format('CREATE CONSTRAINT TRIGGER reference_integrity AFTER INSERT OR UPDATE OR DELETE ON %I DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION check_reference_integrity()', t);
  END LOOP;
END
$$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DO $$
DECLARE
  t text;
BEGIN
  FOREACH t IN ARRAY ARRAY[
    'sales_invoices', 'sales_invoice_lines', 'purchase_bills', 'purchase_bill_lines',
    'stock_docs', 'stock_doc_lines', 'stock_moves', 'payments', 'payment_allocations',
    'notes', 'note_lines', 'orders', 'order_lines', 'goods_receipts', 'goods_receipt_lines',
    'pos_sessions', 'pos_sales', 'pos_sale_lines', 'pos_returns', 'pos_return_lines',
    'journal_entries', 'journal_lines'
  ] LOOP
    EXECUTE format('DROP TRIGGER IF EXISTS reference_integrity ON %I', t);
  END LOOP;
END
$$;
-- +goose StatementEnd
DROP FUNCTION IF EXISTS check_reference_integrity();
DROP FUNCTION IF EXISTS reference_child_problem(text, uuid);
DROP FUNCTION IF EXISTS reference_problems();
DROP FUNCTION IF EXISTS lock_allocation_sides(uuid, text, uuid);
DROP FUNCTION IF EXISTS reference_allocation_problem(uuid, uuid, text, uuid);
DROP FUNCTION IF EXISTS reference_account_ok(uuid, uuid);
DROP FUNCTION IF EXISTS reference_item_ok(uuid, uuid);
DROP FUNCTION IF EXISTS reference_party_ok(uuid, text, uuid);
DROP FUNCTION IF EXISTS reference_branch_ok(uuid, uuid);
