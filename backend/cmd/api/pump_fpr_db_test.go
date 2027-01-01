//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fprWorld is a branch with two products on synthetic data: Petrol (MS) in tank TM by nozzle NM and
// Diesel (HSD) in tank TD by nozzle ND, both at ₹100 a litre, cash tenders only, and a second branch
// for moves that land in the wrong place.
type fprWorld struct {
	w               *billingWorld
	base, today, br string
	br2             uuid.UUID
	ms, hsd         string
	tankM, tankD    string
	nozM, nozD      string
	cust, cashAcc   string
}

func newFPRWorld(t *testing.T) *fprWorld {
	t.Helper()
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
	f := &fprWorld{w: w, base: w.base + "/pump", today: time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02"), br: w.br.String()}
	item := func(code, name string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "goods", "hsn": "2710",
			"unit": "LTR", "salePrice": "100", "purchasePrice": "90", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	f.ms, f.hsd = item("MS", "Petrol"), item("HSD", "Diesel")
	f.cust = w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co).Scan(&f.cashAcc); err != nil {
		t.Fatal(err)
	}
	var bankAcc string
	if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'bank'`, w.co).Scan(&bankAcc); err != nil {
		t.Fatal(err)
	}
	for _, it := range []string{f.ms, f.hsd} {
		var doc map[string]any
		adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": f.br, "date": f.today, "reason": "opening",
			"lines": []map[string]any{{"itemId": it, "quantity": "5000", "rate": "90"}}}), "id")
		if err := json.Unmarshal(w.must(200, "GET", w.base+"/inventory/adjustments/"+adj, nil), &doc); err != nil {
			t.Fatal(err)
		}
		w.must(200, "POST", w.base+"/inventory/adjustments/"+adj+"/approve", map[string]any{"version": doc["version"]})
		w.must(201, "POST", f.base+"/rates", map[string]any{"branchId": f.br, "itemId": it, "rate": "100", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	}
	f.tankM = w.field(w.must(201, "POST", f.base+"/tanks", map[string]any{"branchId": f.br, "code": "TM", "name": "Petrol tank", "itemId": f.ms, "capacity": "15000"}), "id")
	f.tankD = w.field(w.must(201, "POST", f.base+"/tanks", map[string]any{"branchId": f.br, "code": "TD", "name": "Diesel tank", "itemId": f.hsd, "capacity": "15000"}), "id")
	f.nozM = w.field(w.must(201, "POST", f.base+"/nozzles", map[string]any{"branchId": f.br, "code": "NM", "tankId": f.tankM}), "id")
	f.nozD = w.field(w.must(201, "POST", f.base+"/nozzles", map[string]any{"branchId": f.br, "code": "ND", "tankId": f.tankD}), "id")
	w.must(204, "PUT", f.base+"/branches/"+f.br, map[string]any{"customerId": f.cust, "cashAccountId": f.cashAcc, "bankAccountId": bankAcc})
	w.must(204, "PUT", f.base+"/mops?branch="+f.br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash", "payment": true}}})
	f.br2 = uuid.New()
	loc2 := uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'FPB2', 'Second branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'FPB2', 'Second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, f.br2, w.co, loc2)
	return f
}

// day opens a day of n shifts.
func (f *fprWorld) day(t *testing.T, n int) string {
	t.Helper()
	return f.w.field(f.w.must(201, "POST", f.base+"/days", pumpDayBody(t, f.w, f.br, f.today, n)), "id")
}

// openShift opens a shift of the day; openings names the first shift's meters, nil for later ones.
func (f *fprWorld) openShift(t *testing.T, day string, openings map[string]string) string {
	t.Helper()
	body := map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, f.w)}
	if openings != nil {
		body["openings"] = openings
	}
	return f.w.field(f.w.must(201, "POST", f.base+"/days/"+day+"/shifts", body), "id")
}

// sell saves a shift selling petrol and diesel litres (meters closing at the given readings) as
// summary sales paid in cash, hands the cash over, and closes it. 0 litres of both is a shift that
// posts no document.
func (f *fprWorld) sell(t *testing.T, sh string, closeM, closeD string, litresM, litresD int) {
	t.Helper()
	w := f.w
	var res, alloc []map[string]any
	if litresM > 0 {
		res = append(res, map[string]any{"itemId": f.ms, "kind": "summary_sale", "litres": strconv.Itoa(litresM), "rate": "100", "reason": "Walk-in sales"})
		alloc = append(alloc, map[string]any{"tankId": f.tankM, "litres": strconv.Itoa(litresM)})
	}
	if litresD > 0 {
		res = append(res, map[string]any{"itemId": f.hsd, "kind": "summary_sale", "litres": strconv.Itoa(litresD), "rate": "100", "reason": "Walk-in sales"})
		alloc = append(alloc, map[string]any{"tankId": f.tankD, "litres": strconv.Itoa(litresD)})
	}
	cash := strconv.Itoa((litresM + litresD) * 100)
	body := map[string]any{"version": shiftVersion(t, w, f.base, sh),
		"readings":    []map[string]any{{"nozzleId": f.nozM, "closing": closeM, "operator": "Synthetic salesman"}, {"nozzleId": f.nozD, "closing": closeD, "operator": "Synthetic salesman"}},
		"allocations": alloc, "resolutions": res, "countedCash": cash}
	if litresM+litresD > 0 {
		body["tenders"] = []map[string]any{{"mode": "cash", "amount": cash, "salesman": "Synthetic salesman"}}
	}
	w.must(200, "PUT", f.base+"/shifts/"+sh, body)
	if litresM+litresD > 0 {
		w.must(204, "POST", f.base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": cash, "counted": cash})
	}
	var v struct{ Check struct{ Problems []string } }
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh, nil), &v); err != nil || len(v.Check.Problems) != 0 {
		t.Fatalf("shift before close: %v %+v", err, v.Check.Problems)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh))
}

type fprShiftView struct {
	Status   string
	Version  int
	Recovery *struct {
		Cause, Message string
		Reasons        []string
	}
	Readings []struct{ NozzleID, Opening string }
}

func (f *fprWorld) view(t *testing.T, sh string) fprShiftView {
	t.Helper()
	var v fprShiftView
	if err := json.Unmarshal(f.w.must(200, "GET", f.base+"/shifts/"+sh, nil), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// TestPumpCloseVersion is FPR-09 on the server: a close must name the shift's saved version. No
// version and a stale version are refused and close nothing; the saved version closes it once.
// Shift Details answers the version its save made, so a form adopts only a confirmed version.
func TestPumpCloseVersion(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	v0 := shiftVersion(t, w, f.base, sh)
	var hv struct{ Version int }
	if err := json.Unmarshal(w.must(200, "PUT", f.base+"/shifts/"+sh+"/header", map[string]any{"version": v0, "supervisorId": pumpSup(t, w), "startTime": "06:00", "endTime": ""}), &hv); err != nil || hv.Version != v0+1 {
		t.Fatalf("header save answers version %d (%v), want %d", hv.Version, err, v0+1)
	}
	if got := shiftVersion(t, w, f.base, sh); got != hv.Version {
		t.Fatalf("header answered %d, shift reads %d", hv.Version, got)
	}
	// Save the sale, hand over, then try to close three ways.
	w.must(200, "PUT", f.base+"/shifts/"+sh, map[string]any{"version": hv.Version,
		"readings":    []map[string]any{{"nozzleId": f.nozM, "closing": "10", "operator": "Synthetic salesman"}, {"nozzleId": f.nozD, "closing": "0", "operator": "Synthetic salesman"}},
		"allocations": []map[string]any{{"tankId": f.tankM, "litres": "10"}}, "resolutions": []map[string]any{{"itemId": f.ms, "kind": "summary_sale", "litres": "10", "rate": "100", "reason": "Walk-in"}},
		"tenders": []map[string]any{{"mode": "cash", "amount": "1000", "salesman": "Synthetic salesman"}}, "countedCash": "1000"})
	w.must(204, "POST", f.base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": "1000", "counted": "1000"})
	cur := shiftVersion(t, w, f.base, sh)
	if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", nil); st != 409 || !strings.Contains(string(b), "version_required") {
		t.Fatalf("close with no version: %d %s", st, b)
	}
	if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", map[string]any{"version": cur - 1}); st != 409 || !strings.Contains(string(b), "changed_meanwhile") {
		t.Fatalf("close with a stale version: %d %s", st, b)
	}
	if v := f.view(t, sh); v.Status != "open" {
		t.Fatalf("a refused close changed the shift: %+v", v)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `'`); n != 0 {
		t.Fatalf("a refused close posted %d invoice(s)", n)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh+"/close", map[string]any{"version": cur})
	if st, _ := w.call("POST", f.base+"/shifts/"+sh+"/close", map[string]any{"version": cur}); st != 409 {
		t.Fatalf("a second close: %d", st)
	}
	if n := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `'`); n != 1 {
		t.Fatalf("one close posted %d invoice(s)", n)
	}
}

