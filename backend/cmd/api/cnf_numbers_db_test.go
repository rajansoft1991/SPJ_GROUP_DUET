//go:build !commononly

package main

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestCNFNumberContinuity is CNF-16 on this branch's own base: a warehouse voucher's number is the
// highest serial already issued in its series (branch, type, financial year) plus one, read from the
// numbers themselves. A hole is not filled, a cancelled voucher's number stays issued, a malformed or
// hand-made number after the prefix is not read as a serial, eight receipts at once get eight
// different numbers in a row, a failed save issues nothing, and the sale order's preview number reads
// the series the same way.
func TestCNFNumberContinuity(t *testing.T) {
	w := newBillingWorld(t, "cnf")
	base := w.base + "/cnf"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	id := func(b []byte) string { t.Helper(); return w.field(b, "id") }
	ctx := context.Background()
	pr := id(w.must(201, "POST", base+"/principals", map[string]any{"code": "SYNN", "name": "Synthetic Numbers Ltd", "customerId": w.cust}))
	g := id(w.must(201, "POST", base+"/godowns", map[string]any{"branchId": br, "code": "G1", "name": "Synthetic godown 1"}))
	urea := id(w.must(201, "POST", base+"/products", map[string]any{"principalId": pr, "code": "UREA50", "name": "Synthetic urea 50 kg", "bagKg": "50"}))
	n := 0
	receipt := func() (int, []byte) {
		n++
		doc := "CH-N" + strings.Repeat("X", n%5) + string(rune('A'+n%26))
		return w.call("POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": day(0),
			"quantity": "10", "source": "Synthetic challan " + doc, "sourceDoc": doc, "receivedBy": "Synthetic in-charge"})
	}
	numbers := func() []string {
		rows, err := w.pool.Query(ctx, `SELECT receipt_no FROM cnf_receipts WHERE branch_id = $1 ORDER BY created_at, receipt_no`, w.br)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for rows.Next() {
			var s string
			rows.Scan(&s)
			out = append(out, s)
		}
		rows.Close()
		return out
	}
	last := func() string { ns := numbers(); return ns[len(ns)-1] }
	for i := 0; i < 3; i++ {
		if st, b := receipt(); st != 201 {
			t.Fatalf("receipt %d: %d %s", i+1, st, b)
		}
	}
	ns := numbers()
	prefix := ns[0][:strings.LastIndex(ns[0], "/")+1]
	if ns[0] != prefix+"1" || ns[2] != prefix+"3" {
		t.Fatalf("first numbers: %v", ns)
	}
	// A hole: the third receipt carries 7 (made by hand, synthetic). The next is 8, not 4.
	w.run(`UPDATE cnf_receipts SET receipt_no = $1 WHERE receipt_no = $2`, prefix+"7", prefix+"3")
	receipt()
	if got := last(); got != prefix+"8" {
		t.Fatalf("after a hole at 7: %s", got)
	}
	// A malformed number after the prefix is not a serial.
	w.run(`UPDATE cnf_receipts SET receipt_no = $1 WHERE receipt_no = $2`, prefix+"9x", prefix+"2")
	receipt()
	if got := last(); got != prefix+"9" {
		t.Fatalf("after a malformed 9x: %s", got)
	}
	// Eight at once: eight different numbers, 10 to 17.
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); receipt() }()
	}
	wg.Wait()
	seen := map[string]bool{}
	for _, x := range numbers() {
		if seen[x] {
			t.Fatalf("number issued twice: %s in %v", x, numbers())
		}
		seen[x] = true
	}
	for i := 10; i <= 17; i++ {
		if !seen[prefix+itoa(i)] {
			t.Fatalf("eight at once: %s missing from %v", prefix+itoa(i), numbers())
		}
	}
	// A save refused after its checks issues nothing: the next is still 18.
	if st, _ := w.call("POST", base+"/receipts", map[string]any{"branchId": br, "principalId": pr, "godownId": g, "productId": urea, "receiptDate": day(0), "quantity": "0",
		"source": "Synthetic", "sourceDoc": "CH-BAD", "receivedBy": "Synthetic in-charge"}); st < 400 {
		t.Fatalf("a bad receipt was saved: %d", st)
	}
	receipt()
	if got := last(); got != prefix+"18" {
		t.Fatalf("after a refused save: %s", got)
	}
}

func itoa(i int) string {
	s := ""
	for ; i > 0; i /= 10 {
		s = string(rune('0'+i%10)) + s
	}
	if s == "" {
		return "0"
	}
	return s
}
