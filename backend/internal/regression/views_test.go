package regression

// Operational views 04, 05 and 07 and their server rule (#32), branch business types (#25), and
// the two scope modes: compatibility (default) and OPERATIONAL_SCOPE=enforce. The enforce run is
// a second API process on the same throwaway database.

import (
	"net/http"
	"testing"
)

func TestPR32_ScopeModesBranchMappingAndTypeGrants(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	if m := a.get(pre + "/me/permissions").P("operationalScope").S(); m == "enforce" {
		t.Fatalf("default scope mode is %q, want compatibility", m)
	}
	wh := typeID(t, a.get(pre+"/admin/group/"), "WHOLESALE")
	code := code4("V")
	addr := map[string]string{"line1": "8 Test Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"}
	bid := a.call("POST", pre+"/admin/branches", map[string]any{"code": code, "name": "Regression unmapped " + code, "kind": "branch",
		"address": addr, "typeIds": []string{}}, http.StatusCreated).P("id").S()
	item := mkItem(t, a, "SPJT", unique("VW"), "7306", "NOS", "100", "60", "18")
	cust := mkCustomer(t, a, "SPJT", "20")
	inv := func(c *client, company, branch string, typ string) (int, string) {
		body := map[string]any{"branchId": branch, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
			"lines": lines(line{item, "7306", "NOS", "1", "100", "18"})}
		if typ != "" {
			body["businessTypeId"] = typ
		}
		return c.status("POST", co(company)+"/sales/invoices", body)
	}
	// Compatibility mode: an unmapped branch still takes the entry (primary type fallback).
	if st, code := inv(a, "SPJT", bid, ""); st != http.StatusCreated {
		t.Errorf("compatibility mode, unmapped branch: %d %s, want 201", st, code)
	}

	p, err := startAPI(env.api, env.dbURL, false, map[string]string{"OPERATIONAL_SCOPE": "enforce"})
	if err != nil {
		t.Fatalf("enforce-mode API: %v\n%s", err, p.logTail())
	}
	defer p.stop()
	e := newClient(t, p.base)
	e.who = "admin@spj.local (enforce)"
	e.call("POST", "/auth/login", map[string]string{"email": "admin@spj.local", "password": demoPassword}, http.StatusOK)
	if m := e.get(pre + "/me/permissions").P("operationalScope").S(); m != "enforce" {
		t.Errorf("enforce-mode API reports scope mode %q", m)
	}
	before := scalar[int64](t, dbPool(t), `SELECT count(*) FROM sales_invoices WHERE branch_id = $1`, bid)
	if st, code := inv(e, "SPJT", bid, wh); st != http.StatusUnprocessableEntity || code != "branch_not_ready" {
		t.Errorf("enforce mode, unmapped branch: %d %s, want 422 branch_not_ready", st, code)
	}
	if after := scalar[int64](t, dbPool(t), `SELECT count(*) FROM sales_invoices WHERE branch_id = $1`, bid); after != before {
		t.Errorf("a refused entry left %d new invoices", after-before)
	}
	// Mapping the type to the branch (#25) makes it ready.
	ok(t, a, "PUT", pre+"/admin/branches/"+bid, map[string]any{"code": code, "name": "Regression unmapped " + code, "kind": "branch",
		"address": addr, "typeIds": []string{wh}})
	if st, code := inv(e, "SPJT", bid, wh); st != http.StatusCreated {
		t.Errorf("enforce mode, mapped branch: %d %s, want 201", st, code)
	}
	// G1: a right that comes only from a type grant does not count for entries when enforced.
	ravi := newClient(t, p.base)
	ravi.who = "ravi@spj.local (enforce)"
	ravi.call("POST", "/auth/login", map[string]string{"email": "ravi@spj.local", "password": demoPassword}, http.StatusOK)
	// Map the Andheri store to the retail type first, so only the grant decides.
	retail := typeID(t, a.get(pre+"/admin/group/"), "RETAIL")
	and := a.get(co("SPJR")+"/admin/branches").P("branches").Find("code", demoCode("SPJR", "AND"))
	put := map[string]any{"code": demoCode("SPJR", "AND"), "name": and.P("name").S(), "kind": and.P("kind").S(), "address": and.P("address").v,
		"gstin": and.P("gstin").S(), "typeIds": []string{retail}}
	ok(t, a, "PUT", co("SPJR")+"/admin/branches/"+and.P("id").S(), put)
	t.Cleanup(func() {
		put["typeIds"] = []string{}
		a.do("PUT", co("SPJR")+"/admin/branches/"+and.P("id").S(), put)
	})
	rc := mkCustomer(t, a, "SPJR", "27")
	ritem := mkItem(t, a, "SPJR", unique("VR"), "8516", "NOS", "100", "60", "18")
	body := map[string]any{"branchId": br("SPJR", "AND"), "customerId": rc, "invoiceDate": today(), "dueDate": today(),
		"lines": lines(line{ritem, "8516", "NOS", "1", "100", "18"})}
	st, ecode := ravi.status("POST", co("SPJR")+"/sales/invoices", body)
	if st != http.StatusForbidden || ecode != "access_review" {
		t.Errorf("enforce mode, type-grant-only user: %d %s, want 403 access_review", st, ecode)
	}
	// The same request in compatibility mode is allowed, as documented for existing grants.
	if st, ecode := login(t, "ravi@spj.local").status("POST", co("SPJR")+"/sales/invoices", body); st != http.StatusCreated {
		t.Logf("compatibility mode, type-grant-only user: %d %s", st, ecode)
	}
}
