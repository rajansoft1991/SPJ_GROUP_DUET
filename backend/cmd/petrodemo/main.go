// Command petrodemo prepares and plays the Petroleum (Fuel station) client walkthrough on an
// isolated, synthetic demo database (Duet D3, demo branch). Every command first checks the demo's
// effective settings (preflight): only the spj_petro_demo database on this computer, an API that
// listens on localhost, APP_ENV=development, and no environment variable that would override the
// .env file. Anything else stops it before it writes. It writes only synthetic records.
//
// Steps, in order (docs/handoffs/PETROLEUM-DEMO.md):
//
//	petrodemo -env .env.petrodemo preflight  check the settings only (scripts/petro-demo.ps1 runs it before release, api and web)
//	petrodemo -env .env.petrodemo reset   drop and create the demo database (asks you to type RESET, or -yes)
//	api -env .env.petrodemo -release      Common schema and the Common demo seed (SEED_DEMO=true)
//	petrodemo -env .env.petrodemo stage   the synthetic fuel company, its two branches, roles and users
//	(walkthrough flow 1: install the Fuel station, run api -release, switch it on)
//	petrodemo -env .env.petrodemo masters products, opening stock, tanks, nozzles, rates, parties, accounts
//	petrodemo -env .env.petrodemo play    optional: plays flows 2 and 3 and checks every expected result
//	petrodemo -env .env.petrodemo check   prints where the walkthrough stands
//
// stage writes the organisation rows directly, as the Common demo seed does; masters and play go
// through the running API (-api, default from HTTP_ADDR) as the demo users, so every rule applies.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/auth"
	"spjerp/internal/seed"
)

const (
	companyCode = "SPJP"
	pumpCode    = "PMP1"
	focCode     = "FOC1"
)

// Demo users. All share the Common demo password (seed.DemoPassword); development data only.
var demoUsers = []struct{ email, name, role, level string }{
	{"fuel.shift@spj.local", "Synthetic shift manager", "FUEL_SHIFT", "company"},
	{"fuel.day@spj.local", "Synthetic day manager", "FUEL_DAY", "company"},
	{"fuel.accounts@spj.local", "Synthetic fuel accountant", "ACCOUNTANT", "company"},
	{"fuel.audit@spj.local", "Synthetic fuel auditor", "AUDITOR", "company"},
}

type roleDef struct {
	code, name, desc string
	perms            []string // resource pattern:actions, actions comma-separated or *
}

var demoRoles = []roleDef{
	{"FUEL_SHIFT", "Fuel shift manager", "Opens shifts, enters readings, bills and cash at a fuel station (demo).", []string{
		"pump.shift:VIEW,CREATE,EDIT,APPROVE", "pump.day:VIEW,CREATE,EDIT", "pump.dip:VIEW,CREATE", "pump.setup:VIEW",
		"sales.invoice:VIEW,READ,CREATE,EDIT,APPROVE,PRINT", "sales.customer:VIEW,READ", "inventory.item:VIEW,READ",
		"inventory.stock_transfer:VIEW,READ,CREATE,EDIT,APPROVE", "inventory.stock_ledger:VIEW,READ", "reports.sales:VIEW,READ"}},
	{"FUEL_DAY", "Fuel day manager", "Checks and approves shifts, dips and cash, closes the day (demo).", []string{
		"pump.%:*", "sales.%:VIEW,READ,PRINT", "finance.%:VIEW,READ", "inventory.%:VIEW,READ", "reports.%:VIEW,READ,DOWNLOAD"}},
}

type env struct {
	db, api, appEnv string
}

func main() {
	envFile := flag.String("env", ".env.petrodemo", "the demo instance's .env file")
	apiURL := flag.String("api", "", "the demo API's address (default http://localhost and HTTP_ADDR's port)")
	yes := flag.Bool("yes", false, "reset: do not ask")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: petrodemo [-env file] [-api url] preflight|reset|stage|masters|play|check|cnfstage|cnfplay")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	e, err := load(*envFile, *apiURL)
	if err == nil {
		ctx := context.Background()
		switch flag.Arg(0) {
		case "reset":
			err = reset(ctx, e, *yes)
		case "stage":
			err = stage(ctx, e)
		case "masters":
			err = masters(ctx, e)
		case "play":
			err = play(ctx, e)
		case "check":
			err = check(ctx, e)
		case "cnfstage":
			err = cnfStage(ctx, e)
		case "cnfplay":
			err = cnfPlay(ctx, e)
		case "preflight":
			fmt.Printf("Demo settings checked: database %s on this computer, API %s, no environment override.\n", demoDB, e.api)
		default:
			flag.Usage()
			os.Exit(2)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "petrodemo:", err)
		os.Exit(1)
	}
}

