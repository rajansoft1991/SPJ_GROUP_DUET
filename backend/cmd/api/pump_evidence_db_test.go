//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestPumpPostingEvidence is FPR-04 on synthetic data: a retained-posting correction (the round's
// record says vouchersKept) is trusted only while what the shift posted still stands as recorded.
// A missing, cancelled, inconsistent or reversed reference, or a missing round, refuses the reclose
// and the settlement with a recovery reason and changes nothing; put right, the same shift recloses
// once with nothing posted twice. Two recloses at once close it once, and another branch's
// settlement is not held by it.
func TestPumpPostingEvidence(t *testing.T) {
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
	base := w.base + "/pump"
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	approve := func(path string) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal(w.must(200, "GET", path, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", path+"/approve", map[string]any{"version": doc["version"]})
	}
	hsd := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSD", "name": "High speed diesel", "kind": "goods", "hsn": "2710",
		"unit": "LTR", "salePrice": "90", "purchasePrice": "85", "gstRate": "0", "reorderLevel": "0"}), "id")
	cust := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	acc := func(where string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND `+where, w.co).Scan(&id); err != nil {
			t.Fatal(where, err)
		}
		return id
	}
	cashAcc, bankAcc, officeExp := acc(`system_key = 'cash'`), acc(`system_key = 'bank'`), acc(`code = '5230'`)
	w.must(204, "PUT", base+"/expense-items", map[string]any{"items": []map[string]any{{"head": "Office", "particular": "Tea", "accountId": officeExp}}})
	var ex struct{ Items []struct{ ID string } }
	if err := json.Unmarshal(w.must(200, "GET", base+"/expense-items", nil), &ex); err != nil || len(ex.Items) != 1 {
		t.Fatalf("expense items: %v %+v", err, ex)
	}
	// A second branch, switched on for the Fuel station like the first.
	br2 := uuid.New()
	loc2 := uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIB2', 'Second branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIB2', 'Second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	w.run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) SELECT $1, company_id, business_type_id FROM branch_business_types WHERE branch_id = $2`, br2, w.br)
	w.run(`INSERT INTO plugin_branches (company_id, branch_id, code, enabled) VALUES ($1, $2, 'pump', true)`, w.co, br2)

	// One closed shift at a branch: 100 L at ₹90, ₹8,900 cash and ₹100 UPI, a ₹100 tea expense in cash.
	shift := func(br string, code string) (sh, day string) {
		t.Helper()
		adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
			"lines": []map[string]any{{"itemId": hsd, "quantity": "5000", "rate": "85"}}}), "id")
		approve(w.base + "/inventory/adjustments/" + adj)
		tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T" + code, "name": "HSD tank " + code, "itemId": hsd, "capacity": "15000"}), "id")
		noz := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N" + code, "tankId": tank}), "id")
		w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
		w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cust, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
		w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash", "payment": true}, {"name": "PhonePe Received", "kind": "upi", "payment": true}}})
		day = w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 3)), "id")
		sh = w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w), "openings": map[string]string{noz: "0"}}), "id")
		var v struct {
			Version int
			Check   struct{ Problems []string }
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
		w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": "100", "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
			"tenders":     []map[string]any{{"mode": "cash", "amount": "8900", "salesman": "Synthetic salesman"}, {"mode": "upi", "amount": "100", "reference": "UPI " + code, "salesman": "Synthetic salesman"}},
			"cashLines":   []map[string]any{{"kind": "expense", "expenseId": ex.Items[0].ID, "amount": "100"}},
			"countedCash": "8800", "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "100", "rate": "90", "reason": "Walk-in sales"}}})
		w.must(204, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": "8800", "counted": "8800"})
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil || len(v.Check.Problems) != 0 {
			t.Fatalf("shift before close: %v %+v", err, v.Check.Problems)
		}
		w.must(200, "POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh))
		return sh, day
	}
	br := w.br.String()
	sh, _ := shift(br, "1")
	sh2, _ := shift(br2.String(), "2")
	// What the first shift posted: one summary invoice, two receipts, one shift journal (the expense).
	var inv, upi, cashR, jnl string
	if err := w.pool.QueryRow(ctx, `SELECT (SELECT invoice_id::text FROM pump_resolutions WHERE shift_id = $1 AND invoice_id IS NOT NULL),
		(SELECT payment_id::text FROM pump_tenders WHERE shift_id = $1 AND mode = 'upi'), (SELECT payment_id::text FROM pump_tenders WHERE shift_id = $1 AND mode = 'cash'),
		(SELECT id::text FROM journal_entries WHERE source = 'pump.shift' AND source_id IS NOT NULL AND company_id = $2 AND reversal_of IS NULL AND branch_id = $4
		   AND id IN (SELECT entry_id FROM journal_lines WHERE account_id = $3) LIMIT 1)`, sh, w.co, officeExp, w.br).Scan(&inv, &upi, &cashR, &jnl); err != nil {
		t.Fatal(err)
	}
	if inv == "" || upi == "" || cashR == "" || jnl == "" {
		t.Fatalf("first close: invoice %q, UPI receipt %q, cash receipt %q, journal %q", inv, upi, cashR, jnl)
	}
	w.must(200, "POST", base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})

	records := func() string {
		t.Helper()
		var s string
		if err := w.pool.QueryRow(ctx, `SELECT
			(SELECT string_agg(id::text || ':' || COALESCE(invoice_no, '') || ':' || status || ':' || total::text, ',' ORDER BY id) FROM sales_invoices WHERE company_id = $1) || '|' ||
			(SELECT string_agg(id::text || ':' || COALESCE(payment_no, '') || ':' || status || ':' || amount::text, ',' ORDER BY id) FROM payments WHERE company_id = $1) || '|' ||
			(SELECT string_agg(id::text || ':' || status || ':' || COALESCE(reversal_of::text, ''), ',' ORDER BY id) FROM journal_entries WHERE company_id = $1) || '|' ||
			(SELECT trim_scale(sum(qty))::text || ':' || count(*) FROM stock_moves WHERE company_id = $1) || '|' ||
			(SELECT count(*) FROM pump_settlements WHERE company_id = $1)::text || '|' ||
			(SELECT string_agg(s.status || ':' || s.correction_round || ':' || (c.after IS NULL)::text, ',' ORDER BY s.shift_no) FROM pump_shifts s
			   LEFT JOIN pump_shift_corrections c ON c.shift_id = s.id AND c.round = s.correction_round WHERE s.company_id = $1)`, w.co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	type view struct {
		Status   string
		Recovery *struct{ Cause, Message string }
	}
	// Each case breaks the evidence in one way, is refused with its reason and without a change, and
	// is put back.
	cases := []struct {
		name, want  string
		break_, fix []string
		keepsStatus bool
	}{
		{"missing reference", "no longer linked", []string{`UPDATE pump_tenders SET payment_id = NULL WHERE shift_id = '` + sh + `' AND mode = 'upi'`},
			[]string{`UPDATE pump_tenders SET payment_id = '` + upi + `' WHERE shift_id = '` + sh + `' AND mode = 'upi'`}, true},
		{"cancelled receipt", "is cancelled", []string{`UPDATE payments SET status = 'cancelled' WHERE id = '` + upi + `'`},
			[]string{`UPDATE payments SET status = 'posted' WHERE id = '` + upi + `'`}, true},
		{"inconsistent stock", "should move", []string{`UPDATE stock_moves SET qty = qty + 1 WHERE doc_id = '` + inv + `'`},
			[]string{`UPDATE stock_moves SET qty = qty - 1 WHERE doc_id = '` + inv + `'`}, true},
		{"reference not recorded", "not recorded when the shift was reopened",
			[]string{`UPDATE pump_shift_corrections SET before = jsonb_set(before, '{receiptIds}', (before -> 'receiptIds') - '` + cashR + `') WHERE shift_id = '` + sh + `'`},
			[]string{`UPDATE pump_shift_corrections SET before = jsonb_set(before, '{receiptIds}', (before -> 'receiptIds') || '["` + cashR + `"]'::jsonb) WHERE shift_id = '` + sh + `'`}, true},
		{"reversed journal", "reversed or missing", []string{`UPDATE journal_entries SET status = 'cancelled' WHERE id = '` + jnl + `'`},
			[]string{`UPDATE journal_entries SET status = 'posted' WHERE id = '` + jnl + `'`}, true},
		{"missing round", "needs recovery", []string{`UPDATE pump_shift_corrections SET round = 99 WHERE shift_id = '` + sh + `'`},
			[]string{`UPDATE pump_shift_corrections SET round = 1 WHERE shift_id = '` + sh + `'`}, true},
		{"flag true, record says nothing kept", "needs recovery", []string{`UPDATE pump_shift_corrections SET before = before - 'vouchersKept' WHERE shift_id = '` + sh + `'`},
			[]string{`UPDATE pump_shift_corrections SET before = before || '{"vouchersKept": true}'::jsonb WHERE shift_id = '` + sh + `'`}, true},
	}
	for _, c := range cases {
		for _, q := range c.break_ {
			w.run(q)
		}
		pre := records()
		var v view
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
		if c.name != "missing round" && c.name != "flag true, record says nothing kept" && (v.Status != "correction" || v.Recovery == nil || v.Recovery.Cause != "inconsistent" || !strings.Contains(v.Recovery.Message, c.want)) {
			t.Fatalf("%s: shift shows %+v", c.name, v)
		}
		if st, b := w.call("POST", base+"/shifts/"+sh+"/close", closeBody(t, w, base, sh)); st != 409 || !strings.Contains(string(b), "recovery_required") || !strings.Contains(string(b), c.want) {
			t.Fatalf("%s: reclose %d %s", c.name, st, b)
		}
		if c.name != "missing round" && c.name != "flag true, record says nothing kept" {
			if st, b := w.call("POST", base+"/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAcc, "gross": "100", "reference": "UPI-SET-E"}); st != 409 || !strings.Contains(string(b), c.want) {
				t.Fatalf("%s: settlement %d %s", c.name, st, b)
			}
		}
		if post := records(); post != pre {
			t.Fatalf("%s: a refused step changed a record:\n%s\n%s", c.name, pre, post)
		}
		for _, q := range c.fix {
			w.run(q)
		}
	}
	// Put right, the first branch's shift recloses once: two recloses at once, one succeeds.
	var v view
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil || v.Recovery != nil {
		t.Fatalf("put right: %v %+v", err, v)
	}
	// Another branch's settlement is not held by a shift in correction here.
	w.run(`UPDATE payments SET status = 'cancelled' WHERE id = '` + upi + `'`)
	if st, b := w.call("POST", base+"/settlements", map[string]any{"branchId": br2.String(), "day": today, "mode": "upi", "toAccountId": cashAcc, "gross": "100", "reference": "UPI-SET-B2"}); st != 201 {
		t.Fatalf("second branch settlement held: %d %s", st, b)
	}
	w.run(`UPDATE payments SET status = 'posted' WHERE id = '` + upi + `'`)
	pre := records()
	var wg sync.WaitGroup
	codes := make([]int, 2)
	ver := shiftVersion(t, w, base, sh)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			codes[i], _ = w.call("POST", base+"/shifts/"+sh+"/close", map[string]any{"version": ver})
		}(i)
	}
	wg.Wait()
	if !(codes[0] == 200 && codes[1] == 409 || codes[0] == 409 && codes[1] == 200) {
		t.Fatalf("two recloses at once: %v", codes)
	}
	post := records()
	// Nothing posted twice: documents and journals are as before; only the shift and its round closed.
	if strings.Join(strings.Split(pre, "|")[:5], "|") != strings.Join(strings.Split(post, "|")[:5], "|") {
		t.Fatalf("the reclose posted or changed a voucher:\n%s\n%s", pre, post)
	}
	if n := w.count(`SELECT count(*) FROM pump_shifts WHERE id = '` + sh + `' AND status = 'closed'`); n != 1 {
		t.Fatal("the shift did not reclose")
	}
	if n := w.count(`SELECT count(*) FROM pump_shift_corrections WHERE shift_id = '` + sh + `' AND after IS NOT NULL`); n != 1 {
		t.Fatal("the round did not close once")
	}
	// Links emptied under rows that post documents (the second branch's shift, reopened, with its
	// links, record and journal emptied, synthetic only) is not a zero-document round: its summary
	// sale has no invoice, so it needs recovery (FPR-11). A genuine zero-document shift is in
	// TestPumpProductEvidence.
	w.must(200, "POST", base+"/shifts/"+sh2+"/reopen", map[string]any{"reason": "Zero-document check"})
	for _, q := range []string{
		`UPDATE pump_tenders SET payment_id = NULL WHERE shift_id = '` + sh2 + `'`, `UPDATE pump_cash_lines SET payment_id = NULL WHERE shift_id = '` + sh2 + `'`,
		`UPDATE pump_resolutions SET invoice_id = NULL WHERE shift_id = '` + sh2 + `'`,
		`UPDATE journal_entries SET status = 'cancelled' WHERE source = 'pump.shift' AND id::text IN (SELECT jsonb_array_elements_text(before -> 'journalIds') FROM pump_shift_corrections WHERE shift_id = '` + sh2 + `')`,
		`UPDATE pump_shift_corrections SET before = before || '{"invoices": [], "receipts": [], "journals": [], "invoiceIds": [], "receiptIds": [], "journalIds": [], "allocations": []}'::jsonb WHERE shift_id = '` + sh2 + `'`,
	} {
		w.run(q)
	}
	if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh2, nil), &v); err != nil || v.Status != "correction" || v.Recovery == nil ||
		v.Recovery.Cause != "inconsistent" || !strings.Contains(v.Recovery.Message, "has no invoice linked") {
		t.Fatalf("links emptied under sale rows: %v %+v", err, v)
	}
}
