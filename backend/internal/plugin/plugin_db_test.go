package plugin_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/db"
	"spjerp/internal/plugin"
	"spjerp/internal/testdb"
)

func TestInstallSwitchAndRemove(t *testing.T) {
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

	plugin.ResetForTest()
	t.Cleanup(plugin.ResetForTest)
	plugin.Register(plugin.Spec{
		Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90,
		Resources: []plugin.Resource{{Code: "sample_yard.page", Name: "Sample yard", Sort: 1, Actions: []string{"VIEW"}}},
	})

	user := uuid.New()
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, full_name, password_hash)
		VALUES ($1, $2, 'Plugin tester', 'x')`, user, "plugin-"+user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	_, _ = pool.Exec(ctx, `UPDATE company_modules SET enabled = false WHERE module_id IN (SELECT id FROM modules WHERE code = 'sample_yard')`)
	dropPluginGroup(ctx, pool)
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	on, err := plugin.Installed(ctx, pool, "sample_yard")
	if err != nil || !on {
		t.Fatalf("installed = %v %v", on, err)
	}

	group, company := uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, 'PLUG', 'Plugin group')`, group); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { dropPluginGroup(ctx, pool) })
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	cat, sub, typ := uuid.New(), uuid.New(), uuid.New()
	for _, step := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, 'PYRD', 'Plugin Yard', 'Plugin Yard', 'INR', 4)`, []any{company, group}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'KYARD', 'Plugin category')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'GENERAL', 'Plugin sub-category')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'YARDS', 'Plugin yard')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, step.q, step.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		dropPluginGroup(ctx, pool)
		_, _ = pool.Exec(ctx, `DELETE FROM company_modules WHERE module_id IN (SELECT id FROM modules WHERE code = 'sample_yard')`)
		_, _ = pool.Exec(ctx, `DELETE FROM plugin_installs WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM resource_actions WHERE resource_id IN (SELECT id FROM resources WHERE code = 'sample_yard.page')`)
		_, _ = pool.Exec(ctx, `DELETE FROM resources WHERE code = 'sample_yard.page'`)
		_, _ = pool.Exec(ctx, `DELETE FROM modules WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
	})

	enabled := func() bool {
		var n int
		if err := pool.QueryRow(ctx, `
			SELECT count(*) FROM company_enabled_modules em
			  JOIN modules m ON m.id = em.module_id
			 WHERE em.company_id = $1 AND m.code = 'sample_yard'`, company).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}
	if enabled() {
		t.Fatal("install switched the module on for the company")
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO company_modules (company_id, module_id, enabled)
		SELECT $1, id, true FROM modules WHERE code = 'sample_yard'`, company); err != nil {
		t.Fatal(err)
	}
	if !enabled() {
		t.Fatal("company switch on did not enable the installed module")
	}
	if err := plugin.Remove(ctx, pool, "sample_yard", user); err == nil || err.Error() != "on" {
		t.Fatalf("remove while on: %v", err)
	}
	if _, err := pool.Exec(ctx, `UPDATE company_modules SET enabled = false WHERE company_id = $1`, company); err != nil {
		t.Fatal(err)
	}
	if enabled() {
		t.Fatal("company switch off left the module enabled")
	}
	if err := plugin.Remove(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE company_modules SET enabled = true WHERE company_id = $1`, company); err != nil {
		t.Fatal(err)
	}
	if enabled() {
		t.Fatal("removed module stayed enabled")
	}
	if err := plugin.Remove(ctx, pool, "sales", user); err == nil || err.Error() != "common" {
		t.Fatalf("common remove: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO business_category_modules (category_id, module_id)
		SELECT $1, id FROM modules WHERE code = 'sample_yard'`, cat); err != nil {
		t.Fatal(err)
	}
	var kept bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM company_modules WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company).Scan(&kept); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	if enabled() {
		t.Fatal("reinstall switched the module on before an admin turned it on")
	}
	var still bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM company_modules WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company).Scan(&still); err != nil {
		t.Fatal("reinstall dropped the company switch row")
	}
	if still {
		t.Fatal("reinstall left the company switch on")
	}
	var listed bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM business_category_modules km
			  JOIN modules m ON m.id = km.module_id
			 WHERE km.category_id = $1 AND m.code = 'sample_yard')`, cat).Scan(&listed); err != nil || !listed {
		t.Fatal("reinstall dropped the saved type configuration")
	}
	_ = kept
}

