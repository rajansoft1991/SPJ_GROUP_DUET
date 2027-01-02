package finance_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"spjerp/internal/tax"
)

// DUET-FIX-02 gap 1: a refund that pays back a receipt or payment cannot be dated before it. The
// rule holds on create, edit and approve, for a customer refund and a supplier recovery, and
// catches an older draft saved before the rule. Same-day and later refunds, refunds that name no
// source, and the amount limit are unchanged.
func TestRefundDateNotBeforeSource(t *testing.T) {
	w := newVoucherWorld(t)
	pool := gstPool(t)
	ctx := context.Background()
	day := func(n int) string { return w.today.AddDate(0, 0, n).Format(tax.DateLayout) }
	src, before, after := day(-3), day(-4), day(-2)
	field := func(out map[string]any, key string) string {
		e, _ := out["error"].(map[string]any)
		f, _ := e["fields"].(map[string]any)
		s, _ := f[key].(string)
		return s
	}
	pay := func(kind, party, amount, utr string) string {
		t.Helper()
		st, out := w.call("POST", "/finance/payments", map[string]any{"kind": kind, "branchId": w.branch, "partyId": party, "accountId": w.bank,
			"date": src, "amount": amount, "mode": "transfer", "instrumentNo": utr, "narration": "Synthetic advance"})
		if st != 201 {
			t.Fatalf("%s: %d %v", kind, st, out)
		}
		id := out["id"].(string)
		if st, out := w.call("POST", "/finance/payments/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
			t.Fatalf("approve %s: %d %v", kind, st, out)
		}
		return id
	}
	receipt := pay("receipt", w.customer.String(), "1000", "UTRRFD1")
	payment := pay("payment", w.supplier.String(), "600", "UTRRFD2")

	customerRF := func(date, amount string, refundOf any) map[string]any {
		return map[string]any{"voucherType": "RF", "branchId": w.branch, "date": date, "narration": "Synthetic advance returned", "refundOf": refundOf,
			"lines": []map[string]any{{"accountId": w.receivables, "partyId": w.customer, "debit": amount}, {"accountId": w.bank, "credit": amount}}}
	}
	supplierRF := func(date, amount string, refundOf any) map[string]any {
		return map[string]any{"voucherType": "RF", "branchId": w.branch, "date": date, "narration": "Synthetic money back from supplier", "refundOf": refundOf,
			"lines": []map[string]any{{"accountId": w.payables, "partyId": w.supplier, "credit": amount}, {"accountId": w.bank, "debit": amount}}}
	}
	const want = "before the receipt or payment it pays back"

	// Create: a day before the receipt, and a day before the supplier's payment, are refused.
	if st, out := w.call("POST", "/finance/journals", customerRF(before, "100", receipt)); st != 422 || !strings.Contains(field(out, "date"), want) {
		t.Fatalf("customer refund before its receipt: %d %v", st, out)
	}
	if st, out := w.call("POST", "/finance/journals", supplierRF(before, "100", payment)); st != 422 || !strings.Contains(field(out, "date"), want) {
		t.Fatalf("supplier recovery before its payment: %d %v", st, out)
	}
	// A refund that names no source keeps any date in the open period.
	if st, out := w.call("POST", "/finance/journals", customerRF(before, "100", nil)); st != 201 {
		t.Fatalf("unlinked refund: %d %v", st, out)
	}
	// Same day and the day after are fine, and approve.
	approve := func(body map[string]any) string {
		t.Helper()
		st, out := w.call("POST", "/finance/journals", body)
		if st != 201 {
			t.Fatalf("refund: %d %v", st, out)
		}
		id := out["id"].(string)
		if st, out := w.call("POST", "/finance/journals/"+id+"/approve", map[string]any{"version": 1}); st != 200 {
			t.Fatalf("approve refund: %d %v", st, out)
		}
		return id
	}
	approve(customerRF(src, "200", receipt))
	approve(customerRF(after, "100", receipt))
	approve(supplierRF(src, "150", payment))

	// Edit: a valid draft moved to the day before is refused.
	st, out := w.call("POST", "/finance/journals", customerRF(after, "100", receipt))
	if st != 201 {
		t.Fatalf("draft refund: %d %v", st, out)
	}
	draft := out["id"].(string)
	edit := customerRF(before, "100", receipt)
	edit["version"] = 1
	if st, out := w.call("PUT", "/finance/journals/"+draft, edit); st != 422 || !strings.Contains(field(out, "date"), want) {
		t.Fatalf("edit refund to before its receipt: %d %v", st, out)
	}
	// Approve: an older draft saved with a date before its source is refused, for both kinds.
	if _, err := pool.Exec(ctx, `UPDATE journal_entries SET entry_date = $2 WHERE id = $1`, draft, before); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("POST", "/finance/journals/"+draft+"/approve", map[string]any{"version": 1}); st != 409 || !strings.Contains(fmt.Sprint(out), want) {
		t.Fatalf("approve an old draft dated before its receipt: %d %v", st, out)
	}
	st, out = w.call("POST", "/finance/journals", supplierRF(after, "50", payment))
	if st != 201 {
		t.Fatalf("supplier draft: %d %v", st, out)
	}
	supDraft := out["id"].(string)
	if _, err := pool.Exec(ctx, `UPDATE journal_entries SET entry_date = $2 WHERE id = $1`, supDraft, before); err != nil {
		t.Fatal(err)
	}
	if st, out := w.call("POST", "/finance/journals/"+supDraft+"/approve", map[string]any{"version": 1}); st != 409 || !strings.Contains(fmt.Sprint(out), want) {
		t.Fatalf("approve an old supplier draft dated before its payment: %d %v", st, out)
	}
	// The amount limit still holds on a valid date: ₹700 is left on the receipt.
	if st, out := w.call("POST", "/finance/journals", customerRF(src, "800", receipt)); st != 422 || !strings.Contains(field(out, "refundOf"), "₹700") {
		t.Fatalf("refund above what is left: %d %v", st, out)
	}
	// Approved history is not touched: the three approved refunds keep their dates.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM journal_entries WHERE company_id = $1 AND voucher_type = 'RF' AND status = 'posted'`, w.company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("approved refunds: %d, want 3", n)
	}
}
