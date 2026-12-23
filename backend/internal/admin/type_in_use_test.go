package admin

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// Removing a company type that a draft invoice still uses must fail, leave both types in place,
// and be recognised as the clear refusal rather than a general error.
func TestRemovingTypeUsedByDocumentIsRefusedClearly(t *testing.T) {
	pool := testPool(t)
	ctx, tx := begin(t, pool)

	group, company := uuid.New(), uuid.New()
	exec(t, ctx, tx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Synthetic group')`, group, freeGroupCode(t, tx))
	insertCompany(t, tx, company, group, "TYPE", "Type company", uuid.Nil)

	var primary, sub uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`, company).Scan(&primary); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, `SELECT sub_category_id FROM business_types WHERE id = $1`, primary).Scan(&sub); err != nil {
		t.Fatal(err)
	}
	extra := uuid.New()
	exec(t, ctx, tx, `INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'EXTRA', 'Extra type')`, extra, sub)
	exec(t, ctx, tx, `INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, false)`, company, extra)

	user, loc, branch, customer := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(t, ctx, tx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Synthetic user', 'x')`, user, "type-"+user.String()+"@example.invalid")
	exec(t, ctx, tx, `INSERT INTO locations (id, group_id, code, name, address) VALUES ($1, $2, 'TYPL', 'Synthetic location', '{"state":"Jharkhand"}')`, loc, group)
	exec(t, ctx, tx, `INSERT INTO branches (id, company_id, location_id, code, name) VALUES ($1, $2, $3, 'TYPL', 'Synthetic branch')`, branch, company, loc)
	exec(t, ctx, tx, `INSERT INTO customers (id, company_id, code, name, state_code) VALUES ($1, $2, 'C1', 'Synthetic customer', '20')`, customer, company)
	exec(t, ctx, tx, `
		INSERT INTO sales_invoices (
			id, company_id, branch_id, business_type_id, invoice_date, due_date, customer_id, customer,
			place_of_supply, supply_type, subtotal, cgst, sgst, igst, round_off, total, created_by)
		VALUES ($1, $2, $3, $4, '2026-04-01', '2026-04-01', $5, '{"name":"Synthetic customer"}',
			'20', 'intra', 0, 0, 0, 0, 0, 0, $6)`,
		uuid.New(), company, branch, extra, customer, user)

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM sales_invoices WHERE company_id = $1`, company)
		_, _ = pool.Exec(context.Background(), `DELETE FROM customers WHERE company_id = $1`, company)
		_, _ = pool.Exec(context.Background(), `DELETE FROM branches WHERE company_id = $1`, company)
		_, _ = pool.Exec(context.Background(), `DELETE FROM company_business_types WHERE company_id = $1`, company)
		_, _ = pool.Exec(context.Background(), `DELETE FROM companies WHERE id = $1`, company)
	})

	ctx = context.Background()
	save, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	q := &req{ctx: ctx}
	err = writeTypes(q, save, company, companyTypesInput{TypeIDs: []uuid.UUID{primary}, Primary: primary})
	_ = save.Rollback(ctx)
	if err == nil {
		t.Fatal("removing a type used by a draft invoice succeeded")
	}
	if msg := typeInUseProblem(err); msg == "" {
		t.Fatalf("refusal was not recognised: %v", err)
	}

	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM company_business_types WHERE company_id = $1`, company).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Fatalf("company types after the refused save = %d, want 2", n)
	}
}

func TestTypeInUseProblemIgnoresOtherErrors(t *testing.T) {
	if msg := typeInUseProblem(pgx.ErrNoRows); msg != "" {
		t.Fatalf("unrelated error produced %q", msg)
	}
	if msg := typeInUseProblem(nil); msg != "" {
		t.Fatalf("nil error produced %q", msg)
	}
}