// demoDB is the one database the demo may use.
const demoDB = "spj_petro_demo"

// configKeys are the settings the API reads; an environment variable of the same name wins over
// the .env file (internal/config), so a demo shell must not carry one that differs. The PG*
// variables can send a database connection elsewhere.
var configKeys = []string{"ACCESS_SCOPE", "APP_BASE_URL", "APP_ENV", "BACKUP_DIR", "COOKIE_SECURE", "DATABASE_URL", "HTTP_ADDR",
	"JWT_SECRET", "MAIL_FROM", "MAINTENANCE_DATABASE_URL", "MFA_ENCRYPTION_KEY", "MFA_FOR_ADMINS", "MIGRATION_DATABASE_URL",
	"OPERATIONAL_SCOPE", "PG_BIN", "REDIS_URL", "REQUIRE_SERVER_PROFILE", "SEED_DEMO", "SMTP_HOST", "SMTP_PASSWORD", "SMTP_PORT", "SMTP_USER"}
var pgKeys = []string{"PGHOST", "PGHOSTADDR", "PGPORT", "PGDATABASE", "PGSERVICE", "PGSERVICEFILE"}

func readEnvFile(path string) (map[string]string, error) {
	vals := map[string]string{}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), string(rune(0xFEFF))))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			vals[strings.TrimSpace(k)] = strings.Trim(strings.TrimSpace(v), `"'`)
		}
	}
	return vals, sc.Err()
}

func isLoopback(host string) bool {
	h := strings.Trim(strings.ToLower(host), "[]")
	return h == "localhost" || h == "127.0.0.1" || h == "::1"
}

// checkDBURL accepts only a postgres URL to the demo database on this computer, with no setting
// that could send the connection to another host or database.
func checkDBURL(key, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		return fmt.Errorf("%s is not a postgres:// address", key)
	}
	if strings.Contains(u.Host, ",") || !isLoopback(u.Hostname()) {
		return fmt.Errorf("%s points to another computer; the demo database must be on localhost", key)
	}
	if strings.TrimPrefix(u.Path, "/") != demoDB {
		return fmt.Errorf("%s names another database; the demo uses only %s", key, demoDB)
	}
	for k := range u.Query() {
		switch k {
		case "sslmode", "connect_timeout", "application_name":
		default:
			return fmt.Errorf("%s carries the setting %q, which the demo does not accept", key, k)
		}
	}
	return nil
}

// preflight checks the demo's effective settings: the .env.petrodemo file and anything the shell
// would put over it. It answers every problem at once and changes nothing.
func preflight(vals map[string]string, lookup func(string) (string, bool), apiURL string) []string {
	var bad []string
	add := func(err error) {
		if err != nil {
			bad = append(bad, err.Error())
		}
	}
	for _, k := range configKeys {
		if v, set := lookup(k); set && v != vals[k] {
			bad = append(bad, fmt.Sprintf("the environment sets %s, which would override the demo's .env file; open a new window without it", k))
		}
	}
	for _, k := range pgKeys {
		if _, set := lookup(k); set {
			bad = append(bad, fmt.Sprintf("the environment sets %s, which can send database connections elsewhere; open a new window without it", k))
		}
	}
	if vals["APP_ENV"] != "development" {
		bad = append(bad, "APP_ENV must be development in the demo's .env file")
	}
	if vals["SEED_DEMO"] != "true" {
		bad = append(bad, "SEED_DEMO must be true in the demo's .env file (the Common demo seed)")
	}
	if strings.EqualFold(vals["REQUIRE_SERVER_PROFILE"], "true") {
		bad = append(bad, "REQUIRE_SERVER_PROFILE must not be true for the demo")
	}
	add(checkDBURL("DATABASE_URL", vals["DATABASE_URL"]))
	for _, k := range []string{"MIGRATION_DATABASE_URL", "MAINTENANCE_DATABASE_URL"} {
		if vals[k] != "" {
			add(checkDBURL(k, vals[k]))
		}
	}
	host, port, err := splitAddr(vals["HTTP_ADDR"])
	if err != nil || !isLoopback(host) {
		bad = append(bad, "HTTP_ADDR must listen on this computer only, for example 127.0.0.1:8091")
	} else if port == "8080" {
		bad = append(bad, "HTTP_ADDR uses 8080, the daily API's port; the demo uses 8091")
	}
	if b := vals["APP_BASE_URL"]; b != "" {
		if u, err := url.Parse(b); err != nil || !isLoopback(u.Hostname()) {
			bad = append(bad, "APP_BASE_URL must be a localhost address")
		}
	}
	if r := vals["REDIS_URL"]; r != "" {
		if u, err := url.Parse(r); err != nil || !isLoopback(u.Hostname()) {
			bad = append(bad, "REDIS_URL must be empty or a localhost address")
		}
	}
	if vals["SMTP_HOST"] != "" {
		bad = append(bad, "SMTP_HOST must be empty for the demo, so no mail leaves this computer")
	}
	if u, err := url.Parse(apiURL); err != nil || u.Scheme != "http" || !isLoopback(u.Hostname()) {
		bad = append(bad, "the demo API address must be http on localhost")
	}
	return bad
}

