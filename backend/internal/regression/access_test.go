package regression

// Access: branch scope, approval rights and limits, own records, cost visibility (#21, #32) and
// MFA (#14, optional since #23). Every refused write is checked for no change and no posting.

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// postings counts journal entries made from a document.
func postings(t *testing.T, doc string) int64 {
	t.Helper()
	return scalar[int64](t, dbPool(t), `SELECT count(*) FROM journal_entries WHERE source_id = $1`, doc)
}

func roleID(t *testing.T, a *client, company, code string) string {
	t.Helper()
	r := a.get(co(company)+"/admin/roles").P("roles").Find("code", code)
	if !r.Exists() {
		t.Fatalf("role %s not found", code)
	}
	return r.P("id").S()
}

func userID(t *testing.T, a *client, company, email string) string {
	t.Helper()
	r := a.get(co(company)+"/admin/users?q="+email).P("users").Find("email", email)
	if !r.Exists() {
		t.Fatalf("user %s not found", email)
	}
	return r.P("id").S()
}

func TestPR21_ScopeApprovalLimitsOwnRecordsAndCost(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	pun, bhw := br("SPJT", "PUN"), br("SPJT", "BHW")
	item := mkItem(t, a, "SPJT", unique("AC"), "7306", "NOS", "1000", "600", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	sup := mkSupplier(t, a, "SPJT", "27")

	// Arjun sells at Pune only.
	arjun := login(t, "arjun@spj.local")
	body := map[string]any{"branchId": bhw, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"lines": lines(line{item, "7306", "NOS", "2", "1000", "18"})}
	if st, _ := arjun.status("POST", pre+"/sales/invoices", body); st != http.StatusForbidden {
		t.Errorf("Pune-only user creating an invoice at Bhiwandi: %d, want 403", st)
	}
	if st, _ := arjun.status("GET", co("SPJE")+"/sales/invoices", nil); st != http.StatusForbidden && st != http.StatusNotFound {
		t.Errorf("Pune-only user reading another company: %d, want 403 or 404", st)
	}
	inv := mkInvoice(t, arjun, "SPJT", pun, cust, line{item, "7306", "NOS", "2", "1000", "18"})

	// An approval limit of 1,000 on the Sales Manager role stops a 2,360 approval with no posting.
	sm := roleID(t, a, "SPJT", "SALES_MANAGER")
	ok(t, a, "PUT", pre+"/admin/roles/"+sm+"/limits", map[string]any{"limits": map[string]string{"sales.invoice": "1000"}})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/roles/"+sm+"/limits", map[string]any{"limits": map[string]string{}}) })
	v := atoi(arjun.get(pre + "/sales/invoices/" + inv).P("version").S())
	if st, code := arjun.status("POST", pre+"/sales/invoices/"+inv+"/approve", map[string]any{"version": v}); st < 400 {
		t.Errorf("approval above the role's limit: %d %s, want a refusal", st, code)
	}
	if n := postings(t, inv); n != 0 {
		t.Errorf("a refused approval posted %d journal entries", n)
	}
	if s := a.get(pre + "/sales/invoices/" + inv).P("status").S(); s != "draft" {
		t.Errorf("invoice status after the refused approval: %q, want draft", s)
	}
	ok(t, a, "PUT", pre+"/admin/roles/"+sm+"/limits", map[string]any{"limits": map[string]string{}})
	approve(t, arjun, pre+"/sales/invoices/"+inv)
	if n := postings(t, inv); n != 1 {
		t.Errorf("journal entries after the approval: %d, want 1", n)
	}

	// Vikram enters bills at Bhiwandi but may not approve them.
	vikram := login(t, "vikram@spj.local")
	vb := mkBill(t, vikram, "SPJT", bhw, sup, line{item, "7306", "NOS", "1", "600", "18"})
	v = atoi(vikram.get(pre + "/purchase/bills/" + vb).P("version").S())
	if st, _ := vikram.status("POST", pre+"/purchase/bills/"+vb+"/approve", map[string]any{"version": v}); st != http.StatusForbidden {
		t.Errorf("purchase executive approving a bill: %d, want 403", st)
	}
	if n := postings(t, vb); n != 0 {
		t.Errorf("a refused bill approval posted %d journal entries", n)
	}
	// Own records: with the role limited to its own bills, Vikram no longer sees the admin's bill.
	ab := mkBill(t, a, "SPJT", bhw, sup, line{item, "7306", "NOS", "1", "600", "18"})
	pe := roleID(t, a, "SPJT", "PURCHASE_EXECUTIVE")
	ok(t, a, "PUT", pre+"/admin/roles/"+pe+"/own", map[string]any{"resources": []string{"purchase.bill"}})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/roles/"+pe+"/own", map[string]any{"resources": []string{}}) })
	list := vikram.get(pre + "/purchase/bills?pageSize=200").S()
	if strings.Contains(list, ab) || !strings.Contains(list, vb) {
		t.Errorf("own-records list: admin's bill shown %v, own bill shown %v", strings.Contains(list, ab), strings.Contains(list, vb))
	}
	if st, _ := vikram.status("GET", pre+"/purchase/bills/"+ab, nil); st != http.StatusForbidden && st != http.StatusNotFound {
		t.Errorf("own-records user opening another user's bill: %d, want 403 or 404", st)
	}
	ok(t, a, "PUT", pre+"/admin/roles/"+pe+"/own", map[string]any{"resources": []string{}})

	// Cost visibility: with inventory.cost denied, Deepak sees quantities but no values.
	dk := userID(t, a, "SPJT", "deepak@spj.local")
	ok(t, a, "PUT", pre+"/admin/users/"+dk+"/overrides", map[string]any{"overrides": []map[string]string{
		{"resource": "inventory.cost", "action": "VIEW", "effect": "deny", "reason": "Regression test of cost visibility"}}})
	t.Cleanup(func() { a.do("PUT", pre+"/admin/users/"+dk+"/overrides", map[string]any{"overrides": []any{}}) })
	deepak := login(t, "deepak@spj.local")
	row := deepak.get(pre+"/inventory/stock").P("items").Find("id", item)
	if !row.Exists() {
		t.Fatal("the item is missing from the stock summary")
	}
	if val := row.P("value"); val.Exists() && val.S() != "" {
		t.Errorf("stock value shown without the cost right: %s", val.S())
	}
	if full := stockOf(t, a, "SPJT", item).P("value"); !full.Exists() || full.S() == "" {
		t.Error("stock value hidden from the admin")
	}
}

// totp computes an authenticator code for a step, as the server does (RFC 6238, SHA-1, 6 digits).
func totp(secret []byte, step int64) string {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(step))
	m := hmac.New(sha1.New, secret)
	m.Write(msg[:])
	s := m.Sum(nil)
	off := s[len(s)-1] & 0x0f
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(s[off:off+4])&0x7fffffff)%1_000_000)
}

