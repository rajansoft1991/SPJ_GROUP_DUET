package finance_test

import (
	"context"
	"testing"

	"spjerp/internal/tax"
)

// TestFinanceApproveChecksVersion refuses approval of a draft the reviewer did not see.
func TestFinanceApproveChecksVersion(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	day := w.today.Format(tax.DateLayout)

	for _, kind := range []string{"receipt", "payment"} {
		party := w.customer
		if kind == "payment" {
			party = w.supplier
		}
		st, out := w.call("POST", "/finance/payments", map[string]any{
			"kind": kind, "branchId": w.branch, "partyId": party, "accountId": w.cash,
			"date": day, "amount": "100.00", "mode": "cash", "narration": "Synthetic stale approval",
		})
		if st != 201 {
			t.Fatalf("%s draft: %d %v", kind, st, out)
		}
		id := out["id"].(string)
		st, doc := w.call("GET", "/finance/payments/"+id, nil)
		if st != 200 || doc["version"].(float64) != 1 || doc["amount"] != "100.00" {
			t.Fatalf("%s opened: %d %v", kind, st, doc)
		}
		st, out = w.call("PUT", "/finance/payments/"+id, map[string]any{
			"kind": kind, "branchId": w.branch, "partyId": party, "accountId": w.cash,
			"date": day, "amount": "120.00", "mode": "cash", "narration": "Synthetic stale approval", "version": 1,
		})
		if st != 200 {
			t.Fatalf("%s edit: %d %v", kind, st, out)
		}
		st, out = w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1})
		if st != 409 {
			t.Fatalf("%s stale approve: %d %v", kind, st, out)
		}
		st, doc = w.call("GET", "/finance/payments/"+id, nil)
		if st != 200 || doc["status"] != "draft" || doc["amount"] != "120.00" || doc["version"].(float64) != 2 || doc["number"] != nil {
			t.Fatalf("%s changed after stale approve: %d %v", kind, st, doc)
		}
		var journals, allocations int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'finance.payment' AND source_id = $1`, id).Scan(&journals); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM payment_allocations WHERE payment_id = $1`, id).Scan(&allocations); err != nil {
			t.Fatal(err)
		}
		if journals != 0 || allocations != 0 {
			t.Fatalf("%s stale approve posted journals %d allocations %d", kind, journals, allocations)
		}
		st, out = w.call("POST", "/finance/payments/"+id+"/approve", nil)
		if st < 400 {
			t.Fatalf("%s missing version approved: %d %v", kind, st, out)
		}
		st, out = w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 2})
		if st != 200 {
			t.Fatalf("%s approve reviewed version: %d %v", kind, st, out)
		}
		st, doc = w.call("GET", "/finance/payments/"+id, nil)
		if st != 200 || doc["status"] != "posted" || doc["amount"] != "120.00" {
			t.Fatalf("%s posted: %d %v", kind, st, doc)
		}
		st, out = w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 2})
		if st != 409 {
			t.Fatalf("%s second approve: %d %v", kind, st, out)
		}
	}

	st, out := w.call("POST", "/finance/payments", map[string]any{
		"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.cash,
		"date": day, "amount": "50.00", "mode": "cash", "narration": "Synthetic parallel approval",
	})
	if st != 201 {
		t.Fatalf("parallel draft: %d %v", st, out)
	}
	id := out["id"].(string)
	start := make(chan struct{})
	results := make(chan int, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			st, _ := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1})
			results <- st
		}()
	}
	close(start)
	a, b := <-results, <-results
	if !((a == 200 && b == 409) || (a == 409 && b == 200)) {
		t.Fatalf("parallel approve statuses %d %d", a, b)
	}
	var journals int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE source = 'finance.payment' AND source_id = $1`, id).Scan(&journals); err != nil {
		t.Fatal(err)
	}
	if journals != 1 {
		t.Fatalf("parallel approve journals %d", journals)
	}
}
