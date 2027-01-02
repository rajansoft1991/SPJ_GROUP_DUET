//go:build !commononly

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

// handlingPersona logs in a synthetic user holding exactly the given grants ("resource:ACTION"),
// company-wide, or only at the given branch when one is named for a grant (HT-08).
func handlingPersona(t *testing.T, w *billingWorld, code string, company, atBranch []string, branch uuid.UUID) func(method, path string, body any) (int, []byte) {
	t.Helper()
	assign := func(grants []string, br *uuid.UUID, suffix string, uid uuid.UUID) {
		if len(grants) == 0 {
			return
		}
		role := uuid.New()
		w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, $3, $3)`, role, w.g, code+suffix)
		for _, g := range grants {
			p := strings.SplitN(g, ":", 2)
			w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id) SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = $2 AND a.code = $3`, role, p[0], p[1])
		}
		if br == nil {
			w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, w.co)
		} else {
			w.run(`INSERT INTO role_assignments (id, user_id, role_id, branch_id) VALUES ($1, $2, $3, $4)`, uuid.New(), uid, role, *br)
		}
	}
	hash, err := auth.HashPassword("Synthetic-Scope-Pass-1")
	if err != nil {
		t.Fatal(err)
	}
	uid := uuid.New()
	email := strings.ToLower(code) + "@example.invalid"
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, $2, $3, $4)`, uid, email, "Synthetic "+code, hash)
	assign(company, nil, "_C", uid)
	assign(atBranch, &branch, "_B", uid)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": email, "password": "Synthetic-Scope-Pass-1"}, nil); st != 200 {
		t.Fatalf("%s login: %d %s", code, st, b)
	}
	return func(method, path string, body any) (int, []byte) {
		return call(t, cl, w.baseURL, method, path, body, nil)
	}
}

// checkSettlementScope is HT-08: the weekly settlement, read while a draft payment waits, answers
// Finance's payment details only to a user with the Finance payment right at the branch.
func checkSettlementScope(t *testing.T, w *billingWorld, url string, branch uuid.UUID, draftID string) {
	t.Helper()
	type view struct {
		FinanceHidden, CanPay bool
		Due                   string
		Drafts                []json.RawMessage
		Bills                 []struct {
			Due, Pending, Payable string
			Awaiting              bool
			Payments              []string
			Allocations           []json.RawMessage
		}
	}
	read := func(who string, as func(string, string, any) (int, []byte)) (view, string) {
		t.Helper()
		st, b := as("GET", url, nil)
		if st != 200 {
			t.Fatalf("%s reads the settlement: %d %s", who, st, b)
		}
		var v view
		if err := json.Unmarshal(b, &v); err != nil {
			t.Fatal(err)
		}
		return v, string(b)
	}
	hidden := func(who string, v view, raw string) {
		t.Helper()
		if !v.FinanceHidden || v.CanPay || len(v.Drafts) != 0 || strings.Contains(raw, draftID) || strings.Contains(raw, "Draft, not approved") || strings.Contains(raw, "1100 · ") {
			t.Fatalf("%s sees Finance's payment details: %s", who, raw)
		}
		awaiting := false
		for _, b := range v.Bills {
			if len(b.Payments) != 0 || len(b.Allocations) != 0 || b.Pending != "" || b.Payable != "" {
				t.Fatalf("%s sees a bill's payments: %s", who, raw)
			}
			awaiting = awaiting || b.Awaiting
		}
		if !awaiting || v.Due == "" {
			t.Fatalf("%s does not see the minimal status (due, awaiting approval): %s", who, raw)
		}
	}
	// A labour-only viewer: amounts and "awaiting approval" only.
	labour := handlingPersona(t, w, "HT8_LABOUR", []string{"handling.labour:VIEW"}, nil, branch)
	v, raw := read("labour viewer", labour)
	hidden("labour viewer", v, raw)
	// Finance rights at another branch only: still hidden here.
	loc2, br2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO locations (id, group_id, company_id, code, name) VALUES ($1, $2, $3, 'HT8B', 'Synthetic other branch')`, loc2, w.g, w.co)
	w.run(`INSERT INTO branches (id, company_id, location_id, code, name, kind, address) VALUES ($1, $2, $3, 'HT8B', 'Synthetic other branch', 'branch', '{"state":"Maharashtra"}'::jsonb)`, br2, w.co, loc2)
	restricted := handlingPersona(t, w, "HT8_OTHERBR", []string{"handling.labour:VIEW"}, []string{"finance.payment:VIEW", "finance.payment:APPROVE", "finance.payment:CREATE"}, br2)
	v, raw = read("branch-restricted Finance user", restricted)
	hidden("branch-restricted Finance user", v, raw)
	// A Finance viewer at this branch: the details, but no Pay.
	viewer := handlingPersona(t, w, "HT8_FINVIEW", []string{"handling.labour:VIEW"}, []string{"finance.payment:VIEW"}, branch)
	v, raw = read("Finance viewer", viewer)
	if v.FinanceHidden || v.CanPay || len(v.Drafts) != 1 || !strings.Contains(raw, draftID) {
		t.Fatalf("Finance viewer: %s", raw)
	}
	// A Finance approver who may also create payments at this branch: the details and Pay.
	approver := handlingPersona(t, w, "HT8_FINAPPR", []string{"handling.labour:VIEW"}, []string{"finance.payment:VIEW", "finance.payment:CREATE", "finance.payment:APPROVE"}, branch)
	v, raw = read("Finance approver", approver)
	if v.FinanceHidden || !v.CanPay || len(v.Drafts) != 1 {
		t.Fatalf("Finance approver: %s", raw)
	}
}
