package regression

// Manufacturing, BOMs and by-products (#9, #20) and the counter: POS sales, returns and IGST (#10, #20).

import (
	"net/http"
	"testing"

	"github.com/google/uuid"
)

func TestPR09_BOMProductionAndByProducts(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJF")
	bhw := br("SPJF", "CHK")
	rm1 := mkItem(t, a, "SPJF", unique("RM"), "7208", "KGS", "150", "100", "18")
	rm2 := mkItem(t, a, "SPJF", unique("RM"), "7208", "KGS", "80", "50", "18")
	fg := mkItem(t, a, "SPJF", unique("FG"), "7308", "NOS", "2000", "0", "18")
	byp := mkItem(t, a, "SPJF", unique("BY"), "7204", "KGS", "100", "0", "18")
	sup := mkSupplier(t, a, "SPJF", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJF", bhw, sup,
		line{rm1, "7208", "KGS", "10", "100", "18"}, line{rm2, "7208", "KGS", "20", "50", "18"}))
	bom := a.call("POST", pre+"/manufacturing/boms", map[string]any{"code": unique("B"), "name": "Regression frame", "itemId": fg,
		"outputQty": "1", "overhead": "50", "lines": []map[string]string{{"itemId": rm1, "qty": "2"}, {"itemId": rm2, "qty": "4"}}}, http.StatusCreated).P("id").S()
	order := func(qty string, outputs []map[string]string) string {
		body := map[string]any{"branchId": bhw, "bomId": bom, "itemId": fg, "qty": qty, "date": today()}
		if outputs != nil {
			body["outputs"] = outputs
		}
		st, out := a.callKey("POST", pre+"/manufacturing/production", uuid.NewString(), body)
		if st != http.StatusCreated {
			t.Fatalf("production order: %d %s", st, clip(out))
		}
		return decode(t, out).P("id").S()
	}
	// More than the branch holds: completion is refused and nothing moves.
	big := order("100", nil)
	v := a.get(pre + "/manufacturing/production/" + big).P("order.version").S()
	if st, code := a.status("POST", pre+"/manufacturing/production/"+big+"/complete", map[string]any{"version": atoi(v)}); st < 400 {
		t.Errorf("completing an order without the materials: %d %s, want a refusal", st, code)
	}
	if q := stockOf(t, a, "SPJF", rm1).P("total").F(); q != 10 {
		t.Errorf("material after the refused completion: %.3f, want 10", q)
	}
	ord := order("2", []map[string]string{{"itemId": byp, "qty": "1", "rate": "100"}})
	got := a.get(pre + "/manufacturing/production/" + ord)
	v = got.P("order.version").S()
	if v == "" {
		v = got.P("version").S()
	}
	a.call("POST", pre+"/manufacturing/production/"+ord+"/complete", map[string]any{"version": atoi(v)}, http.StatusOK)
	for _, c := range []struct {
		name, id string
		qty      float64
	}{{"first material", rm1, 6}, {"second material", rm2, 12}, {"finished item", fg, 2}, {"by-product", byp, 1}} {
		if q := stockOf(t, a, "SPJF", c.id).P("total").F(); q != c.qty {
			t.Errorf("%s after production: %.3f, want %.3f", c.name, q, c.qty)
		}
	}
	// Materials 4 x 100 + 8 x 50 = 800, overhead 2 x 50 = 100; the by-product takes 100 at its rate.
	fgv, byv := stockOf(t, a, "SPJF", fg).P("value").F(), stockOf(t, a, "SPJF", byp).P("value").F()
	t.Logf("finished value %.2f, by-product value %.2f", fgv, byv)
	eqMoney(t, "finished plus by-product value", fgv+byv, 900)
	eqMoney(t, "by-product value", byv, 100)
	// A completed order cannot be completed twice.
	if st, _ := a.status("POST", pre+"/manufacturing/production/"+ord+"/complete", map[string]any{"version": atoi(v)}); st < 400 {
		t.Errorf("a second completion: %d, want a refusal", st)
	}
}

func TestPR10_CounterSaleReturnAndIGST(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJR")
	bhw := br("SPJR", "AND")
	item := mkItem(t, a, "SPJR", unique("PS"), "8516", "NOS", "1180", "500", "18")
	sup := mkSupplier(t, a, "SPJR", "27")
	approve(t, a, pre+"/purchase/bills/"+mkBill(t, a, "SPJR", bhw, sup, line{item, "8516", "NOS", "10", "500", "18"}))
	ses := a.call("POST", pre+"/pos/sessions", map[string]any{"branchId": bhw, "openingCash": "1000"}, http.StatusCreated).P("id").S()
	sale := func(key, gstinNo, pos string, qty, amount string) (int, J) {
		body := map[string]any{"idempotencyKey": key, "sessionId": ses, "customerName": "Walk-in", "customerGstin": gstinNo, "placeOfSupply": pos,
			"lines": []map[string]string{{"itemId": item, "qty": qty, "price": "1180"}}, "cash": amount, "tendered": amount}
		st, out := a.do("POST", pre+"/pos/sales", body)
		return st, decode(t, out)
	}
	key := uuid.NewString()
	st, s1 := sale(key, "", "", "2", "2360")
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("counter sale: %d %s", st, clip([]byte(s1.S())))
	}
	id := s1.P("id").S()
	// The same key again returns the same sale, not a second one.
	if _, again := sale(key, "", "", "2", "2360"); again.P("id").S() != id {
		t.Errorf("a repeated sale with the same key made another sale")
	}
	if q := stockOf(t, a, "SPJR", item).P("total").F(); q != 8 {
		t.Errorf("stock after the counter sale: %.3f, want 8", q)
	}
	got := a.get(pre + "/pos/sales/" + id)
	t.Logf("counter sale: %s", clip([]byte(got.S())))
	// Return one with a cash refund.
	rst, rout := a.do("POST", pre+"/pos/sales/"+id+"/returns", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Damaged",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "1"}}, "cash": "1180"})
	if rst != http.StatusCreated && rst != http.StatusOK {
		t.Fatalf("counter return: %d %s", rst, clip(rout))
	}
	if q := stockOf(t, a, "SPJR", item).P("total").F(); q != 9 {
		t.Errorf("stock after the return: %.3f, want 9", q)
	}
	// Returning more than is left is refused.
	if st, _ := a.status("POST", pre+"/pos/sales/"+id+"/returns", map[string]any{"idempotencyKey": uuid.NewString(), "sessionId": ses, "reason": "Again",
		"lines": []map[string]any{{"saleLineNo": 1, "qty": "5"}}, "cash": "5900"}); st < 400 {
		t.Errorf("returning more than was sold: %d, want a refusal", st)
	}
	// A registered buyer from Jharkhand at a Maharashtra counter pays IGST.
	st, s2 := sale(uuid.NewString(), gstin("20"), "20", "1", "1180")
	if st != http.StatusCreated && st != http.StatusOK {
		t.Fatalf("inter-state counter sale: %d %s", st, clip([]byte(s2.S())))
	}
	inter := a.get(pre + "/pos/sales/" + s2.P("id").S())
	if f := findMoney(inter, "igst"); f <= 0 {
		t.Errorf("inter-state counter sale has no IGST: %s", clip([]byte(inter.S())))
	}
	if f := findMoney(inter, "cgst"); f != 0 {
		t.Errorf("inter-state counter sale charged CGST %.2f", f)
	}
}
