package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestNavigationFacts is the Duet D2 proof for views 08 Location Wise and 09 Module Wise: GET
// /me/navigation gives each authorised company's enabled modules and the company-owned location of
// each branch the user may work in, and nothing more. A branch-limited user sees only that branch,
// a second branch's location and another company stay out, and a company's disabled module is not
// offered. Synthetic data only.
func TestNavigationFacts(t *testing.T) {
	w := newBillingWorld(t)
	type facts struct {
		Companies []struct {
			ID       string                  `json:"id"`
			Modules  []struct{ Code string } `json:"modules"`
			Branches []struct {
				ID, LocationID, LocationCode, Location string
			} `json:"branches"`
		} `json:"companies"`
	}
	read := func(b []byte) facts {
		t.Helper()
		var f facts
		if err := json.Unmarshal(b, &f); err != nil {
			t.Fatal(err)
		}
		return f
	}

	// A second branch at its own location in the same company, and a second company.
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'NAV2', 'Second yard')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'NAV2', 'Second yard', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	other := uuid.New()
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM company_business_types WHERE company_id = $1 LIMIT 1`, w.co).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	insertCompany(t, w.pool, other, w.g, "NAVO", "Other synthetic company", typ)
	// POS is switched off for the first company.
	w.run(`UPDATE company_modules SET enabled = false WHERE company_id = $1 AND module_id = (SELECT id FROM modules WHERE code = 'pos')`, w.co)

	// The super admin sees both companies; the first company's two branches each with its location.
	all := read(w.must(http.StatusOK, "GET", "/me/navigation", nil))
	seen := map[string]bool{}
	for _, c := range all.Companies {
		seen[c.ID] = true
		if c.ID == w.co.String() {
			if len(c.Branches) != 2 {
				t.Fatalf("admin branches: %+v", c.Branches)
			}
			for _, m := range c.Modules {
				if m.Code == "pos" {
					t.Fatal("a module switched off for the company was offered")
				}
			}
		}
	}
	if !seen[w.co.String()] || !seen[other.String()] {
		t.Fatalf("admin companies: %v", seen)
	}

	// A user limited to the first branch sees that branch's location only, and not the other company.
	hash, err := auth.HashPassword("Synthetic-Navigation-1")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'NAV_SALES', 'Synthetic sales')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'sales.invoice' AND a.code = ANY('{VIEW,READ}')`, role)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'nav.limited@example.invalid', 'Synthetic limited', $2)`, user, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, w.br)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": "nav.limited@example.invalid", "password": "Synthetic-Navigation-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	st, b := call(t, cl, w.baseURL, "GET", "/me/navigation", nil, nil)
	if st != 200 {
		t.Fatalf("navigation: %d %s", st, b)
	}
	lim := read(b)
	if len(lim.Companies) != 1 || lim.Companies[0].ID != w.co.String() {
		t.Fatalf("limited companies: %+v", lim.Companies)
	}
	if br := lim.Companies[0].Branches; len(br) != 1 || br[0].ID != w.br.String() || br[0].LocationCode != "DIBR" {
		t.Fatalf("limited branches: %+v", br)
	}
	// Signed out: no facts.
	if st, _ := call(t, &http.Client{}, w.baseURL, "GET", "/me/navigation", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("signed out: %d", st)
	}
}
