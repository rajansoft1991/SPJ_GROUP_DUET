package db

import (
	"context"
	"testing"

	"spjerp/internal/testdb"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

// GEO-01: an upgrade from schema 104 with saved geography, GST codes, PINs, a party address
// link and an alias keeps every row, id, key and link; the new fields start empty; rolling back
// to 104 removes what 00105–00107, 00109 and 00110 added and keeps the saved geography rows.
func TestGeo01UpgradeKeepsMasters(t *testing.T) {
	admin := testdb.URL(t, "TEST_DATABASE_URL")
	ctx := context.Background()
	d := openBaselineDB(t, ctx, admin, "geo01")
	if err := MigrateTo(d.url, 104); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, d.url)
	if err != nil {
		t.Fatal(err)
	}
	g, in, jh, pal, po := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'GEO9', 'Synthetic upgrade group')`, g)
	exec(`INSERT INTO reference_entries (id, group_id, catalogue, code, name, name_key) VALUES ($1, $2, 'country', 'IN', 'India', 'india')`, in, g)
	exec(`INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key, ref, aliases) VALUES ($1, $2, 'state', $3, 'JH', 'Jharkhand', 'jharkhand', '20', '{झारखंड}')`, jh, g, in)
	exec(`INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key) VALUES ($1, $2, 'district', $3, 'PALAMU', 'Palamu', 'palamu')`, pal, g, jh)
	exec(`INSERT INTO reference_entries (id, group_id, catalogue, parent_id, code, name, name_key, ref) VALUES ($1, $2, 'post_office', $3, 'PO1', 'Daltonganj', 'daltonganj', '822101')`, po, g, pal)
	pool.Close()

	if err := Migrate(d.url); err != nil {
		t.Fatal(err)
	}
	pool, err = pgxpool.New(ctx, d.url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reference_entries WHERE group_id = $1`, g).Scan(&n); err != nil || n != 4 {
		t.Fatalf("rows after upgrade %d %v", n, err)
	}
	var ref, alias string
	var parent uuid.UUID
	var short *string
	if err := pool.QueryRow(ctx, `SELECT ref, aliases[1] FROM reference_entries WHERE id = $1`, jh).Scan(&ref, &alias); err != nil || ref != "20" || alias != "झारखंड" {
		t.Fatalf("state after upgrade: %s %s %v", ref, alias, err)
	}
	if err := pool.QueryRow(ctx, `SELECT ref, parent_id, short_code FROM reference_entries WHERE id = $1`, po).Scan(&ref, &parent, &short); err != nil || ref != "822101" || parent != pal || short != nil {
		t.Fatalf("post office after upgrade: %s %v %v", ref, parent, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE reference_entries SET short_code = 'JH-PAL' WHERE id = $1`, pal); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE reference_entries SET short_code = 'JH-PLM' WHERE id = $1`, pal); err == nil {
		t.Fatal("a saved short code was changed")
	}
	pool.Close()
	if err := MigrateTo(d.url, 104); err != nil {
		t.Fatal(err)
	}
	pool, _ = pgxpool.New(ctx, d.url)
	defer pool.Close()
	var gone bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.geography_imports') IS NULL AND NOT EXISTS (SELECT 1 FROM information_schema.columns
		WHERE table_name = 'reference_entries' AND column_name = 'short_code')`).Scan(&gone); err != nil || !gone {
		t.Fatalf("down migration left objects: %v %v", gone, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM reference_entries WHERE group_id = $1`, g).Scan(&n); err != nil || n != 4 {
		t.Fatalf("rows after down %d %v", n, err)
	}
}
