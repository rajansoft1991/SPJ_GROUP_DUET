package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"spjerp/internal/cnf"
	"spjerp/internal/tax"
)

// TestCNFOneDataset is CNF-08 on synthetic data. A receipt committed exactly where the preview used
// to make its second read (a deterministic barrier) can no longer give fee lines from one state and
// a token from another: the preview's lines, total and sources agree, a post from it is refused with
// the refreshed preview, and the invoice posted from the fresh preview carries exactly its total. An
// LC renamed, or the fee agreement switched, while the preview is under review also refuses the
// post, with no invoice, journal or link.
func TestCNFOneDataset(t *testing.T) {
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
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-30), "receiptRate": "10", "dispatchRate": "5", "itemId": fee})
	n := 0
	receiptBody := func(d, qty string) map[string]any {
		n++
		doc := "CH-" + string(rune('A'+n))
		return map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": d,
			"quantity": qty, "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"}
	}
	type source struct{ Kind, ID, No, Quantity, Rate string }
	type preview struct {
		Taxable, Token string
		Postable       bool
		Lines          []struct{ Quantity, Rate, Amount string }
		Sources        []source
	}
	url := base + "/bills/preview?branchId=" + br + "&principalId=" + pr + "&periodFrom=" + day(-10) + "&periodTo=" + day(0)
	parse := func(b []byte) preview {
		t.Helper()
		var p preview
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p
	}
	read := func() preview { t.Helper(); return parse(w.must(200, "GET", url, nil)) }
	// The preview agrees with itself: its total is the sum of its lines, and the lines are its sources.
	consistent := func(what string, p preview) {
		t.Helper()
		var lines, srcs int64
		for _, l := range p.Lines {
			a, _ := tax.ParseFixed(l.Amount, 2)
			lines += a
		}
		for _, s := range p.Sources {
			q, _ := tax.ParseFixed(s.Quantity, 3)
			r, _ := tax.ParseFixed(s.Rate, 2)
			srcs += tax.MulDiv(q, r, 1, 1000)
		}
		tot, _ := tax.ParseFixed(p.Taxable, 2)
		if lines != tot || srcs != tot {
			t.Fatalf("%s: lines %d, sources %d, total %s", what, lines, srcs, p.Taxable)
		}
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
		return w.call("POST", base+"/bills", map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-10), "periodTo": day(0), "previewToken": token})
	}
	refused := func(what, token string) preview {
		t.Helper()
		pre := records()
		st, b := post(token)
		if st != 409 || !strings.Contains(string(b), "preview_changed") {
			t.Fatalf("%s: post from the reviewed preview %d %s", what, st, b)
		}
		if now := records(); now != pre {
			t.Fatalf("%s: a refused post changed records: %s to %s", what, pre, now)
		}
		var e struct{ Error struct{ Details preview } }
		if err := json.Unmarshal(b, &e); err != nil {
			t.Fatal(err)
		}
		return e.Error.Details
	}

	w.must(201, "POST", base+"/receipts", receiptBody(day(-5), "100"))
	// The fee agreement switched while under review: another agreement at the same fee, from an
	// earlier day than the entry.
	p0 := read()
	w.must(201, "POST", base+"/agreements", map[string]any{"branchId": br, "principalId": pr, "validFrom": day(-6), "receiptRate": "10", "dispatchRate": "5", "itemId": fee})
	if r := refused("agreement switched", p0.Token); r.Taxable != "1000.00" {
		t.Fatalf("refreshed after the switch (same fee, another agreement): %+v", r)
	}
	// Barrier: another operator's 20 MT commits right after the preview's read.
	var once sync.Once
	var injected int
	cnf.AfterFeeRead = func() {
		once.Do(func() { injected, _ = w.call("POST", base+"/receipts", receiptBody(day(-4), "20")) })
	}
	p1 := read()
	cnf.AfterFeeRead = nil
	if injected != 201 {
		t.Fatalf("barrier receipt: %d", injected)
	}
	consistent("preview read at the barrier", p1)
	if p1.Taxable != "1000.00" || len(p1.Sources) != 1 {
		t.Fatalf("preview read at the barrier shows %s over %d sources", p1.Taxable, len(p1.Sources))
	}
	fresh := refused("20 MT committed at the barrier", p1.Token)
	consistent("refreshed preview", fresh)
	if fresh.Taxable != "1200.00" {
		t.Fatalf("refreshed preview: %+v", fresh)
	}
	st, b := post(fresh.Token)
	if st != 201 || w.field(b, "total") != "1416.00" { // 1,200 + GST 18%
		t.Fatalf("post from the fresh preview: %d %s", st, b)
	}

	// An LC renamed while its preview is under review.
	o := id(w.must(201, "POST", base+"/orders", map[string]any{"branchId": br, "principalId": pr, "orderNo": "SO-1", "orderDate": day(-3), "partyId": party, "productId": urea, "quantity": "100"}))
	gp := id(w.must(201, "POST", base+"/gate-passes", map[string]any{"orderId": o, "godownId": g, "gpDate": day(-2), "truckNo": "JH01SY0001", "quantity": "60"}))
	lc := id(w.must(201, "POST", base+"/gate-passes/"+gp+"/liftings", map[string]any{"lcDate": day(-2), "quantity": "20", "docNo": "LC-A"}))
	p2 := read()
	consistent("LC preview", p2)
	if p2.Taxable != "100.00" || len(p2.Sources) != 1 || p2.Sources[0].No != "LC-A" {
		t.Fatalf("LC preview: %+v", p2)
	}
	w.must(204, "PUT", base+"/liftings/"+lc, map[string]any{"docNo": "LC-A-RENAMED", "remarks": "Synthetic rename"})
	if r := refused("LC renamed", p2.Token); len(r.Sources) != 1 || r.Sources[0].No != "LC-A-RENAMED" {
		t.Fatalf("refreshed after the rename: %+v", r)
	}
	p4 := read()
	if st, b := post(p4.Token); st != 201 || w.field(b, "total") != "118.00" {
		t.Fatalf("post after the rename: %d %s", st, b)
	}
}
