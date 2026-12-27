package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestDeliveryChallanAndGodown: a posted challan moves stock once, the later invoice does not
// move it again, and a godown transfer is refused until godown masters exist. Synthetic data only.
func TestDeliveryChallanAndGodown(t *testing.T) {
	w := newBillingWorld(t)
	adj := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/adjustments", w.adjust), "id")
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})

	ch := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/delivery-challans", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "challanDate": w.day,
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}), "id")
	var saved map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans/"+ch, nil), &saved); err != nil {
		t.Fatal(err)
	}
	if lines, _ := saved["lines"].([]any); len(lines) != 1 {
		t.Fatalf("challan lines %v", saved["lines"])
	}
	w.must(http.StatusOK, "GET", w.base+"/sales/delivery-challans", nil)
	w.must(http.StatusOK, "POST", w.base+"/sales/delivery-challans/"+ch+"/approve", map[string]any{"version": saved["version"]})
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.delivery_challan' AND NOT reversal`); n != 1 {
		t.Fatalf("challan moves %d", n)
	}
	inv := map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": w.day, "dueDate": w.day, "challanId": ch,
		"lines": []map[string]any{{"itemId": w.item, "description": "Synthetic goods", "hsn": "8418", "unit": "NOS", "quantity": "1", "rate": "100", "gstRate": "18", "challanLineNo": 1}},
	}
	id := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", inv), "id")
	var invoice map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+id, nil), &invoice); err != nil {
		t.Fatal(err)
	}
	w.must(http.StatusOK, "POST", w.base+"/sales/invoices/"+id+"/approve", map[string]any{"version": invoice["version"]})
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_type = 'sales.invoice' AND doc_id = '` + id + `'`); n != 0 {
		t.Fatalf("invoice moved stock again: %d", n)
	}
	if st, b := w.call("POST", w.base+"/sales/delivery-challans/"+ch+"/cancel", map[string]any{}); st != http.StatusConflict || !strings.Contains(string(b), "challan_billed") {
		t.Fatalf("cancel billed challan: %d %s", st, b)
	}

	if st, b := w.call("POST", w.base+"/inventory/godown-transfers", map[string]any{
		"branchId": w.br.String(), "date": w.day, "fromGodownId": uuid.NewString(), "toGodownId": uuid.NewString(),
		"lines": []map[string]any{{"itemId": w.item, "quantity": "1"}},
	}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "godown") {
		t.Fatalf("godown transfer before masters: %d %s", st, b)
	}
}

// TestGroupLedgerHoldContract installs the Duet hold function on a synthetic database and checks
// create and approve. A posted journal stays readable after the ledger is closed.
func TestGroupLedgerHoldContract(t *testing.T) {
	w := newBillingWorld(t)
	w.must(http.StatusOK, "GET", w.base+"/finance/accounts", nil)
	var rent, cash uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM accounts WHERE company_id = $1 AND code = '5200'`, w.co).Scan(&rent); err != nil {
		t.Fatal(err)
	}
	if err := w.pool.QueryRow(t.Context(), `SELECT id FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co).Scan(&cash); err != nil {
		t.Fatal(err)
	}
	ledgerID := uuid.New()
	// On the combined build (#121 applied) the real group ledger tables and group_ledger_open exist:
	// close and open a real ledger through the company's scope. Before #121, a stand-in function.
	var real bool
	if err := w.pool.QueryRow(t.Context(), `SELECT to_regclass('public.group_ledgers') IS NOT NULL`).Scan(&real); err != nil {
		t.Fatal(err)
	}
	setOpen := func(open bool) {
		t.Helper()
		if real {
			w.run(`INSERT INTO company_ledger_scopes (company_id, group_ledger_id, enabled, reason) VALUES ($1, $2, $3, 'Synthetic hold check')
				ON CONFLICT (company_id, group_ledger_id) DO UPDATE SET enabled = EXCLUDED.enabled`, w.co, ledgerID, open)
			return
		}
		w.run(fmt.Sprintf(`CREATE OR REPLACE FUNCTION group_ledger_open(uuid, uuid, uuid) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT %v $$`, open))
	}
	if real {
		w.run(`INSERT INTO group_ledgers (id, group_id, code, name, group_code, kind) VALUES ($1, $2, 'HOLDRENT', 'Hold check rent', 'indirect_expenses', 'optional')`, ledgerID, w.g)
	} else {
		w.run(`ALTER TABLE accounts ADD COLUMN IF NOT EXISTS group_ledger_id uuid`)
	}
	setOpen(false)
	w.run(`UPDATE accounts SET group_ledger_id = $1 WHERE id = $2`, ledgerID, rent)
	journal := map[string]any{
		"branchId": w.br.String(), "date": w.day, "narration": "Closed ledger",
		"lines": []map[string]any{
			{"accountId": rent.String(), "debit": "10.00"},
			{"accountId": cash.String(), "credit": "10.00"},
		},
	}
	if st, b := w.call("POST", w.base+"/finance/journals", journal); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("create on closed ledger: %d %s", st, b)
	}
	setOpen(true)
	draft := w.field(w.must(http.StatusCreated, "POST", w.base+"/finance/journals", journal), "id")
	setOpen(false)
	var doc map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/journals/"+draft, nil), &doc); err != nil {
		t.Fatal(err)
	}
	edit := map[string]any{
		"branchId": w.br.String(), "date": w.day, "narration": "Closed ledger edit", "version": doc["version"],
		"lines": journal["lines"],
	}
	if st, b := w.call("PUT", w.base+"/finance/journals/"+draft, edit); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("edit on closed ledger: %d %s", st, b)
	}
	if st, b := w.call("POST", w.base+"/finance/journals/"+draft+"/approve", map[string]any{"version": doc["version"]}); st != http.StatusConflict || !strings.Contains(string(b), "ledger_closed") {
		t.Fatalf("approve on closed ledger: %d %s", st, b)
	}
	setOpen(true)
	w.must(http.StatusOK, "POST", w.base+"/finance/journals/"+draft+"/approve", map[string]any{"version": doc["version"]})
	setOpen(false)
	w.must(http.StatusOK, "GET", w.base+"/finance/journals/"+draft, nil)
}
