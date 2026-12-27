//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/plugin"
)

// TestBusinessModules is the Duet D3 proof of plug-in business modules on synthetic data: a Common
// deployment with no module installed, then the Fuel station installed (its own schema), then Sample
// yard beside it; switched on for the company and only at the chosen eligible branch; refused while
// work is in flight; switched off and on with its history intact; removed without deleting anything,
// and reinstalled to show every record again.
func TestBusinessModules(t *testing.T) {
	w := newBillingWorld(t) // Common modules only
	ctx := context.Background()
	owner := os.Getenv("DATABASE_URL")
	br := w.br.String()
	exists := func(table string) bool {
		var ok bool
		if err := w.pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, table).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}
	type branchRow struct {
		ID       string
		Eligible bool
		Enabled  bool
		Reason   string
	}
	type moduleRow struct {
		Code, Version, Status        string
		Compiled, CompanyOn          bool
		SchemaVersion, PackageSchema int64
		Blocker                      string
		Branches                     []branchRow
	}
	modules := func() map[string]moduleRow {
		t.Helper()
		var list []moduleRow
		if err := json.Unmarshal(w.must(200, "GET", w.base+"/business-modules", nil), &list); err != nil {
			t.Fatal(err)
		}
		out := map[string]moduleRow{}
		for _, m := range list {
			out[m.Code] = m
		}
		return out
	}

	// 1. Common alone: the build carries the Fuel station and Sample yard, but neither is installed,
	// so no table of theirs exists and their routes answer "not installed".
	m := modules()
	if m["pump"].Status != "not_installed" || !m["pump"].Compiled || m["pump"].Version != "1.0.0" || m["pump"].PackageSchema != 1 || m["yard"].Status != "not_installed" {
		t.Fatalf("modules before install: %+v", m)
	}
	if exists("pump_shifts") || exists("yard_notes") {
		t.Fatal("a module's tables exist before it is installed")
	}
	if st, b := w.call("GET", w.base+"/pump/setup?branch="+br, nil); st != 403 || !strings.Contains(string(b), "module_not_installed") {
		t.Fatalf("pump route before install: %d %s", st, b)
	}

	// 2. The Fuel station is asked to install; the release step applies its own schema.
	var inst struct{ Status string }
	if err := json.Unmarshal(w.must(200, "POST", w.base+"/business-modules/pump/install", nil), &inst); err != nil || inst.Status != "install_requested" {
		t.Fatalf("install asked: %v %+v", err, inst)
	}
	// Until its schema is applied the module is unknown to the company switch.
	if st, b := w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}}); st != 422 || !strings.Contains(string(b), "pump") {
		t.Fatalf("company on before the schema is applied: %d %s", st, b)
	}
	if err := plugin.ApplyRequested(ctx, owner); err != nil {
		t.Fatal(err)
	}
	if !exists("pump_shifts") || exists("yard_notes") {
		t.Fatal("pump schema not applied, or yard applied without being asked")
	}
	if m = modules(); m["pump"].Status != "installed" || m["pump"].SchemaVersion != 1 {
		t.Fatalf("pump installed: %+v", m["pump"])
	}

	// 3. On for the company; then only at a branch whose business type serves it. The world's branch
	// type serves it once its category lists the module; a second branch with no type does not.
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}})
	if st, b := w.call("GET", w.base+"/pump/setup?branch="+br, nil); st != 403 || !strings.Contains(string(b), "not switched on at this branch") {
		t.Fatalf("pump at a branch not switched on: %d %s", st, b)
	}
	if st, b := w.call("PUT", w.base+"/business-modules/pump/branches/"+br, map[string]any{"enabled": true}); st != 409 || !strings.Contains(string(b), "business types serves") {
		t.Fatalf("branch on without an eligible type: %d %s", st, b)
	}
	w.run(`INSERT INTO business_category_modules (category_id, module_id) SELECT bc.id, m.id FROM business_categories bc, modules m
		WHERE bc.code = 'TRADE' AND m.code IN ('pump', 'yard') ON CONFLICT DO NOTHING`)
	w.must(204, "PUT", w.base+"/business-modules/pump/branches/"+br, map[string]any{"enabled": true})
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'DIB2', 'Second branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'DIB2', 'Second branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	if st, b := w.call("PUT", w.base+"/business-modules/pump/branches/"+br2.String(), map[string]any{"enabled": true}); st != 409 || !strings.Contains(string(b), "business types serves") {
		t.Fatalf("branch with no type: %d %s", st, b)
	}
	// A permitted branch answers; the other is refused.
	w.must(200, "GET", w.base+"/pump/setup?branch="+br, nil)
	if st, b := w.call("GET", w.base+"/pump/setup?branch="+br2.String(), nil); st != 403 || !strings.Contains(string(b), "not switched on at this branch") {
		t.Fatalf("pump at the other branch: %d %s", st, b)
	}
	for _, b := range modules()["pump"].Branches {
		if (b.ID == br && (!b.Enabled || !b.Eligible)) || (b.ID == br2.String() && (b.Enabled || b.Reason == "")) {
			t.Fatalf("branch view: %+v", modules()["pump"].Branches)
		}
	}

	// 4. Sample yard beside it: installed, on for the company and the branch, both answer.
	w.must(200, "POST", w.base+"/business-modules/yard/install", nil)
	if err := plugin.ApplyRequested(ctx, owner); err != nil {
		t.Fatal(err)
	}
	w.run(`INSERT INTO business_category_modules (category_id, module_id) SELECT bc.id, m.id FROM business_categories bc, modules m
		WHERE bc.code = 'TRADE' AND m.code = 'yard' ON CONFLICT DO NOTHING`)
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"yard": true}})
	if st, b := w.call("POST", w.base+"/yard/notes", map[string]any{"branchId": br, "note": "First note"}); st != 403 {
		t.Fatalf("yard note at a branch it is off at: %d %s", st, b)
	}
	w.must(204, "PUT", w.base+"/business-modules/yard/branches/"+br, map[string]any{"enabled": true})
	w.must(201, "POST", w.base+"/yard/notes", map[string]any{"branchId": br, "note": "Synthetic yard note"})
	w.must(200, "GET", w.base+"/pump/setup?branch="+br, nil)

	// 5. Work in flight holds the switch: an open pump day keeps it on for the company and the branch.
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	day := w.field(w.must(201, "POST", w.base+"/pump/days", map[string]any{"branchId": br, "day": today}), "id")
	if st, b := w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}}); st != 409 || !strings.Contains(string(b), "open day") {
		t.Fatalf("company off with an open day: %d %s", st, b)
	}
	if st, b := w.call("PUT", w.base+"/business-modules/pump/branches/"+br, map[string]any{"enabled": false}); st != 409 || !strings.Contains(string(b), "open day") {
		t.Fatalf("branch off with an open day: %d %s", st, b)
	}
	if m = modules(); !strings.Contains(m["pump"].Blocker, "open day") {
		t.Fatalf("blocker shown: %+v", m["pump"])
	}
	if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupRef": "synthetic-backup-1"}); st != 409 || !strings.Contains(string(b), "Switch it off for every company") {
		t.Fatalf("remove while on: %d %s", st, b)
	}
	w.run(`UPDATE pump_days SET status = 'closed', closed_at = now() WHERE id = $1`, day) // the synthetic day is finished

	// 6. Off and on again: every record is where it was. Off, the routes refuse.
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}})
	if st, _ := w.call("GET", w.base+"/pump/days?branch="+br, nil); st != 403 {
		t.Fatalf("pump route while off for the company: %d", st)
	}
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}})
	days := func() int {
		var d struct{ Days []struct{ ID string } }
		if err := json.Unmarshal(w.must(200, "GET", w.base+"/pump/days?branch="+br, nil), &d); err != nil {
			t.Fatal(err)
		}
		return len(d.Days)
	}
	if n := days(); n != 1 {
		t.Fatalf("days after off and on: %d", n)
	}

	// 7. Remove: refused without a backup reference; then marked removed, its routes answer "not
	// installed", and nothing is deleted. Sample yard keeps working.
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}})
	if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupRef": ""}); st != 422 || !strings.Contains(string(b), "backup") {
		t.Fatalf("remove without a backup: %d %s", st, b)
	}
	w.must(204, "POST", w.base+"/business-modules/pump/remove", map[string]any{"backupRef": "synthetic-backup-before-remove.dump"})
	if st, b := w.call("GET", w.base+"/pump/days?branch="+br, nil); st != 403 || !strings.Contains(string(b), "module_not_installed") {
		t.Fatalf("pump route after remove: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM pump_days`); n != 1 || !exists("pump_shifts") {
		t.Fatalf("pump history after remove: %d", n)
	}
	if st, b := w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}}); st != 422 || !strings.Contains(string(b), "Install") {
		t.Fatalf("company on after remove: %d %s", st, b)
	}
	w.must(200, "GET", w.base+"/yard/notes?branch="+br, nil)

	// 8. A compatible reinstall is installed at once (its schema is there) and shows the old day.
	if err := json.Unmarshal(w.must(200, "POST", w.base+"/business-modules/pump/install", nil), &inst); err != nil || inst.Status != "installed" {
		t.Fatalf("reinstall: %v %+v", err, inst)
	}
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": true}})
	if n := days(); n != 1 {
		t.Fatalf("days after reinstall: %d", n)
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action IN ('module.install', 'module.remove', 'module.branch')`); n < 5 {
		t.Fatalf("module audit: %d", n)
	}
}
