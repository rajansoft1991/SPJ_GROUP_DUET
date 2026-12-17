package regression

// HR, attendance, leave and payroll: PRs #8, #15, #20 (HR imports, PF/ESI files) and #23 (date of birth).

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// newBranch adds a branch with a synthetic GSTIN to a demo company.
func newBranch(t *testing.T, c *client, company, state, stateCode, city string) string {
	t.Helper()
	// Four characters: a longer branch code makes counter sale numbers too long for the e-invoice
	// portal (see the observation in docs/REGRESSION_MATRIX.md).
	return newBranchN(t, c, company, state, stateCode, city, 4)
}

// newBranchN adds a branch whose code has n characters, trying another code if one is taken.
// A 4-character code comes from code4, which no other call in the run repeats.
func newBranchN(t *testing.T, c *client, company, state, stateCode, city string, n int) string {
	t.Helper()
	pin := map[string]string{"27": "400001", "20": "834001", "10": "800001"}[stateCode]
	for try := 0; ; try++ {
		code := unique("B")[:n]
		if n == 4 {
			code = code4("B")
		}
		body := map[string]any{"code": code, "name": "Regression " + city + " " + code, "kind": "branch",
			"address": map[string]string{"line1": "1 Test Road", "city": city, "state": state, "postalCode": pin}, "gstin": gstin(stateCode)}
		if try < 5 {
			if st, _ := c.status("POST", co(company)+"/admin/branches", body); st != http.StatusCreated {
				continue
			}
			return c.get(co(company)+"/admin/branches").P("branches").Find("code", code).P("id").S()
		}
		return c.call("POST", co(company)+"/admin/branches", body, http.StatusCreated).P("id").S()
	}
}

// mkEmployee adds an employee; with ids true it gets a synthetic UAN and ESI IP number.
func mkEmployee(t *testing.T, c *client, company, branch, basic, hra, special string, ids bool) string {
	t.Helper()
	code := unique("E")
	uan, ip := "", ""
	if ids {
		n := time.Now().UnixNano()
		uan, ip = fmt.Sprintf("9%011d", n%100000000000), fmt.Sprintf("8%09d", n%1000000000)
	}
	return c.call("POST", co(company)+"/hr/employees", map[string]any{"code": code, "name": "Regression employee " + code, "branchId": branch,
		"designation": "Clerk", "department": "Accounts", "joiningDate": "2026-04-01", "birthDate": "1990-08-15", "uan": uan, "esiNo": ip,
		"salary": map[string]any{"basic": basic, "hra": hra, "special": special, "pf": true, "esi": true, "pt": true, "taxRegime": "new"},
	}, http.StatusCreated).P("id").S()
}

