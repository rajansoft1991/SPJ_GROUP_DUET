package regression

import (
	"net/http"
	"strings"
	"testing"
)

// DUET-FIX 07 (Rajan, 26 Dec 2026): a GST return is one GSTIN's, its documents are the ones issued
// under that GSTIN as recorded when they were posted, and a voucher with no recorded GSTIN is never
// given to one by a guess: it holds the company's final files for the period. Each test makes a
// company of its own, so the demo companies' vouchers (their branches have no GSTIN) do not hold it.

// gstCompany makes a company with its current financial year started and returns its code.
func gstCompany(t *testing.T, a *client) string {
	t.Helper()
	grp := co("SPJT") + "/admin/group"
	wh := typeID(t, a.get(grp+"/"), "WHOLESALE")
	code := code4("Z")
	id := a.call("POST", grp+"/companies", map[string]any{"code": code, "legalName": "Regression GST " + code + " Private Limited",
		"shortName": "Regression GST " + code, "fiscalYearStart": 4, "typeIds": []string{wh}, "primaryTypeId": wh}, http.StatusCreated).P("id").S()
	env.ids.company[code] = id
	fy := a.get(co(code) + "/finance/years").P("canStart").Arr()[0].P("fiscalYear").S()
	a.call("POST", co(code)+"/finance/years/start", map[string]any{"fiscalYear": fy}, http.StatusCreated)
	return code
}

// gstBranch adds a branch in a state, with a GSTIN or none.
func gstBranch(t *testing.T, a *client, company, city, state, pin, gst string) string {
	t.Helper()
	body := map[string]any{"code": code4("Y"), "name": "Regression " + city, "kind": "branch",
		"address": map[string]string{"line1": "1 Test Road", "city": city, "state": state, "postalCode": pin}}
	if gst != "" {
		body["gstin"] = gst
	}
	return a.call("POST", co("SPJT")+"/admin/group/companies/"+env.ids.company[company]+"/branches", body, http.StatusCreated).P("id").S()
}

// gstSale posts one B2B invoice at a branch and returns its number.
func gstSale(t *testing.T, a *client, company, branch, state string) string {
	t.Helper()
	item := mkItem(t, a, company, unique("G"), "7306", "NOS", "1000", "600", "18")
	inv := mkInvoice(t, a, company, branch, mkCustomer(t, a, company, state), line{item, "7306", "NOS", "1", "1000", "18"})
	approve(t, a, co(company)+"/sales/invoices/"+inv)
	return a.get(co(company) + "/sales/invoices/" + inv).P("number").S()
}

// gstPreview is the GST returns page for a GSTIN this month. The tests read the page rather than
// download files where they can: downloads count toward the user's export pause (20 in ten minutes),
// which later tests of the suite would meet.
func gstPreview(a *client, company, gst string) string {
	return a.get(co(company) + "/reports/gst/?gstin=" + gst + "&month=" + monthOf(today())).S()
}

func gstJSON(a *client, company, gst string) (int, string) {
	st, body, _ := a.raw("GET", co(company)+"/reports/gst/export?return=gstr1&format=json&gstin="+gst+"&month="+monthOf(today()), nil)
	return st, string(body)
}

// One GSTIN in a state, and a voucher of that state with no GSTIN: it is not given to the one GSTIN.
// The preview lists it and the final file waits.
func TestDUETFIX07_SingleGSTINMissingVoucher(t *testing.T) {
	need(t)
	if baselineAPI() {
		return // an older API has one return per state and no attribution hold
	}
	a := login(t, "admin@spj.local")
	c := gstCompany(t, a)
	g := gstin("24")
	gstSale(t, a, c, gstBranch(t, a, c, "Surat", "Gujarat", "395003", g), "24")
	if rep := a.get(co(c) + "/reports/gst/?gstin=" + g + "&month=" + monthOf(today())); rep.P("final").S() != "true" {
		t.Fatalf("preview before the voucher with no GSTIN: %s", clip([]byte(rep.S())))
	}
	blank := gstSale(t, a, c, gstBranch(t, a, c, "Rajkot", "Gujarat", "360001", ""), "24")
	rep := a.get(co(c) + "/reports/gst/?gstin=" + g + "&month=" + monthOf(today()))
	if rep.P("final").S() != "false" || !strings.Contains(rep.P("exceptions").S(), blank) {
		t.Fatalf("preview with a voucher of no GSTIN: %s", clip([]byte(rep.S())))
	}
	if st, body := gstJSON(a, c, g); st != http.StatusConflict || !strings.Contains(body, "attribution_exceptions") {
		t.Fatalf("GSTR-1 JSON with a voucher of no GSTIN: %d %s", st, clip([]byte(body)))
	}
}

// A branch moves to a new GSTIN and its old GSTIN goes to another branch: the old invoice stays in
// the return of the GSTIN recorded when it was posted.
func TestDUETFIX07_BranchGSTINChange(t *testing.T) {
	need(t)
	if baselineAPI() {
		return // an older API has one return per state
	}
	a := login(t, "admin@spj.local")
	c := gstCompany(t, a)
	g1, g2 := gstin("24"), gstin("24")
	x := gstBranch(t, a, c, "Surat", "Gujarat", "395003", g1)
	old := gstSale(t, a, c, x, "24")
	b := a.get(co(c)+"/admin/branches").P("branches").Find("id", x)
	a.call("PUT", co(c)+"/admin/branches/"+x, map[string]any{"name": b.P("name").S(), "kind": "branch",
		"address": map[string]string{"line1": "1 Test Road", "city": "Surat", "state": "Gujarat", "postalCode": "395003"}, "gstin": g2}, http.StatusNoContent)
	gstBranch(t, a, c, "Vadodara", "Gujarat", "390001", g1)
	if body := gstPreview(a, c, g1); !strings.Contains(body, old) || !strings.Contains(body, `"final":true`) {
		t.Fatalf("return of the recorded GSTIN after the branch moved: %s", clip([]byte(body)))
	}
	if body := gstPreview(a, c, g2); strings.Contains(body, old) {
		t.Fatalf("return of the branch's new GSTIN: %s", clip([]byte(body)))
	}
}
