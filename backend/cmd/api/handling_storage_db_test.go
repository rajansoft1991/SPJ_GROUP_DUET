package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"

	"spjerp/internal/plugin"
)

// TestHandlingStorageRates: a vendor's contract renewed at a new storage rate. The renewal guard holds
// on create, on moving the old contract's last day and on switching it back on; storage is priced day
// by day at the rate then in force, an earlier unbilled stretch still shows after a later one was
// billed, and is billed at the old contract's rate even after that contract ended and was switched
// off; bills already made stay as they were.
func TestHandlingStorageRates(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	item := func(code, name, sac string) string {
		return w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": "service", "hsn": sac,
			"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	}
	svcItem := item("HSVC", "Handling service", "996719")
	svc := func(code, name, kind string) string {
		return w.field(w.must(201, "POST", base+"/services", map[string]any{"code": code, "name": name, "kind": kind, "itemId": svcItem}), "id")
	}
	direct, storage := svc("D", "Direct unloading", "direct"), svc("S", "Storage", "storage")
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP", "name": "Synthetic RP", "kind": "rake_point"}), "id")
	wh := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "WH", "name": "Synthetic WH", "kind": "warehouse"}), "id")
	supGang := w.field(w.must(201, "POST", w.base+"/purchase/suppliers", map[string]any{"code": "SGANG", "name": "Synthetic gang", "stateCode": "27"}), "id")
	gt := w.field(w.must(201, "POST", base+"/gang-types", map[string]any{"code": "UNL", "name": "Unloading gang"}), "id")
	gang := w.field(w.must(201, "POST", base+"/gangs", map[string]any{"branchId": br, "code": "G1", "name": "Gang G1", "gangTypeId": gt, "supplierId": supGang}), "id")
	w.must(201, "POST", base+"/labour-rates", map[string]any{"branchId": br, "gangTypeId": gt, "operation": "direct", "basis": "MT", "rate": "40", "validFrom": day(-6)})
	v1 := w.field(w.must(201, "POST", base+"/vehicles", map[string]any{"branchId": br, "vehicleNo": "JH01SR0001", "kind": "own", "capacity": "30"}), "id")

	// Contract A: storage Rs 2 a tonne a day, from six days ago.
	a := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SA", "name": "Synthetic old contract",
		"validFrom": day(-6), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "100"}, {"serviceId": storage, "basis": "MTDAY", "clientRate": "2"}}}), "id")
	// 30 MT received into the warehouse four days ago.
	placed := time.Now().Add(-4 * 24 * time.Hour).UTC().Format(time.RFC3339)
	job := w.field(w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": a, "siteId": rp, "rrNo": "RR-SYN-SR1", "placedAt": placed,
		"wagons": []map[string]any{{"wagonNo": "W1", "goods": "Rice", "rrQty": "30", "rrBags": 600}}}), "id")
	jp := base + "/jobs/" + job
	var rake struct{ Wagons []struct{ ID string } }
	decode(w.must(200, "GET", jp, nil), &rake)
	placedDay := time.Now().Add(-4 * 24 * time.Hour).In(ist).Format("2006-01-02")
	w.must(201, "POST", jp+"/unloads", map[string]any{"wagonId": rake.Wagons[0].ID, "gangId": gang, "operation": "direct", "workDate": placedDay, "quantity": "30", "bags": 600})
	lid := w.field(w.must(201, "POST", jp+"/loads", map[string]any{"loadDate": placedDay, "vehicleId": v1, "goods": "Rice", "source": "wagon", "quantity": "30", "bags": 600,
		"toKind": "godown", "godownId": wh, "transport": false, "truckNo": "JH01SR0001", "ewayExempt": "annexure"}), "id")
	w.must(204, "PUT", jp+"/loads/"+lid+"/receipt", map[string]any{"receivedOn": placedDay, "receivedQty": "30", "receivedBags": 600, "receivedBy": "Synthetic keeper"})

	// Renewal: A ends three days ago; B, Rs 3 a tonne a day, from two days ago. An overlapping one is refused.
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SB", "name": "Too early",
		"validFrom": day(-3), "rates": []map[string]any{{"serviceId": storage, "basis": "MTDAY", "clientRate": "3"}}})
	w.must(204, "PUT", base+"/contracts/"+a+"/end", map[string]any{"validTo": day(-3)})
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SB", "name": "Synthetic renewal",
		"validFrom": day(-2), "rates": []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": "110"}, {"serviceId": storage, "basis": "MTDAY", "clientRate": "3"}}})
	// A's last day cannot then be moved into B's days.
	refuse(422, "is in force for this vendor", "PUT", base+"/contracts/"+a+"/end", map[string]any{"validTo": day(-1)})

	// From four days ago to today: two days at Rs 2 (60 tonne-days, Rs 120) and three at Rs 3 (90, Rs 270).
	var pv struct {
		MTDays, Amount string
		Parts          []struct{ Contract, MTDays, Rate, Amount string }
	}
	decode(w.must(200, "GET", base+"/storage?branch="+br+"&customer="+w.cust+"&from="+placedDay+"&to="+day(0), nil), &pv)
	if pv.Amount != "390.00" || len(pv.Parts) != 2 || pv.Parts[0].Contract != "SA" || pv.Parts[0].Amount != "120.00" || pv.Parts[1].Rate != "3.00" || pv.Parts[1].Amount != "270.00" {
		t.Fatalf("storage across the renewal: %+v", pv)
	}
	// The later stretch billed first: the earlier one still shows as not billed.
	var later struct{ Amount, InvoiceID string }
	decode(w.must(201, "POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": day(-2), "to": day(0)}), &later)
	if later.Amount != "270.00" {
		t.Fatalf("later storage bill: %+v", later)
	}
	var due struct {
		Due []struct{ From, To, MTDays, Amount string }
	}
	decode(w.must(200, "GET", base+"/storage-due?branch="+br, nil), &due)
	if len(due.Due) != 1 || due.Due[0].From != placedDay || due.Due[0].To != day(-3) || due.Due[0].Amount != "120.00" {
		t.Fatalf("earlier stretch not billed: %+v", due)
	}
	// A switched off, then the old days are still billed at A's Rs 2.
	w.must(204, "PUT", base+"/masters/contracts/"+a+"/active", map[string]any{"active": false})
	var earlier struct{ Amount string }
	decode(w.must(201, "POST", base+"/storage-bills", map[string]any{"branchId": br, "customerId": w.cust, "from": placedDay, "to": day(-3)}), &earlier)
	if earlier.Amount != "120.00" {
		t.Fatalf("earlier storage bill at the ended contract's rate: %+v", earlier)
	}
	decode(w.must(200, "GET", base+"/storage-due?branch="+br, nil), &due)
	if len(due.Due) != 0 {
		t.Fatalf("storage due after both bills: %+v", due)
	}
	// Bills already made stay as they were.
	var sub string
	if err := w.pool.QueryRow(context.Background(), `SELECT subtotal::text FROM sales_invoices WHERE id = $1`, later.InvoiceID).Scan(&sub); err != nil || sub != "270.00" {
		t.Fatalf("later bill changed: %s %v", sub, err)
	}
	// Switching A back on is checked like a new contract: its dates are apart from B's, so it is
	// allowed; a new contract over B's open-ended days is refused.
	w.must(204, "PUT", base+"/masters/contracts/"+a+"/active", map[string]any{"active": true})
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SD", "name": "Overlap",
		"validFrom": day(0), "rates": []map[string]any{{"serviceId": storage, "basis": "MTDAY", "clientRate": "4"}}})
}

