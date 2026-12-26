package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
	"spjerp/internal/config"
	spjdb "spjerp/internal/db"
	"spjerp/internal/release"
	"spjerp/internal/testdb"
)

// TestG7LocationReview is the DUET-FIX 10 proof: the cases the G7 conversion kept for review are
// listed, read-only, to the group's administrators only, and listing them changes nothing. Two
// companies at one address stay two separate locations. Synthetic data only.
func TestG7LocationReview(t *testing.T) {
	ctx := context.Background()
	adminURL := testdb.URL(t, "TEST_DATABASE_URL")
	adm, err := pgx.Connect(ctx, adminURL)
	if err != nil {
		t.Fatal(err)
	}
	defer adm.Close(ctx)
	name := "g7_review_test_" + strings.ReplaceAll(uuid.NewString()[:8], "-", "")
	if _, err := adm.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	defer adm.Exec(context.Background(), "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
	u, _ := url.Parse(adminURL)
	u.Path = "/" + name
	dbURL := u.String()
	pc, err := pgx.ParseConfig(dbURL)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.Run(ctx, release.Options{DatabaseURL: dbURL, NoBackup: true, WhileServing: true, RuntimeRole: pc.User, Note: "G7 review"}); err != nil {
		t.Fatal(err)
	}
	if err := spjdb.MigrateTo(dbURL, 67); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
	}

	g1, g2 := uuid.New(), uuid.New()
	exec(`INSERT INTO company_groups (id, code, name) VALUES ($1, 'G7R1', 'Synthetic G7'), ($2, 'G7R2', 'Synthetic other')`, g1, g2)
	coA, coB, coC := uuid.New(), uuid.New(), uuid.New()
	insertCompany(t, pool, coA, g1, "RVWA", "Company A", uuid.Nil)
	insertCompany(t, pool, coB, g1, "RVWB", "Company B", uuid.Nil)
	insertCompany(t, pool, coC, g2, "RVWC", "Company C", uuid.Nil)
	exec(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT c.id, m.id, true FROM companies c CROSS JOIN modules m WHERE m.code = 'admin' AND c.id IN ($1, $2, $3)`, coA, coB, coC)

	shared, spare, drift, other := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	addr := `{"line1":"1 Main Road","city":"Ranchi","state":"Jharkhand"}`
	exec(`INSERT INTO locations (id, group_id, code, name, address) VALUES
		($1, $5, 'RNC1', 'Ranchi', $6::jsonb), ($2, $5, 'SPR1', 'Spare yard', '{}'),
		($3, $5, 'DRF1', 'Dhanbad', '{}'), ($4, $7, 'OTH1', 'Other group', '{}')`, shared, spare, drift, other, g1, addr, g2)
	brA, brB, brD, brC := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	exec(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES
		($1, $2, $3, 'RNC1', 'Ranchi', 'branch', $4::jsonb),
		($5, $6, $3, 'RNC1', 'Ranchi', 'head_office', $4::jsonb),
		($7, $2, $8, 'DRF1', 'Dhanbad Depot', 'branch', '{}'),
		($9, $10, $11, 'OTH1', 'Other group', 'branch', '{}')`,
		brA, coA, shared, addr, brB, coB, brD, drift, brC, coC, other)
	if err := spjdb.Migrate(dbURL); err != nil {
		t.Fatal(err)
	}

	snapshot := func() string {
		t.Helper()
		var s string
		if err := pool.QueryRow(ctx, `SELECT md5(
			(SELECT string_agg(concat_ws('|', id, company_id, code, name, address, retired_at, deleted_at, original_location_id), ',' ORDER BY id) FROM locations) ||
			(SELECT string_agg(concat_ws('|', id, company_id, location_id, code, name, kind, address, is_active), ',' ORDER BY id) FROM branches) ||
			(SELECT count(*)::text FROM g7_review) || (SELECT count(*)::text FROM audit_log WHERE action LIKE 'g7.%'))`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()

	const password = "Synthetic-G7R-Pass-1"
	hash, err := auth.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	groupAdmin, companyAdmin := uuid.New(), uuid.New()
	exec(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'g7r.group@example.invalid', 'Synthetic group admin', $3),
		($2, 'g7r.company@example.invalid', 'Synthetic company admin', $3)`, groupAdmin, companyAdmin, hash)
	role := uuid.New()
	exec(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'G7R_ADMIN', 'Synthetic admin')`, role, g1)
	exec(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'admin.company' AND a.code IN ('VIEW', 'READ')`, role)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, group_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), groupAdmin, role, g1)
	exec(`INSERT INTO role_assignments (id, user_id, role_id, company_id, valid_from) VALUES ($1, $2, $3, $4, '2026-04-01')`, uuid.New(), companyAdmin, role, coA)

	t.Setenv("DATABASE_URL", dbURL)
	t.Setenv("JWT_SECRET", "g7-review-secret-0123456789abcdef0123")
	t.Setenv("APP_ENV", "development")
	t.Setenv("BACKUP_DIR", t.TempDir())
	cfg, err := config.Load("does-not-exist.env")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MFAForAdmins = false
	srv, err := newServer(cfg, pool, time.Minute, "")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.router)
	defer ts.Close()
	signIn := func(email string) *http.Client {
		jar, _ := cookiejar.New(nil)
		cl := &http.Client{Jar: jar}
		if st, body := call(t, cl, ts.URL, "POST", "/auth/login", map[string]string{"email": email, "password": password}, nil); st != 200 {
			t.Fatalf("login %s: %d %s", email, st, body)
		}
		return cl
	}
	path := fmt.Sprintf("/c/%s/admin/group/location-review", coA)

	st, body := call(t, signIn("g7r.group@example.invalid"), ts.URL, "GET", path, nil, nil)
	if st != 200 {
		t.Fatalf("group admin: %d %s", st, body)
	}
	var out struct {
		Entries []struct {
			Kind, Detail, Code, Company string
			Retired                     bool
			LocationID                  *uuid.UUID
			Copies                      []struct {
				LocationID    uuid.UUID
				Company, Code string
			}
		}
		ConvertedAt *time.Time
	}
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	kinds := map[string]int{}
	for _, e := range out.Entries {
		kinds[e.Kind]++
		if e.Code == "OTH1" || e.Company == "Company C" {
			t.Fatalf("another group's entry was listed: %+v", e)
		}
		switch e.Kind {
		case "shared_split":
			// The shared original stays retired; each company has its own copy with its own id.
			if e.LocationID == nil || *e.LocationID != shared || !e.Retired || len(e.Copies) != 2 ||
				e.Copies[0].LocationID == e.Copies[1].LocationID || e.Copies[0].Company != "Company A" || e.Copies[1].Company != "Company B" {
				t.Fatalf("split entry: %+v", e)
			}
		case "drift":
			if e.Code != "DRF1" || e.Company != "Company A" || !strings.Contains(e.Detail, "Dhanbad Depot") {
				t.Fatalf("drift entry: %+v", e)
			}
		case "unlinked":
			if e.Code != "SPR1" || e.Company != "" {
				t.Fatalf("unlinked entry: %+v", e)
			}
		}
	}
	if kinds["shared_split"] != 1 || kinds["drift"] != 1 || kinds["unlinked"] != 1 || out.ConvertedAt == nil {
		t.Fatalf("entries: %v converted %v", kinds, out.ConvertedAt)
	}

	// A company-level administrator does not see the group's list.
	if st, body := call(t, signIn("g7r.company@example.invalid"), ts.URL, "GET", path, nil, nil); st != http.StatusForbidden {
		t.Fatalf("company admin: %d %s", st, body)
	}

	// Listing changed nothing: ids, retired history, the optional head office, drift and the
	// two companies' separate rows at one address are exactly as the conversion left them.
	if after := snapshot(); after != before {
		t.Fatal("the review list changed locations, branches or the review entries")
	}
	var copies, heads int
	if err := pool.QueryRow(ctx, `SELECT count(DISTINCT id) FROM locations WHERE original_location_id = $1 AND company_id IN ($2, $3)`, shared, coA, coB).Scan(&copies); err != nil || copies != 2 {
		t.Fatalf("two companies at one address: %d %v", copies, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office'`, coA).Scan(&heads); err != nil || heads != 0 {
		t.Fatalf("company A was given a head office: %d %v", heads, err)
	}
}
