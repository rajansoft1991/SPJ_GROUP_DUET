package main

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestMasterPrivateFieldsAndExport is the T04 proof that a synthetic HR viewer can see an
// employee without pay, cannot export items without Download, and that a company grant
// cannot add a group unit. Synthetic accounts only.
func TestMasterPrivateFieldsAndExport(t *testing.T) {
	w := newBillingWorld(t, "hr", "payroll")
	w.must(http.StatusCreated, "POST", w.base+"/hr/employees", map[string]any{
		"code": "F56P1", "name": "Synthetic paid clerk", "branchId": w.br.String(),
		"designation": "Clerk", "department": "Accounts", "joiningDate": w.day,
		"salary": map[string]any{"basic": "10000", "hra": "0", "special": "0", "pf": false, "esi": false, "pt": false, "taxRegime": "new"},
	})
	var adminList struct {
		Employees []struct {
			Code   string         `json:"code"`
			Salary map[string]any `json:"salary"`
		} `json:"employees"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/hr/employees?q=F56P1&status=all", nil), &adminList); err != nil {
		t.Fatal(err)
	}
	if len(adminList.Employees) != 1 || adminList.Employees[0].Salary == nil {
		t.Fatalf("admin salary %+v", adminList.Employees)
	}

	hash, err := auth.HashPassword("Synthetic-Master-Rights-1")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'F56HR', 'Synthetic HR viewer')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a
		 WHERE (r.code = 'hr.employee' AND a.code = ANY('{VIEW,READ}'))
		    OR (r.code = 'inventory.item' AND a.code = ANY('{VIEW,READ}'))
		    OR (r.code = 'master.uom' AND a.code = ANY('{VIEW,CREATE}'))`, role)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'f56.hr@example.invalid', 'Synthetic HR viewer', $2)`, user, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, w.co)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": "f56.hr@example.invalid", "password": "Synthetic-Master-Rights-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	st, raw := call(t, cl, w.baseURL, "GET", w.base+"/hr/employees?q=F56P1&status=all", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("hr list: %d %s", st, raw)
	}
	var seen struct {
		Employees []struct {
			Salary map[string]any `json:"salary"`
		} `json:"employees"`
	}
	if err := json.Unmarshal(raw, &seen); err != nil {
		t.Fatal(err)
	}
	if len(seen.Employees) != 1 || seen.Employees[0].Salary != nil {
		t.Fatalf("salary leaked to HR viewer: %s", raw)
	}
	if st, b := call(t, cl, w.baseURL, "GET", w.base+"/inventory/items/export?status=all", nil, nil); st != http.StatusForbidden {
		t.Fatalf("item export without Download: %d %s", st, b)
	}
	if st, b := call(t, cl, w.baseURL, "POST", w.base+"/masters/units", map[string]any{"code": "FSKU", "name": "Synthetic unit"}, nil); st != http.StatusForbidden {
		t.Fatalf("company grant created a group unit: %d %s", st, b)
	}
	if !strings.Contains(string(w.must(http.StatusOK, "GET", w.base+"/inventory/items/export?q=BHITEM&status=all", nil)), "BHITEM") {
		t.Fatal("admin item export missing the synthetic item")
	}
}