// TestHandlingRRUpgrade: an earlier H&T demo (schema 1, one live RR a branch) upgrades to one live RR
// a company. With the same live RR at two branches the upgrade stops, names them and changes nothing;
// once one is cancelled it goes through, and the RR is then one rake company-wide.
func TestHandlingRRUpgrade(t *testing.T) {
	w := newBillingWorld(t, "handling")
	ctx := context.Background()
	m, ok := plugin.Get("handling")
	if !ok {
		t.Fatal("handling not registered")
	}
	db, err := goose.OpenDBWithDriver("pgx", w.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, m.Migrations, goose.WithTableName("plugin_handling_db_version"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 1); err != nil {
		t.Fatal(err)
	}
	// A second branch of the same company, each with a rake point, and one contract.
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIB2', 'Second branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIB2', 'Second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	rp1, rp2, con := uuid.New(), uuid.New(), uuid.New()
	w.run(`INSERT INTO handling_sites (id, company_id, branch_id, code, name, kind) VALUES ($1, $2, $3, 'RP1', 'Synthetic RP1', 'rake_point'), ($4, $2, $5, 'RP2', 'Synthetic RP2', 'rake_point')`,
		rp1, w.co, w.br, rp2, br2)
	w.run(`INSERT INTO handling_contracts (id, company_id, branch_id, customer_id, code, name, valid_from) VALUES ($1, $2, $3, $4, 'UP1', 'Synthetic contract', current_date - 5)`,
		con, w.co, w.br, w.cust)
	j1, j2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO handling_jobs (id, company_id, branch_id, job_no, contract_id, site_id, rr_no, placed_at) VALUES
		($1, $2, $3, 1, $4, $5, 'RR-SYN-DUP', now() - interval '1 day'), ($6, $2, $7, 1, $4, $8, 'rr-syn-dup', now() - interval '1 day')`,
		j1, w.co, w.br, con, rp1, j2, br2, rp2)
	// The upgrade stops with the list and leaves schema 1.
	err = plugin.Apply(ctx, w.dbURL, "handling")
	if err == nil || !strings.Contains(err.Error(), "RR-SYN-DUP") || !strings.Contains(err.Error(), "branch DIB2") || !strings.Contains(err.Error(), "nothing was changed") {
		t.Fatalf("upgrade with a duplicate RR: %v", err)
	}
	if v, err := plugin.SchemaVersion(ctx, w.pool, "handling"); err != nil || v != 1 {
		t.Fatalf("schema after the stopped upgrade: %d %v", v, err)
	}
	// One rake cancelled: the upgrade goes through.
	w.run(`UPDATE handling_jobs SET status = 'cancelled', cancel_reason = 'Synthetic duplicate RR' WHERE id = $1`, j2)
	if err := plugin.Apply(ctx, w.dbURL, "handling"); err != nil {
		t.Fatal(err)
	}
	if v, err := plugin.SchemaVersion(ctx, w.pool, "handling"); err != nil || v != 3 { // through 00002 to the latest
		t.Fatalf("schema after the upgrade: %d %v", v, err)
	}
	// Now the same RR cannot be live at the other branch either.
	if _, err := w.pool.Exec(ctx, `INSERT INTO handling_jobs (company_id, branch_id, job_no, contract_id, site_id, rr_no, placed_at) VALUES ($1, $2, 2, $3, $4, 'RR-SYN-DUP', now())`,
		w.co, br2, con, rp2); err == nil || !strings.Contains(err.Error(), "handling_jobs_rr_key") {
		t.Fatalf("same RR at another branch after the upgrade: %v", err)
	}
}
