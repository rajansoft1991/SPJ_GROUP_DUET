package finance_test

import (
	"context"
	"fmt"
	"strings"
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
		if st, out := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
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
		return func() int {
			st, _ := w.call("POST", "/finance/journals/"+id+"/approve", map[string]any{"version": 1})
			return st
		}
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

// DUET-FIX 03 correction: a refund at a branch the user cannot open still uses up the advance, for
// the refund check, the allocation limit and cancelling the advance; the user is not shown it.
func TestRefundAdvanceOtherBranch(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	today := w.today.Format(tax.DateLayout)
	field := func(out map[string]any, key string) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f[key].(string)
		return s
	}
	st, out := w.call("POST", "/finance/payments", map[string]any{"kind": "receipt", "branchId": w.branch, "partyId": w.customer, "accountId": w.bank,
		"date": today, "amount": "1000", "mode": "transfer", "instrumentNo": "UTRBR1", "narration": "Synthetic advance"})
	if st != 201 {
		t.Fatalf("advance: %d %v", st, out)
	}
	adv := out["id"].(string)
	if st, out := w.call("POST", "/finance/payments/"+adv+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve advance: %d %v", st, out)
	}
	rf := func(branch uuid.UUID, bank uuid.UUID, amount string) map[string]any {
		return map[string]any{"voucherType": "RF", "branchId": branch, "date": today, "narration": "Synthetic advance returned", "refundOf": adv,
			"lines": []map[string]any{{"accountId": w.receivables, "partyId": w.customer, "debit": amount}, {"accountId": bank, "credit": amount}}}
	}
	// ₹400 paid back at the other branch, by the accountant who has every branch.
	st, out = w.call("POST", "/finance/journals", rf(w.other, w.otherBank, "400"))
	if st != 201 {
		t.Fatalf("refund at the other branch: %d %v", st, out)
	}
	far := out["id"].(string)
	if st, out := w.call("POST", "/finance/journals/"+far+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve the other branch's refund: %d %v", st, out)
	}
	var farNo string
	if err := pool.QueryRow(ctx, `SELECT entry_no FROM journal_entries WHERE id = $1`, far).Scan(&farNo); err != nil {
		t.Fatal(err)
	}
	// A clerk with the same rights at the advance's branch only.
	clerk := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic branch clerk', 'x')`,
		clerk, "clerk-"+clerk.String()[:8]+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), clerk, w.role, w.branch); err != nil {
		t.Fatal(err)
	}
	as := func(method, path string, body any) (int, map[string]any) { return w.callAs(clerk, method, path, body) }
	// The clerk cannot open the other branch's refund, and their rights stay as they are.
	if st, _ := as("GET", "/finance/journals/"+far, nil); st == 200 {
		t.Fatalf("the clerk opened a refund of a branch outside their rights")
	}
	// ₹700 more would pass ₹1,000 with the hidden ₹400: refused, nothing posted.
	if st, out := as("POST", "/finance/journals", rf(w.branch, w.bank, "700")); st != 422 || !strings.Contains(field(out, "refundOf"), "₹600") {
		t.Fatalf("clerk's refund above what is left: %d %v", st, out)
	}
	// A draft made before the other refund is checked again at approval.
	st, out = as("POST", "/finance/journals", rf(w.branch, w.bank, "600"))
	if st != 201 {
		t.Fatalf("clerk's refund of what is left: %d %v", st, out)
	}
	mine := out["id"].(string)
	if st, out := as("GET", "/finance/payments/"+adv, nil); st != 200 || out["refunded"] != "400.00" || out["unallocated"] != "600.00" {
		t.Fatalf("clerk's view of the advance: %d refunded %v unallocated %v", st, out["refunded"], out["unallocated"])
	}
	if st, out := as("POST", "/finance/journals/"+mine+"/approve", map[string]any{"version": 1}); st != 200 {
		t.Fatalf("approve the clerk's refund: %d %v", st, out)
	}
	// Nothing is left to set against bills, and the advance cannot be cancelled; the message does
	// not name the refund the clerk cannot open.
	_, d := as("GET", "/finance/payments/"+adv, nil)
	if st, out := as("PUT", "/finance/payments/"+adv+"/allocations", map[string]any{"version": d["version"],
		"allocations": []map[string]any{{"docId": uuid.New(), "amount": "1"}}}); st < 400 || st >= 500 {
		t.Fatalf("allocation with nothing left: %d %v", st, out)
	}
	st, out = as("POST", "/finance/payments/"+adv+"/cancel", map[string]any{"reason": "Synthetic mistake"})
	if st != 409 || !strings.Contains(fmt.Sprint(out), "1 at a branch you cannot open") || strings.Contains(fmt.Sprint(out), farNo) {
		t.Fatalf("clerk cancelling an advance with a hidden refund: %d %v", st, out)
	}
	var posted int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE refund_payment_id = $1 AND status = 'posted'`, adv).Scan(&posted); err != nil {
		t.Fatal(err)
	}
	if posted != 2 {
		t.Fatalf("posted refunds: %d, want 2", posted)
	}
}
