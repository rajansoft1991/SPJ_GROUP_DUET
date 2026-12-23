package regression

import (
	"context"
	"net/http"
	"testing"

	"github.com/google/uuid"
)

// TestG01_ReceiptTotalsMatchTheSavedSale checks that the saved counter sale, its lines and the
// cash taken agree in paise. The receipt adds the same line amounts.
func TestG01_ReceiptTotalsMatchTheSavedSale(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	branch := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("G5"), "8516", "NOS", "10.10", "5.00", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", branch, sup, line{item, "8516", "NOS", "5", "5.00", "18"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": branch, "openingCash": "500"}, http.StatusCreated).P("id").S()
	closePOS(t, a, pre, ses)
	sale := a.call("POST", pre+"/pos/sales", map[string]any{
		"idempotencyKey": uuid.NewString(), "sessionId": ses,
		"lines": []map[string]string{{"itemId": item, "qty": "3", "price": "10.10"}},
		"cash":  "30.00", "tendered": "30.00",
	}, http.StatusCreated)
	id := sale.P("id").S()
	var header, lines, roundOff, cash, cgst, lineCGST string
	err := dbPool(t).QueryRow(context.Background(), `
		SELECT s.total::text, COALESCE(sum(l.total), 0)::text, s.round_off::text, s.cash::text,
		       s.cgst::text, COALESCE(sum(l.cgst), 0)::text
		  FROM pos_sales s JOIN pos_sale_lines l ON l.sale_id = s.id
		 WHERE s.id = $1 GROUP BY s.total, s.round_off, s.cash, s.cgst`, id).Scan(&header, &lines, &roundOff, &cash, &cgst, &lineCGST)
	if err != nil {
		t.Fatal(err)
	}
	if cgst != lineCGST {
		t.Errorf("sale CGST %s, line CGST %s", cgst, lineCGST)
	}
	if cash != header {
		t.Errorf("cash %s, sale total %s", cash, header)
	}
	var balanced bool
	if err := dbPool(t).QueryRow(context.Background(), `
		SELECT s.total = sum(l.total) + s.round_off AND s.cash + s.upi + s.card = s.total
		  FROM pos_sales s JOIN pos_sale_lines l ON l.sale_id = s.id
		 WHERE s.id = $1 GROUP BY s.total, s.round_off, s.cash, s.upi, s.card`, id).Scan(&balanced); err != nil {
		t.Fatal(err)
	}
	if !balanced {
		t.Errorf("saved sale total %s, lines %s, round off %s and cash %s do not agree", header, lines, roundOff, cash)
	}
	got := a.get(pre + "/pos/sales/" + id)
	if got.P("sale.total").S() != header && got.P("total").S() != header {
		t.Errorf("sale view total does not match the saved total %s: %s", header, clip([]byte(got.S())))
	}
	if cash == "" {
		t.Error("saved sale has no cash amount")
	}
}
