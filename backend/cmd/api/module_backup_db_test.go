package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"spjerp/internal/plugin"
)

// TestVerifiedBackupBeforeRemove checks the Common remove path for a module that keeps its own
// records: a missing, stale, unreadable or incomplete backup is refused, a verified backup lets
// the remove proceed, and a reinstall still shows the kept row.
func TestVerifiedBackupBeforeRemove(t *testing.T) {
	plugin.ResetForTest()
	plugin.ResetModulesForTest()
	t.Cleanup(func() {
		plugin.ResetModulesForTest()
		plugin.ResetForTest()
	})
	plugin.RegisterModule(plugin.Module{
		Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90, TablePrefix: "yard_",
		Migrations: fstest.MapFS{
			"00001_yard.sql": &fstest.MapFile{Data: []byte(`-- +goose Up
CREATE TABLE yard_notes (id int PRIMARY KEY, note text NOT NULL);
-- +goose Down
DROP TABLE yard_notes;
`)},
		},
	})
	w := newBillingWorld(t)
	ctx := context.Background()
	dir := os.Getenv("BACKUP_DIR")
	if dir == "" {
		t.Fatal("BACKUP_DIR")
	}
	dbURL := w.pool.Config().ConnString()

	w.must(200, "POST", w.base+"/business-modules/sample_yard/install", nil)
	if err := plugin.Apply(ctx, dbURL, "sample_yard"); err != nil {
		t.Fatal(err)
	}
	w.run(`INSERT INTO yard_notes (id, note) VALUES (1, 'kept')`)

	if st, b := w.call("POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": ""}); st != 422 || !strings.Contains(string(b), "backup") {
		t.Fatalf("remove without a backup name: %d %s", st, b)
	}
	if st, b := w.call("POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": "missing.dump"}); st != 422 || !strings.Contains(string(b), "no backup file") {
		t.Fatalf("missing backup: %d %s", st, b)
	}

	bad := filepath.Join(dir, "unreadable.dump")
	if err := os.WriteFile(bad, []byte("not a backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": "unreadable.dump"}); st != 422 || !strings.Contains(string(b), "cannot read") {
		t.Fatalf("unreadable backup: %d %s", st, b)
	}

	if _, err := w.pool.Exec(ctx, `ALTER TABLE yard_notes RENAME TO yard_notes_away`); err != nil {
		t.Fatal(err)
	}
	dumpDB(t, dbURL, filepath.Join(dir, "other-module.dump"))
	if _, err := w.pool.Exec(ctx, `ALTER TABLE yard_notes_away RENAME TO yard_notes`); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": "other-module.dump"}); st != 422 || !strings.Contains(string(b), "does not hold this module") {
		t.Fatalf("backup missing this module: %d %s", st, b)
	}

	stale := filepath.Join(dir, "stale-yard.dump")
	dumpDB(t, dbURL, stale)
	old := time.Now().Add(-48 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	if st, b := w.call("POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": "stale-yard.dump"}); st != 422 || !strings.Contains(string(b), "more than a day old") {
		t.Fatalf("stale backup: %d %s", st, b)
	}

	good := filepath.Join(dir, "yard-ready.dump")
	dumpDB(t, dbURL, good)
	w.must(204, "POST", w.base+"/business-modules/sample_yard/remove", map[string]any{"backupName": "yard-ready.dump"})
	if w.count(`SELECT count(*) FROM yard_notes WHERE note = 'kept'`) != 1 {
		t.Fatal("remove deleted the module row")
	}
	if w.count(`SELECT count(*) FROM plugin_installs WHERE code = 'sample_yard' AND status = 'removed' AND backup_ref = 'yard-ready.dump'`) != 1 {
		t.Fatal("remove did not keep the backup reference")
	}
	if w.count(`SELECT count(*) FROM plugin_backup_checks WHERE code = 'sample_yard' AND result = 'passed'`) < 1 {
		t.Fatal("passed backup check was not recorded")
	}
	if w.count(`SELECT count(*) FROM plugin_backup_checks WHERE code = 'sample_yard' AND result = 'failed'`) < 1 {
		t.Fatal("failed backup checks were not recorded")
	}

	w.must(200, "POST", w.base+"/business-modules/sample_yard/install", nil)
	if w.count(`SELECT count(*) FROM yard_notes WHERE note = 'kept'`) != 1 {
		t.Fatal("reinstall lost the kept row")
	}
	if w.count(`SELECT count(*) FROM plugin_installs WHERE code = 'sample_yard' AND status = 'installed'`) != 1 {
		t.Fatal("compatible reinstall did not install at once")
	}
}

func dumpDB(t *testing.T, dbURL, path string) {
	t.Helper()
	cmd := exec.Command("/usr/lib/postgresql/17/bin/pg_dump", "-Fc", "-f", path, dbURL)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pg_dump: %v\n%s", err, out)
	}
}