// TestPumpProductEvidence is FPR-11 on synthetic data: a correction of a shift that sold Petrol
// 100 L and Diesel 200 L is trusted only while every row, invoice line and stock move stands product
// by product. Moves of 95 L and 205 L (the same 300 L together), a move of the wrong product, branch
// or direction, a row without its invoice, a line of another quantity, a stock move that no longer
// matches the round's record, and a record that cannot be read are each refused with the reason and
// change nothing; put right, the shift recloses once. A shift that posted no document passes alone.
func TestPumpProductEvidence(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	ctx := context.Background()
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	f.sell(t, sh, "100", "200", 100, 200)
	var invM, invD string
	if err := w.pool.QueryRow(ctx, `SELECT (SELECT invoice_id::text FROM pump_resolutions WHERE shift_id = $1 AND item_id = $2), (SELECT invoice_id::text FROM pump_resolutions WHERE shift_id = $1 AND item_id = $3)`,
		sh, f.ms, f.hsd).Scan(&invM, &invD); err != nil || invM == "" || invD == "" {
		t.Fatalf("invoices of the close: %q %q %v", invM, invD, err)
	}
	// The original postings, product by product: Petrol -100 on its invoice, Diesel -200 on its.
	if n := w.count(`SELECT count(*) FROM stock_moves WHERE doc_id = '` + invM + `' AND item_id = '` + f.ms + `' AND qty = -100`); n != 1 {
		t.Fatal("petrol invoice did not move 100 L of petrol out")
	}
	w.must(200, "POST", f.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	var recorded string
	if err := w.pool.QueryRow(ctx, `SELECT (before -> 'stockMoves')::text FROM pump_shift_corrections WHERE shift_id = $1 AND round = 1`, sh).Scan(&recorded); err != nil ||
		!strings.Contains(recorded, invM+"|"+f.ms) || !strings.Contains(recorded, invD+"|"+f.hsd) {
		t.Fatalf("the reopen did not record the stock moves product by product: %s %v", recorded, err)
	}
	if v := f.view(t, sh); v.Recovery != nil {
		t.Fatalf("a standing correction reads recovery: %+v", v.Recovery)
	}
	records := func() string {
		t.Helper()
		var s string
		if err := w.pool.QueryRow(ctx, `SELECT
			(SELECT string_agg(id::text || ':' || status || ':' || total::text, ',' ORDER BY id) FROM sales_invoices WHERE company_id = $1) || '|' ||
			(SELECT string_agg(id::text || ':' || status, ',' ORDER BY id) FROM journal_entries WHERE company_id = $1) || '|' ||
			(SELECT string_agg(s.status || ':' || s.correction_round, ',' ORDER BY s.shift_no) FROM pump_shifts s WHERE s.company_id = $1)`, w.co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	mv := func(inv, item string) string {
		return `UPDATE stock_moves SET %s WHERE doc_id = '` + inv + `' AND item_id = '` + item + `'`
	}
	set := func(tmpl, what string) string { return strings.Replace(tmpl, "%s", what, 1) }
	cases := []struct {
		name, want  string
		break_, fix []string
	}{
		{"95 L and 205 L, 300 L together", "Petrol should move 100 out of its branch, but its stock moves 95 out",
			[]string{set(mv(invM, f.ms), "qty = -95"), set(mv(invD, f.hsd), "qty = -205")},
			[]string{set(mv(invM, f.ms), "qty = -100"), set(mv(invD, f.hsd), "qty = -200")}},
		{"the wrong product, the same litres", "Petrol should move 100 out of its branch, but its stock moves 0 out",
			[]string{set(mv(invM, f.ms), "item_id = '"+f.hsd+"'")},
			[]string{`UPDATE stock_moves SET item_id = '` + f.ms + `' WHERE doc_id = '` + invM + `'`}},
		// A move at another branch is not a move out of this one (and that branch's rows are not this
		// shift's to see): Petrol reads as not moved.
		{"another branch", "Petrol should move 100 out of its branch, but its stock moves 0 out",
			[]string{set(mv(invM, f.ms), "branch_id = '"+f.br2.String()+"'")},
			[]string{set(mv(invM, f.ms), "branch_id = '"+f.br+"'")}},
		{"an inward move", "(an inward move)",
			[]string{set(mv(invD, f.hsd), "qty = 200")},
			[]string{set(mv(invD, f.hsd), "qty = -200")}},
		{"a row without its invoice", "has no invoice linked",
			[]string{`ALTER TABLE pump_resolutions DISABLE TRIGGER USER`, `UPDATE pump_resolutions SET invoice_id = NULL WHERE shift_id = '` + sh + `' AND item_id = '` + f.hsd + `'`},
			[]string{`UPDATE pump_resolutions SET invoice_id = '` + invD + `' WHERE shift_id = '` + sh + `' AND item_id = '` + f.hsd + `'`, `ALTER TABLE pump_resolutions ENABLE TRIGGER USER`}},
		{"a line of another quantity", "is on invoice",
			[]string{`UPDATE sales_invoice_lines SET quantity = 90 WHERE invoice_id = '` + invM + `' AND item_id = '` + f.ms + `'`},
			[]string{`UPDATE sales_invoice_lines SET quantity = 100 WHERE invoice_id = '` + invM + `' AND item_id = '` + f.ms + `'`}},
		{"a recorded move that no longer stands", "Stock moves recorded when the shift was reopened no longer stand",
			[]string{`UPDATE pump_shift_corrections SET before = jsonb_set(before, '{stockMoves}', '["` + invM + `|` + f.ms + `|` + f.br + `||-101"]'::jsonb || ((before -> 'stockMoves') - 0)) WHERE shift_id = '` + sh + `'`},
			[]string{`UPDATE pump_shift_corrections SET before = jsonb_set(before, '{stockMoves}', '` + recorded + `'::jsonb) WHERE shift_id = '` + sh + `'`}},
	}
	for _, c := range cases {
		for _, q := range c.break_ {
			w.run(q)
		}
		pre := records()
		v := f.view(t, sh)
		if v.Status != "correction" || v.Recovery == nil || v.Recovery.Cause != "inconsistent" || !strings.Contains(v.Recovery.Message, c.want) {
			t.Fatalf("%s: shift shows %+v", c.name, v.Recovery)
		}
		if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh)); st != 409 || !strings.Contains(string(b), "recovery_required") || !strings.Contains(string(b), c.want) {
			t.Fatalf("%s: reclose %d %s", c.name, st, b)
		}
		var rec struct {
			CanClose bool
			Recovery *struct{ Cause string }
		}
		if err := json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh+"/reconciliation", nil), &rec); err != nil || rec.CanClose || rec.Recovery == nil || rec.Recovery.Cause != "inconsistent" {
			t.Fatalf("%s: reconciliation %+v %v", c.name, rec, err)
		}
		if post := records(); post != pre {
			t.Fatalf("%s: a refused step changed a record:\n%s\n%s", c.name, pre, post)
		}
		for _, q := range c.fix {
			w.run(q)
		}
		if v := f.view(t, sh); v.Recovery != nil {
			t.Fatalf("%s: put right, still %+v", c.name, v.Recovery)
		}
	}
	// A record that cannot be read is the cause unproven or inconsistent, never trusted.
	var raw string
	if err := w.pool.QueryRow(ctx, `SELECT before::text FROM pump_shift_corrections WHERE shift_id = $1 AND round = 1`, sh).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	w.run(`ALTER TABLE pump_shifts DISABLE TRIGGER USER`)
	w.run(`UPDATE pump_shift_corrections SET before = '"not a record"'::jsonb WHERE shift_id = $1`, sh)
	if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh)); st != 409 || !strings.Contains(string(b), "recovery_required") {
		t.Fatalf("malformed record: reclose %d %s", st, b)
	}
	w.run(`UPDATE pump_shift_corrections SET before = $2::jsonb WHERE shift_id = $1`, sh, raw)
	w.run(`ALTER TABLE pump_shifts ENABLE TRIGGER USER`)
	// Put right, it recloses once, posting nothing new.
	before := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `'`)
	w.must(200, "POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh))
	if after := w.count(`SELECT count(*) FROM sales_invoices WHERE company_id = '` + w.co.String() + `'`); after != before {
		t.Fatalf("the reclose posted invoices: %d to %d", before, after)
	}

	// A genuine zero-document shift: no litres, no sale, no invoice. Its correction stands and recloses.
	sh2 := f.openShift(t, day, nil)
	f.sell(t, sh2, "100", "200", 0, 0)
	if n := w.count(`SELECT count(*) FROM pump_resolutions WHERE shift_id = '` + sh2 + `'`); n != 0 {
		t.Fatalf("the zero-document shift has %d sale rows", n)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh2+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	if v := f.view(t, sh2); v.Recovery != nil {
		t.Fatalf("a zero-document correction reads recovery: %+v", v.Recovery)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh2+"/close", closeBody(t, w, f.base, sh2))
}

// TestPumpRecoveryProgression is FPR-12 on synthetic data. A shift that needs recovery (a legacy
// round, or a correction whose postings do not stand) shows its actual reason on Shift Update, the
// Final Reconciliation, the days list and the Day Summary; it is never offered or allowed to
// reclose; it is in no register, outstanding or report total, each of which names it; and, by
// Rajan's decision of 1 Jan 2027, it does not stop the branch opening the next shift or closing the
// day. The next shift's meters follow its readings.
func TestPumpRecoveryProgression(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	day := f.day(t, 3)
	s1 := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	f.sell(t, s1, "100", "200", 100, 200)
	w.must(200, "POST", f.base+"/shifts/"+s1+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	// Legacy: the round's record shows nothing kept, so the shift reads recovery (FPR-03 trigger).
	w.run(`UPDATE pump_shift_corrections SET before = before - 'vouchersKept' WHERE shift_id = $1`, s1)
	w.run(`UPDATE pump_shifts SET status = 'correction' WHERE id = $1`, s1)
	v1 := f.view(t, s1)
	if v1.Status != "recovery" || v1.Recovery == nil || v1.Recovery.Cause == "inconsistent" || !strings.Contains(v1.Recovery.Message, "new shifts and days") {
		t.Fatalf("legacy shift: %+v", v1)
	}

	// The next shift opens, and its meters follow shift 1's closing readings (100 and 200).
	s2 := f.openShift(t, day, nil)
	v2 := f.view(t, s2)
	for _, r := range v2.Readings {
		want := map[string]float64{f.nozM: 100, f.nozD: 200}[r.NozzleID]
		if got, _ := strconv.ParseFloat(r.Opening, 64); got != want {
			t.Fatalf("shift 2 opens nozzle %s at %s, want %v", r.NozzleID, r.Opening, want)
		}
	}
	f.sell(t, s2, "110", "220", 10, 20)

	// Shift 3 is a correction whose postings do not stand: status correction, reason inconsistent.
	s3 := f.openShift(t, day, nil)
	f.sell(t, s3, "120", "240", 10, 20)
	w.must(200, "POST", f.base+"/shifts/"+s3+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	w.run(`UPDATE stock_moves SET qty = qty + 1 WHERE doc_id IN (SELECT invoice_id FROM pump_resolutions WHERE shift_id = $1)`, s3)
	v3 := f.view(t, s3)
	if v3.Status != "correction" || v3.Recovery == nil || v3.Recovery.Cause != "inconsistent" || len(v3.Recovery.Reasons) == 0 {
		t.Fatalf("inconsistent correction: %+v", v3)
	}
	for _, sh := range []string{s1, s3} {
		if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh)); st != 409 || !strings.Contains(string(b), "recovery_required") {
			t.Fatalf("reclose of a shift needing recovery: %d %s", st, b)
		}
		var rec struct {
			CanClose bool
			Recovery *struct{ Cause, Message string }
		}
		if err := json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh+"/reconciliation", nil), &rec); err != nil || rec.CanClose || rec.Recovery == nil {
			t.Fatalf("reconciliation of a shift needing recovery: %+v %v", rec, err)
		}
	}

	// The days list and the Day Summary name both with their reasons; neither counts.
	var days struct {
		Days []struct {
			Shifts []struct {
				ID       string
				Recovery *struct{ Cause string }
			}
		}
	}
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/days?branch="+f.br, nil), &days); err != nil || len(days.Days) != 1 {
		t.Fatalf("days: %v %+v", err, days)
	}
	causes := map[string]string{}
	for _, s := range days.Days[0].Shifts {
		if s.Recovery != nil {
			causes[s.ID] = s.Recovery.Cause
		}
	}
	if len(causes) != 2 || causes[s3] != "inconsistent" || causes[s1] == "" || causes[s1] == "inconsistent" {
		t.Fatalf("days list recovery: %+v", causes)
	}
	var sum struct {
		Shifts []struct {
			ID       string
			Counts   string
			Recovery *struct{ Cause string }
		}
		Totals struct{ Litres, Tendered string }
	}
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/days/"+day+"/summary", nil), &sum); err != nil {
		t.Fatal(err)
	}
	for _, s := range sum.Shifts {
		needs := s.ID == s1 || s.ID == s3
		if needs != (s.Counts == "none") || needs != (s.Recovery != nil) {
			t.Fatalf("day summary shift %s: %+v", s.ID, s)
		}
	}
	if sum.Totals.Litres != "30" || mustFixed(t, sum.Totals.Tendered, 2) != 300000 {
		t.Fatalf("day summary totals: %+v", sum.Totals)
	}

	// Register, salesman register, outstanding: shift 2 only, and each says which shifts it leaves out.
	var rep struct {
		Rows         []struct{ ShiftID string }
		Tanks        []struct{ Tank, Litres string }
		Tenders      []struct{ Mode, Amount string }
		Recovery     []struct{ ShiftID string }
		RecoveryNote string
	}
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/report?branch="+f.br+"&from="+f.today+"&to="+f.today, nil), &rep); err != nil {
		t.Fatal(err)
	}
	for _, r := range rep.Rows {
		if r.ShiftID != s2 {
			t.Fatalf("register counts shift %s", r.ShiftID)
		}
	}
	litres := 0.0
	for _, tk := range rep.Tanks {
		x, _ := strconv.ParseFloat(tk.Litres, 64)
		litres += x
	}
	if litres != 30 || len(rep.Recovery) != 2 || !strings.Contains(rep.RecoveryNote, "Left out of these totals") || len(rep.Tenders) != 1 || mustFixed(t, rep.Tenders[0].Amount, 2) != 300000 {
		t.Fatalf("register: litres %v %+v", litres, rep)
	}
	var sm struct {
		Rows         []struct{ Shift int }
		RecoveryNote string
	}
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/report/salesmen?branch="+f.br+"&from="+f.today+"&to="+f.today, nil), &sm); err != nil || sm.RecoveryNote == "" {
		t.Fatalf("salesman register: %v %+v", err, sm)
	}
	for _, r := range sm.Rows {
		if r.Shift != 2 {
			t.Fatalf("salesman register counts shift %d", r.Shift)
		}
	}
	var sets struct {
		Recovery     []struct{ ShiftID string }
		RecoveryNote string
	}
	if err := json.Unmarshal(w.must(200, "GET", f.base+"/settlements?branch="+f.br+"&from="+f.today+"&to="+f.today, nil), &sets); err != nil || len(sets.Recovery) != 2 || sets.RecoveryNote == "" {
		t.Fatalf("outstanding: %v %+v", err, sets)
	}

	// The day closes past both (Rajan): nothing about recovery or an open shift refuses it. Its closing
	// dips are the only thing it waits for here.
	st, b := w.call("POST", f.base+"/days/"+day+"/close", nil)
	if strings.Contains(string(b), "recovery_required") || strings.Contains(string(b), "shift_open") || strings.Contains(string(b), "still open") {
		t.Fatalf("day close held by a shift needing recovery: %d %s", st, b)
	}
}