func TestRepeatedInstallKeepsCompanySwitch(t *testing.T) {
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
	plugin.ResetForTest()
	t.Cleanup(plugin.ResetForTest)
	plugin.Register(plugin.Spec{Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90})
	user := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Plugin repeat', 'x')`, user, "plugin-repeat-"+user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	dropPluginGroup(ctx, pool)
	t.Cleanup(func() {
		dropPluginGroup(ctx, pool)
		_, _ = pool.Exec(ctx, `DELETE FROM company_modules WHERE module_id IN (SELECT id FROM modules WHERE code = 'sample_yard')`)
		_, _ = pool.Exec(ctx, `DELETE FROM plugin_installs WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM modules WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
	})
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	group, company, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO company_groups (id, code, name) VALUES ($1, 'PLUG', 'Plugin group')`, []any{group}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, 'PYRD', 'Plugin Yard', 'Plugin Yard', 'INR', 4)`, []any{company, group}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'KYARD', 'Plugin category')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'KYARDS', 'Plugin sub-category')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'KYARDT', 'Plugin yard')`, []any{typ, sub}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
		{`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'sample_yard'`, []any{company}},
	} {
		if _, err := tx.Exec(ctx, step.q, step.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	var on bool
	if err := pool.QueryRow(ctx, `SELECT enabled FROM company_modules WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company).Scan(&on); err != nil || !on {
		t.Fatal("repeated install changed the company switch")
	}
	if _, err := pool.Exec(ctx, `UPDATE company_modules SET enabled = false WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Remove(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE company_modules SET enabled = true WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT enabled FROM company_modules WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'sample_yard')`, company).Scan(&on); err != nil {
		t.Fatal("reinstall dropped the company switch row")
	}
	if on {
		t.Fatal("reinstall after remove left the company switch on")
	}
}

func TestNewCompanyKeepsBusinessModuleOff(t *testing.T) {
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
	plugin.ResetForTest()
	t.Cleanup(plugin.ResetForTest)
	plugin.Register(plugin.Spec{Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90})
	user := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Plugin new company', 'x')`, user, "plugin-new-"+user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	dropPluginGroup(ctx, pool)
	t.Cleanup(func() {
		dropPluginGroup(ctx, pool)
		_, _ = pool.Exec(ctx, `DELETE FROM company_modules WHERE module_id IN (SELECT id FROM modules WHERE code = 'sample_yard')`)
		_, _ = pool.Exec(ctx, `DELETE FROM plugin_installs WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM modules WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
	})
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	group, company, cat, sub, typ := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		q    string
		args []any
	}{
		{`INSERT INTO company_groups (id, code, name) VALUES ($1, 'PLUG', 'Plugin group')`, []any{group}},
		{`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'KYARD', 'Plugin category')`, []any{cat, group}},
		{`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'KYARDS', 'Plugin sub-category')`, []any{sub, cat}},
		{`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'KYARDT', 'Plugin yard')`, []any{typ, sub}},
		{`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code IN ('sample_yard', 'sales')`, []any{cat}},
		{`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start) VALUES ($1, $2, 'PYRD', 'Plugin Yard', 'Plugin Yard', 'INR', 4)`, []any{company, group}},
		{`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true)`, []any{company, typ}},
	} {
		if _, err := tx.Exec(ctx, step.q, step.args...); err != nil {
			_ = tx.Rollback(ctx)
			t.Fatal(err)
		}
	}
	if err := plugin.LockRegistry(ctx, tx); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := plugin.HoldNewCompanyOff(ctx, tx, company, &user); err != nil {
		_ = tx.Rollback(ctx)
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	var businessOn, salesOn, listed bool
	if err := pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'sample_yard'),
		       EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'sales'),
		       EXISTS (SELECT 1 FROM business_category_modules km JOIN modules m ON m.id = km.module_id WHERE km.category_id = $2 AND m.code = 'sample_yard')`,
		company, cat).Scan(&businessOn, &salesOn, &listed); err != nil {
		t.Fatal(err)
	}
	if businessOn {
		t.Fatal("new company inherited the business module from the saved type list")
	}
	if !salesOn {
		t.Fatal("new company lost the common Sales module")
	}
	if !listed {
		t.Fatal("new company dropped the saved category configuration")
	}
}

func TestRemoveWaitsForTheModuleLock(t *testing.T) {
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
	plugin.ResetForTest()
	t.Cleanup(plugin.ResetForTest)
	plugin.Register(plugin.Spec{Code: "sample_yard", Name: "Sample yard", Version: "1.0.0", Sort: 90})
	user := uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, 'Plugin lock', 'x')`, user, "plugin-lock-"+user.String()+"@example.test"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM company_modules WHERE module_id IN (SELECT id FROM modules WHERE code = 'sample_yard')`)
		_, _ = pool.Exec(ctx, `DELETE FROM plugin_installs WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM modules WHERE code = 'sample_yard'`)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, user)
	})
	if err := plugin.Install(ctx, pool, "sample_yard", user); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := plugin.LockRegistry(ctx, tx); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- plugin.Remove(ctx, pool, "sample_yard", user) }()
	select {
	case err := <-done:
		_ = tx.Rollback(ctx)
		t.Fatalf("remove finished while the module lock was held: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func dropPluginGroup(ctx context.Context, pool *pgxpool.Pool) {
	_, _ = pool.Exec(ctx, `DELETE FROM business_category_modules WHERE category_id IN (SELECT id FROM business_categories WHERE name = 'Plugin category')`)
	_, _ = pool.Exec(ctx, `DELETE FROM companies WHERE short_name = 'Plugin Yard'`)
	_, _ = pool.Exec(ctx, `DELETE FROM business_types WHERE name = 'Plugin yard'`)
	_, _ = pool.Exec(ctx, `DELETE FROM business_sub_categories WHERE name = 'Plugin sub-category'`)
	_, _ = pool.Exec(ctx, `DELETE FROM business_categories WHERE name = 'Plugin category'`)
	_, _ = pool.Exec(ctx, `DELETE FROM units_of_measure WHERE group_id IN (SELECT id FROM company_groups WHERE code = 'PLUG')`)
	_, _ = pool.Exec(ctx, `DELETE FROM company_groups WHERE code = 'PLUG'`)
}
