package release

// Duet D3 (demo branch): the upgrade of a demo database made by the reviewed Duet build (e828fd6,
// where the plug-in registry was migration 00104) to this build, where Common's 00104 is supplier
// IRN and E-Way Bill and the registry is 00105.
//
//   SPJ_DUET_OLD_API  optional: the API binary built from e828fd6 (go build ./cmd/api at that
//                     commit). With it, that build makes the demo database with its demo seed;
//                     without it (CI), the same schema is laid down from that build's own files.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"os"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"spjerp/internal/db"
)

func TestDuetDemoUpgrade(t *testing.T) {
	old := os.Getenv("SPJ_DUET_OLD_API")
	e := setupEnv(t)
	ctx := context.Background()
	url := e.createDB(t, "duet_upgrade")
	dir := t.TempDir()

	// 1. The demo database as the reviewed build left it. With SPJ_DUET_OLD_API, that build itself
	// makes it with its synthetic demo seed. Without it (CI), the earlier release binary makes it
	// with its demo seed, Common's migrations take it to 00102, and the reviewed build's registry
	// is laid down as version 104 from that build's own file, with its checksum, exactly as that
	// build recorded it.
	seeded := true
	if old != "" {
		e.mustRun(t, old, url, dir, true, "-release")
	} else {
		e.mustRun(t, e.previous, url, dir, true, "-migrate-only")
		if err := db.MigrateTo(url, 102); err != nil {
			t.Fatal(err)
		}
		body, err := os.ReadFile("testdata/duet_e828fd6_00104_plugin_registry.sql")
		if err != nil {
			t.Fatal(err)
		}
		up := string(body)
		up = up[strings.Index(up, "-- +goose Up"):strings.Index(up, "-- +goose Down")]
		c, err := pgx.Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(body)
		for _, q := range []string{up,
			`INSERT INTO goose_db_version (version_id, is_applied) VALUES (104, true)`,
			`INSERT INTO migration_checksums (version_id, filename, sha256) VALUES (104, '00104_plugin_registry.sql', '` + hex.EncodeToString(sum[:]) + `')`} {
			if _, err := c.Exec(ctx, q); err != nil {
				t.Fatalf("%v\n%.200s", err, q)
			}
		}
		c.Close(ctx)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	one := func(q string, args ...any) string {
		t.Helper()
		var s string
		if err := conn.QueryRow(ctx, q, args...).Scan(&s); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return s
	}
	if got := one(`SELECT filename FROM migration_checksums WHERE version_id = 104`); got != "00104_plugin_registry.sql" {
		t.Fatalf("the old build's version 104 is %q", got)
	}
	// The Fuel station module is installed with exactly the schema the old build carried (its
	// 00001, kept as testdata) and its own version table, as the old plugin.Apply did. (The old
	// release applied a requested install only when Common also had a migration pending; this
	// build applies it on every release.)
	body, err := os.ReadFile("testdata/duet_e828fd6_pump_00001.sql")
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	prov, err := goose.NewProvider(goose.DialectPostgres, sqlDB, fstest.MapFS{"00001_fixed_pump.sql": {Data: body}},
		goose.WithTableName("plugin_pump_db_version"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO plugin_installs (code, version, status, installed_at) VALUES ('pump', '1.0.0', 'installed', now())`); err != nil {
		t.Fatal(err)
	}
	// Synthetic pump records at a seeded branch.
	var company, branch, item string
	if err := conn.QueryRow(ctx, `SELECT b.company_id::text, b.id::text, i.id::text FROM branches b JOIN items i ON true
		WHERE i.company_id = b.company_id ORDER BY b.code, i.name LIMIT 1`).Scan(&company, &branch, &item); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO pump_tanks (company_id, branch_id, code, name, item_id, capacity) VALUES ($1, $2, 'UPG-T1', 'Upgrade tank', $3, 15000)`,
		company, branch, item); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO pump_nozzles (company_id, branch_id, code, name) VALUES ($1, $2, 'UPG-N1', 'Upgrade nozzle')`, company, branch); err != nil {
		t.Fatal(err)
	}
	before := tableCounts(t, conn)
	if seeded && before["journal_entries"] == 0 {
		t.Fatal("the demo seed posted no vouchers to compare")
	}
	goose := one(`SELECT string_agg(version_id::text, ',' ORDER BY version_id) FROM goose_db_version WHERE is_applied AND version_id > 0`)
	pumpHist := one(`SELECT string_agg(version_id::text || ':' || tstamp::text, ',' ORDER BY id) FROM plugin_pump_db_version WHERE version_id > 0`)

	// 2. This build releases over it.
	out := e.mustRun(t, e.api, url, dir, false, "-release")
	t.Logf("release output:\n%s", out)

	// Version 104 is now Common's, 105 the registry; the old 104 record is archived with its reason.
	for v, want := range map[int]string{103: "00103_maker_pack_stock.sql", 104: "00104_supplier_irn_ewb.sql", 105: "00105_plugin_registry.sql"} {
		if got := one(`SELECT filename FROM migration_checksums WHERE version_id = $1`, v); got != want {
			t.Errorf("version %d: %s, want %s", v, got, want)
		}
	}
	if got := one(`SELECT filename || ' | ' || reason FROM migration_history_archive WHERE version_id = 104`); !strings.HasPrefix(got, "00104_plugin_registry.sql | Duet demo upgrade") {
		t.Errorf("archived record: %s", got)
	}
	if got := one(`SELECT count(*)::text FROM audit_log WHERE action = 'module.legacy_adopted'`); got != "1" {
		t.Errorf("adoption audit rows: %s", got)
	}
	// Every earlier migration stays applied; Common's supplier IRN column exists.
	after := one(`SELECT string_agg(version_id::text, ',' ORDER BY version_id) FROM goose_db_version WHERE is_applied AND version_id > 0`)
	for _, v := range strings.Split(goose, ",") {
		if v != "104" && !strings.Contains(","+after+",", ","+v+",") {
			t.Errorf("migration %s lost: %s", v, after)
		}
	}
	if got := one(`SELECT count(*)::text FROM information_schema.columns WHERE table_name = 'purchase_bills' AND column_name = 'supplier_irn'`); got != "1" {
		t.Error("Common 00104 did not apply")
	}
	// The module's own history keeps its first record unchanged; its later schema follows it.
	newPump := one(`SELECT string_agg(version_id::text || ':' || tstamp::text, ',' ORDER BY id) FROM plugin_pump_db_version WHERE version_id > 0`)
	if !strings.HasPrefix(newPump, pumpHist) {
		t.Errorf("pump migration history changed: %s -> %s", pumpHist, newPump)
	}
	if got := one(`SELECT status || ' ' || version FROM plugin_installs WHERE code = 'pump'`); !strings.HasPrefix(got, "installed ") {
		t.Errorf("pump install after upgrade: %s", got)
	}
	// No record is lost: every table keeps at least what it had, pump and voucher tables exactly.
	afterCounts := tableCounts(t, conn)
	for table, n := range before {
		m := afterCounts[table]
		exact := strings.HasPrefix(table, "pump_") || strings.HasPrefix(table, "journal_") || table == "plugin_installs" || table == "stock_moves"
		if m < n || (exact && m != n) {
			t.Errorf("%s: %d rows before, %d after", table, n, m)
		}
	}
	// A second release changes nothing more.
	e.mustRun(t, e.api, url, dir, false, "-release")
	if got := one(`SELECT count(*)::text FROM migration_history_archive`); got != "1" {
		t.Errorf("archive after a second release: %s rows", got)
	}
}

func tableCounts(t *testing.T, conn *pgx.Conn) map[string]int64 {
	t.Helper()
	ctx := context.Background()
	rows, err := conn.Query(ctx, `SELECT tablename FROM pg_tables WHERE schemaname = 'public' AND tablename NOT IN ('release_log', 'audit_log', 'migration_checksums', 'goose_db_version', 'migration_history_archive') ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	out := map[string]int64{}
	for _, n := range names {
		var c int64
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM `+pgx.Identifier{n}.Sanitize()).Scan(&c); err != nil {
			t.Fatal(err)
		}
		out[n] = c
	}
	return out
}

// TestDuetCleanInstallThenModule: a clean install of this build is Common alone (no module tables);
// a module asked for afterwards is applied by the next release even with no Common migration
// pending, and a release after that changes nothing.
func TestDuetCleanInstallThenModule(t *testing.T) {
	e := setupEnv(t)
	ctx := context.Background()
	url := e.createDB(t, "duet_clean")
	dir := t.TempDir()
	e.mustRun(t, e.api, url, dir, false, "-release")
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	count := func(q string) int {
		t.Helper()
		var n int
		if err := conn.QueryRow(ctx, q).Scan(&n); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		return n
	}
	if n := count(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND (tablename LIKE 'pump\_%' OR tablename LIKE 'yard\_%')`); n != 0 {
		t.Fatalf("a clean install made %d module tables", n)
	}
	if n := count(`SELECT count(*) FROM migration_checksums WHERE version_id IN (103, 104, 105)`); n != 3 {
		t.Fatalf("Common 103, 104 and the registry 105: %d recorded", n)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO plugin_installs (code, version, status, requested_at) VALUES ('pump', '1.0.0', 'install_requested', now())`); err != nil {
		t.Fatal(err)
	}
	e.mustRun(t, e.api, url, dir, false, "-release")
	if n := count(`SELECT count(*) FROM plugin_installs WHERE code = 'pump' AND status = 'installed'`); n != 1 {
		t.Fatal("the requested module was not applied by the next release")
	}
	if n := count(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename LIKE 'yard\_%'`); n != 0 {
		t.Fatal("installing the Fuel station made Sample Yard tables")
	}
	tables := count(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`)
	e.mustRun(t, e.api, url, dir, false, "-release")
	if n := count(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public'`); n != tables {
		t.Fatalf("a repeat release changed the table count: %d -> %d", tables, n)
	}
}
