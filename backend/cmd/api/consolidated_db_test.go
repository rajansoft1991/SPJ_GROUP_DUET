package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestConsolidatedReport is the proof for View 10 after Rajan's review of 27 December 2026: each
// company is read with the user's rights there; a refused figure, or receivable and payable under a
// line-of-business filter, is not included and never counted as zero; receivable is as on the end
// date (historical ageing); the CSV is built on the server from the same filter snapshot, needs
// Download and is audited in each company. Synthetic data only.
func TestConsolidatedReport(t *testing.T) {
	w := newBillingWorld(t, "finance", "reports")
	approve := func(path, id string) {
		t.Helper()
		var d map[string]any
		if err := json.Unmarshal(w.must(200, "GET", w.base+path+"/"+id, nil), &d); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", w.base+path+"/"+id+"/approve", map[string]any{"version": d["version"]})
	}
	bill := w.field(w.must(201, "POST", w.base+"/purchase/bills", w.bill), "id")
	approve("/purchase/bills", bill)
	inv := w.field(w.must(201, "POST", w.base+"/sales/invoices", w.invoice), "id")
	approve("/sales/invoices", inv)
	co2 := uuid.New()
	insertCompany(t, w.pool, co2, w.g, "CNS2", "Second synthetic company", uuid.Nil)

	gbase := "/g/" + w.g.String() + "/reports/consolidated"
	type side struct {
		Included bool
		Amount   *string
		Reason   string
	}
	type out struct {
		Snapshot struct{ Key string }
		Lines    []struct {
			CompanyID                            uuid.UUID
			Sales, Purchase, Receivable, Payable side
		}
		Totals map[string]struct {
			Amount  string
			Missing int
		}
	}
	get := func(call func(string, string, any) (int, []byte), q string) out {
		t.Helper()
		st, b := call("GET", gbase+"?"+q, nil)
		if st != 200 {
			t.Fatalf("consolidated %s: %d %s", q, st, b)
		}
		var o out
		if err := json.Unmarshal(b, &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	both := fmt.Sprintf("from=2026-06-01&to=2026-06-30&c=%s&c=%s", w.co, co2)
	o := get(w.call, both)
	a, b := o.Lines[0], o.Lines[1]
	if !a.Sales.Included || *a.Sales.Amount != "118.00" || !a.Purchase.Included || *a.Purchase.Amount != "60.00" ||
		!a.Receivable.Included || *a.Receivable.Amount != "118.00" || b.Sales.Included || b.Sales.Amount != nil {
		t.Fatalf("admin lines: %s %s %s / %+v", deref(a.Sales.Amount), deref(a.Purchase.Amount), deref(a.Receivable.Amount), b)
	}
	// The second company has no reports module: not included, and the total says so.
	if o.Totals["sales"].Amount != "118.00" || o.Totals["sales"].Missing != 1 {
		t.Fatalf("totals: %+v", o.Totals)
	}
	// Receivable as on a day before the invoice: the historical ageing answers nothing open.
	early := get(w.call, fmt.Sprintf("from=2026-06-01&to=2026-06-14&c=%s", w.co))
	if *early.Lines[0].Receivable.Amount != "0.00" {
		t.Fatalf("receivable before the invoice: %+v", early.Lines[0].Receivable)
	}
	// A line-of-business filter leaves receivable and payable out, not at zero.
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM branch_business_types WHERE branch_id = $1`, w.br).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	typed := get(w.call, both+"&types="+typ.String())
	if typed.Lines[0].Receivable.Included || typed.Lines[0].Receivable.Amount != nil || !strings.Contains(typed.Lines[0].Receivable.Reason, "not split") ||
		typed.Totals["receivable"].Missing != 2 || *typed.Lines[0].Sales.Amount != "118.00" {
		t.Fatalf("typed: %+v %+v", typed.Lines, typed.Totals)
	}

	// A user with only the sales report in the first company.
	role := uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'CONS_SALES', 'Consolidated sales')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'reports.sales' AND a.code = ANY('{VIEW,DOWNLOAD}')`, role)
	hash, err := auth.HashPassword("Synthetic-Cons-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'cons.sales@example.invalid', 'Synthetic reader', $2)`, uid, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, w.co)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, body := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": "cons.sales@example.invalid", "password": "Synthetic-Cons-Pass-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, body)
	}
	reader := func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, nil)
	}
	one := fmt.Sprintf("from=2026-06-01&to=2026-06-30&c=%s", w.co)
	r := get(reader, one)
	l := r.Lines[0]
	if !l.Sales.Included || l.Purchase.Included || l.Purchase.Amount != nil || l.Payable.Included || r.Totals["purchase"].Missing != 1 || r.Totals["purchase"].Amount != "0.00" {
		t.Fatalf("reader: %+v %+v", r.Lines, r.Totals)
	}
	// A company outside the reader's rights is refused, not shown as empty.
	if st, _ := reader("GET", gbase+"?"+both, nil); st != 422 {
		t.Fatalf("company outside rights: %d", st)
	}
	// The CSV uses the same snapshot; a changed filter is refused; the export is audited.
	if st, _ := reader("GET", gbase+"/export?"+one+"&key=stale0000000000", nil); st != 409 {
		t.Fatalf("stale key: %d", st)
	}
	st, csv := reader("GET", gbase+"/export?"+one+"&key="+r.Snapshot.Key, nil)
	if st != 200 || !strings.Contains(string(csv), "Not included") || !strings.Contains(string(csv), "118.00") || !strings.Contains(string(csv), "1 not included") {
		t.Fatalf("csv: %d %s", st, csv)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE action = 'reports.exported' AND company_id = '%s' AND user_id = '%s' AND details->>'report' = 'Consolidated report'`, w.co, uid)); n != 1 {
		t.Fatalf("export audit: %d", n)
	}
	// The same export as XLSX: same check and audit, a workbook in place of CSV.
	if st, book := reader("GET", gbase+"/export?"+one+"&key="+r.Snapshot.Key+"&format=xlsx", nil); st != 200 || !strings.HasPrefix(string(book), "PK") {
		t.Fatalf("xlsx: %d", st)
	}
	if n := w.count(fmt.Sprintf(`SELECT count(*) FROM audit_log WHERE action = 'reports.exported' AND company_id = '%s' AND user_id = '%s' AND details->>'report' = 'Consolidated report'`, w.co, uid)); n != 2 {
		t.Fatalf("xlsx audit: %d", n)
	}
	// A register export as XLSX, and the reader's refusal stays a refusal.
	if st, book := w.call("GET", w.base+"/purchase/bills/export?format=xlsx", nil); st != 200 || !strings.HasPrefix(string(book), "PK") {
		t.Fatalf("bills xlsx: %d", st)
	}
	if st, _ := reader("GET", w.base+"/purchase/bills/export?format=xlsx", nil); st != 403 {
		t.Fatalf("reader bills xlsx: %d", st)
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}
