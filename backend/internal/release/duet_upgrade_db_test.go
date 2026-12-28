package release

// Duet D3 (demo branch): the upgrade of demo databases made by earlier Duet builds to this one. The
// plug-in registry always takes the next free number after Common's last migration, so it has moved:
// 00104 at e828fd6, 00105 at 275327a and 622c4d1, 00108 now (after Common #124's 00105 to 00107).
// Each earlier database is upgraded and checked: every module record, voucher and migration record
// is kept, the old registry record is archived once, and a second release changes nothing. An
// unknown registry checksum stops the release with nothing changed.
//
//   SPJ_DUET_OLD_API     optional: the API binary built from e828fd6 (registry 00104)
//   SPJ_DUET_OLD105_API  optional: the API binary built from 622c4d1 (registry 00105)
//
// With a binary, that build makes its demo database with its own demo seed. Without it (CI), the
// earlier release binary makes the database with its demo seed, Common's migrations take it to the
// version that build stood on, and that build's registry is laid down from its own file (testdata)
// under its number and checksum, exactly as that build recorded it.

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"spjerp/internal/db"
	"spjerp/internal/plugin"
)

// oldDemo is one earlier Duet build's demo database.
type oldDemo struct {
	name      string
	binaryEnv string // the earlier build's binary, if given
	common    int64  // Common's version that build stood on
	registry  int64  // the registry's number in that build
	file      string // that build's registry file (testdata), recorded under its own name
	pump      []string
	pumpVer   string
	edit      bool // change the registry file's bytes, so its checksum is one no build wrote
}

var (
	demoE828 = oldDemo{name: "e828fd6", binaryEnv: "SPJ_DUET_OLD_API", common: 102, registry: 104,
		file: "duet_e828fd6_00104_plugin_registry.sql", pump: []string{"duet_e828fd6_pump_00001.sql"}, pumpVer: "1.0.0"}
	demo622c = oldDemo{name: "622c4d1", binaryEnv: "SPJ_DUET_OLD105_API", common: 104, registry: 105,
		file: "duet_622c4d1_00105_plugin_registry.sql", pump: []string{"duet_e828fd6_pump_00001.sql", "duet_622c4d1_pump_00002.sql"}, pumpVer: "1.1.0"}
)

func registryFilename(file string) string { return file[strings.Index(file, "_00")+1:] }

// buildRegistry is this build's registry migration.
func buildRegistry(t *testing.T) db.MigrationFile {
	t.Helper()
	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if plugin.IsRegistryFile(f.Filename) {
			return f
		}
	}
	t.Fatal("this build has no plug-in registry migration")
	return db.MigrationFile{}
}

