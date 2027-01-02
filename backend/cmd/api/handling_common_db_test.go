package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/ledger"
)

// TestHandlingCommonContracts proves the Common contracts H&T and Warehouse reuse:
// a plug-in journal can name a party, notes set off part of an invoice, service bills
// follow an expense mapping, sales reverse charge and bill of supply are stored, a
// receipt records tax the customer withheld, and one payment can settle two bills.
func TestHandlingCommonContracts(t *testing.T) {
	w := newBillingWorld(t)
	w.must(http.StatusOK, "GET", w.base+"/finance/accounts", nil)
	day := w.day
	approve := func(path, id string) {
		t.Helper()
		var doc struct{ Version int }
		if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+path+"/"+id, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(http.StatusOK, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": doc.Version})
	}
	text := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := w.pool.QueryRow(context.Background(), q, args...).Scan(&s); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		return s
	}
	account := func(code string) string {
		return text(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = $2`, w.co, code)
	}

	gang := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "GANG", "name": "Gang labour", "kind": "service", "hsn": "9985", "unit": "NOS",
		"salePrice": "0", "purchasePrice": "100", "gstRate": "0", "gstSupply": "nil", "expenseAccountId": account("5210"),
	}), "id")
	hire := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "HIRE", "name": "Truck hire", "kind": "service", "hsn": "9966", "unit": "NOS",
		"salePrice": "0", "purchasePrice": "100", "gstRate": "0", "gstSupply": "exempt",
	}), "id")
	fee := w.field(w.must(http.StatusCreated, "POST", w.base+"/inventory/items", map[string]any{
		"code": "HFEE", "name": "Handling fee", "kind": "service", "hsn": "9967", "unit": "NOS",
		"salePrice": "1000", "purchasePrice": "0", "gstRate": "18",
	}), "id")

	bill := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "HTB1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day,
		"lines": []map[string]any{
			{"itemId": gang, "description": "Gang labour", "hsn": "9985", "unit": "NOS", "quantity": "1", "rate": "600", "gstRate": "0"},
			{"itemId": hire, "description": "Truck hire", "hsn": "9966", "unit": "NOS", "quantity": "1", "rate": "400", "gstRate": "0"},
		},
	}), "id")
	approve("/purchase/bills", bill)
	if text(`SELECT COALESCE(sum(l.debit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'purchase.bill' AND e.source_id = $1 AND a.code = '5210'`, bill) != "600.00" {
		t.Fatal("gang labour did not post to the mapped expense account")
	}
	if text(`SELECT COALESCE(sum(l.debit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'purchase.bill' AND e.source_id = $1 AND a.system_key = 'purchase_expenses'`, bill) != "400.00" {
		t.Fatal("unmapped truck hire did not fall back to purchased services")
	}

	w.run(`UPDATE accounts SET is_active = false WHERE company_id = $1 AND code = '5210'`, w.co)
	bad := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "HTB2", "supplierInvoiceDate": day, "billDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": gang, "description": "Gang labour", "hsn": "9985", "unit": "NOS", "quantity": "1", "rate": "10", "gstRate": "0"}},
	}), "id")
	var badDoc struct{ Version int }
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/purchase/bills/"+bad, nil), &badDoc)
	if st, body := w.call("POST", w.base+"/purchase/bills/"+bad+"/approve", map[string]any{"version": badDoc.Version}); st == http.StatusOK {
		t.Fatalf("closed expense mapping was accepted: %s", body)
	}
	w.run(`UPDATE accounts SET is_active = true WHERE company_id = $1 AND code = '5210'`, w.co)

	inv := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": day, "dueDate": day, "taxTreatment": "reverse_charge",
		"lines": []map[string]any{{"itemId": fee, "description": "Handling", "hsn": "9967", "unit": "NOS", "quantity": "1", "rate": "1000", "gstRate": "18"}},
	}), "id")
	approve("/sales/invoices", inv)
	var view struct {
		TaxTreatment  string `json:"taxTreatment"`
		DocumentType  string `json:"documentType"`
		ReverseCharge bool   `json:"reverseCharge"`
		Total         string `json:"total"`
		CGST          string `json:"cgst"`
	}
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+inv, nil), &view)
	if view.TaxTreatment != "reverse_charge" || !view.ReverseCharge || view.DocumentType != "tax_invoice_reverse_charge" || view.Total != "1000.00" || view.CGST == "0.00" {
		t.Fatalf("reverse charge invoice: %+v", view)
	}
	if text(`SELECT COALESCE(sum(l.credit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'sales.invoice' AND e.source_id = $1 AND a.system_key IN ('output_cgst','output_sgst','output_igst')`, inv) != "0" {
		t.Fatal("reverse charge invoice posted output GST")
	}

	exempt := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": day, "dueDate": day, "taxTreatment": "bill_of_supply",
		"lines": []map[string]any{{"itemId": hire, "description": "Exempt handling", "hsn": "9966", "unit": "NOS", "quantity": "1", "rate": "200", "gstRate": "0"}},
	}), "id")
	approve("/sales/invoices", exempt)
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/sales/invoices/"+exempt, nil), &view)
	if view.DocumentType != "bill_of_supply" || view.Total != "200.00" {
		t.Fatalf("bill of supply: %+v", view)
	}

	taxable := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/invoices", map[string]any{
		"branchId": w.br.String(), "customerId": w.cust, "invoiceDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": fee, "description": "Handling", "hsn": "9967", "unit": "NOS", "quantity": "1", "rate": "1000", "gstRate": "18"}},
	}), "id")
	approve("/sales/invoices", taxable)
	cn := w.field(w.must(http.StatusCreated, "POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": taxable, "noteDate": day, "reason": "other", "notes": "Partial claim set-off",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "400"}},
	}), "id")
	approve("/sales/credit-notes", cn)
	if text(`SELECT amount_credited::text FROM sales_invoices WHERE id = $1`, taxable) == "0.00" {
		t.Fatal("partial credit note did not reduce the invoice")
	}
	if st, body := w.call("POST", w.base+"/sales/credit-notes", map[string]any{
		"docId": taxable, "noteDate": day, "reason": "other",
		"lines": []map[string]any{{"docLineNo": 1, "quantity": "1", "rate": "1000"}},
	}); st != http.StatusUnprocessableEntity {
		t.Fatalf("over-credit was accepted: %d %s", st, body)
	}

	open := text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv)
	rcpt := w.field(w.must(http.StatusCreated, "POST", w.base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": w.br.String(), "partyId": w.cust, "accountId": account("1110"),
		"date": day, "amount": open, "mode": "transfer", "reference": "HT-RCPT",
		"tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000", "tdsAmount": "20", "tdsCertificate": "SYN-194C",
		"allocations": []map[string]any{{"docId": inv, "amount": open}},
	}), "id")
	if st, body := w.call("POST", w.base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": w.br.String(), "partyId": w.cust, "accountId": account("1110"),
		"date": day, "amount": "1000", "mode": "transfer",
		"tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000", "tdsAmount": "20", "tdsCertificate": strings.Repeat("C", 41),
	}); st != http.StatusUnprocessableEntity {
		t.Fatalf("long TDS certificate: %d %s", st, body)
	}
	draft := w.field(w.must(http.StatusCreated, "POST", w.base+"/finance/payments", map[string]any{
		"kind": "receipt", "branchId": w.br.String(), "partyId": w.cust, "accountId": account("1110"),
		"date": day, "amount": open, "mode": "transfer", "reference": "HT-DRAFT",
		"tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000", "tdsAmount": "20", "tdsCertificate": "SYN-OLD",
	}), "id")
	var draftView struct {
		Version        int    `json:"version"`
		TDSCertificate string `json:"tdsCertificate"`
	}
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/payments/"+draft, nil), &draftView)
	if draftView.TDSCertificate != "SYN-OLD" {
		t.Fatalf("draft certificate %s", draftView.TDSCertificate)
	}
	w.must(http.StatusOK, "PUT", w.base+"/finance/payments/"+draft, map[string]any{
		"kind": "receipt", "branchId": w.br.String(), "partyId": w.cust, "accountId": account("1110"),
		"date": day, "amount": open, "mode": "transfer", "reference": "HT-DRAFT",
		"tdsSection": "194C", "tdsRate": "2", "tdsBase": "1000", "tdsAmount": "20", "tdsCertificate": "SYN-194C",
		"version": draftView.Version,
	})
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/payments/"+draft, nil), &draftView)
	if draftView.TDSCertificate != "SYN-194C" {
		t.Fatalf("edited certificate %s", draftView.TDSCertificate)
	}
	approve("/finance/payments", rcpt)
	var postedView struct {
		TDSCertificate string `json:"tdsCertificate"`
		TDSAmount      string `json:"tdsAmount"`
		NetPaid        string `json:"netPaid"`
	}
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/payments/"+rcpt, nil), &postedView)
	if postedView.TDSCertificate != "SYN-194C" || postedView.TDSAmount != "20.00" || postedView.NetPaid != "980.00" {
		t.Fatalf("posted receipt %+v", postedView)
	}
	if text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv) != "0.00" {
		t.Fatal("receipt withholding did not settle the invoice once")
	}
	if text(`SELECT COALESCE(sum(l.debit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'finance.payment' AND e.source_id = $1 AND a.system_key = 'tds_receivable'`, rcpt) != "20.00" {
		t.Fatal("withheld tax was not posted to TDS receivable")
	}
	if text(`SELECT COALESCE(sum(l.debit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'finance.payment' AND e.source_id = $1 AND a.code = '1110'`, rcpt) != "980.00" {
		t.Fatal("bank receipt was not 980")
	}
	var rcptDoc struct{ Version int }
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/payments/"+rcpt, nil), &rcptDoc)
	var tdsBefore struct {
		Rows []struct {
			PaymentID string `json:"paymentId"`
			TDS       string `json:"tds"`
		} `json:"rows"`
	}
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/tds?from="+day+"&to="+day, nil), &tdsBefore)
	found := false
	for _, row := range tdsBefore.Rows {
		if row.PaymentID == rcpt && row.TDS == "20.00" {
			found = true
		}
	}
	if !found {
		t.Fatal("TDS register did not show the withheld receipt")
	}
	if st, body := w.call("POST", w.base+"/finance/payments/"+rcpt+"/cancel", map[string]any{"reason": "Synthetic reversal"}); st != http.StatusNoContent {
		t.Fatalf("cancel receipt: %d %s", st, body)
	}
	if text(`SELECT (total - amount_paid - amount_credited)::text FROM sales_invoices WHERE id = $1`, inv) == "0.00" {
		t.Fatal("cancelled receipt left the invoice settled")
	}
	if text(`SELECT COALESCE(sum(l.debit - l.credit),0)::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id JOIN accounts a ON a.id = l.account_id
		WHERE e.source = 'finance.payment' AND (e.source_id = $1 OR e.reversal_of IN (SELECT id FROM journal_entries WHERE source_id = $1)) AND a.system_key = 'tds_receivable'`, rcpt) != "0.00" {
		t.Fatal("cancelled receipt left TDS receivable posted")
	}
	json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/finance/tds?from="+day+"&to="+day, nil), &tdsBefore)
	for _, row := range tdsBefore.Rows {
		if row.PaymentID == rcpt {
			t.Fatal("cancelled receipt stayed on the TDS register")
		}
	}

	b1 := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "GANG1", "supplierInvoiceDate": day, "billDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": hire, "description": "Week 1", "hsn": "9966", "unit": "NOS", "quantity": "1", "rate": "600", "gstRate": "0"}},
	}), "id")
	b2 := w.field(w.must(http.StatusCreated, "POST", w.base+"/purchase/bills", map[string]any{
		"branchId": w.br.String(), "supplierId": w.sup, "supplierInvoiceNo": "GANG2", "supplierInvoiceDate": day, "billDate": day, "dueDate": day,
		"lines": []map[string]any{{"itemId": hire, "description": "Week 2", "hsn": "9966", "unit": "NOS", "quantity": "1", "rate": "400", "gstRate": "0"}},
	}), "id")
	approve("/purchase/bills", b1)
	approve("/purchase/bills", b2)
	pay := w.field(w.must(http.StatusCreated, "POST", w.base+"/finance/payments", map[string]any{
		"kind": "payment", "branchId": w.br.String(), "partyId": w.sup, "accountId": account("1110"),
		"date": day, "amount": "1000", "mode": "transfer",
		"allocations": []map[string]any{{"docId": b1, "amount": "600"}, {"docId": b2, "amount": "400"}},
	}), "id")
	approve("/finance/payments", pay)
	if w.count(`SELECT count(*) FROM journal_entries WHERE source = 'finance.payment' AND source_id = '`+pay+`' AND reversal_of IS NULL`) != 1 {
		t.Fatal("two allocations did not post once")
	}

	cust := uuid.MustParse(w.cust)
	var user uuid.UUID
	if err := w.pool.QueryRow(context.Background(), `SELECT id FROM users WHERE email = 'admin.docid@example.invalid'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	claim := uuid.New()
	err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		return ledger.PostJournal(context.Background(), tx, ledger.Journal{
			Company: w.co, Branch: w.br, Source: "handling.claim", SourceID: claim, Number: "HTC1", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
			Narration: "Synthetic claim",
			Lines: []ledger.JournalLine{
				{Key: ledger.KeyReceivables, Debit: 5000, PartyType: "customer", PartyID: &cust},
				{Key: ledger.KeyStockLosses, Credit: 5000},
			},
		}, user)
	})
	if err != nil {
		t.Fatal(err)
	}
	if text(`SELECT party_id::text FROM journal_lines l JOIN journal_entries e ON e.id = l.entry_id WHERE e.source_id = $1 AND l.party_id IS NOT NULL`, claim) != w.cust {
		t.Fatal("claim journal did not keep the customer")
	}
	err = pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) error {
		other := uuid.New()
		return ledger.PostJournal(context.Background(), tx, ledger.Journal{
			Company: w.co, Branch: w.br, Source: "handling.claim", SourceID: uuid.New(), Number: "HTC2", Date: time.Date(2026, 6, 15, 0, 0, 0, 0, time.UTC),
			Lines: []ledger.JournalLine{
				{Key: ledger.KeyReceivables, Debit: 100, PartyType: "customer", PartyID: &other},
				{Key: ledger.KeyStockLosses, Credit: 100},
			},
		}, user)
	})
	if err == nil {
		t.Fatal("unknown claim party was accepted")
	}
}
