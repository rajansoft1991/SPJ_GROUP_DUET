//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"spjerp/internal/backup"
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
	// The modules the menu shows: /me/permissions lists a business module only while it is on for
	// the company; the menu hides its masters, vouchers and reports otherwise.
	menuModules := func() []string {
		var p struct{ Modules []string }
		if err := json.Unmarshal(w.must(200, "GET", w.base+"/me/permissions", nil), &p); err != nil {
			t.Fatal(err)
		}
		return p.Modules
	}
	hasModule := func(code string) bool {
		for _, m := range menuModules() {
			if m == code {
				return true
			}
		}
		return false
	}

	// 1. Common alone: the build carries the Fuel station and Sample yard, but neither is installed,
	// so no table of theirs exists and their routes answer "not installed".
	m := modules()
	if m["pump"].Status != "not_installed" || !m["pump"].Compiled || m["pump"].Version != "1.2.0" || m["pump"].PackageSchema != 3 || m["yard"].Status != "not_installed" {
		t.Fatalf("modules before install: %+v", m)
	}
	if hasModule("pump") || hasModule("yard") {
		t.Fatalf("Common alone: the menu lists a business module: %v", menuModules())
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
	if m = modules(); m["pump"].Status != "installed" || m["pump"].SchemaVersion != 3 {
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
	if !hasModule("pump") {
		t.Fatalf("pump on for the company but not in the menu: %v", menuModules())
	}
	// A Petroleum master made now must come back after off, remove and reinstall.
	w.must(201, "POST", w.base+"/pump/dispensers", map[string]any{"branchId": br, "code": "D1", "name": "Synthetic dispenser"})
	if st, b := w.call("POST", w.base+"/pump/dispensers", map[string]any{"branchId": br2.String(), "code": "D9"}); st != 422 || !strings.Contains(string(b), "where you may set up the pump") {
		t.Fatalf("dispenser at a branch the module is off at: %d %s", st, b)
	}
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
	if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": "synthetic-backup-1.dump"}); st != 409 || !strings.Contains(string(b), "Switch it off for every company") {
		t.Fatalf("remove while on: %d %s", st, b)
	}
	w.run(`UPDATE pump_days SET status = 'closed', closed_at = now() WHERE id = $1`, day) // the synthetic day is finished

	// 5b. A switch-off and new work at the same moment run one after the other, never half and half.
	// (a) Work already running (holding the module's lock, as a posting does) opens a day; the
	// switch-off sent meanwhile waits for it, then sees the open day and refuses.
	held, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Rollback(ctx) //nolint:errcheck // committed below; this only frees it if the test stops early
	if err := plugin.UseLock(ctx, held, "pump", w.co); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		st int
		b  []byte
	}
	off := make(chan answer, 1)
	go func() {
		st, b := w.call("PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}})
		off <- answer{st, b}
	}()
	select {
	case a := <-off:
		t.Fatalf("the switch-off did not wait for running work: %d %s", a.st, a.b)
	case <-time.After(700 * time.Millisecond):
	}
	tomorrow := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, 1).Format("2006-01-02")
	var raceDay string
	if err := held.QueryRow(ctx, `INSERT INTO pump_days (company_id, branch_id, day, status) VALUES ($1, $2, $3, 'open') RETURNING id::text`, w.co, w.br, tomorrow).Scan(&raceDay); err != nil {
		t.Fatal(err)
	}
	if err := held.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if a := <-off; a.st != 409 || !strings.Contains(string(a.b), "open day") {
		t.Fatalf("switch-off after the running work opened a day: %d %s", a.st, a.b)
	}
	w.run(`DELETE FROM pump_days WHERE id = $1`, raceDay)
	// (b) A switch-off already under way (holding the company's lock) commits first; a new day asked
	// for meanwhile waits for it, then finds the module off and saves nothing.
	chg, err := w.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer chg.Rollback(ctx) //nolint:errcheck // committed below
	if err := plugin.ChangeLock(ctx, chg, "pump", w.co); err != nil {
		t.Fatal(err)
	}
	if _, err := chg.Exec(ctx, `UPDATE plugin_branches SET enabled = false WHERE branch_id = $1 AND code = 'pump'`, w.br); err != nil {
		t.Fatal(err)
	}
	yesterday := time.Now().In(time.FixedZone("IST", 5*3600+1800)).AddDate(0, 0, -1).Format("2006-01-02")
	open := make(chan answer, 1)
	go func() {
		st, b := w.call("POST", w.base+"/pump/days", map[string]any{"branchId": br, "day": yesterday})
		open <- answer{st, b}
	}()
	select {
	case a := <-open:
		t.Fatalf("the new day did not wait for the switch-off: %d %s", a.st, a.b)
	case <-time.After(700 * time.Millisecond):
	}
	if err := chg.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if a := <-open; a.st != 409 || !strings.Contains(string(a.b), "module_state_changed") {
		t.Fatalf("new day after the switch-off: %d %s", a.st, a.b)
	}
	if n := w.count(`SELECT count(*) FROM pump_days WHERE day = '` + yesterday + `'`); n != 0 {
		t.Fatalf("a day was saved after the switch-off: %d", n)
	}
	w.must(204, "PUT", w.base+"/business-modules/pump/branches/"+br, map[string]any{"enabled": true})

	// 6. Off and on again: every record is where it was. Off, the menu drops the module and every
	// route refuses, masters, vouchers and reports alike, whatever the user's rights.
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}})
	if hasModule("pump") || !hasModule("yard") {
		t.Fatalf("menu modules with pump off: %v", menuModules())
	}
	for _, path := range []string{"/pump/days?branch=" + br, "/pump/setup?branch=" + br, "/pump/report/dsr?branch=" + br + "&from=" + today + "&to=" + today,
		"/pump/settlements?branch=" + br, "/pump/report/stock-check?branch=" + br, "/pump/days/" + day + "/vouchers"} {
		if st, _ := w.call("GET", w.base+path, nil); st != 403 {
			t.Fatalf("pump route %s while off for the company: %d", path, st)
		}
	}
	if st, _ := w.call("POST", w.base+"/pump/dispensers", map[string]any{"branchId": br, "code": "D2"}); st != 403 {
		t.Fatalf("pump master write while off: %d", st)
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

	// 7. Remove: refused without a backup, with a name that is not in the backup folder, with a file
	// pg_restore cannot read, with an old backup, and with a backup taken before the module existed;
	// each refusal is recorded. Then a real backup of this database taken now passes its check, the
	// module is marked removed, its routes answer "not installed", and nothing is deleted. Sample
	// yard keeps working.
	w.must(204, "PUT", w.base+"/admin/company/modules", map[string]any{"modules": map[string]any{"pump": false}})
	if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": ""}); st != 422 || !strings.Contains(string(b), "backup") {
		t.Fatalf("remove without a backup: %d %s", st, b)
	}
	store, err := backup.NewStore(w.backupDir, os.Getenv("SPJ_PG_BIN"), w.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.backupDir, "not-a-backup.dump"), []byte("synthetic, not a pg_dump file"), 0o600); err != nil {
		t.Fatal(err)
	}
	stale, err := store.Create(ctx, "manual-")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(filepath.Join(w.backupDir, stale.Name), old, old); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, want string }{
		{"no-such-backup.dump", "no backup file named"},
		{"not-a-backup.dump", "cannot read that file"},
		{stale.Name, "more than a day old"},
	} {
		if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": c.name}); st != 422 || !strings.Contains(string(b), c.want) {
			t.Fatalf("remove with %s: %d %s", c.name, st, b)
		}
	}
	// A backup without the module's data: its tables are left out of the dump.
	partial := filepath.Join(w.backupDir, "without-pump.dump")
	if out, err := exec.Command(filepath.Join(os.Getenv("SPJ_PG_BIN"), "pg_dump"), "--format=custom", "--exclude-table-data=pump_*", "--file="+partial, w.dbURL).CombinedOutput(); err != nil {
		t.Fatalf("pg_dump: %v %s", err, out)
	}
	if st, b := w.call("POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": "without-pump.dump"}); st != 422 || !strings.Contains(string(b), "does not hold this module") {
		t.Fatalf("remove with a backup lacking the module: %d %s", st, b)
	}
	if n := w.count(`SELECT count(*) FROM plugin_backup_checks WHERE code = 'pump' AND result = 'failed'`); n != 4 {
		t.Fatalf("failed backup checks recorded: %d", n)
	}
	good, err := store.Create(ctx, "manual-")
	if err != nil {
		t.Fatal(err)
	}
	w.must(204, "POST", w.base+"/business-modules/pump/remove", map[string]any{"backupName": good.Name})
	if n := w.count(`SELECT count(*) FROM plugin_installs i JOIN plugin_backup_checks c ON c.id = i.backup_check_id
		WHERE i.code = 'pump' AND i.status = 'removed' AND c.result = 'passed' AND c.module_tables > 20 AND length(c.sha256) = 64 AND i.backup_ref = '` + good.Name + `'`); n != 1 {
		t.Fatal("the remove does not name its passed backup check")
	}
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
	if b := w.must(200, "GET", w.base+"/pump/setup?branch="+br, nil); !strings.Contains(string(b), `"code":"D1"`) {
		t.Fatalf("dispenser after reinstall: %s", b)
	}
	if !hasModule("pump") || !hasModule("yard") {
		t.Fatalf("both modules on after reinstall: %v", menuModules())
	}
	if n := w.count(`SELECT count(*) FROM audit_log WHERE action IN ('module.install', 'module.remove', 'module.branch')`); n < 5 {
		t.Fatalf("module audit: %d", n)
	}
}