func TestPR14_OptionalMFA(t *testing.T) {
	need(t)
	const email = "production@spj.local"
	c := login(t, email)
	if c.get("/me/mfa").P("required").S() == "true" {
		t.Error("MFA is required by default; #23 made sign-in password only unless a user turns MFA on")
	}
	setup := c.call("POST", "/me/mfa/setup", map[string]string{"password": demoPassword}, http.StatusOK)
	raw := strings.ReplaceAll(setup.P("secret").S(), " ", "")
	secret, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(raw)
	if err != nil {
		t.Fatalf("setup secret: %v", err)
	}
	step := time.Now().Unix() / 30
	en := c.call("POST", "/me/mfa/enable", map[string]string{"code": totp(secret, step-1)}, http.StatusOK)
	codes := en.P("recoveryCodes").Arr()
	if len(codes) == 0 {
		t.Fatal("no recovery codes")
	}
	t.Cleanup(func() {
		c2 := newClient(t, c.base)
		st, out := c2.do("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword})
		if st != http.StatusOK {
			return
		}
		ch := decode(t, out).P("challenge").S()
		c2.do("POST", "/auth/mfa/verify", map[string]string{"challenge": ch, "code": codes[len(codes)-1].S()})
		c2.do("POST", "/me/mfa/disable", map[string]string{"password": demoPassword, "code": codes[len(codes)-2].S()})
	})
	// Sign-in now asks for a second step; the password alone gives no session.
	n := newClient(t, c.base)
	ch := n.call("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword}, http.StatusOK)
	if ch.P("mfaRequired").S() != "true" || ch.P("challenge").S() == "" {
		t.Fatalf("sign-in with MFA on: %s", ch.S())
	}
	if st, _ := n.status("GET", "/me", nil); st != http.StatusUnauthorized {
		t.Errorf("session before the second step: %d, want 401", st)
	}
	// The code already used to turn MFA on cannot be used again.
	if st, code := n.status("POST", "/auth/mfa/verify", map[string]string{"challenge": ch.P("challenge").S(), "code": totp(secret, step-1)}); st != http.StatusUnauthorized {
		t.Errorf("reused code: %d %s, want 401", st, code)
	}
	n.call("POST", "/auth/mfa/verify", map[string]string{"challenge": ch.P("challenge").S(), "code": totp(secret, step+1)}, http.StatusOK)
	if st, _ := n.status("GET", "/me", nil); st != http.StatusOK {
		t.Errorf("session after the second step: %d, want 200", st)
	}
	// A recovery code works once.
	r := newClient(t, c.base)
	ch2 := r.call("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword}, http.StatusOK).P("challenge").S()
	r.call("POST", "/auth/mfa/verify", map[string]string{"challenge": ch2, "code": codes[0].S()}, http.StatusOK)
	r2 := newClient(t, c.base)
	ch3 := r2.call("POST", "/auth/login", map[string]string{"email": email, "password": demoPassword}, http.StatusOK).P("challenge").S()
	if st, _ := r2.status("POST", "/auth/mfa/verify", map[string]string{"challenge": ch3, "code": codes[0].S()}); st != http.StatusUnauthorized {
		t.Errorf("a recovery code used twice: %d, want 401", st)
	}
}
