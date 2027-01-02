//go:build !commononly

package main

import (
	"os"
	"strings"
	"testing"
)

// TestFinanceApproveChecksVersion is the contract H&T's approval needs from Common Finance (HT-19,
// owner Cursor): approving a draft payment at the version the operator reviewed must be refused as
// 409 stale, with nothing posted, once the draft was edited to a newer version, the check made after
// the draft is locked and before anything posts. Finance's approvePayment does not check it yet, so
// this test fails today; it runs only with SPJ_FINANCE_APPROVE_CONTRACT=1 until Common carries the
// check, and then joins the suite unchanged.
func TestFinanceApproveChecksVersion(t *testing.T) {
	if os.Getenv("SPJ_FINANCE_APPROVE_CONTRACT") != "1" {
		t.Skip("Common Finance contract (HT-19): set SPJ_FINANCE_APPROVE_CONTRACT=1 to check it")
	}
	w := newBillingWorld(t)
	cash := f56JSON(t, w.must(200, "GET", w.base+"/finance/payments/options", nil))["accounts"].([]any)[0].(map[string]any)["id"]
	body := map[string]any{"kind": "payment", "branchId": w.br.String(), "partyId": w.sup, "accountId": cash, "date": w.day, "amount": "100.00", "mode": "cash",
		"reference": "Synthetic advance", "narration": "HT-19 contract"}
	id := w.field(w.must(201, "POST", w.base+"/finance/payments", body), "id")
	body["version"], body["amount"] = 1, "120.00"
	w.must(200, "PUT", w.base+"/finance/payments/"+id, body) // edited: now version 2
	st, b := w.call("POST", w.base+"/finance/payments/"+id+"/approve", map[string]any{"version": 1})
	posted := w.count(`SELECT count(*) FROM payments WHERE id = '` + id + `' AND status = 'posted'`)
	if st != 409 || !strings.Contains(string(b), "stale") || posted != 0 {
		t.Fatalf("approve at the reviewed version 1 after an edit to version 2: %d %s (posted %d); want 409 stale, nothing posted", st, b, posted)
	}
}
