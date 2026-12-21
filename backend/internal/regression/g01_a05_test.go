package regression

import (
	"bytes"
	"context"
	"encoding/csv"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestG01_A05_WrongBranchFilterIsRefused checks that a branch filter which is not a branch of the
// company is refused. An unreadable value used to be ignored, and the report then showed every branch.
func TestG01_A05_WrongBranchFilterIsRefused(t *testing.T) {
	need(t)
	if !fixPresent(t, "backend/internal/reports/handler.go", "errBadBranch") {
		baselineA05Branch(t)
		return
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	pun := br("SPJT", "PUN")
	item := mkItem(t, a, "SPJT", unique("A5"), "7306", "NOS", "10", "5", "0")
	cust := mkCustomer(t, a, "SPJT", "27")
	sup := mkSupplier(t, a, "SPJT", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", pun, sup, line{item, "7306", "NOS", "2", "5", "0"}))
	approve(t, a, pre+"/sales/invoices/"+mkInvoice(t, a, "SPJT", pun, cust, line{item, "7306", "NOS", "1", "10", "0"}))
	bhw := br("SPJT", "BHW")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "2", "5", "0"}))
	approve(t, a, pre+"/sales/invoices/"+mkInvoice(t, a, "SPJT", bhw, cust, line{item, "7306", "NOS", "1", "10", "0"}))

	period := "?from=" + today() + "&to=" + today()
	all := a.get(pre + "/reports/sales" + period).P("report.documents").F()
	one := a.get(pre + "/reports/sales" + period + "&branch=" + pun).P("report.documents").F()
	if all == one {
		t.Fatalf("sales documents all branches %v and Pune %v did not differ, so the filter check is not meaningful", all, one)
	}

	other := br("SPJR", "AND")
	for _, path := range []string{
		pre + "/reports/sales" + period,
		pre + "/reports/sales/export" + period,
		pre + "/reports/inventory" + period,
		pre + "/reports/inventory/export" + period,
		pre + "/reports/finance/trial-balance",
		pre + "/inventory/stock",
	} {
		sep := "?"
		if strings.Contains(path, "?") {
			sep = "&"
		}
		for _, bad := range []string{"not-a-uuid", uuid.NewString(), other} {
			st, code := a.status("GET", path+sep+"branch="+bad, nil)
			if st != http.StatusUnprocessableEntity {
				t.Errorf("%s branch=%s: %d %s, want 422", path, bad, st, code)
			}
		}
		if st, _ := a.status("GET", path+sep+"branch="+pun, nil); st != http.StatusOK {
			t.Errorf("%s with a real branch: %d, want 200", path, st)
		}
	}
}

// TestG01_A05_InventoryExportSaysWhenItStops checks the item export at the row cap. A file of
// 19,999 or 20,000 rows is complete. A file that stopped at 20,000 while more rows remain says so.
func TestG01_A05_InventoryExportSaysWhenItStops(t *testing.T) {
	need(t)
	if !fixPresent(t, "backend/internal/inventory/items.go", "exportTruncated") {
		baselineA05Export(t)
		return
	}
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
	add := func(n int) {
		t.Helper()
		if n <= 0 {
			return
		}
		if _, err := p.Exec(context.Background(), `
			INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate, reorder_level, created_by)
			SELECT gen_random_uuid(), $1, $2 || lpad(g::text, 5, '0'), 'Cap item ' || g, 'goods', '7306', 'NOS', 1, 1, 0, 0, $3
			  FROM generate_series(1, $4) g`, company, unique("Z"), user, n); err != nil {
			t.Fatal(err)
		}
	}
	export := func() (int, bool) {
		t.Helper()
		st, body, _ := a.raw("GET", pre+"/inventory/items/export", nil)
		if st == http.StatusUnprocessableEntity {
			return -1, true
		}
		if st != http.StatusOK {
			t.Fatalf("item export: %d %s", st, clip(body))
		}
		r := csv.NewReader(bytes.NewReader(body))
		r.FieldsPerRecord = -1
		recs, err := r.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		data, truncated := 0, false
		for i, rec := range recs {
			if i == 0 {
				continue
			}
			if len(rec) > 0 && strings.HasPrefix(rec[0], "Incomplete") {
				truncated = true
				continue
			}
			data++
		}
		return data, truncated
	}

	add(19999 - have)
	if data, truncated := export(); data != 19999 || truncated {
		t.Errorf("19999 items: %d data rows, truncated %v", data, truncated)
	}
	add(1)
	if data, truncated := export(); data != 20000 || truncated {
		t.Errorf("20000 items: %d data rows, truncated %v", data, truncated)
	}
	add(1)
	if data, refused := export(); data != -1 || !refused {
		t.Errorf("20001 items: %d data rows, refused %v, want a refusal and no partial file", data, refused)
	}
	add(1)
	if data, refused := export(); data != -1 || !refused {
		t.Errorf("20002 items: %d data rows, refused %v, want a refusal and no partial file", data, refused)
	}
}
