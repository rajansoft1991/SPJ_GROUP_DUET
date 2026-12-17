package masters_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
		run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Synthetic category')`, cat, group, "K"+code)
		run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GEN', 'Synthetic sub-category')`, sub, cat)
		run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRD', 'Synthetic trading')`, primary, sub)
	}
	run(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, id, primary)
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}
