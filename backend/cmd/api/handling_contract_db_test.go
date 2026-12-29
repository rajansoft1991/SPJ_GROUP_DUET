package main

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pressly/goose/v3"

	"spjerp/internal/plugin"
)

// TestHandlingContractRenewal: a vendor's contract renewed at new rates. One contract is in force for
// a vendor at a branch on any day: the guard holds on create, on moving the old contract's last day
// and on switching it back on, and the last day is not before a rake placed under it. Storage of the
// goods afterwards is the Warehouse (CNF) module's, not H&T's.
func TestHandlingContractRenewal(t *testing.T) {
	w := newBillingWorld(t, "handling")
	base := w.base + "/handling"
	br := w.br.String()
	ist := time.FixedZone("IST", 5*3600+1800)
	day := func(n int) string { return time.Now().In(ist).AddDate(0, 0, n).Format("2006-01-02") }
	refuse := func(want int, text, method, path string, body any) {
		t.Helper()
		if st, b := w.call(method, path, body); st != want || !strings.Contains(string(b), text) {
			t.Fatalf("%s %s: want %d %q, got %d %s", method, path, want, text, st, b)
		}
	}
	svcItem := w.field(w.must(201, "POST", w.base+"/inventory/items", map[string]any{"code": "HSVC", "name": "Handling service", "kind": "service", "hsn": "996719",
		"unit": "NOS", "salePrice": "0", "purchasePrice": "0", "gstRate": "0", "reorderLevel": "0"}), "id")
	direct := w.field(w.must(201, "POST", base+"/services", map[string]any{"code": "D", "name": "Direct unloading", "kind": "direct", "itemId": svcItem}), "id")
	rp := w.field(w.must(201, "POST", base+"/sites", map[string]any{"branchId": br, "code": "RP", "name": "Synthetic RP", "kind": "rake_point"}), "id")
	rates := func(r string) []map[string]any {
		return []map[string]any{{"serviceId": direct, "basis": "MT", "clientRate": r}}
	}
	a := w.field(w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SA", "name": "Synthetic old contract",
		"validFrom": day(-6), "rates": rates("100")}), "id")
	w.must(201, "POST", base+"/jobs", map[string]any{"branchId": br, "contractId": a, "siteId": rp, "rrNo": "RR-SYN-SR1",
		"placedAt": time.Now().Add(-4 * 24 * time.Hour).UTC().Format(time.RFC3339), "wagons": []map[string]any{{"wagonNo": "W1", "goods": "Rice", "rrQty": "30"}}})
	// Renewal: an overlapping contract is refused; A's last day is not before its rake.
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SB", "name": "Too early",
		"validFrom": day(-3), "rates": rates("110")})
	refuse(422, "A rake under this contract is dated", "PUT", base+"/contracts/"+a+"/end", map[string]any{"validTo": day(-5)})
	w.must(204, "PUT", base+"/contracts/"+a+"/end", map[string]any{"validTo": day(-3)})
	w.must(201, "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SB", "name": "Synthetic renewal", "validFrom": day(-2), "rates": rates("110")})
	// A's last day cannot then be moved into B's days.
	refuse(422, "is in force for this vendor", "PUT", base+"/contracts/"+a+"/end", map[string]any{"validTo": day(-1)})
	// Switching A off and on is checked like a new contract: its dates are apart from B's, so it is
	// allowed; a new contract over B's open-ended days is refused.
	w.must(204, "PUT", base+"/masters/contracts/"+a+"/active", map[string]any{"active": false})
	w.must(204, "PUT", base+"/masters/contracts/"+a+"/active", map[string]any{"active": true})
	refuse(422, "is in force for this vendor", "POST", base+"/contracts", map[string]any{"branchId": br, "customerId": w.cust, "code": "SD", "name": "Overlap",
		"validFrom": day(0), "rates": rates("120")})
	// Storage is no H&T service any more.
	refuse(422, "Warehouse (CNF) module", "POST", base+"/services", map[string]any{"code": "S", "name": "Storage", "kind": "storage", "itemId": svcItem})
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
	if v, err := plugin.SchemaVersion(ctx, w.pool, "handling"); err != nil || v != 8 { // through 00002 to the latest
		t.Fatalf("schema after the upgrade: %d %v", v, err)
	}
	// Now the same RR cannot be live at the other branch either.
	if _, err := w.pool.Exec(ctx, `INSERT INTO handling_jobs (company_id, branch_id, job_no, contract_id, site_id, rr_no, placed_at) VALUES ($1, $2, 2, $3, $4, 'RR-SYN-DUP', now())`,
		w.co, br2, con, rp2); err == nil || !strings.Contains(err.Error(), "handling_jobs_rr_key") {
		t.Fatalf("same RR at another branch after the upgrade: %v", err)
	}
}

// TestHandlingChallanKeepUpgrade: the application role may not delete a Delivery Challan, on a fresh
// install and on an installation that was already at 00006 before the rule (00007 adds it on upgrade).
func TestHandlingChallanKeepUpgrade(t *testing.T) {
	w := newBillingWorld(t, "handling")
	ctx := context.Background()
	canDelete := func() bool {
		t.Helper()
		tx, err := w.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback(ctx)
		if _, err := tx.Exec(ctx, `SET LOCAL ROLE erp_app`); err != nil {
			t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `DELETE FROM handling_challans WHERE false`)
		if err != nil && !strings.Contains(err.Error(), "permission denied") {
			t.Fatal(err)
		}
		return err == nil
	}
	if canDelete() {
		t.Fatal("fresh install: the app role can delete a challan")
	}
	m, _ := plugin.Get("handling")
	db, err := goose.OpenDBWithDriver("pgx", w.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	p, err := goose.NewProvider(goose.DialectPostgres, db, m.Migrations, goose.WithTableName("plugin_handling_db_version"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.DownTo(ctx, 6); err != nil {
		t.Fatal(err)
	}
	if !canDelete() {
		t.Fatal("at 00006 the app role should still hold DELETE (as installations made before the rule)")
	}
	if err := plugin.Apply(ctx, w.dbURL, "handling"); err != nil {
		t.Fatal(err)
	}
	if v, err := plugin.SchemaVersion(ctx, w.pool, "handling"); err != nil || v != 8 { // through 00007 to the latest
		t.Fatalf("schema after the upgrade: %d %v", v, err)
	}
	if canDelete() {
		t.Fatal("after the upgrade the app role can still delete a challan")
	}
}
