package sales_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/sales"
	"spjerp/internal/tax"
	"spjerp/internal/testdb"
)

func TestPluginInvoiceReplayBindsBusinessType(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	group, company, branch, loc, customer, item, user := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	cat, sub, typA, typB := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	code := "PT" + strings.ToUpper(company.String()[:2])
	must := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	must(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Plugin type group')`, group, code)
	must(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Plugin type', 'x')`, user, "plugin-type-"+user.String()+"@example.test")
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id) VALUES ($1, $2, $3, 'Plugin type co', 'Plugin type co', 'INR', 4, '')`, []any{company, group, code}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Cat')`, []any{cat, group, "CAT_" + code}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Sub')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TYPEA', 'Type A')`, []any{typA, sub}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TYPEB', 'Type B')`, []any{typB, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typA}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, false)`, []any{company, typB}},
	} {
		if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if _, err := tx.Exec(ctx, `INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), $1,
		       lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'),
		       make_date(y, 4, 1), make_date(y + 1, 3, 31)
		  FROM generate_series(2022, CASE WHEN extract(month FROM current_date) < 4
		       THEN extract(year FROM current_date)::int - 1 ELSE extract(year FROM current_date)::int END) AS y`, company); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	must(`INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, $3, 'Plugin yard', '{"state":"Maharashtra"}')`, loc, group, code)
	must(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, 'Plugin branch', 'branch', '{"state":"Maharashtra"}')`, branch, company, loc, code)
	must(`INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'PTC1', 'Plugin customer', '27')`, customer, company)
	must(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, gst_rate) VALUES ($1, $2, 'PTS1', 'Handling fee', 'service', '9967', 'NOS', 10, 18)`, item, company)

	key := uuid.New()
	base := sales.PluginInvoice{
		Company: company, Branch: branch, BusinessType: typA, Customer: customer, User: user,
		Date: tax.Today(), IdempotencyKey: key,
		Lines: []sales.PluginLine{{ItemID: item, Description: "Handling", Qty: 1000, Rate: 1000}},
	}
	var posted sales.PostedInvoice
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		posted, err = sales.PostPluginInvoice(ctx, tx, base)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM operation_keys WHERE company_id = $1 AND request_key = $2`, company, key); err != nil {
		t.Fatal(err)
	}
	other := base
	other.BusinessType = typB
	var replay sales.PostedInvoice
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		replay, err = sales.PostPluginInvoice(ctx, tx, other)
		return err
	})
	var inv *sales.InvoiceError
	if !errors.As(err, &inv) || inv.Code != "idempotency_conflict" || replay.ID != uuid.Nil {
		t.Fatalf("type B received type A: %+v %v", replay, err)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM sales_invoices WHERE company_id = $1`, company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("invoices %d", n)
	}
	same := base
	same.Reference, same.Notes = "changed ref", "changed note"
	same.Lines = []sales.PluginLine{{ItemID: item, Description: "Changed words", Qty: 1000, Rate: 1000}}
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		replay, err = sales.PostPluginInvoice(ctx, tx, same)
		return err
	}); err != nil || !replay.Replay || replay.ID != posted.ID {
		t.Fatalf("reference, notes and description are stored, not identity: %+v %v", replay, err)
	}
	if _, err := pool.Exec(ctx, `UPDATE company_business_types SET is_primary = (business_type_id = $2) WHERE company_id = $1`, company, typB); err != nil {
		t.Fatal(err)
	}
	named := base
	if err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		replay, err = sales.PostPluginInvoice(ctx, tx, named)
		return err
	}); err != nil || !replay.Replay || replay.ID != posted.ID {
		t.Fatalf("named type A after primary change: %+v %v", replay, err)
	}
	implicit := base
	implicit.BusinessType = uuid.Nil
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		replay, err = sales.PostPluginInvoice(ctx, tx, implicit)
		return err
	})
	if !errors.As(err, &inv) || inv.Code != "idempotency_conflict" || replay.ID != uuid.Nil {
		t.Fatalf("changed primary type retry: %+v %v", replay, err)
	}
}

func TestPluginCancelReasonAndDate(t *testing.T) {
	url := testdb.URL(t, "TEST_DATABASE_URL")
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	// Reason checks run before the invoice is read, so a missing id is enough for these refusals.
	for _, reason := range []string{"", "  ", "ab", "  ab  ", strings.Repeat("क", 2), strings.Repeat("a", 201)} {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return sales.CancelPluginInvoice(ctx, tx, uuid.New(), uuid.New(), uuid.New(), reason, tax.Today(), true)
		})
		var inv *sales.InvoiceError
		if !errors.As(err, &inv) || inv.Code != "validation" {
			t.Fatalf("reason %q: %v", reason, err)
		}
	}
	for _, reason := range []string{"yes", strings.Repeat("क", 3), strings.Repeat("a", 200)} {
		err := db.WithTx(ctx, pool, func(tx pgx.Tx) error {
			return sales.CancelPluginInvoice(ctx, tx, uuid.New(), uuid.New(), uuid.New(), "  "+reason+"  ", tax.Today(), true)
		})
		var inv *sales.InvoiceError
		if errors.As(err, &inv) && inv.Code == "validation" {
			t.Fatalf("valid reason %q refused: %v", reason, err)
		}
	}
}
