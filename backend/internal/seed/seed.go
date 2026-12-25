// Package seed loads a demo organisation, roles and test users into an empty development database,
// and sets up the first organisation of a new production server.
package seed

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/db"
	"spjerp/internal/masters"
)

// DemoPassword is the password of every seeded test user. Development data only;
// SEED_DEMO is refused outside APP_ENV=development.
const DemoPassword = "Spj@Demo2026"

type typeDef struct {
	code, name string
	addModules []string
}
type subDef struct {
	code, name string
	types      []typeDef
}
type catDef struct {
	code, name string
	modules    []string
	subs       []subDef
}
type branchDef struct{ code, name, kind string }
type companyDef struct {
	code, short, legal string
	types              []string // the first is primary
	branches           []branchDef
}
type permDef struct {
	pattern string
	actions []string // nil = every action the resource supports
}
type roleDef struct {
	code, name, desc string
	system           bool
	perms            []permDef
}
type grantDef struct{ role, level, at string }
type userDef struct {
	email, name       string
	super, mustChange bool
	grants            []grantDef
}

var (
	noDelete = []string{"VIEW", "READ", "CREATE", "EDIT", "DOWNLOAD", "PRINT", "APPROVE", "IMPORT"}
	readOnly = []string{"VIEW", "READ", "DOWNLOAD", "PRINT"}

	categories = []catDef{
		{"MANUFACTURING", "Manufacturing",
			[]string{"finance", "sales", "purchase", "inventory", "manufacturing", "hr", "payroll", "reports", "admin"},
			[]subDef{
				{"ENGINEERING_GOODS", "Engineering goods", []typeDef{{"ENGINEERING", "Engineering", nil}, {"FABRICATION", "Fabrication", nil}}},
				{"FOOD_PRODUCTS", "Food products", []typeDef{{"FOOD_PROCESSING", "Food processing", nil}}},
			}},
		{"TRADING", "Trading",
			[]string{"finance", "sales", "purchase", "inventory", "hr", "payroll", "reports", "admin"},
			[]subDef{
				{"DOMESTIC_TRADE", "Domestic trade", []typeDef{{"RETAIL", "Retail", []string{"pos"}}, {"WHOLESALE", "Wholesale", nil}}},
				{"INTERNATIONAL_TRADE", "International trade", []typeDef{{"EXPORT", "Export", nil}, {"IMPORT", "Import", nil}}},
			}},
		{"SERVICES", "Services",
			[]string{"finance", "sales", "purchase", "hr", "payroll", "reports", "admin"},
			[]subDef{
				{"PROFESSIONAL_SERVICES", "Professional services", []typeDef{{"CONSULTING", "Consulting", nil}}},
				{"LOGISTICS", "Logistics", []typeDef{{"TRANSPORT", "Transport", nil}}},
			}},
	}

	companies = []companyDef{
		{"SPJT", "SPJ Traders", "SPJ Traders Private Limited", []string{"WHOLESALE", "EXPORT"},
			[]branchDef{{"HO", "Head office, Mumbai", "head_office"}, {"PUN", "Pune branch", "branch"}, {"BHW", "Bhiwandi warehouse", "warehouse"}}},
		{"SPJE", "SPJ Engineering", "SPJ Engineering Works Private Limited", []string{"ENGINEERING"},
			[]branchDef{{"HO", "Head office, Nashik", "head_office"}, {"NSK", "Nashik plant", "plant"}}},
		{"SPJF", "SPJ Foods", "SPJ Foods Private Limited", []string{"FOOD_PROCESSING", "WHOLESALE"},
			[]branchDef{{"HO", "Head office, Pune", "head_office"}, {"CHK", "Chakan plant", "plant"}, {"DEP", "Pune depot", "warehouse"}}},
		{"SPJR", "SPJ Retail", "SPJ Retail Mart Private Limited", []string{"RETAIL"},
			[]branchDef{{"HO", "Head office, Thane", "head_office"}, {"AND", "Andheri store", "store"}, {"THN", "Thane store", "store"}}},
		{"SPJL", "SPJ Logistics", "SPJ Logistics Private Limited", []string{"TRANSPORT"},
			[]branchDef{{"HO", "Head office, Navi Mumbai", "head_office"}}},
	}

	roles = []roleDef{
		{"GROUP_ADMIN", "Group Admin", "Full access to every company in the group.", true, []permDef{{"*", nil}}},
		{"COMPANY_ADMIN", "Company Admin", "Full access inside one company and its branches.", true, []permDef{{"*", nil}}},
		{"ACCOUNTANT", "Accountant", "Books, payments and financial statements.", false, []permDef{
			{"finance.*", noDelete}, {"reports.finance", readOnly}, {"reports.gst", []string{"VIEW", "READ", "DOWNLOAD", "PRINT", "EDIT"}},
			{"sales.invoice", []string{"VIEW", "READ", "PRINT"}}, {"purchase.bill", []string{"VIEW", "READ", "PRINT"}}}},
		{"SALES_MANAGER", "Sales Manager", "Quotations, orders, invoices and customers.", false, []permDef{
			{"sales.*", nil}, {"reports.sales", readOnly},
			{"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}, {"pos.*", []string{"VIEW", "READ", "APPROVE"}}}},
		{"STOREKEEPER", "Storekeeper", "Stock movements at a location.", false, []permDef{
			{"inventory.*", []string{"VIEW", "READ", "CREATE", "EDIT", "PRINT"}}}},
		{"AUDITOR", "Auditor", "Read-only access to records and reports.", false, []permDef{
			{"finance.*", readOnly}, {"sales.*", readOnly}, {"purchase.*", readOnly}, {"inventory.*", readOnly},
			{"manufacturing.*", readOnly}, {"pos.*", readOnly}, {"hr.*", readOnly}, {"payroll.*", readOnly},
			{"reports.*", readOnly}, {"admin.audit", readOnly}, {"admin.recycle_bin", readOnly}}},
		{"FINANCE_VIEWER", "Finance Viewer", "Views finance records and statements.", false, []permDef{
			{"finance.*", []string{"VIEW", "READ", "DOWNLOAD"}}, {"reports.finance", []string{"VIEW", "READ", "DOWNLOAD"}},
			{"reports.gst", []string{"VIEW", "READ", "DOWNLOAD"}}}},
		{"PURCHASE_MANAGER", "Purchase Manager", "Purchase orders, supplier bills and suppliers.", false, []permDef{
			{"purchase.*", nil}, {"reports.purchase", readOnly}, {"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}}},
		{"PURCHASE_EXECUTIVE", "Purchase Executive", "Enters supplier bills for approval and keeps suppliers up to date.", false, []permDef{
			{"purchase.bill", []string{"VIEW", "READ", "CREATE", "EDIT", "PRINT"}},
			{"purchase.supplier", []string{"VIEW", "READ", "CREATE", "EDIT"}}, {"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}}},
		{"INVENTORY_MANAGER", "Inventory Manager", "Items, stock levels, and approval of stock adjustments and transfers.", false, []permDef{
			{"inventory.*", nil}, {"reports.inventory", readOnly}}},
		{"HR_MANAGER", "HR Manager", "Employees, attendance and leave. Does not see salaries.", false, []permDef{
			{"hr.*", nil}}},
		{"PAYROLL_MANAGER", "Payroll Manager", "Salaries, payroll runs and payslips, with employees and attendance to read.", false, []permDef{
			{"payroll.*", nil}, {"hr.employee", []string{"VIEW", "READ", "EDIT", "DOWNLOAD"}},
			{"hr.attendance", []string{"VIEW", "READ"}}, {"hr.leave", []string{"VIEW", "READ"}}}},
		{"PRODUCTION_MANAGER", "Production Manager", "Bills of materials and production orders, with items and stock to read.", false, []permDef{
			{"manufacturing.*", nil}, {"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}, {"inventory.stock_ledger", []string{"VIEW", "READ"}}}},
		{"CASHIER", "Cashier", "Bills at the counter in their own cash session, and closes it.", false, []permDef{
			{"pos.sale", []string{"VIEW", "READ", "CREATE", "PRINT"}}, {"pos.session", []string{"VIEW", "READ", "CREATE", "EDIT"}},
			{"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}}},
		{"STORE_MANAGER", "Store Manager", "Runs the counters: every cash session and sale, cancellations and closing any session.", false, []permDef{
			{"pos.*", nil}, {"inventory.item", []string{"VIEW", "READ"}}, {"inventory.cost", []string{"VIEW"}}, {"inventory.stock_ledger", []string{"VIEW", "READ"}},
			{"reports.sales", readOnly}}},
	}

	users = []userDef{
		{"admin@spj.local", "System Administrator", true, false, nil},
		{"group.admin@spj.local", "Meera Shah", false, false, []grantDef{{"GROUP_ADMIN", "group", "SPJ"}}},
		{"ravi@spj.local", "Ravi Kumar", false, false, []grantDef{{"ACCOUNTANT", "company", "SPJT"}, {"SALES_MANAGER", "type", "RETAIL"}}},
		{"auditor@spj.local", "Anita Desai", false, false, []grantDef{{"AUDITOR", "subCategory", "INTERNATIONAL_TRADE"}}},
		{"store@spj.local", "Suresh Patil", false, false, []grantDef{{"STOREKEEPER", "branch", "SPJT/BHW"}}},
		{"neha@spj.local", "Neha Joshi", false, true, []grantDef{{"FINANCE_VIEWER", "company", "SPJE"}}},
		{"priya@spj.local", "Priya Nair", false, false, []grantDef{{"COMPANY_ADMIN", "company", "SPJT"}}},
		{"hr@spj.local", "Kiran Rao", false, false, []grantDef{{"HR_MANAGER", "branch", "SPJT/BHW"}}},
		{"payroll@spj.local", "Farhan Sheikh", false, false, []grantDef{{"PAYROLL_MANAGER", "company", "SPJT"}}},
		{"arjun@spj.local", "Arjun Mehta", false, false, []grantDef{{"SALES_MANAGER", "branch", "SPJT/PUN"}}},
		{"kavita@spj.local", "Kavita Rao", false, false, []grantDef{{"PURCHASE_MANAGER", "company", "SPJT"}}},
		{"vikram@spj.local", "Vikram Singh", false, false, []grantDef{{"PURCHASE_EXECUTIVE", "branch", "SPJT/BHW"}}},
		{"deepak@spj.local", "Deepak Verma", false, false, []grantDef{{"INVENTORY_MANAGER", "company", "SPJT"}}},
		{"production@spj.local", "Sanjay Kulkarni", false, false, []grantDef{{"PRODUCTION_MANAGER", "branch", "SPJE/NSK"}}},
		{"cashier@spj.local", "Pooja Shah", false, false, []grantDef{{"CASHIER", "branch", "SPJR/AND"}}},
		{"storemanager@spj.local", "Imran Ansari", false, false, []grantDef{{"STORE_MANAGER", "company", "SPJR"}}},
	}

	levelColumn = map[string]string{
		"group": "group_id", "category": "category_id", "subCategory": "sub_category_id",
		"type": "business_type_id", "company": "company_id", "branch": "branch_id",
	}
)

func newID() uuid.UUID { return uuid.Must(uuid.NewV7()) }

// Demo seeds the database once. When the database already holds an organisation, it tops up the
// demo organisation only, adding what a newer version of the demo introduced (roles, users, branch
// addresses, masters, documents and units), so data entered since is left as it is. It acts only
// on a group it can prove is the demo (demoGroup); when it cannot, it writes nothing and says so.
func Demo(ctx context.Context, pool *pgxpool.Pool) error {
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM company_groups`).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		group, why, err := demoGroup(ctx, pool)
		if err != nil {
			return err
		}
		if group == uuid.Nil {
			slog.Warn("demo seed skipped: this database is not a demo installation, nothing was written", "reason", why)
			return nil
		}
		if err := topUp(ctx, pool, group); err != nil {
			return err
		}
		return demoDocuments(ctx, pool, group)
	}
	hash, err := auth.HashPassword(DemoPassword)
	if err != nil {
		return err
	}
	var group uuid.UUID
	err = db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		var err error
		group, err = seed(ctx, tx, hash)
		return err
	})
	if err != nil {
		return err
	}
	slog.Info("demo data loaded", "users", len(users), "companies", len(companies))
	return demoDocuments(ctx, pool, group)
}

// demoGroup finds the demo organisation, reading only. The evidence is either the demo
// installation record that the demo seed writes with the demo group (migration 00046), or, for a
// demo seeded before that record existed, the whole demo fingerprint: group code SPJ named
// "SPJ Group", every demo company with its demo legal name in that group, and the demo super
// admin. A group code alone is never enough: an ordinary group may have the code SPJG, or SPJ from
// an older setup. More than one record, or a record and a fingerprint for different groups, is
// ambiguous. It returns uuid.Nil and the reason when there is no single demo group.
func demoGroup(ctx context.Context, pool *pgxpool.Pool) (uuid.UUID, string, error) {
	ids := func(q string, args ...any) ([]uuid.UUID, error) {
		rows, err := pool.Query(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	}
	marked, err := ids(`SELECT group_id FROM demo_installations`)
	if err != nil {
		return uuid.Nil, "", err
	}
	if len(marked) > 1 {
		return uuid.Nil, "more than one demo installation record", nil
	}
	codes := make([]string, len(companies))
	legal := make([]string, len(companies))
	for i, c := range companies {
		codes[i], legal[i] = c.code, c.legal
	}
	legacy, err := ids(`
		SELECT g.id FROM company_groups g
		 WHERE g.code = 'SPJ' AND g.name = 'SPJ Group'
		   AND (SELECT count(*) FROM unnest($1::text[], $2::text[]) d(code, legal)
		         WHERE EXISTS (SELECT 1 FROM companies c WHERE c.group_id = g.id AND c.code = d.code AND c.legal_name = d.legal)) = $3
		   AND EXISTS (SELECT 1 FROM users WHERE email = 'admin@spj.local' AND is_super_admin)`, codes, legal, len(companies))
	if err != nil {
		return uuid.Nil, "", err
	}
	switch {
	case len(marked) == 1 && len(legacy) == 0:
		return marked[0], "", nil
	case len(marked) == 1 && len(legacy) == 1 && legacy[0] == marked[0]:
		return marked[0], "", nil
	case len(marked) == 1:
		return uuid.Nil, "a demo installation record and an older demo fingerprint name different groups", nil
	case len(legacy) == 1:
		return legacy[0], "", nil
	}
	return uuid.Nil, "no demo installation record and no group matches the full older demo fingerprint", nil
}

// demoDocuments adds the masters that sales and purchase documents need, and opening stock.
func demoDocuments(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	if err := startDemoYears(ctx, pool, group); err != nil {
		return err
	}
	if err := demoSales(ctx, pool, group); err != nil {
		return err
	}
	if err := demoPurchase(ctx, pool, group); err != nil {
		return err
	}
	if err := demoInventory(ctx, pool, group); err != nil {
		return err
	}
	if err := demoManufacturing(ctx, pool, group); err != nil {
		return err
	}
	if err := demoPOS(ctx, pool, group); err != nil {
		return err
	}
	if err := demoFinance(ctx, pool, group); err != nil {
		return err
	}
	return demoUnits(ctx, pool, group)
}

// demoUnits puts on the demo group's Units of measure list every unit its demo items use (PKT is
// not one of the 24 standard units), on a first run and on every later run. Other groups keep the
// standard list; no item or document is changed.
func demoUnits(ctx context.Context, pool *pgxpool.Pool, demo uuid.UUID) error {
	var group, adminID uuid.UUID
	var companies []uuid.UUID
	err := pool.QueryRow(ctx, `
		SELECT g.id, (SELECT id FROM users WHERE email = 'admin@spj.local'), array_agg(c.id)
		  FROM company_groups g JOIN companies c ON c.group_id = g.id
		 WHERE g.id = $1 GROUP BY g.id`, demo).Scan(&group, &adminID, &companies)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return err
	}
	return db.InCompanyTx(ctx, pool, adminID, companies, nil, func(tx pgx.Tx) error {
		_, err := masters.AddUnitsInUse(ctx, tx, group)
		return err
	})
}

func seed(ctx context.Context, tx pgx.Tx, hash string) (uuid.UUID, error) {
	ids := map[string]uuid.UUID{} // "level:code" -> id

	groupID := newID()
	ids["group:SPJ"] = groupID
	if _, err := tx.Exec(ctx, `INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'SPJ Group')`, groupID, demoGroupCode); err != nil {
		return groupID, err
	}
	// The record that makes this group the demo for every later top-up (demoGroup).
	if _, err := tx.Exec(ctx, `INSERT INTO demo_installations (group_id) VALUES ($1)`, groupID); err != nil {
		return groupID, err
	}

	if err := addCategories(ctx, tx, groupID, ids); err != nil {
		return groupID, err
	}

	for _, c := range companies {
		cid := newID()
		ids["company:"+c.code] = cid
		if _, err := tx.Exec(ctx,
			`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start)
			 VALUES ($1, $2, $3, $4, $5, 'INR', 4)`, cid, groupID, c.code, c.legal, c.short); err != nil {
			return groupID, err
		}
		for i, t := range c.types {
			if _, err := tx.Exec(ctx,
				`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, $3)`,
				cid, ids["type:"+t], i == 0); err != nil {
				return groupID, err
			}
		}
		for _, b := range c.branches {
			bid := newID()
			ids["branch:"+c.code+"/"+b.code] = bid
			code := demoBranchCode[c.code+"/"+b.code]
			loc, err := ensureLocation(ctx, tx, groupID, cid, code, b.name, map[string]string{})
			if err != nil {
				return groupID, err
			}
			if _, err := tx.Exec(ctx, `INSERT INTO branches (id, company_id, location_id, code, name, kind) VALUES ($1,$2,$3,$4,$5,$6)`,
				bid, cid, loc, code, b.name, b.kind); err != nil {
				return groupID, err
			}
		}
	}

	roleIDs := map[string]uuid.UUID{}
	if _, err := addRoles(ctx, tx, groupID, roleIDs); err != nil {
		return groupID, err
	}

	_, err := addUsers(ctx, tx, hash, ids, roleIDs)
	return groupID, err
}

// addRoles inserts the demo roles the group does not have yet, with their permissions, and
// fills roleIDs with the id of every demo role.
func addRoles(ctx context.Context, tx pgx.Tx, groupID uuid.UUID, roleIDs map[string]uuid.UUID) (int, error) {
	added := 0
	for _, r := range roles {
		var id uuid.UUID
		err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE group_id = $1 AND company_id IS NULL AND code = $2 AND deleted_at IS NULL`, groupID, r.code).Scan(&id)
		if err == nil {
			roleIDs[r.code] = id
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return added, err
		}
		id = newID()
		roleIDs[r.code] = id
		if _, err := tx.Exec(ctx,
			`INSERT INTO roles (id, group_id, code, name, description, is_system) VALUES ($1, $2, $3, $4, $5, $6)`,
			id, groupID, r.code, r.name, r.desc, r.system); err != nil {
			return added, err
		}
		for _, p := range r.perms {
			if _, err := tx.Exec(ctx,
				`INSERT INTO role_permissions (role_id, resource_id, action_id)
				 SELECT $1, ra.resource_id, ra.action_id
				   FROM resource_actions ra
				   JOIN resources r ON r.id = ra.resource_id
				   JOIN actions a   ON a.id = ra.action_id
				  WHERE r.code LIKE $2 AND ($3::text[] IS NULL OR a.code = ANY($3))
				    -- Group master rights (master.*) are given to no role by default: a pattern such
				    -- as "*" never includes them; only a role that names one exactly gets it.
				    AND (r.code NOT LIKE 'master.%' OR r.code = $2)
				 ON CONFLICT DO NOTHING`,
				id, strings.ReplaceAll(p.pattern, "*", "%"), p.actions); err != nil {
				return added, err
			}
		}
		added++
	}
	return added, nil
}

// topUp adds the demo roles and users missing from the demo group, with their grants. Grant
// targets are looked up inside the demo group only.
func topUp(ctx context.Context, pool *pgxpool.Pool, groupID uuid.UUID) error {
	var err error
	emails := make([]string, len(users))
	for i, u := range users {
		emails[i] = u.email
	}
	var have int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM users WHERE email = ANY($1)`, emails).Scan(&have); err != nil {
		return err
	}
	var hash string
	if have < len(users) {
		if hash, err = auth.HashPassword(DemoPassword); err != nil {
			return err
		}
	}
	return db.WithTx(ctx, pool, func(tx pgx.Tx) error {
		roleIDs := map[string]uuid.UUID{}
		addedRoles, err := addRoles(ctx, tx, groupID, roleIDs)
		if err != nil {
			return err
		}
		if addedRoles > 0 {
			slog.Info("demo roles added", "roles", addedRoles)
		}
		if have == len(users) {
			return nil
		}
		ids := map[string]uuid.UUID{}
		rows, err := tx.Query(ctx, `
			SELECT 'group:' || code, id FROM company_groups WHERE id = $1
			UNION ALL SELECT 'category:' || code, id FROM business_categories WHERE group_id = $1 AND deleted_at IS NULL
			UNION ALL SELECT 'subCategory:' || s.code, s.id FROM business_sub_categories s
			  JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1 AND s.deleted_at IS NULL
			UNION ALL SELECT 'type:' || t.code, t.id FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
			  JOIN business_categories k ON k.id = s.category_id WHERE k.group_id = $1 AND t.deleted_at IS NULL
			UNION ALL SELECT 'company:' || code, id FROM companies WHERE group_id = $1
			UNION ALL SELECT 'branch:' || c.code || '/' || b.code, b.id FROM branches b JOIN companies c ON c.id = b.company_id WHERE c.group_id = $1`, groupID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var id uuid.UUID
			if err := rows.Scan(&k, &id); err != nil {
				rows.Close()
				return err
			}
			ids[demoLegacyKey(k)] = id
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		added, err := addUsers(ctx, tx, hash, ids, roleIDs)
		if err == nil && added > 0 {
			slog.Info("demo users added", "users", added)
		}
		return err
	})
}

// addUsers inserts the demo users that do not exist yet, with their grants.
func addUsers(ctx context.Context, tx pgx.Tx, hash string, ids, roleIDs map[string]uuid.UUID) (int, error) {
	added := 0
	for _, u := range users {
		uid := newID()
		tag, err := tx.Exec(ctx,
			`INSERT INTO users (id, email, full_name, password_hash, is_super_admin, must_change_password)
			 VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (email) DO NOTHING`, uid, u.email, u.name, hash, u.super, u.mustChange)
		if err != nil {
			return added, err
		}
		if tag.RowsAffected() == 0 {
			continue
		}
		added++
		for _, g := range u.grants {
			col, ok := levelColumn[g.level]
			at, found := ids[g.level+":"+g.at]
			if !ok || !found {
				return added, fmt.Errorf("seed: unknown grant target %s:%s", g.level, g.at)
			}
			if _, err := tx.Exec(ctx, fmt.Sprintf(
				`INSERT INTO role_assignments (id, user_id, role_id, %s) VALUES ($1, $2, $3, $4)`, col),
				newID(), uid, roleIDs[g.role], at); err != nil {
				return added, err
			}
		}
	}
	return added, nil
}

// Demo codes (CODE-LOCK-01). A new demo database gets codes that meet the new-code rule: the
// database refuses any other new code (00045). The demo definitions keep their short keys (the
// codes demo databases made before B04 hold, such as SPJT/HO), and a database seeded earlier keeps
// its codes: lookups accept both, so topping up an older demo database works as before.
const demoGroupCode = "SPJG"

var demoBranchCode = map[string]string{
	"SPJT/HO": "HOMB", "SPJT/PUN": "PUNE", "SPJT/BHW": "BHWD",
	"SPJE/HO": "HONK", "SPJE/NSK": "NSKP",
	"SPJF/HO": "HOPN", "SPJF/CHK": "CHKN", "SPJF/DEP": "DEPO",
	"SPJR/HO": "HOTN", "SPJR/AND": "ANDH", "SPJR/THN": "THNE",
	"SPJL/HO": "HONM",
}

// demoKey turns a demo branch code, new or old, into its short key (HOMB and HO are both HO).
func demoKey(code string) string {
	for k, v := range demoBranchCode {
		if v == code {
			return k[strings.Index(k, "/")+1:]
		}
	}
	return code
}

// demoLegacyKey normalises an "level:code" or "branch:COMPANY/CODE" key read from the database.
func demoLegacyKey(k string) string {
	if k == "group:"+demoGroupCode {
		return "group:SPJ"
	}
	if rest, ok := strings.CutPrefix(k, "branch:"); ok {
		if c, b, ok := strings.Cut(rest, "/"); ok {
			return "branch:" + c + "/" + demoKey(b)
		}
	}
	return k
}

// startDemoYears starts each demo company's years from 2022 through the current year, so demo
// documents can be entered. A real first setup does not start a year.
func startDemoYears(ctx context.Context, pool *pgxpool.Pool, group uuid.UUID) error {
	_, err := pool.Exec(ctx, `
		INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
		SELECT gen_random_uuid(), c.id,
		       CASE WHEN c.fiscal_year_start = 1 THEN y::text
		            ELSE lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0') END,
		       make_date(y, c.fiscal_year_start, 1),
		       (make_date(y, c.fiscal_year_start, 1) + interval '1 year' - interval '1 day')::date
		  FROM companies c
		  CROSS JOIN generate_series(2022, CASE
		       WHEN extract(month FROM current_date) < c.fiscal_year_start
		       THEN extract(year FROM current_date)::int - 1
		       ELSE extract(year FROM current_date)::int END) AS y
		 WHERE c.group_id = $1
		ON CONFLICT (company_id, fiscal_year) DO NOTHING`, group)
	return err
}

// ensureLocation returns the company's location with this code and name, adding it when it is new.
// Every company owns its own location rows (G7, 00071), so two companies at one place have two.
// It reads first and inserts only a new one: the database checks every new location code
// (CODE-LOCK-01, 00045), so an insert that would only meet an existing row is not tried.
func ensureLocation(ctx context.Context, tx pgx.Tx, groupID, companyID uuid.UUID, code, name string, address any) (uuid.UUID, error) {
	var id uuid.UUID
	err := tx.QueryRow(ctx, `SELECT id FROM locations WHERE company_id = $1 AND code = $2 AND name = $3 AND deleted_at IS NULL`,
		companyID, code, name).Scan(&id)
	if !errors.Is(err, pgx.ErrNoRows) {
		return id, err
	}
	err = tx.QueryRow(ctx, `INSERT INTO locations (id, group_id, company_id, code, name, address) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		newID(), groupID, companyID, code, name, address).Scan(&id)
	return id, err
}