func splitAddr(addr string) (string, string, error) {
	i := strings.LastIndex(addr, ":")
	if i < 0 {
		return "", "", errors.New("no port")
	}
	host, port := addr[:i], addr[i+1:]
	if host == "" || port == "" {
		return "", "", errors.New("no host")
	}
	return host, port, nil
}

func load(path, apiURL string) (env, error) {
	vals, err := readEnvFile(path)
	if err != nil {
		return env{}, err
	}
	e := env{db: vals["DATABASE_URL"], appEnv: vals["APP_ENV"], api: apiURL}
	if e.api == "" {
		host, port, err := splitAddr(vals["HTTP_ADDR"])
		if err != nil {
			host, port = "127.0.0.1", "8091"
		}
		if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
			host = "[" + host + "]"
		}
		e.api = "http://" + host + ":" + port
	}
	if bad := preflight(vals, os.LookupEnv, e.api); len(bad) > 0 {
		return e, fmt.Errorf("the demo settings were refused, so nothing was changed:\n  - %s", strings.Join(bad, "\n  - "))
	}
	return e, nil
}

// ---- reset ----

func reset(ctx context.Context, e env, yes bool) error {
	u, _ := url.Parse(e.db)
	name := strings.TrimPrefix(u.Path, "/")
	if !yes {
		fmt.Printf("This drops the database %s and every record in it, then makes it empty again. Type RESET to go on: ", name)
		line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
		if strings.TrimSpace(line) != "RESET" {
			return errors.New("not confirmed; nothing was changed")
		}
	}
	u.Path = "/postgres"
	conn, err := pgx.Connect(ctx, u.String())
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	id := pgx.Identifier{name}.Sanitize()
	if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+id+" WITH (FORCE)"); err != nil {
		return err
	}
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+id); err != nil {
		return err
	}
	fmt.Printf("%s is empty. Next: api -env <this .env> -release, then petrodemo stage.\n", name)
	return nil
}

// ---- stage ----

