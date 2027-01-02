package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestCNFPostStatus is CNF-10 on synthetic data. A Post carries its own request key. The status of
// that key answers "not_posted" until the request commits and "posted" with its invoice after; the
// same key sent again returns the same bill and posts nothing more, even from a preview that no
// longer matches; a key belongs to its branch, principal and dates only.
func TestCNFPostStatus(t *testing.T) {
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
	ctx = context.Background()
	w.must(201, "POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": day(-2),
		"quantity": "100", "source": "Synthetic challan CH-S", "sourceDoc": "CH-S", "receivedBy": "Synthetic in-charge"})
	_ = party
	period := "branchId=" + br + "&principalId=" + pr + "&periodFrom=" + day(-10) + "&periodTo=" + day(0)
	var pv struct{ Token, Taxable string }
	json.Unmarshal(w.must(200, "GET", base+"/bills/preview?"+period, nil), &pv)
	key := uuid.NewString()
	type status struct {
		Status string
		Bill   *struct{ ID, InvoiceNo, Total, InvoiceStatus string }
	}
	statusOf := func(k, q string) status {
		t.Helper()
		var s status
		json.Unmarshal(w.must(200, "GET", base+"/bills/requests/"+k+"?"+q, nil), &s)
		return s
	}
	if s := statusOf(key, period); s.Status != "not_posted" || s.Bill != nil {
		t.Fatalf("status before the post: %+v", s)
	}
	body := map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-10), "periodTo": day(0), "previewToken": pv.Token, "requestKey": key}
	var made struct{ ID, InvoiceNo, Total string }
	json.Unmarshal(w.must(201, "POST", base+"/bills", body), &made)
	if made.InvoiceNo == "" || made.Total != "1180.00" {
		t.Fatalf("posted: %+v", made)
	}
	s := statusOf(key, period)
	if s.Status != "posted" || s.Bill == nil || s.Bill.ID != made.ID || s.Bill.InvoiceNo != made.InvoiceNo || s.Bill.Total != made.Total || s.Bill.InvoiceStatus != "posted" {
		t.Fatalf("status after the post: %+v", s)
	}
	count := func() string {
		var c string
		w.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM cnf_bills)::text || '|' || (SELECT count(*) FROM sales_invoices)::text || '|' || (SELECT count(*) FROM journal_entries)::text`).Scan(&c)
		return c
	}
	before := count()
	// The same request again (its answer was lost): the same bill, nothing more, though the preview
	// token no longer matches (its entries are billed now).
	var again struct{ ID, InvoiceNo string }
	json.Unmarshal(w.must(200, "POST", base+"/bills", body), &again)
	if again.ID != made.ID || again.InvoiceNo != made.InvoiceNo || count() != before {
		t.Fatalf("replay: %+v, records %s to %s", again, before, count())
	}
	// CNF-13: the same key with another preview token is a conflict, not the first bill; nothing more.
	body["previewToken"] = pv.Token + "-other"
	if st, b := w.call("POST", base+"/bills", body); st != 409 || !strings.Contains(string(b), "request_conflict") || count() != before {
		t.Fatalf("same key, other preview: %d %s", st, b)
	}
	body["previewToken"] = pv.Token
	var storedToken, storedHash string
	w.pool.QueryRow(ctx, `SELECT COALESCE(preview_token, ''), COALESCE(payload_hash, '') FROM cnf_bills WHERE id = $1`, made.ID).Scan(&storedToken, &storedHash)
	if storedToken != pv.Token || len(storedHash) != 64 {
		t.Fatalf("durable request fingerprint: %q %q", storedToken, storedHash)
	}
	// A new key from the stale preview is refused as changed; nothing is posted.
	body["requestKey"] = uuid.NewString()
	if st, b := w.call("POST", base+"/bills", body); st != 409 || !strings.Contains(string(b), "preview_changed") || count() != before {
		t.Fatalf("new key from a stale preview: %d %s", st, b)
	}
	// A key is answered only for its own branch, principal and dates.
	other := "branchId=" + br + "&principalId=" + pr + "&periodFrom=" + day(-9) + "&periodTo=" + day(0)
	if st, b := w.call("GET", base+"/bills/requests/"+key+"?"+other, nil); st != 409 || !strings.Contains(string(b), "request_other_bill") {
		t.Fatalf("status for other dates: %d %s", st, b)
	}
	if st, _ := w.call("GET", base+"/bills/requests/not-a-key?"+period, nil); st != 404 {
		t.Fatalf("a malformed key: %d", st)
	}
	if st, b := w.call("POST", base+"/bills", map[string]any{"branchId": br, "principalId": pr, "periodFrom": day(-10), "periodTo": day(0), "previewToken": pv.Token, "requestKey": "x"}); st != 422 || !strings.Contains(string(b), "requestKey") {
		t.Fatalf("a malformed request key: %d %s", st, b)
	}
	// CNF-13: the invoice that request made is cancelled in Common; the status says so, and the same
	// request again answers that invoice with its status, posting nothing.
	w.run(`UPDATE sales_invoices SET status = 'cancelled' WHERE id = (SELECT invoice_id FROM cnf_bills WHERE id = $1)`, made.ID)
	if s := statusOf(key, period); s.Status != "cancelled" || s.Bill == nil || s.Bill.InvoiceStatus != "cancelled" {
		t.Fatalf("status after the invoice was cancelled: %+v", s)
	}
	body["requestKey"] = key
	var replayed struct{ InvoiceNo, InvoiceStatus string }
	json.Unmarshal(w.must(200, "POST", base+"/bills", body), &replayed)
	if replayed.InvoiceNo != made.InvoiceNo || replayed.InvoiceStatus != "cancelled" || count() != before {
		t.Fatalf("replay of a cancelled invoice: %+v", replayed)
	}
}
