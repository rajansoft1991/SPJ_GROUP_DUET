package seed

// MASTER-02 correction round 1: the demo group's Units of measure list holds every unit its demo
// items use, on a first run and on a repeated run, and ordinary groups keep the standard 24. Needs
// DEMO_DATABASE_URL: a throwaway database on which the demo has already been seeded once (CI runs
// `api -migrate-only` with SEED_DEMO=true first). Skipped without it. The test seeds again, then
// adds one ordinary group inside a transaction that it rolls back.

import (
	"context"
	"errors"
	"slices"
	"spjerp/internal/testdb"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
)

var standard = []string{"NOS", "PCS", "SET", "PRS", "DOZ", "KGS", "GMS", "TON", "QTL", "LTR", "MLT", "MTR", "CMS",
	"SQM", "SQF", "BOX", "CTN", "BAG", "PAC", "ROL", "BTL", "UNT", "JOB", "OTH"}

func TestDemoUnitsCoverItems(t *testing.T) {
	url := testdb.URL(t, "DEMO_DATABASE_URL")
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	check := func(when string) map[string]int {
		t.Helper()
		var group uuid.UUID
		var companies []uuid.UUID
		if err := pool.QueryRow(ctx, `SELECT g.id, array_agg(c.id) FROM company_groups g JOIN companies c ON c.group_id = g.id
			 WHERE g.code = $1 GROUP BY g.id`, demoGroupCode).Scan(&group, &companies); err != nil {
			t.Fatalf("%s: demo group: %v", when, err)
		}
		used := map[string]int{}
		var missing, list []string
		err := db.InCompanyTx(ctx, pool, uuid.Nil, companies, nil, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT unit, count(*) FROM items GROUP BY unit`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var u string
				var n int
				if err := rows.Scan(&u, &n); err != nil {
					return err
				}
				used[u] = n
			}
			if err := rows.Err(); err != nil {
				return err
			}
			rows, err = tx.Query(ctx, `SELECT i.unit FROM items i WHERE NOT EXISTS
				 (SELECT 1 FROM units_of_measure u WHERE u.group_id = $1 AND u.code = i.unit) GROUP BY i.unit`, group)
			if err != nil {
				return err
			}
			if missing, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				return err
			}
			rows, err = tx.Query(ctx, `SELECT code FROM units_of_measure WHERE group_id = $1 AND sort_order < 100 ORDER BY sort_order`, group)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, pgx.RowTo[string])
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if used["PKT"] == 0 {
			t.Fatalf("%s: the demo has no PKT items any more; this test no longer covers its case", when)
		}
		if len(missing) > 0 {
			t.Fatalf("%s: demo items use units missing from the group's list: %v", when, missing)
		}
		if !slices.Equal(list, standard) {
			t.Fatalf("%s: standard list changed: %v", when, list)
		}
		return used
	}

	before := check("after the first seed")
	if err := Demo(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if after := check("after a repeated seed"); len(after) != len(before) || after["PKT"] != before["PKT"] {
		t.Fatalf("item units changed by the repeated seed: %v -> %v", before, after)
	}

	// An ordinary group gets the standard 24 and nothing else (no PKT from the demo).
	errRollback := errors.New("rollback")
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		id := uuid.New()
		if _, err := tx.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic ordinary group')`,
			id, "Q"+strings.ToUpper(id.String()[:3])); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, `SELECT code FROM units_of_measure WHERE group_id = $1 ORDER BY sort_order`, id)
		if err != nil {
			return err
		}
		got, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		if !slices.Equal(got, standard) {
			t.Errorf("ordinary group list = %v", got)
		}
		return errRollback
	})
	if !errors.Is(err, errRollback) {
		t.Fatal(err)
	}

	// No role, demo or standard, is given the units right by the seed.
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM role_permissions rp JOIN resources r ON r.id = rp.resource_id
		 WHERE r.code = 'master.uom'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d role permissions on master.uom after seeding", n)
	}
}