func TestPR08_HRAttendanceLeavePayroll(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	jh := newBranch(t, a, "SPJT", "Jharkhand", "20", "Ranchi")
	bh := newBranch(t, a, "SPJT", "Bihar", "10", "Patna")
	ej := mkEmployee(t, a, "SPJT", jh, "25000", "10000", "5000", true)
	eb := mkEmployee(t, a, "SPJT", bh, "25000", "10000", "5000", false)
	small := mkEmployee(t, a, "SPJT", jh, "12000", "4000", "2000", true)
	rich := mkEmployee(t, a, "SPJT", jh, "300000", "100000", "100000", true)
	emp := a.get(pre + "/hr/employees/" + ej)
	if !strings.Contains(emp.S(), "1990-08-15") {
		t.Errorf("the date of birth did not come back (#23): %s", clip([]byte(emp.S())))
	}
	// Attendance and leave.
	ok(t, a, "PUT", pre+"/hr/attendance", map[string]any{"date": today(), "marks": []map[string]string{{"employeeId": ej, "status": "present"}}})
	lt := a.call("POST", pre+"/hr/leave/types", map[string]any{"code": unique("LT")[:6], "name": "Regression leave", "annualQuota": "12", "paid": true}, http.StatusOK).P("id").S()
	lv := a.call("POST", pre+"/hr/leave", map[string]any{"employeeId": eb, "typeId": lt, "fromDate": today(), "toDate": today(), "reason": "Family function"}, http.StatusCreated).P("id").S()
	ok(t, a, "POST", pre+"/hr/leave/"+lv+"/approve", map[string]any{"note": "Approved"})

	// Payroll for this month at the Jharkhand and Bihar branches (#15: state PT slabs).
	month := monthOf(today())
	run := func(branch string) string {
		id := a.call("POST", pre+"/payroll/runs", map[string]any{"branchId": branch, "month": month, "payDate": today()}, http.StatusCreated).P("id").S()
		approve(t, a, pre+"/payroll/runs/"+id)
		return id
	}
	rj, rb := run(jh), run(bh)
	slip := func(runID, empID string) J { return a.get(pre + "/payroll/payslips/" + runID + "/" + empID) }
	sj := slip(rj, ej)
	t.Logf("Jharkhand payslip: %s", clip([]byte(sj.S())))
	// Gross 40,000 a month is 4.8 lakh a year: Jharkhand 1,200 a year, 100 a month; Bihar 1,000 a year.
	if pt := findMoney(sj, "pt", "professionalTax"); pt != 100 {
		t.Errorf("Jharkhand professional tax: %.2f, want 100.00", pt)
	}
	if pf := findMoney(sj, "pf", "pfEmployee"); pf != 1800 {
		t.Errorf("PF on basic 25,000 (ceiling 15,000): %.2f, want 1800.00", pf)
	}
	// #15: TDS from the income-tax slabs (new regime). The year's salary is what was paid so far plus
	// this month and the months left (no earlier run here): at 5 lakh a month that is well over the
	// rebate limit and tax is due; at 40,000 a month it is inside the rebate and none is.
	sr := slip(rj, rich)
	if tds := sr.P("payslip.tds").F(); tds <= 0 || !sr.P("payslip.taxCalc").Exists() {
		t.Errorf("TDS at 5,00,000 a month: %.2f, want more than 0; tds %s taxCalc %s", tds, sr.P("payslip.tds").S(), sr.P("payslip.taxCalc").S())
	}
	if tds := sj.P("payslip.tds"); !tds.Exists() || tds.F() != 0 {
		t.Errorf("TDS at 40,000 a month: %s, want 0", tds.S())
	}
	sb := slip(rb, eb)
	if pt := findMoney(sb, "pt", "professionalTax"); pt < 83 || pt > 84 {
		t.Errorf("Bihar professional tax: %.2f, want about 83.33", pt)
	}
	// ESI applies at gross 18,000 (limit 21,000): 0.75%.
	if esi := findMoney(slip(rj, small), "esi", "esiEmployee"); esi != 135 {
		t.Errorf("ESI on gross 18,000: %.2f, want 135.00", esi)
	}
	// PF (ECR) and ESI files (#20).
	for _, f := range []string{"ecr", "esi", "export"} {
		if st, body, _ := a.raw("GET", pre+"/payroll/runs/"+rj+"/"+f, nil); st != http.StatusOK || len(body) == 0 {
			t.Errorf("payroll %s file: %d", f, st)
		}
	}
	// A PF member without a UAN stops the ECR file; a run with no ESI member has no ESI file.
	if st, code := a.status("GET", pre+"/payroll/runs/"+rb+"/ecr", nil); st != http.StatusConflict || code != "missing_uan" {
		t.Errorf("ECR with a missing UAN: %d %s, want 409 missing_uan", st, code)
	}
	if st, code := a.status("GET", pre+"/payroll/runs/"+rb+"/esi", nil); st != http.StatusConflict || code != "no_members" {
		t.Errorf("ESI file with no ESI member: %d %s, want 409 no_members", st, code)
	}
	// Employee and attendance import (#20).
	code := unique("EI")
	_, tpl, _ := a.raw("GET", pre+"/hr/employees/import/template", nil)
	t.Logf("employee import template: %s", clip(tpl))
	a.call("POST", pre+"/hr/employees/import", map[string]any{"csv": strings.SplitN(string(tpl), "\n", 2)[0] + "\n" +
		code + ",Imported worker," + demoCode("SPJT", "HO") + ",Clerk,Stores,,,01-04-2026,,01-01-1992,,,,,,,15000,5000,0,Yes,Yes,Yes,New,\n", "commit": true}, http.StatusOK)
	if !strings.Contains(a.get(pre+"/hr/employees?search="+code).S(), code) {
		t.Error("the imported employee is missing")
	}
}

// findMoney looks for the first of the field names anywhere in a payslip and returns its value.
func findMoney(j J, names ...string) float64 {
	var walk func(v any) (float64, bool)
	walk = func(v any) (float64, bool) {
		switch x := v.(type) {
		case map[string]any:
			for _, n := range names {
				if val, ok := x[n]; ok {
					if f := (J{val}).F(); f != 0 || (J{val}).S() == "0.00" {
						return f, true
					}
				}
			}
			for _, val := range x {
				if f, ok := walk(val); ok {
					return f, true
				}
			}
		case []any:
			for _, val := range x {
				if f, ok := walk(val); ok {
					return f, true
				}
			}
		}
		return 0, false
	}
	f, _ := walk(j.v)
	return f
}