func stage(ctx context.Context, e env) error {
	conn, err := pgx.Connect(ctx, e.db)
	if err != nil {
		return err
	}
	defer conn.Close(ctx)
	var group uuid.UUID
	if err := conn.QueryRow(ctx, `SELECT group_id FROM demo_installations LIMIT 1`).Scan(&group); err != nil {
		return fmt.Errorf("the Common demo seed is not there (run api -release with SEED_DEMO=true first): %w", err)
	}
	var have bool
	if err := conn.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM companies WHERE group_id = $1 AND code = $2)`, group, companyCode).Scan(&have); err != nil {
		return err
	}
	if have {
		fmt.Println("The synthetic fuel company is already staged; nothing changed.")
		return nil
	}
	hash, err := auth.HashPassword(seed.DemoPassword)
	if err != nil {
		return err
	}
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck // committed below
	run := func(q string, args ...any) error {
		_, err := tx.Exec(ctx, q, args...)
		if err != nil {
			return fmt.Errorf("%w\n%s", err, q)
		}
		return nil
	}
	cat, sub, fixed, foc, co := uuid.New(), uuid.New(), uuid.New(), uuid.New(), uuid.New()
	modules := []string{"admin", "masters", "finance", "sales", "purchase", "inventory", "hr", "payroll", "reports"}
	steps := []func() error{
		func() error {
			return run(`INSERT INTO business_categories (id, group_id, code, name) VALUES ($1, $2, 'PETROLEUM_DEMO', 'Petroleum (demo)')`, cat, group)
		},
		func() error {
			return run(`INSERT INTO business_sub_categories (id, category_id, code, name) VALUES ($1, $2, 'FUEL_RETAIL_DEMO', 'Fuel retail (demo)')`, sub, cat)
		},
		func() error {
			return run(`INSERT INTO business_types (id, sub_category_id, code, name) VALUES ($1, $2, 'FIXED_PUMP_DEMO', 'Fixed pump (demo)'), ($3, $2, 'FUEL_ON_CALL_DEMO', 'Fuel on call (demo)')`, fixed, sub, foc)
		},
		func() error {
			return run(`INSERT INTO business_category_modules (category_id, module_id) SELECT $1, id FROM modules WHERE code = ANY($2)`, cat, modules)
		},
		func() error {
			return run(`INSERT INTO companies (id, group_id, code, legal_name, short_name, base_currency, fiscal_year_start, tax_id)
				VALUES ($1, $2, $3, 'SPJ Fuels Demo Private Limited', 'SPJ Fuels (demo)', 'INR', 4, $4)`, co, group, companyCode, gstin("20", 7101))
		},
		func() error {
			return run(`INSERT INTO company_business_types (company_id, business_type_id, is_primary) VALUES ($1, $2, true), ($1, $3, false)`, co, fixed, foc)
		},
		func() error {
			return run(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date)
				SELECT gen_random_uuid(), $1, lpad((y % 100)::text, 2, '0') || lpad(((y + 1) % 100)::text, 2, '0'), make_date(y, 4, 1), make_date(y + 1, 3, 31)
				  FROM generate_series(2025, CASE WHEN extract(month FROM current_date) < 4 THEN extract(year FROM current_date)::int - 1
				       ELSE extract(year FROM current_date)::int END) AS y`, co)
		},
	}
	for _, s := range steps {
		if err := s(); err != nil {
			return err
		}
	}
	branches := map[string]uuid.UUID{}
	for _, b := range []struct {
		code, name string
		typ        uuid.UUID
	}{{pumpCode, "Demo fixed pump", fixed}, {focCode, "Demo fuel on call", foc}} {
		loc, br := uuid.New(), uuid.New()
		branches[b.code] = br
		if err := run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, $4, $5)`, loc, group, co, b.code, b.name); err != nil {
			return err
		}
		if err := run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, $4, $5, 'branch', '{"state":"Jharkhand","city":"Synthetic town"}'::jsonb)`,
			br, co, loc, b.code, b.name); err != nil {
			return err
		}
		if err := run(`INSERT INTO branch_business_types (branch_id, company_id, business_type_id) VALUES ($1, $2, $3)`, br, co, b.typ); err != nil {
			return err
		}
	}
	if err := run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = ANY($2)`, co, modules); err != nil {
		return err
	}
	roleIDs := map[string]uuid.UUID{}
	for _, r := range demoRoles {
		id := uuid.New()
		roleIDs[r.code] = id
		if err := run(`INSERT INTO roles (id, group_id, code, name, description, is_system) VALUES ($1, $2, $3, $4, $5, false)`, id, group, r.code, r.name, r.desc); err != nil {
			return err
		}
	}
	if err := grantRolePerms(ctx, tx); err != nil {
		return err
	}
	for _, u := range demoUsers {
		uid := uuid.New()
		if err := run(`INSERT INTO users (id, email, full_name, password_hash, is_super_admin, must_change_password) VALUES ($1, $2, $3, $4, false, false)`,
			uid, u.email, u.name, hash); err != nil {
			return err
		}
		role, ok := roleIDs[u.role]
		if !ok {
			if err := tx.QueryRow(ctx, `SELECT id FROM roles WHERE group_id = $1 AND company_id IS NULL AND code = $2 AND deleted_at IS NULL`, group, u.role).Scan(&role); err != nil {
				return fmt.Errorf("role %s: %w", u.role, err)
			}
		}
		if err := run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, co); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("Staged: company %s (SPJ Fuels (demo)) with branches %s (Demo fixed pump) and %s (Demo fuel on call), the Fuel station not installed.\n", companyCode, pumpCode, focCode)
	fmt.Println("Users (password as the Common demo users): " + userList())
	return nil
}

// grantRolePerms gives the demo roles every right whose resource exists now. The Fuel station's
// rights exist only once it is installed, so masters runs this again.
// demoReadGrants lets the seed's auditor read the Petroleum screens in the demo group only, so the
// report-to-voucher walk can be shown read-only. Nothing outside the demo database changes.
var demoReadGrants = []roleDef{{code: "AUDITOR", perms: []string{"pump.%:VIEW"}}}

func grantRolePerms(ctx context.Context, tx pgx.Tx) error {
	for _, r := range append(append([]roleDef{}, demoRoles...), demoReadGrants...) {
		for _, p := range r.perms {
			pattern, acts, _ := strings.Cut(p, ":")
			var actions []string
			if acts != "*" {
				actions = strings.Split(acts, ",")
			}
			if _, err := tx.Exec(ctx, `INSERT INTO role_permissions (role_id, resource_id, action_id)
				SELECT ro.id, ra.resource_id, ra.action_id FROM roles ro
				  JOIN company_groups g ON g.id = ro.group_id
				  CROSS JOIN resource_actions ra JOIN resources rs ON rs.id = ra.resource_id JOIN actions a ON a.id = ra.action_id
				 WHERE ro.code = $1 AND ro.deleted_at IS NULL AND ro.group_id IN (SELECT group_id FROM demo_installations)
				   AND rs.code LIKE $2 AND rs.code NOT LIKE 'master.%' AND ($3::text[] IS NULL OR a.code = ANY($3))
				ON CONFLICT DO NOTHING`, r.code, pattern, actions); err != nil {
				return err
			}
		}
	}
	return nil
}

func userList() string {
	var s []string
	for _, u := range demoUsers {
		s = append(s, u.email)
	}
	return strings.Join(s, ", ")
}

// gstin makes a synthetic GSTIN with a valid check character (state code and a running number).
func gstin(state string, n int) string {
	const chars = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	body := fmt.Sprintf("%sAAAPD%04dQ1Z", state, n%10000)
	sum := 0
	for i, c := range body {
		v := strings.IndexRune(chars, c)
		f := 1
		if i%2 == 1 {
			f = 2
		}
		p := v * f
		sum += p/36 + p%36
	}
	return body + string(chars[(36-sum%36)%36])
}

// ---- API client ----

type client struct {
	api, base string
	hc        *http.Client
	who       string
}

func login(e env, email string) (*client, error) {
	jar, _ := cookiejar.New(nil)
	c := &client{api: e.api, hc: &http.Client{Jar: jar, Timeout: 2 * time.Minute}, who: email}
	if _, err := c.do(200, "POST", "/auth/login", map[string]string{"email": email, "password": seed.DemoPassword}); err != nil {
		return nil, fmt.Errorf("sign in as %s (is the demo API running at %s?): %w", email, e.api, err)
	}
	return c, nil
}

func (c *client) do(want int, method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.api+"/api/v1"+path, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	if method == http.MethodPost {
		req.Header.Set("Idempotency-Key", uuid.NewString())
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		return b, fmt.Errorf("%s %s as %s: %d %s", method, path, c.who, resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return b, nil
}

// must calls and decodes, stopping the run on any refusal with the API's own message.
func (c *client) must(want int, method, path string, body any, out any) {
	b, err := c.do(want, method, path, body)
	if err != nil {
		fail(err)
	}
	if out != nil && len(b) > 0 {
		if err := json.Unmarshal(b, out); err != nil {
			fail(fmt.Errorf("%s %s: %w in %s", method, path, err, b))
		}
	}
}

func (c *client) id(want int, method, path string, body any) string {
	var m map[string]any
	c.must(want, method, path, body, &m)
	s, _ := m["id"].(string)
	if s == "" {
		fail(fmt.Errorf("%s %s: no id in the answer", method, path))
	}
	return s
}

// approve approves a Common document at its current version and answers its number.
func (c *client) approve(path string) string {
	var doc map[string]any
	c.must(200, "GET", path, nil, &doc)
	var out map[string]any
	c.must(200, "POST", path+"/approve", map[string]any{"version": doc["version"]}, &out)
	n, _ := out["number"].(string)
	return n
}

type stopErr struct{ error }

func fail(err error) { panic(stopErr{err}) }

func guarded(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if s, ok := r.(stopErr); ok {
				err = s.error
				return
			}
			panic(r)
		}
	}()
	f()
	return nil
}

// ---- shared lookups ----

type world struct {
	conn                                 *pgx.Conn
	co, pmp, foc                         string
	hsd, ms, charge                      string
	cashP, cashF, cust1, cust2, oil      string
	cashAcc, bankAcc, clearAcc, feeAcc   string
	t1, t2, t3, b1, n1, n2, n3, bm       string
	emp1, emp2, driver, dayMgr, shiftMgr string
	mgrEmp, supEmp                       string // the day manager and shift supervisor in charge (employees)
}

func open(ctx context.Context, e env) (*world, error) {
	conn, err := pgx.Connect(ctx, e.db)
	if err != nil {
		return nil, err
	}
	w := &world{conn: conn}
	if err := conn.QueryRow(ctx, `SELECT c.id::text, p.id::text, f.id::text FROM companies c
		JOIN branches p ON p.company_id = c.id AND p.code = $2 JOIN branches f ON f.company_id = c.id AND f.code = $3
		WHERE c.code = $1 AND c.group_id IN (SELECT group_id FROM demo_installations)`, companyCode, pumpCode, focCode).Scan(&w.co, &w.pmp, &w.foc); err != nil {
		conn.Close(ctx)
		return nil, fmt.Errorf("the synthetic fuel company is not staged (run petrodemo stage): %w", err)
	}
	return w, nil
}

func (w *world) str(ctx context.Context, q string, args ...any) string {
	var s *string
	if err := w.conn.QueryRow(ctx, q, args...).Scan(&s); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		fail(fmt.Errorf("%w\n%s", err, q))
	}
	if s == nil {
		return ""
	}
	return *s
}

func (w *world) lookups(ctx context.Context) {
	q := func(sql string, args ...any) string { return w.str(ctx, sql, args...) }
	item := func(code string) string {
		return q(`SELECT id::text FROM items WHERE company_id = $1 AND code = $2`, w.co, code)
	}
	party := func(code string) string {
		return q(`SELECT id::text FROM customers WHERE company_id = $1 AND code = $2`, w.co, code)
	}
	w.hsd, w.ms, w.charge = item("HSD"), item("MS"), item("DELCH")
	w.cashP, w.cashF, w.cust1, w.cust2 = party("CASHP"), party("CASHF"), party("CUST1"), party("CUST2")
	w.oil = q(`SELECT id::text FROM suppliers WHERE company_id = $1 AND code = 'OMC1'`, w.co)
	w.cashAcc = q(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co)
	w.bankAcc = q(`SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'bank'`, w.co)
	w.clearAcc = q(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = 'UPICARD'`, w.co)
	w.feeAcc = q(`SELECT id::text FROM accounts WHERE company_id = $1 AND code = 'MDRFEE'`, w.co)
	tank := func(br, code string) string {
		return q(`SELECT id::text FROM pump_tanks WHERE branch_id = $1 AND code = $2`, br, code)
	}
	nozzle := func(br, code string) string {
		return q(`SELECT id::text FROM pump_nozzles WHERE branch_id = $1 AND code = $2`, br, code)
	}
	if q(`SELECT to_regclass('public.pump_tanks')::text`) != "" {
		w.t1, w.t2, w.t3, w.b1 = tank(w.pmp, "T1"), tank(w.pmp, "T2"), tank(w.pmp, "T3"), tank(w.foc, "B1")
		w.n1, w.n2, w.n3, w.bm = nozzle(w.pmp, "N1"), nozzle(w.pmp, "N2"), nozzle(w.pmp, "N3"), nozzle(w.foc, "BM1")
	}
	emp := func(code string) string {
		return q(`SELECT id::text FROM employees WHERE company_id = $1 AND code = $2`, w.co, code)
	}
	w.emp1, w.emp2, w.driver = emp("FS01"), emp("FS02"), emp("FD01")
	w.mgrEmp, w.supEmp = emp("FM01"), emp("FV01")
	w.dayMgr = q(`SELECT id::text FROM users WHERE email = 'fuel.day@spj.local'`)
	w.shiftMgr = q(`SELECT id::text FROM users WHERE email = 'fuel.shift@spj.local'`)
}

