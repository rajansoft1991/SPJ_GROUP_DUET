package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// TestCNFReviewedPost is CNF-05, CNF-06 and CNF-07 on synthetic data.
// CNF-05: a fee bill posts exactly what its preview showed. The preview of 100 MT at 10 a tonne
// (1,000 before tax) is stale once another operator adds 20 MT, cancels an entry, replaces one at an
// equal total, changes the agreement or enters a backdated receipt: the post is refused with the
// refreshed preview and makes no invoice, journal or link; posting from the refreshed preview bills
// 1,200. CNF-06: an edit and a cancel of the same lifting certificate, released together from a
// deterministic barrier, serialize without a deadlock. CNF-07: a zero-fee-only preview says nothing
// can be invoiced and lists its sources; a mixed bill lists the no-charge sources it would link, and
// once linked they cannot be cancelled (the demo policy, unchanged).
func TestCNFReviewedPost(t *testing.T) {
	w := newBillingWorld(t, "cnf")
	base := w.base + "/cnf"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	id := func(b []byte) string { t.Helper(); return w.field(b, "id") }
	ctx := context.Background()
	fee := id(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "CFFEE", "name": "C&F handling service", "kind": "service", "hsn": "996729",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "18", "reorderLevel": "0"}))
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNF", "name": "Synthetic Fertilisers Ltd", "customerId": w.cust}))
	g := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA50", "name": "Synthetic urea 50 kg", "bagKg": "50"}))
	party := id(w.must(201, "POST", base+"/parties", map[string]any{"principalId": pr, "code": "D1", "name": "Synthetic dealer"}))
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-30), "receiptRate": "10", "dispatchRate": "0", "itemId": fee})
	n := 0
	receipt := func(d, qty string) string {
		t.Helper()
		n++
		doc := "CH-" + string(rune('A'+n))
		return id(w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": d,
			"quantity": qty, "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"}))
	}
	period := map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-10), "periodTo": day(0)}
	type preview struct {
		Taxable, Token string
		Postable       bool
		ZeroSources    []struct{ Kind, ID, No, Quantity string }
	}
	read := func() preview {
		t.Helper()
		var p preview
		if err := json.Unmarshal(w.must(200, "GET", base+"/bills/preview?branchId="+br+"&principalId="+pr+"&periodFrom="+day(-10)+"&periodTo="+day(0), nil), &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	records := func() string {
		t.Helper()
		var s string
		if err := w.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM sales_invoices)::text || '|' || (SELECT count(*) FROM journal_entries)::text || '|' || (SELECT count(*) FROM cnf_bills)::text || '|' ||
			(SELECT count(*) FROM cnf_receipts WHERE bill_id IS NOT NULL)::text || '|' || (SELECT count(*) FROM cnf_liftings WHERE bill_id IS NOT NULL)::text`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	post := func(token string) (int, []byte) {
		body := map[string]any{"previewToken": token}
		for k, v := range period {
			body[k] = v
		}
		return w.call("POST", base+"/bills", body)
	}
	stale := func(what, token, wantTaxable string) {
		t.Helper()
		pre := records()
		st, b := post(token)
		if st != 409 || !strings.Contains(string(b), "preview_changed") {
			t.Fatalf("%s: post from the stale preview %d %s", what, st, b)
		}
		var e struct {
			Error struct{ Details preview }
		}
		if err := json.Unmarshal(b, &e); err != nil || e.Error.Details.Taxable != wantTaxable || e.Error.Details.Token == "" {
			t.Fatalf("%s: refreshed preview %+v %v", what, e.Error.Details, err)
		}
		if post := records(); post != pre {
			t.Fatalf("%s: a refused post changed records: %s to %s", what, pre, post)
		}
	}

	// A post without a preview is refused.
	if st, b := w.call("POST", base+"/bills", period); st != 422 || !strings.Contains(string(b), "previewToken") {
		t.Fatalf("post without a preview: %d %s", st, b)
	}
	// 100 MT at 10 = 1,000 reviewed; 20 MT more added by another operator before Post.
	r100 := receipt(day(-5), "100")
	p1 := read()
	if p1.Taxable != "1000.00" || !p1.Postable {
		t.Fatalf("preview of 100 MT: %+v", p1)
	}
	r20 := receipt(day(-4), "20")
	stale("20 MT added", p1.Token, "1200.00")
	// Cancelled between preview and post.
	p2 := read()
	w.must(204, "POST", base+"/receipts/"+r20+"/cancel", map[string]any{"reason": "Synthetic wrong entry"})
	stale("an entry cancelled", p2.Token, "1000.00")
	// Replaced at an equal total: cancel the 100 and enter another 100.
	p3 := read()
	w.must(204, "POST", base+"/receipts/"+r100+"/cancel", map[string]any{"reason": "Synthetic wrong challan"})
	receipt(day(-5), "100")
	stale("an entry replaced at an equal total", p3.Token, "1000.00")
	// The agreement changes: a new fee from an earlier day than the entry.
	p4 := read()
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-6), "receiptRate": "12", "dispatchRate": "0", "itemId": fee})
	stale("the agreement changed", p4.Token, "1200.00")
	// A backdated receipt entered late.
	p5 := read()
	receipt(day(-8), "10")
	stale("a backdated entry", p5.Token, "1300.00") // 10 MT at 10 (before day -6) + 100 MT at 12
	// Posting from the fresh preview bills what it shows: 1,300 + GST 18% = 1,534.
	p6 := read()
	st, b := post(p6.Token)
	if st != 201 || w.field(b, "total") != "1534.00" {
		t.Fatalf("post from the fresh preview: %d %s", st, b)
	}

	// CNF-07: dispatches are at zero fee. A zero-only preview offers nothing to post and lists them.
	o := id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-1", "orderDate": day(-3), "partyId": party, "productId": urea, "quantity": "100"}))
	gp := id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": day(-2), "truckNo": "JH01SY0001", "quantity": "60"}))
	lcA := id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "20", "docNo": "LC-A"}))
	zp := read()
	if zp.Postable || zp.Taxable != "0.00" || len(zp.ZeroSources) != 1 || zp.ZeroSources[0].ID != lcA {
		t.Fatalf("zero-only preview: %+v", zp)
	}
	pre := records()
	if st, b := post(zp.Token); st != 409 || !strings.Contains(string(b), "Nothing of") || records() != pre {
		t.Fatalf("zero-only post: %d %s", st, b)
	}

	// CNF-06: an edit and a cancel of certificate A wait behind a lock on its gate pass, the cancel
	// first, then both are released: they serialize, with no deadlock and no partial change.
	hold, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := hold.Exec(ctx, `SELECT 1 FROM cnf_gate_passes WHERE id = $1 FOR UPDATE`, gp); err != nil {
		t.Fatal(err)
	}
	waiting := func(want int) {
		t.Helper()
		for i := 0; i < 200; i++ {
			if w.count(`SELECT count(*) FROM pg_locks WHERE NOT granted AND locktype IN ('transactionid', 'tuple')`) >= want {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %d waiters", want)
	}
	type res struct {
		st int
		b  []byte
	}
	cancelDone, editDone := make(chan res, 1), make(chan res, 1)
	go func() {
		st, b := w.call("POST", base+"/liftings/"+lcA+"/cancel", map[string]any{"reason": "Synthetic concurrent cancel"})
		cancelDone <- res{st, b}
	}()
	waiting(1)
	go func() {
		st, b := w.call("PUT", base+"/liftings/"+lcA, map[string]any{"docNo": "LC-A2", "remarks": "Synthetic concurrent edit"})
		editDone <- res{st, b}
	}()
	waiting(2)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var c, e res
	for i := 0; i < 2; i++ {
		select {
		case c = <-cancelDone:
		case e = <-editDone:
		case <-time.After(15 * time.Second):
			t.Fatal("the edit and the cancel did not finish")
		}
	}
	if c.st != 204 || (e.st != 204 && !(e.st == 409 && strings.Contains(string(e.b), "cancelled"))) {
		t.Fatalf("cancel %d %s; edit %d %s", c.st, c.b, e.st, e.b)
	}
	var cancelled bool
	var docNo string
	if err := w.pool.QueryRow(ctx, `SELECT cancelled_at IS NOT NULL, doc_no FROM cnf_liftings WHERE id = $1`, lcA).Scan(&cancelled, &docNo); err != nil || !cancelled {
		t.Fatalf("certificate A after both: cancelled %v doc %s %v", cancelled, docNo, err)
	}

	// CNF-07, mixed: a receipt at 12 and a zero-fee certificate. The preview lists the certificate as
	// a no-charge source the bill would link; once linked it cannot be cancelled.
	receipt(day(-1), "5")
	lcB := id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-1), "quantity": "10", "docNo": "LC-B"}))
	mp := read()
	if !mp.Postable || mp.Taxable != "60.00" || len(mp.ZeroSources) != 1 || mp.ZeroSources[0].ID != lcB || mp.ZeroSources[0].No != "LC-B" {
		t.Fatalf("mixed preview: %+v", mp)
	}
	if st, b := post(mp.Token); st != 201 {
		t.Fatalf("mixed post: %d %s", st, b)
	}
	if st, b := w.call("POST", base+"/liftings/"+lcB+"/cancel", map[string]any{"reason": "Synthetic"}); st != 409 || !strings.Contains(string(b), "on a fee bill") {
		t.Fatalf("cancel of a linked no-charge certificate: %d %s", st, b)
	}
}