// makeOldDemo makes the earlier build's demo database with the Fuel station installed at that
// build's pump schema and a few synthetic pump records, and answers its URL.
func makeOldDemo(t *testing.T, e relEnv, d oldDemo) (string, string) {
	t.Helper()
	ctx := context.Background()
	url := e.createDB(t, "duet_up_"+strings.ReplaceAll(d.name, "-", "_"))
	dir := t.TempDir()
	if bin := os.Getenv(d.binaryEnv); bin != "" && !d.edit {
		t.Logf("made by the %s build itself (%s), with its demo seed", d.name, bin)
		e.mustRun(t, bin, url, dir, true, "-release")
	} else {
		t.Logf("made from the %s build's registry file (testdata/%s) over the earlier release's demo seed", d.name, d.file)
		e.mustRun(t, e.previous, url, dir, true, "-migrate-only")
		if err := db.MigrateTo(url, d.common); err != nil {
			t.Fatal(err)
		}
		layRegistry(t, url, filepath.Join("testdata", d.file), d.registry, registryFilename(d.file), d.edit)
	}
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	var got string
	if err := conn.QueryRow(ctx, `SELECT filename FROM migration_checksums WHERE version_id = $1`, d.registry).Scan(&got); err != nil || got != registryFilename(d.file) {
		t.Fatalf("the %s build's version %d is %q (%v)", d.name, d.registry, got, err)
	}
	// The Fuel station module installed with exactly the schema that build carried, in its own
	// version table, as that build's plugin.Apply did.
	mfs := fstest.MapFS{}
	for _, f := range d.pump {
		body, err := os.ReadFile(filepath.Join("testdata", f))
		if err != nil {
			t.Fatal(err)
		}
		mfs[strings.TrimSuffix(f[strings.Index(f, "_pump_")+6:], ".sql")+"_pump.sql"] = &fstest.MapFile{Data: body}
	}
	sqlDB, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	prov, err := goose.NewProvider(goose.DialectPostgres, sqlDB, mfs, goose.WithTableName("plugin_pump_db_version"), goose.WithDisableGlobalRegistry(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prov.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(ctx, `INSERT INTO plugin_installs (code, version, status, installed_at) VALUES ('pump', $1, 'installed', now())
		ON CONFLICT (code) DO UPDATE SET version = EXCLUDED.version, status = 'installed', installed_at = now()`, d.pumpVer); err != nil {
		t.Fatal(err)
	}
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
	return url, dir
}

// layRegistry applies a registry file's Up section and records it as goose and the checksum guard
// would, under version v and the given file name. With edit, the recorded checksum is of changed bytes.
func layRegistry(t *testing.T, url, path string, v int64, filename string, edit bool) {
	t.Helper()
	ctx := context.Background()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	up := string(body)
	up = up[strings.Index(up, "-- +goose Up"):strings.Index(up, "-- +goose Down")]
	if edit {
		body = append(body, []byte("\n-- edited by hand\n")...)
	}
	sum := sha256.Sum256(body)
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(ctx)
	for _, q := range []string{up,
		fmt.Sprintf(`INSERT INTO goose_db_version (version_id, is_applied) VALUES (%d, true)`, v),
		fmt.Sprintf(`INSERT INTO migration_checksums (version_id, filename, sha256) VALUES (%d, '%s', '%s')`, v, filename, hex.EncodeToString(sum[:]))} {
		if _, err := c.Exec(ctx, q); err != nil {
			t.Fatalf("%v\n%.200s", err, q)
		}
	}
}

type dbState struct {
	goose, checksums, archive, pumpHist string
	audit                               string
	counts                              map[string]int64
}

func readState(t *testing.T, url string) dbState {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	one := func(q string) string {
		t.Helper()
		var s *string
		if err := conn.QueryRow(ctx, q).Scan(&s); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
		if s == nil {
			return ""
		}
		return *s
	}
	st := dbState{
		goose:     one(`SELECT string_agg(version_id::text, ',' ORDER BY version_id) FROM goose_db_version WHERE is_applied AND version_id > 0`),
		checksums: one(`SELECT string_agg(version_id || ':' || filename || ':' || sha256, ',' ORDER BY version_id) FROM migration_checksums`),
		audit:     one(`SELECT count(*)::text FROM audit_log WHERE action = 'module.legacy_adopted'`),
		counts:    tableCounts(t, conn),
	}
	if one(`SELECT (to_regclass('public.plugin_pump_db_version') IS NOT NULL)::text`) == "true" {
		st.pumpHist = one(`SELECT string_agg(version_id::text || ':' || tstamp::text, ',' ORDER BY id) FROM plugin_pump_db_version WHERE version_id > 0`)
	}
	if one(`SELECT (to_regclass('public.migration_history_archive') IS NOT NULL)::text`) == "true" {
		st.archive = one(`SELECT string_agg(version_id || ':' || filename || ':' || sha256, ',' ORDER BY id) FROM migration_history_archive`)
	}
	return st
}

func TestDuetDemoUpgrade(t *testing.T) {
	e := setupEnv(t)
	reg := buildRegistry(t)
	files, err := db.MigrationFiles()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []oldDemo{demoE828, demo622c} {
		t.Run("from "+d.name+" registry "+fmt.Sprintf("%05d", d.registry), func(t *testing.T) {
			url, dir := makeOldDemo(t, e, d)
			before := readState(t, url)
			if before.counts["journal_entries"] == 0 {
				t.Fatal("the demo seed posted no vouchers to compare")
			}

			out := e.mustRun(t, e.api, url, dir, false, "-release")
			t.Logf("release output:\n%s", out)
			after := readState(t, url)

			// Every migration of this build is recorded under its own file name and checksum: Common's
			// at their numbers, the registry at reg.Version.
			for _, f := range files {
				if !strings.Contains(","+after.checksums+",", fmt.Sprintf(",%d:%s:%s,", f.Version, f.Filename, f.SHA256)) {
					t.Errorf("version %d is not recorded as %s: %s", f.Version, f.Filename, after.checksums)
				}
			}
			// The old registry record is archived once, with its own file name and checksum.
			old := fmt.Sprintf("%d:%s:", d.registry, registryFilename(d.file))
			if strings.Count(after.archive, old) != 1 {
				t.Errorf("archive: %s", after.archive)
			}
			if after.audit != "1" {
				t.Errorf("adoption audit rows: %s", after.audit)
			}
			// Every earlier migration stays applied, except the archived record's number when this
			// build has no migration there.
			have := map[string]bool{}
			for _, v := range strings.Split(after.goose, ",") {
				have[v] = true
			}
			mine := map[string]bool{}
			for _, f := range files {
				mine[fmt.Sprint(f.Version)] = true
			}
			for _, v := range strings.Split(before.goose, ",") {
				if !have[v] && (v != fmt.Sprint(d.registry) || mine[v]) {
					t.Errorf("migration %s lost: %s", v, after.goose)
				}
			}
			// The module's own migration history is unchanged at its start; its later schema follows.
			if !strings.HasPrefix(after.pumpHist, before.pumpHist) {
				t.Errorf("pump migration history changed: %s -> %s", before.pumpHist, after.pumpHist)
			}
			// No record is lost: every table keeps at least what it had; pump, voucher, stock and
			// registry tables exactly.
			for table, n := range before.counts {
				m := after.counts[table]
				exact := strings.HasPrefix(table, "pump_") || strings.HasPrefix(table, "journal_") || (strings.HasPrefix(table, "plugin_") && !strings.HasSuffix(table, "_db_version")) || table == "stock_moves"
				if m < n || (exact && m != n) {
					t.Errorf("%s: %d rows before, %d after", table, n, m)
				}
			}
			// A second release changes nothing: no second archive or audit row, same records.
			e.mustRun(t, e.api, url, dir, false, "-release")
			again := readState(t, url)
			if again.archive != after.archive || again.audit != after.audit || again.goose != after.goose || again.checksums != after.checksums || again.pumpHist != after.pumpHist {
				t.Errorf("a second release changed the records:\n%+v\n%+v", after, again)
			}
		})
	}

	// The registry applied at this build's own number while Common migrations below it are not yet
	// applied: a database migrated by this Duet build before Common's next migrations landed in
	// demo. In a build where Common has migrations between 00104 and the registry (as after #124),
	// the record moves aside so Common's apply in order; otherwise nothing is archived.
	t.Run("registry ahead of Common migrations below it", func(t *testing.T) {
		url := e.createDB(t, "duet_up_ahead")
		dir := t.TempDir()
		e.mustRun(t, e.previous, url, dir, true, "-migrate-only")
		if err := db.MigrateTo(url, 104); err != nil {
			t.Fatal(err)
		}
		layRegistry(t, url, filepath.Join("..", "db", "migrations", reg.Filename), reg.Version, reg.Filename, false)
		gap := 0
		for _, f := range files {
			if f.Version > 104 && f.Version < reg.Version {
				gap++
			}
		}
		before := readState(t, url)
		e.mustRun(t, e.api, url, dir, false, "-release")
		after := readState(t, url)
		for _, f := range files {
			if !strings.Contains(","+after.checksums+",", fmt.Sprintf(",%d:%s:%s,", f.Version, f.Filename, f.SHA256)) {
				t.Errorf("version %d is not recorded as %s", f.Version, f.Filename)
			}
		}
		wantArchive := 0
		if gap > 0 {
			wantArchive = 1
		}
		if n := strings.Count(after.archive, fmt.Sprintf("%d:%s:", reg.Version, reg.Filename)); n != wantArchive {
			t.Errorf("%d Common migration(s) below the registry; archive: %q", gap, after.archive)
		}
		for table, n := range before.counts {
			if after.counts[table] < n {
				t.Errorf("%s: %d rows before, %d after", table, n, after.counts[table])
			}
		}
		t.Logf("Common migrations between 00104 and the registry %05d in this build: %d", reg.Version, gap)
		e.mustRun(t, e.api, url, dir, false, "-release")
		if again := readState(t, url); again.archive != after.archive || again.checksums != after.checksums {
			t.Error("a second release changed the records")
		}
	})

	// A registry record under a known file name with a checksum no Duet build wrote stops the
	// release before the safety backup, with nothing changed.
	t.Run("unknown registry checksum changes nothing", func(t *testing.T) {
		d := demo622c
		d.name, d.edit = "edited", true
		url, dir := makeOldDemo(t, e, d)
		before := readState(t, url)
		out, err := e.run(t, e.api, url, dir, false, "-release")
		if err == nil || !strings.Contains(out, "unknown plug-in registry record") || !strings.Contains(out, "nothing was changed") {
			t.Fatalf("release over an unknown registry checksum: %v\n%s", err, out)
		}
		after := readState(t, url)
		if fmt.Sprintf("%+v", before) != fmt.Sprintf("%+v", after) {
			t.Errorf("the refused release changed the database:\n%+v\n%+v", before, after)
		}
		if b := backups(t, dir); len(b) != 0 {
			t.Errorf("the refused release wrote a safety backup: %v", b)
		}
	})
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
	reg := buildRegistry(t)
	if n := count(fmt.Sprintf(`SELECT count(*) FROM migration_checksums WHERE version_id IN (103, 104, %d)`, reg.Version)); n != 3 {
		t.Fatalf("Common 103, 104 and the registry %d: %d recorded", reg.Version, n)
	}
	if n := count(`SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename = 'migration_history_archive'`); n != 1 {
		t.Fatal("a clean install has no migration history archive")
	}
	if n := count(`SELECT count(*) FROM migration_history_archive`); n != 0 {
		t.Fatalf("a clean install archived %d records", n)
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