func ist() *time.Location { return time.FixedZone("IST", 5*3600+1800) }

func today() string     { return time.Now().In(ist()).Format("2006-01-02") }
func yesterday() string { return time.Now().In(ist()).AddDate(0, 0, -1).Format("2006-01-02") }

// ---- masters ----

func masters(ctx context.Context, e env) error {
	w, err := open(ctx, e)
	if err != nil {
		return err
	}
	defer w.conn.Close(ctx)
	ready := w.str(ctx, `SELECT (EXISTS (SELECT 1 FROM plugin_installs WHERE code = 'pump' AND status = 'installed')
		AND EXISTS (SELECT 1 FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id WHERE em.company_id = $1 AND m.code = 'pump')
		AND (SELECT count(*) FROM plugin_branches WHERE company_id = $1 AND code = 'pump' AND enabled) = 2)::text`, w.co)
	if ready != "true" {
		return errors.New("first do walkthrough flow 1: install the Fuel station, run api -release, switch it on for SPJ Fuels (demo) and at both branches PMP1 and FOC1")
	}
	if w.str(ctx, `SELECT count(*)::text FROM pump_tanks WHERE company_id = $1`, w.co) != "0" {
		fmt.Println("The masters are already loaded; nothing changed.")
		return nil
	}
	// The Fuel station's rights exist now: give them to the demo roles.
	tx, err := w.conn.Begin(ctx)
	if err != nil {
		return err
	}
	if err := grantRolePerms(ctx, tx); err != nil {
		tx.Rollback(ctx) //nolint:errcheck // failed already
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	return guarded(func() {
		adm, err := login(e, "admin@spj.local")
		if err != nil {
			fail(err)
		}
		base := "/c/" + w.co
		item := func(code, name, kind, hsn, unit, sale, buy, gst string) string {
			return adm.id(201, "POST", base+"/inventory/items", map[string]any{"code": code, "name": name, "kind": kind, "hsn": hsn,
				"unit": unit, "salePrice": sale, "purchasePrice": buy, "gstRate": gst, "reorderLevel": "0"})
		}
		// Fuel is billed at the pump price with no tax line (the oil company deposits the VAT).
		hsd := item("HSD", "High speed diesel", "goods", "2710", "LTR", "90", "85", "0")
		ms := item("MS", "Motor spirit", "goods", "2710", "LTR", "100", "95", "0")
		charge := item("DELCH", "Fuel delivery charge", "service", "996519", "NOS", "0", "0", "18")
		addr := map[string]string{"line1": "Synthetic road", "city": "Synthetic town", "postalCode": "825001"}
		cust := func(code, name string, days int) string {
			return adm.id(201, "POST", base+"/sales/customers", map[string]any{"code": code, "name": name, "stateCode": "20", "address": addr, "creditDays": days})
		}
		cashP := cust("CASHP", "Walk-in sales, Demo fixed pump", 0)
		cashF := cust("CASHF", "Walk-in sales, Demo fuel on call", 0)
		cust("CUST1", "Synthetic transport company", 30)
		cust("CUST2", "Synthetic brick kiln", 30)
		adm.id(201, "POST", base+"/purchase/suppliers", map[string]any{"code": "OMC1", "name": "Synthetic oil company depot", "stateCode": "20", "address": addr, "creditDays": 0})
		// A clearing account for UPI and card money until the bank settles it, and an expense
		// account for the bank's charges on it.
		bankGroup := w.str(ctx, `SELECT group_code FROM accounts WHERE company_id = $1 AND system_key = 'bank'`, w.co)
		expGroup := w.str(ctx, `SELECT group_code FROM accounts WHERE company_id = $1 AND nature = 'expense' AND is_active GROUP BY group_code ORDER BY count(*) DESC LIMIT 1`, w.co)
		clear := adm.id(201, "POST", base+"/finance/accounts", map[string]any{"code": "UPICARD", "name": "UPI and card clearing (demo)", "group": bankGroup})
		adm.id(201, "POST", base+"/finance/accounts", map[string]any{"code": "MDRFEE", "name": "UPI and card charges (demo)", "group": expGroup})
		// Opening stock at the pump through an ordinary stock adjustment, dated yesterday.
		adj := adm.id(201, "POST", base+"/inventory/adjustments", map[string]any{"branchId": w.pmp, "date": yesterday(), "reason": "opening",
			"lines": []map[string]any{{"itemId": hsd, "quantity": "20000", "rate": "85"}, {"itemId": ms, "quantity": "10000", "rate": "95"}}})
		adm.approve(base + "/inventory/adjustments/" + adj)
		pump := base + "/pump"
		tank := func(br, code, name, itm, capacity string, extra map[string]any) string {
			body := map[string]any{"branchId": br, "code": code, "name": name, "itemId": itm, "capacity": capacity}
			for k, v := range extra {
				body[k] = v
			}
			return adm.id(201, "POST", pump+"/tanks", body)
		}
		t1 := tank(w.pmp, "T1", "HSD tank 1", hsd, "15000", nil)
		t2 := tank(w.pmp, "T2", "HSD tank 2", hsd, "15000", nil)
		t3 := tank(w.pmp, "T3", "MS tank", ms, "15000", nil)
		// Dispensers (Petroleum masters): D1 holds the two HSD nozzles, D2 the MS nozzle.
		d1 := adm.id(201, "POST", pump+"/dispensers", map[string]any{"branchId": w.pmp, "code": "D1", "name": "Dispenser 1 (HSD)", "make": "Synthetic make", "serialNo": "SYN-D1"})
		d2 := adm.id(201, "POST", pump+"/dispensers", map[string]any{"branchId": w.pmp, "code": "D2", "name": "Dispenser 2 (MS)", "make": "Synthetic make", "serialNo": "SYN-D2"})
		for _, n := range []struct{ code, tank, disp string }{{"N1", t1, d1}, {"N2", t2, d1}, {"N3", t3, d2}} {
			id := adm.id(201, "POST", pump+"/nozzles", map[string]any{"branchId": w.pmp, "code": n.code, "tankId": n.tank})
			adm.must(204, "PUT", pump+"/nozzles/"+id+"/dispenser", map[string]any{"dispenserId": n.disp}, nil)
		}
		from := time.Now().Add(-48 * time.Hour).Format(time.RFC3339)
		adm.must(201, "POST", pump+"/rates", map[string]any{"branchId": w.pmp, "itemId": hsd, "rate": "90", "from": from}, nil)
		adm.must(201, "POST", pump+"/rates", map[string]any{"branchId": w.pmp, "itemId": ms, "rate": "100", "from": from}, nil)
		adm.must(204, "PUT", pump+"/branches/"+w.pmp, map[string]any{"customerId": cashP, "cashAccountId": w.str(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co),
			"bankAccountId": clear}, nil)
		b1 := tank(w.foc, "B1", "Bowser", hsd, "4000", map[string]any{"kind": "bowser", "vehicle": "JH00DM0001"})
		adm.id(201, "POST", pump+"/nozzles", map[string]any{"branchId": w.foc, "code": "BM1", "tankId": b1})
		adm.must(201, "POST", pump+"/rates", map[string]any{"branchId": w.foc, "itemId": hsd, "rate": "90", "from": from}, nil)
		adm.must(204, "PUT", pump+"/branches/"+w.foc, map[string]any{"customerId": cashF, "cashAccountId": w.str(ctx, `SELECT id::text FROM accounts WHERE company_id = $1 AND system_key = 'cash'`, w.co)}, nil)
		adm.must(204, "PUT", pump+"/branches/"+w.foc+"/delivery", map[string]any{"itemId": charge, "rate": "1.18"}, nil)
		// Salesmen and the driver are employees (payroll recovers a shortage from them later).
		for _, emp := range []struct{ code, name, br string }{{"FS01", "Synthetic salesman A", w.pmp}, {"FS02", "Synthetic salesman B", w.pmp}, {"FD01", "Synthetic driver", w.foc},
			{"FM01", "Synthetic day manager", w.pmp}, {"FV01", "Synthetic shift supervisor", w.pmp}} {
			if _, err := w.conn.Exec(ctx, `INSERT INTO employees (id, company_id, branch_id, code, name, joining_date, created_by)
				SELECT gen_random_uuid(), $1, $2, $3, $4, DATE '2026-01-01', id FROM users WHERE email = 'admin@spj.local'`, w.co, emp.br, emp.code, emp.name); err != nil {
				fail(err)
			}
		}
		fmt.Println("Masters loaded: HSD and MS (pump price, no tax line), delivery charge ₹1.18 a litre; opening stock at PMP1 20,000 L HSD and 10,000 L MS (yesterday);")
		fmt.Println("tanks T1 and T2 (HSD) and T3 (MS) with nozzles N1 to N3 on dispensers D1 (N1, N2) and D2 (N3), bowser B1 with meter BM1 at FOC1; rates HSD ₹90, MS ₹100;")
		fmt.Println("customers CASHP, CASHF, CUST1, CUST2; supplier OMC1; accounts UPICARD (UPI and card clearing) and MDRFEE; salesmen FS01, FS02, driver FD01.")
	})
}
