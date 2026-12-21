package regression

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// fixPresent reports whether the API under test was built from source that contains the fix.
// The F07 baseline is an older API. Its run must still show the old defect, and it must not
// leave a cash session open for the next test. The candidate must show the correction.
func fixPresent(t *testing.T, rel, marker string) bool {
	t.Helper()
	src := os.Getenv("SPJ_REGRESSION_SRC")
	if src == "" {
		return true
	}
	b, err := os.ReadFile(filepath.Join(src, rel))
	if err != nil {
		t.Fatalf("read %s from the API checkout: %v", rel, err)
	}
	return strings.Contains(string(b), marker)
}

// closePOS closes a cash session even when the test fails, so a later test can open its own.
func closePOS(t *testing.T, a *client, pre, ses string) {
	t.Helper()
	t.Cleanup(func() {
		a.do("POST", pre+"/pos/sessions/"+ses+"/close", map[string]any{"countedCash": "0.00", "notes": "regression cleanup"})
	})
}

func baselineA01(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	branch := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("G1"), "8516", "NOS", "2.50", "1.00", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item, "8516", "NOS", "20", "1.00", "18"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "500"}, http.StatusCreated).P("id").S()
	closePOS(t, a, pre, ses)
	saleID := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "10", "price": "2.50"}},
		"cash":  "25.00", "tendered": "25.00",
	}, http.StatusCreated).P("id").S()
	for i := 0; i < 2; i++ {
		got := a.call("POST", pre+"/pos/sales/"+saleID+"/returns", map[string]any{
			"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "One unit back",
			"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "3.00",
		}, http.StatusCreated)
		if got.P("total").S() != "3.00" {
			t.Errorf("baseline return %d total %s, want the old independent rounding of 3.00", i+1, got.P("total").S())
		}
	}
	var sum string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT COALESCE(sum(total), 0)::text FROM pos_returns WHERE sale_id = $1 AND status = 'posted'`, saleID).Scan(&sum); err != nil {
		t.Fatal(err)
	}
	if sum != "6.00" {
		t.Errorf("baseline posted two one-unit returns summing %s, want 6.00", sum)
	}
}

func baselineA02(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	bhw := br("SPJT", "BHW")
	item := mkItem(t, a, "SPJT", unique("A2"), "7306", "NOS", "2", "1", "0")
	sup := mkSupplier(t, a, "SPJT", "27")
	billOn(t, a, "SPJT", bhw, sup, today(), line{item, "7306", "NOS", "9999", "1", "0"})
	billOn(t, a, "SPJT", bhw, sup, today(), line{item, "7306", "NOS", "1", "50", "0"})
	move := a.get(pre+"/reports/inventory?from="+today()+"&to="+today()+"&branch="+bhw).P("report.rows").Find("itemId", item)
	age := a.get(pre+"/reports/inventory?view=ageing&asOf="+today()+"&branch="+bhw).P("report.rows").Find("itemId", item)
	if move.P("value").S() != "10049.00" || age.P("value").S() != "10000.00" {
		t.Errorf("baseline movement %s ageing %s, want 10049.00 and 10000.00", move.P("value").S(), age.P("value").S())
	}
}

func baselineA02FIFO(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJF")
	before := a.get(pre + "/admin/company").P("company.costingMethod").S()
	ok(t, a, "PUT", pre+"/admin/company/costing", map[string]string{"method": "fifo"})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/company/costing", map[string]string{"method": before}) })
	branch := br("SPJF", "DEP")
	item := mkItem(t, a, "SPJF", unique("A2"), "1006", "BAG", "2", "1", "0")
	sup := mkSupplier(t, a, "SPJF", "27")
	billOn(t, a, "SPJF", branch, sup, today(), line{item, "1006", "BAG", "9999", "1", "0"})
	billOn(t, a, "SPJF", branch, sup, today(), line{item, "1006", "BAG", "1", "50", "0"})
	move := a.get(pre+"/reports/inventory?from="+today()+"&to="+today()+"&branch="+branch).P("report.rows").Find("itemId", item)
	age := a.get(pre+"/reports/inventory?view=ageing&asOf="+today()+"&branch="+branch).P("report.rows").Find("itemId", item)
	if move.P("value").S() != "10049.00" || age.P("value").S() != "10000.00" {
		t.Errorf("baseline FIFO movement %s ageing %s, want 10049.00 and 10000.00", move.P("value").S(), age.P("value").S())
	}
}

func baselineA05Branch(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	st, _ := a.status("GET", pre+"/reports/sales?from="+today()+"&to="+today()+"&branch=not-a-uuid", nil)
	if st != http.StatusOK {
		t.Errorf("baseline sales report with an unreadable branch: %d, want 200", st)
	}
}

func baselineA05Export(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	company := strings.TrimPrefix(pre, "/c/")
	p := dbPool(t)
	var user string
	if err := p.QueryRow(context.Background(), `SELECT id::text FROM users WHERE email = 'admin@spj.local'`).Scan(&user); err != nil {
		t.Fatal(err)
	}
	var have int
	if err := p.QueryRow(context.Background(), `SELECT count(*) FROM items WHERE company_id = $1`, company).Scan(&have); err != nil {
		t.Fatal(err)
	}
	if need := 20001 - have; need > 0 {
		if _, err := p.Exec(context.Background(), `
			INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate, reorder_level, created_by)
			SELECT gen_random_uuid(), $1, $2 || lpad(g::text, 5, '0'), 'Cap item ' || g, 'goods', '7306', 'NOS', 1, 1, 0, 0, $3
			  FROM generate_series(1, $4) g`, company, unique("Z"), user, need); err != nil {
			t.Fatal(err)
		}
	}
	st, body, _ := a.raw("GET", pre+"/inventory/items/export", nil)
	if st != http.StatusOK {
		t.Fatalf("baseline item export: %d", st)
	}
	if strings.Contains(string(body), "Incomplete") {
		t.Errorf("baseline export already says it is incomplete")
	}
	data := 0
	for i, line := range strings.Split(strings.TrimSpace(string(body)), "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue
		}
		data++
	}
	if data != 20000 {
		t.Errorf("baseline export of 20001 items wrote %d data rows, want 20000 with no incomplete note", data)
	}
}
