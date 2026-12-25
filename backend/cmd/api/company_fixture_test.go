package main

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// txStarter is a pool or a transaction (a transaction's Begin opens a savepoint).
type txStarter interface {
	Begin(context.Context) (pgx.Tx, error)
}

// insertCompany adds a synthetic company and its primary type of business in one
// transaction. Since migration 00044 (F16) the database refuses to commit a company
// without exactly one valid primary type, so a fixture can no longer add the company alone.
// With primary uuid.Nil the company gets its own synthetic category, sub-category and type.
func insertCompany(t *testing.T, db txStarter, id, group uuid.UUID, code, name string, primary uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after commit
	run := func(q string, args ...any) {
		t.Helper()
		if _, err := tx.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	run(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
		VALUES ($1, $2, $3, $4, $4, 'INR', 4)`, id, group, code, name)
	if primary == uuid.Nil {
		cat, sub := uuid.New(), uuid.New()
		primary = uuid.New()
		run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, cat, group, "KAT_"+code)
		run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Synthetic sub-category')`, sub, cat)
		run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', 'Synthetic trading')`, primary, sub)
	}
	run(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, id, primary)
	// Existing posting tests expect a started year. The dedicated year test removes these rows.
	// Upgrade rehearsals still insert companies on a schema from before 00072.
	var years bool
	if err := tx.QueryRow(ctx, `SELECT to_regclass('public.company_financial_years') IS NOT NULL`).Scan(&years); err != nil {
		t.Fatal(err)
	}
	if years {
		run(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
			SELECT gen_random_uuid(), $1,
			       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
			       make_date(y, 4, 1), make_date(y + 1, 3, 31)
			  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
			       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, id)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// freeGroupCode returns a synthetic group code that meets the CODE-LOCK-01 rule (exactly 4
// characters, first a letter) and that no group in the test database holds, closed or deleted
// ones included. Group codes are unique across the whole database and test databases are reused
// between runs, so a fixed code would collide.
func freeGroupCode(t *testing.T, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) string {
	t.Helper()
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"
	for range 200 {
		b := uuid.New()
		code := "T" + string([]byte{chars[int(b[0])%36], chars[int(b[1])%36], chars[int(b[2])%36]})
		var taken bool
		if err := q.QueryRow(context.Background(), `SELECT EXISTS (SELECT 1 FROM company_groups WHERE upper(btrim(code)) = $1)`, code).Scan(&taken); err != nil {
			t.Fatal(err)
		}
		if !taken {
			return code
		}
	}
	t.Fatal("no free synthetic group code")
	return ""
}

// withLegacyCodes runs fn with the CODE-LOCK-01 insert check (migration 00045) switched off on the
// six organisation tables and locations, so a fixture can stand for rows made under the older
// code rules, such as a 3-letter location code. It is only for a disposable test database the test
// made for itself; the check is switched on again before it returns, and the code lock on update
// stays on throughout.
func withLegacyCodes(t *testing.T, pool interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, fn func()) {
	t.Helper()
	tables := []string{"company_groups", "business_categories", "business_sub_categories", "business_types", "companies", "branches", "locations"}
	set := func(on bool) {
		t.Helper()
		verb := "DISABLE"
		if on {
			verb = "ENABLE"
		}
		for _, tb := range tables {
			if _, err := pool.Exec(context.Background(), "ALTER TABLE "+tb+" "+verb+" TRIGGER check_new_code"); err != nil {
				t.Fatal(err)
			}
		}
	}
	set(false)
	defer set(true)
	fn()
}

// openStock puts quantity of item at branch through an approved opening adjustment, so a later
// sale is not refused for want of stock.
func openStock(t *testing.T, cl *http.Client, tsURL, base, branch, item, qty string) {
	t.Helper()
	today := time.Now().Format("2006-01-02")
	st, b := call(t, cl, tsURL, "POST", base+"/inventory/adjustments", map[string]any{
		"branchId": branch, "date": today, "reason": "opening",
		"lines": []map[string]any{{"itemId": item, "quantity": qty, "rate": "1"}},
	}, nil)
	if st != http.StatusCreated {
		t.Fatalf("opening stock: %d %s", st, b)
	}
	var created struct {
		ID string `json:"id"`
	}
	_ = json.Unmarshal(b, &created)
	st, b = call(t, cl, tsURL, "GET", base+"/inventory/adjustments/"+created.ID, nil, nil)
	if st != http.StatusOK {
		t.Fatalf("opening stock get: %d %s", st, b)
	}
	var ver struct {
		Version int `json:"version"`
	}
	_ = json.Unmarshal(b, &ver)
	st, b = call(t, cl, tsURL, "POST", base+"/inventory/adjustments/"+created.ID+"/approve", map[string]any{"version": ver.Version}, nil)
	if st != http.StatusOK {
		t.Fatalf("opening stock approve: %d %s", st, b)
	}
}
