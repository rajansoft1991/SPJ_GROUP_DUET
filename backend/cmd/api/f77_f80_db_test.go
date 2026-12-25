package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"spjerp/internal/tax"
)

// TestF77FinanceWrites proves the new G6a/G6b writes: valid, denied, malformed and repeated.
func TestF77FinanceWrites(t *testing.T) {
	w := startBooks(t, "f77")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	today := tax.Today().Format("2006-01-02")

	if st, body := call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/accounts/"+w.common.String()+"/bank", nil, nil); st != 200 {
		t.Fatalf("bank get: %d %s", st, body)
	}
	if st, body := call(t, w.clerk, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/accounts/"+w.common.String()+"/bank", nil, nil); st != 403 {
		t.Fatalf("clerk bank get: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "PUT", "/c/"+w.a.String()+"/finance/accounts/"+w.common.String()+"/bank",
		map[string]any{"ownerBranchId": w.b.String(), "operators": []string{}}, nil); st != 422 {
		t.Fatalf("other company owner: %d %s", st, body)
	}
	if st, body := call(t, &http.Client{}, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/accounts/"+w.common.String()+"/bank", nil, nil); st != 401 {
		t.Fatalf("anonymous bank get: %d %s", st, body)
	}

	st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
		"companyCommon": true, "date": today, "narration": "Synthetic F77",
		"lines": []map[string]any{{"accountId": w.salary.String(), "debit": "100.00"}, {"accountId": w.common.String(), "credit": "100.00"}},
	}, map[string]string{"X-Fiscal-Year": fy})
	if st != 201 {
		t.Fatalf("journal: %d %s", st, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		t.Fatalf("journal id: %s", body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/approve", map[string]any{}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
		t.Fatalf("approve: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today, "lines": []map[string]any{},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 422 {
		t.Fatalf("empty allocation: %d %s", st, body)
	}
	if st, body := call(t, w.clerk, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today, "lines": []map[string]any{{"branchId": w.a1.String(), "amount": "40.00"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 403 {
		t.Fatalf("clerk allocate: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today, "lines": []map[string]any{{"branchId": w.a1.String(), "amount": "40.00"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 201 {
		t.Fatalf("allocate: %d %s", st, body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/allocations", map[string]any{
		"method": "amount", "date": today, "lines": []map[string]any{{"branchId": w.a2.String(), "amount": "10.00"}},
	}, map[string]string{"X-Fiscal-Year": fy}); st != 409 {
		t.Fatalf("repeat allocate: %d %s", st, body)
	}
}

// TestF80JournalExport proves a journal export matches the posted source and a
// clerk without download cannot export. Company B export does not include A.
func TestF80JournalExport(t *testing.T) {
	w := startBooks(t, "f80")
	fy := tax.FiscalYear(tax.Today(), 4)
	w.startYear(t, w.a, fy)
	w.startYear(t, w.b, fy)
	today := tax.Today().Format("2006-01-02")
	narration := "Synthetic F80 export row"

	st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals", map[string]any{
		"branchId": w.a1.String(), "date": today, "narration": narration,
		"lines": []map[string]any{{"accountId": w.salary.String(), "debit": "12.00"}, {"accountId": w.common.String(), "credit": "12.00"}},
	}, map[string]string{"X-Fiscal-Year": fy})
	if st != 201 {
		t.Fatalf("journal: %d %s", st, body)
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &created); err != nil || created.ID == "" {
		t.Fatalf("journal id: %s", body)
	}
	if st, body := call(t, w.admin, w.ts.URL, "POST", "/c/"+w.a.String()+"/finance/journals/"+created.ID+"/approve", map[string]any{}, map[string]string{"X-Fiscal-Year": fy}); st != 200 {
		t.Fatalf("approve: %d %s", st, body)
	}

	st, body = call(t, w.admin, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/export?from="+today+"&to="+today, nil, nil)
	if st != 200 {
		t.Fatalf("export: %d %s", st, body)
	}
	if !strings.Contains(string(body), narration) {
		t.Fatalf("export missing source row: %s", body)
	}
	if st, body := call(t, w.clerk, w.ts.URL, "GET", "/c/"+w.a.String()+"/finance/journals/export", nil, nil); st != 403 {
		t.Fatalf("clerk export: %d %s", st, body)
	}
	st, body = call(t, w.admin, w.ts.URL, "GET", "/c/"+w.b.String()+"/finance/journals/export", nil, nil)
	if st != 200 {
		t.Fatalf("B export: %d %s", st, body)
	}
	if strings.Contains(string(body), narration) {
		t.Fatalf("B export leaked A: %s", body)
	}
}
