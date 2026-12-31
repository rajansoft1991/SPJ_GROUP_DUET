//go:build !commononly

package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/pressly/goose/v3"

	"spjerp/internal/plugin"
)

// TestPumpLegacyReopenUpgrade is FPR-03's upgrade proof on synthetic data. Up to schema 7 (d1d374e),
// reopening a closed shift for correction cancelled its receipts and invoices, reversed its journal,
// cleared the links and kept them in the round's record under before.cancelled. From FPR-01 a reclose
// posts nothing and a shift in correction counts as posted, so such a shift, carried across the
// upgrade, would count as posted with nothing posted. Schema 8 tells it apart by its round's own
// record and reads it Recovery required: its records and ledger stay as they are, and reclose,
// settlement, a new shift and the day's close are refused. The retained-posting flow (reopen keeps
// every posting; settle once; same journal across rounds) is TestPumpCorrectionMode, run on the same
// schema with the same trigger in place.
func TestPumpLegacyReopenUpgrade(t *testing.T) {
	w := newBillingWorld(t, "pump")
	ctx := context.Background()
	base := w.base + "/pump"
	br := w.br.String()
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
	adj := w.field(w.must(201, "POST", w.base+"/inventory/adjustments", map[string]any{"branchId": br, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": hsd, "quantity": "5000", "rate": "85"}}}), "id")
	approve(w.base + "/inventory/adjustments/" + adj)
	tank := w.field(w.must(201, "POST", base+"/tanks", map[string]any{"branchId": br, "code": "T1", "name": "HSD tank", "itemId": hsd, "capacity": "15000"}), "id")
	noz := w.field(w.must(201, "POST", base+"/nozzles", map[string]any{"branchId": br, "code": "N1", "tankId": tank}), "id")
	w.must(201, "POST", base+"/rates", map[string]any{"branchId": br, "itemId": hsd, "rate": "90", "from": time.Now().Add(-24 * time.Hour).Format(time.RFC3339)})
	cash := w.field(w.must(201, "POST", w.base+"/sales/customers", map[string]any{"code": "CASH", "name": "Synthetic cash sales", "stateCode": "27",
		"address": map[string]string{"line1": "Forecourt", "city": "Mumbai", "postalCode": "400001"}, "creditDays": 0}), "id")
	w.must(200, "GET", w.base+"/finance/accounts", nil)
	acc := func(key string) string {
		t.Helper()
		var id string
		if err := w.pool.QueryRow(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = $2`, w.co, key).Scan(&id); err != nil {
			t.Fatal(key, err)
		}
		return id
	}
	cashAcc, bankAcc := acc("cash"), acc("bank")
	w.must(204, "PUT", base+"/branches/"+br, map[string]any{"customerId": cash, "cashAccountId": cashAcc, "bankAccountId": bankAcc})
	w.must(204, "PUT", base+"/mops?branch="+br, map[string]any{"mops": []map[string]any{{"name": "Cash", "kind": "cash", "payment": true}, {"name": "PhonePe Received", "kind": "upi", "payment": true}}})
	day := w.field(w.must(201, "POST", base+"/days", pumpDayBody(t, w, br, today, 3)), "id")

	// Shift 1 sells 100 L at ₹90: ₹8,900 cash and ₹100 UPI, and closes with its postings.
	sh := w.field(w.must(201, "POST", base+"/days/"+day+"/shifts", map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w), "openings": map[string]string{noz: "0"}}), "id")
	var v struct {
		Version, CorrectionRound int
		Status, State            string
		Recovery                 *struct{ Cause, Message string }
		Check                    struct{ Problems []string }
	}
	load := func() {
		t.Helper()
		v.Recovery = nil
		if err := json.Unmarshal(w.must(200, "GET", base+"/shifts/"+sh, nil), &v); err != nil {
			t.Fatal(err)
		}
	}
	load()
	w.must(200, "PUT", base+"/shifts/"+sh, map[string]any{"version": v.Version, "readings": []map[string]any{{"nozzleId": noz, "closing": "100", "operator": "Synthetic salesman"}},
		"allocations": []map[string]any{{"tankId": tank, "litres": "100"}},
		"tenders":     []map[string]any{{"mode": "cash", "amount": "8900", "salesman": "Synthetic salesman"}, {"mode": "upi", "amount": "100", "reference": "UPI 1", "salesman": "Synthetic salesman"}},
		"countedCash": "8900", "resolutions": []map[string]any{{"itemId": hsd, "kind": "summary_sale", "litres": "100", "rate": "90", "reason": "Walk-in sales"}}})
	w.must(204, "POST", base+"/shifts/"+sh+"/cash-handovers", map[string]any{"salesman": "Synthetic salesman", "amount": "8900", "counted": "8900"})
	load()
	if len(v.Check.Problems) != 0 {
		t.Fatalf("shift before close: %+v", v.Check.Problems)
	}
	w.must(200, "POST", base+"/shifts/"+sh+"/close", nil)
	if n := w.count(`SELECT count(*) FROM sales_invoices i JOIN pump_resolutions r ON r.invoice_id = i.id WHERE r.shift_id = '` + sh + `' AND i.status = 'posted'`); n != 1 {
		t.Fatalf("first close: %d summary invoices posted", n)
	}

	// The old reopen's own effects (d1d374e reopenShift): takeBack cancels the receipts and invoice and
	// reverses the journal on the correction date (the same takeBack the take-back endpoint runs), the
	// links are cleared, the day handover goes into the round's record, and the round records
	// before.cancelled; the shift reads correction, round 1.
	var tb map[string]any
	if err := json.Unmarshal(w.must(200, "POST", base+"/shifts/"+sh+"/reverse", map[string]any{"reason": "Customer slip was 12 L, not 10 L"}), &tb); err != nil {
		t.Fatal(err)
	}
	legacy := func() {
		t.Helper()
		before, _ := json.Marshal(map[string]any{"grandTotal": "9000.00", "cancelled": tb, "dayHandover": []any{}, "cashAccepted": false})
		for _, q := range []string{
			`UPDATE pump_tenders SET payment_id = NULL WHERE shift_id = $1`, `UPDATE pump_cash_lines SET payment_id = NULL WHERE shift_id = $1`,
			`UPDATE pump_fleet_lines SET payment_id = NULL WHERE shift_id = $1`, `UPDATE pump_resolutions SET invoice_id = NULL WHERE shift_id = $1`,
			`UPDATE pump_counter_sales SET invoice_id = NULL WHERE shift_id = $1`, `UPDATE pump_credit_slips SET invoice_id = NULL WHERE shift_id = $1`,
			`DELETE FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'day'`,
		} {
			w.run(q, sh)
		}
		w.run(`INSERT INTO pump_shift_corrections (company_id, shift_id, round, reason, before, opened_by)
			VALUES ($1, $2, 1, 'Customer slip was 12 L, not 10 L', $3, (SELECT id FROM users ORDER BY created_at LIMIT 1))`, w.co, sh, before)
		w.run(`UPDATE pump_shifts SET status = 'correction', correction_round = 1, reversed_at = NULL, reversed_by = NULL, reverse_reason = NULL, version = version + 1 WHERE id = $1`, sh)
	}
	// Everything that must stay as it is: the shift's day and number, its rows and round history, the
	// invoices, receipts, journals (reversals included) and stock.
	records := func() string {
		t.Helper()
		var b strings.Builder
		for _, q := range []string{
			`SELECT string_agg(day_id::text || ':' || shift_no || ':' || correction_round || ':' || opened_at::text || ':' || COALESCE(closed_at::text, ''), ',') FROM pump_shifts WHERE id = '` + sh + `'`,
			`SELECT string_agg(round || ':' || reason || ':' || md5(before::text), ',' ORDER BY round) FROM pump_shift_corrections WHERE shift_id = '` + sh + `'`,
			`SELECT string_agg(md5(t::text), ',' ORDER BY t.id) FROM pump_tenders t WHERE shift_id = '` + sh + `'`,
			`SELECT string_agg(md5(r::text), ',' ORDER BY r.id) FROM pump_readings r WHERE shift_id = '` + sh + `'`,
			`SELECT string_agg(id::text || ':' || COALESCE(invoice_no, '') || ':' || status || ':' || total::text || ':' || invoice_date::text, ',' ORDER BY id) FROM sales_invoices WHERE company_id = '` + w.co.String() + `'`,
			`SELECT string_agg(id::text || ':' || COALESCE(payment_no, '') || ':' || status || ':' || amount::text, ',' ORDER BY id) FROM payments WHERE company_id = '` + w.co.String() + `'`,
			`SELECT string_agg(id::text || ':' || entry_no || ':' || entry_date::text || ':' || status || ':' || COALESCE(reversal_of::text, ''), ',' ORDER BY id) FROM journal_entries WHERE company_id = '` + w.co.String() + `'`,
			`SELECT trim_scale(sum(qty))::text || ':' || count(*) FROM stock_moves WHERE company_id = '` + w.co.String() + `'`,
		} {
			var s *string
			if err := w.pool.QueryRow(ctx, q).Scan(&s); err != nil {
				t.Fatalf("%v\n%s", err, q)
			}
			if s != nil {
				b.WriteString(*s)
			}
			b.WriteString("|")
		}
		return b.String()
	}
	balanced := func(when string) {
		t.Helper()
		if n := w.count(`SELECT count(*) FROM (SELECT sum(debit) - sum(credit) AS d FROM journal_lines l JOIN journal_entries j ON j.id = l.entry_id
			WHERE j.company_id = '` + w.co.String() + `') x WHERE d <> 0`); n != 0 {
			t.Fatalf("ledger not balanced %s", when)
		}
	}
	refused := func(what string) {
		t.Helper()
		for _, c := range []struct {
			name, method, path string
			body               any
		}{
			{"reclose", "POST", "/shifts/" + sh + "/close", nil},
			{"save", "PUT", "/shifts/" + sh, map[string]any{"version": v.Version}},
			{"reopen", "POST", "/shifts/" + sh + "/reopen", map[string]any{"reason": "Correct it again"}},
			{"take back", "POST", "/shifts/" + sh + "/reverse", map[string]any{"reason": "Take it back"}},
			{"UPI settlement", "POST", "/settlements", map[string]any{"branchId": br, "day": today, "mode": "upi", "toAccountId": cashAcc, "gross": "100", "reference": "UPI-SET-R1"}},
			{"new shift", "POST", "/days/" + day + "/shifts", map[string]any{"openingCash": "0", "supervisorId": pumpSup(t, w)}},
			{"day close", "POST", "/days/" + day + "/close", nil},
		} {
			if st, b := w.call(c.method, base+c.path, c.body); st != 409 || !strings.Contains(string(b), "recovery_required") {
				t.Fatalf("%s: %s not refused as recovery required: %d %s", what, c.name, st, b)
			}
		}
		if n := w.count(`SELECT count(*) FROM pump_settlements WHERE company_id = '` + w.co.String() + `'`); n != 0 {
			t.Fatalf("%s: a settlement was posted", what)
		}
	}
	// Kept out of every total that implies posting: no UPI outstanding, no summary sale on the report.
	outOfTotals := func(what string) {
		t.Helper()
		var sets struct {
			Pending []struct{ Mode, Tendered, Outstanding string }
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/settlements?branch="+br+"&from="+today+"&to="+today, nil), &sets); err != nil {
			t.Fatal(err)
		}
		for _, p := range sets.Pending {
			if zero := func(x string) bool { return x == "0" || x == "0.00" }; p.Mode == "upi" && (!zero(p.Tendered) || !zero(p.Outstanding)) {
				t.Fatalf("%s: UPI of a shift in recovery counted: %+v", what, p)
			}
		}
		var rep struct {
			Rows    []struct{ ShiftID string }
			Tenders []struct{ Mode, Amount string }
		}
		if err := json.Unmarshal(w.must(200, "GET", base+"/report?branch="+br+"&from="+today+"&to="+today, nil), &rep); err != nil {
			t.Fatal(err)
		}
		if len(rep.Rows) != 0 || len(rep.Tenders) != 0 {
			t.Fatalf("%s: report counts a shift in recovery: %+v", what, rep)
		}
	}

	// ---- 1. An older build reopens after the upgrade: the trigger reads the shift recovery. ----
	pre := records()
	legacy()
	load()
	if v.Status != "recovery" || v.State != "Recovery required" || v.Recovery == nil || v.Recovery.Cause != "legacy_reversed" || !strings.Contains(v.Recovery.Message, "C-AMEND-1") {
		t.Fatalf("legacy reopen on schema 8: %+v", v)
	}
	refused("on schema 8")
	outOfTotals("on schema 8")
	balanced("after the legacy reopen on schema 8")
	at8 := records()
	if strings.Split(pre, "|")[4] != strings.Split(at8, "|")[4] || strings.Split(pre, "|")[6] != strings.Split(at8, "|")[6] {
		t.Fatal("the legacy reopen's bookkeeping changed an invoice or a journal")
	}

	// ---- 2. A schema-7 database carrying a legacy round upgrades to schema 8. ----
	// Step the module back to schema 7 with the shift as the old reopen left it (in correction), then up.
	w.run(`ALTER TABLE pump_shifts DISABLE TRIGGER pump_shift_recovery`)
	w.run(`UPDATE pump_shifts SET status = 'correction', recovery_cause = NULL, recovery_since = NULL WHERE id = $1`, sh)
	w.run(`ALTER TABLE pump_shifts ENABLE TRIGGER pump_shift_recovery`)
	m, _ := plugin.Get("pump")
	db, err := sql.Open("pgx", w.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, m.Migrations, goose.WithTableName("plugin_pump_db_version"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 7); err != nil {
		t.Fatal(err)
	}
	if n := w.count(`SELECT count(*) FROM pump_shifts WHERE id = '` + sh + `' AND status = 'correction'`); n != 1 {
		t.Fatal("on schema 7 the legacy shift is not in correction")
	}
	at7 := records()
	if at7 != at8 {
		t.Fatalf("stepping back to schema 7 changed a record:\n%s\n%s", at8, at7)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
	load()
	if v.Status != "recovery" || v.Recovery == nil || v.Recovery.Cause != "legacy_reversed" || v.CorrectionRound != 1 {
		t.Fatalf("after the upgrade: %+v", v)
	}
	if after := records(); after != at7 {
		t.Fatalf("the upgrade changed a record:\n%s\n%s", at7, after)
	}
	refused("after the upgrade")
	outOfTotals("after the upgrade")
	balanced("after the upgrade")
	if after := records(); after != at7 {
		t.Fatalf("a refused step changed a record:\n%s\n%s", at7, after)
	}
	// Stock is back to 5,000 L: the old reopen's cancellation took the sale back, and nothing reposted.
	if n := w.count(`SELECT count(*) FROM (SELECT sum(qty) AS q FROM stock_moves WHERE item_id = '` + hsd + `') x WHERE q = 5000`); n != 1 {
		t.Fatal("stock is not 5000 L")
	}
	// A step back to schema 7, where it would count as posted again, is refused while it stands.
	if _, err := p.DownTo(ctx, 7); err == nil || !strings.Contains(err.Error(), "recovery") {
		t.Fatalf("schema 7 with a shift in recovery: %v", err)
	}

	// ---- 3. A round with no record of either kind reads unproven (rolled back). ----
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `UPDATE pump_shift_corrections SET before = before - 'cancelled' WHERE shift_id = $1`, sh); err != nil {
		t.Fatal(err)
	}
	var cause string
	if err := tx.QueryRow(ctx, `UPDATE pump_shifts SET status = 'correction' WHERE id = $1 RETURNING status || ':' || recovery_cause`, sh).Scan(&cause); err != nil || cause != "recovery:unproven" {
		t.Fatalf("unproven round: %v %s", err, cause)
	}
}
