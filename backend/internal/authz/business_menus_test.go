package authz_test

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/authz"
	"spjerp/internal/plugin"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestBusinessMenusStayUnavailable calls the real mapping query on a disposable database.
// Type labels, including renamed ones, never create a Petroleum, Distribution, H&T or Warehousing row.
func TestBusinessMenusStayUnavailable(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	name := "menu_map_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		adm.Close(context.Background())
	})
	u, err := url.Parse(adminURL)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "business menu mapping"}); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	rows, err := plugin.List(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.Kind == "business" && row.InBuild {
			t.Fatalf("installed business module %s could be a mapping source; this test expects none", row.Code)
		}
	}

	group := uuid.New()
	companyA, companyB := uuid.New(), uuid.New()
	typeA, typeB := uuid.New(), uuid.New()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'MNU1', 'Synthetic menu group')`, group)
	for _, co := range []struct {
		id   uuid.UUID
		code string
		typ  uuid.UUID
		name string
	}{{companyA, "MNA1", typeA, "Water Pump"}, {companyB, "MNB1", typeB, "Fuel On Call"}} {
		cat, sub := uuid.New(), uuid.New()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, step := range []struct {
			q    string
			args []any
		}{
			{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, $3, $4, $4, 'INR', 4)`, []any{co.id, group, co.code, "Synthetic " + co.code}},
			{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, $3, 'Neutral')`, []any{cat, group, "CAT_" + co.code}},
			{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Neutral')`, []any{sub, cat}},
			{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'TRADING', $3)`, []any{co.typ, sub, co.name}},
			{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{co.id, co.typ}},
		} {
			if _, err := tx.Exec(ctx, step.q, step.args...); err != nil {
				_ = tx.Rollback(ctx)
				t.Fatalf("%v\n%s", err, step.q)
			}
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}

	engine := authz.NewEngine(pool)
	got, err := engine.BusinessMenus(ctx, companyA)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != "unavailable" || len(got.Mappings) != 0 {
		t.Fatalf("company A mapping = %+v", got)
	}
	if _, ok := got.TypeModules[typeA.String()]; !ok {
		t.Fatalf("company A type modules missing its own type: %+v", got.TypeModules)
	}
	if _, ok := got.TypeModules[typeB.String()]; ok {
		t.Fatalf("company A type modules included the other company: %+v", got.TypeModules)
	}
	if strings.Contains(got.Reason, "Water Pump") || strings.Contains(got.Reason, "Fuel On Call") {
		t.Fatalf("reason used a type label: %s", got.Reason)
	}

	exec(`UPDATE business_types SET name = 'Handling Equipment' WHERE id = $1`, typeA)
	renamed, err := engine.BusinessMenus(ctx, companyA)
	if err != nil {
		t.Fatal(err)
	}
	if renamed.Status != "unavailable" || len(renamed.Mappings) != 0 {
		t.Fatalf("renamed label changed the mapping: %+v", renamed)
	}

	other, err := engine.BusinessMenus(ctx, companyB)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := other.TypeModules[typeA.String()]; ok || other.Status != "unavailable" {
		t.Fatalf("company B mapping leaked company A: %+v", other)
	}
}
