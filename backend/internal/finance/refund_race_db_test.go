package finance_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/tax"
)

// DUET-FIX 03 correction: what is set against bills and what approved refunds pay back never pass
// the advance, even when two refunds, or a refund and an allocation, are approved at the same
// moment. The one that loses is refused and posts nothing.
func TestRefundAdvanceRace(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	today := w.today.Format(tax.DateLayout)
	advance := func(n int) string {
		t.Helper()
		st, out := w.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.bank,
			"date": today, "amount": "1000", "mode": "transfer", "instrumentNo": fmt.Sprintf("UTRRACE%d", n), "narration": "Synthetic advance"})
		if st != 201 {
			t.Fatalf("advance: %d %v", st, out)
		}
		id := out["id"].(string)
		if st, out := w.call("POST", "/finance/payments/"+id+"/approve", nil); st != 200 {
			t.Fatalf("approve advance: %d %v", st, out)
		}
		return id
	}
	refund := func(adv, amount string) string {
		t.Helper()
		st, out := w.call("POST", "/finance/journals", map[string]any{"voucherType": "RF", "branchId": w.branch, "date": today, "narration": "Synthetic advance returned",
			"refundOf": adv, "lines": []map[string]any{{"accountId": w.receivables, "partyId": w.customer, "debit": amount}, {"accountId": w.bank, "credit": amount}}})
		if st != 201 {
			t.Fatalf("refund draft: %d %v", st, out)
		}
		return out["id"].(string)
	}
	together := func(fs ...func() int) []int {
		var wg sync.WaitGroup
		start := make(chan struct{})
		got := make([]int, len(fs))
		for i, f := range fs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				got[i] = f()
			}()
		}
		close(start)
		wg.Wait()
		return got
	}
	// use is what allocations and approved refunds take of the advance, in rupees, read from the
	// database rather than the screen.
	use := func(adv string) (alloc, refunded string) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT COALESCE((SELECT sum(amount) FROM payment_allocations WHERE payment_id = $1), 0)::numeric(14,2)::text,
			COALESCE((SELECT sum(l.debit + l.credit) FROM journal_entries e JOIN journal_lines l ON l.entry_id = e.id
			   WHERE e.refund_payment_id = $1 AND e.status = 'posted' AND l.party_type IS NOT NULL), 0)::numeric(14,2)::text`, adv).Scan(&alloc, &refunded); err != nil {
			t.Fatal(err)
		}
		return alloc, refunded
	}
	draftOnly := func(id string) {
		t.Helper()
		var status string
		var no *string
		if err := pool.QueryRow(ctx, `SELECT status, entry_no FROM journal_entries WHERE id = $1`, id).Scan(&status, &no); err != nil {
			t.Fatal(err)
		}
		if status != "draft" || no != nil {
			t.Fatalf("the refused refund was posted: status %s number %v", status, no)
		}
	}
	approve := func(id string) func() int {
		return func() int { st, _ := w.call("POST", "/finance/journals/"+id+"/approve", nil); return st }
	}

	// Two refunds of ₹700 each on one ₹1,000 advance, approved together: one passes.
	for round := 0; round < 4; round++ {
		adv := advance(round)
		a, b := refund(adv, "700"), refund(adv, "700")
		got := together(approve(a), approve(b))
		won := map[int]int{}
		for _, st := range got {
			won[st]++
		}
		if won[200] != 1 || won[409] != 1 {
			t.Fatalf("round %d: two refunds approved together: %v", round, got)
		}
		if _, refunded := use(adv); refunded != "700.00" {
			t.Fatalf("round %d: refunded %s of the ₹1,000 advance, want 700.00", round, refunded)
		}
		if got[0] == 200 {
			draftOnly(b)
		} else {
			draftOnly(a)
		}
	}

	// A refund of ₹700 approved while ₹700 of the same advance is set against an invoice: one passes.
	var typ, user uuid.UUID
	if err := pool.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1`, w.company).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 4; round++ {
		adv := advance(10 + round)
		if err := pool.QueryRow(ctx, `SELECT created_by FROM payments WHERE id = $1`, adv).Scan(&user); err != nil {
			t.Fatal(err)
		}
		inv := uuid.New()
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		tx, err := c.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO sales_invoices (id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, created_by, status, invoice_no)
			VALUES ($1, $2, $3, $4, $5, $5, $6, '{"name":"Synthetic buyer"}', '20', 'intra', 700, 0, 0, 0, 0, 700, $7, 'posted', $8)`,
			inv, w.company, w.branch, typ, w.today, w.customer, user, fmt.Sprintf("RACE/%d", round)); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		c.Release()
		rf := refund(adv, "700")
		_, d := w.call("GET", "/finance/payments/"+adv, nil)
		got := together(approve(rf), func() int {
			st, _ := w.call("PUT", "/finance/payments/"+adv+"/allocations", map[string]any{"version": d["version"],
				"allocations": []map[string]any{{"docId": inv, "amount": "700"}}})
			return st
		})
		alloc, refunded := use(adv)
		switch {
		case got[0] == 200 && got[1] == 422 && alloc == "0.00" && refunded == "700.00":
		case got[0] == 409 && got[1] == 200 && alloc == "700.00" && refunded == "0.00":
			draftOnly(rf)
		default:
			t.Fatalf("round %d: refund %d, allocation %d: allocated %s, refunded %s of ₹1,000", round, got[0], got[1], alloc, refunded)
		}
	}
}
