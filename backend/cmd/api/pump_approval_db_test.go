//go:build !commononly

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPumpApprovalVersion is FP-19 on synthetic data. Approver A reads a pending variance at one
// version; B then saves a different variance and a salesman's shortage. A's approval from the
// version A reviewed is refused, writes no approval flag and no success audit; a fresh approval
// at the current version approves exactly what is pending then, and moves the version on. An
// approval with no version is refused; the entrant still cannot approve their own figures.
func TestPumpApprovalVersion(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	save := func(variance, shortage string) {
		t.Helper()
		body := map[string]any{"version": shiftVersion(t, w, f.base, sh),
			"readings":    []map[string]any{{"nozzleId": f.nozM, "closing": "105", "operator": "Synthetic salesman"}, {"nozzleId": f.nozD, "closing": "0", "operator": "Synthetic salesman"}},
			"allocations": []map[string]any{{"tankId": f.tankM, "litres": "105"}},
			"resolutions": []map[string]any{{"itemId": f.ms, "kind": "summary_sale", "litres": "100", "rate": "100", "reason": "Walk-in sales"},
				{"itemId": f.ms, "kind": "variance", "litres": variance, "reason": "Synthetic evaporation"}},
			"tenders": []map[string]any{{"mode": "cash", "amount": "10000", "salesman": "Synthetic salesman"}}, "countedCash": "10000"}
		if shortage != "" {
			body["cashLines"] = []map[string]any{{"kind": "shortage", "amount": shortage, "note": "Synthetic short", "employeeId": pumpSup(t, w)}}
		}
		w.must(200, "PUT", f.base+"/shifts/"+sh, body)
	}
	save("5", "")
	a := secondPumpUser(t, w)
	var seen struct{ Version int }
	_, b := a("GET", f.base+"/shifts/"+sh, nil)
	if err := json.Unmarshal(b, &seen); err != nil || seen.Version == 0 {
		t.Fatalf("A reads the shift: %s %v", b, err)
	}
	// B changes the figures after A's review: another variance and a shortage.
	save("7", "50")
	audits := func() int {
		return w.count(`SELECT count(*) FROM audit_log WHERE action = 'pump.shift_writeoffs_approved' AND entity_id = '` + sh + `'`)
	}
	approved := func() int {
		return w.count(`SELECT (SELECT count(*) FROM pump_resolutions WHERE shift_id = '` + sh + `' AND approved_by IS NOT NULL AND kind = 'variance') +
			(SELECT count(*) FROM pump_cash_lines WHERE shift_id = '` + sh + `' AND kind = 'shortage' AND approved_by IS NOT NULL)`)
	}
	if st, b := a("POST", f.base+"/shifts/"+sh+"/approve", map[string]any{"version": seen.Version}); st != 409 || !strings.Contains(string(b), "changed_meanwhile") {
		t.Fatalf("approval from the stale review: %d %s", st, b)
	}
	if st, b := a("POST", f.base+"/shifts/"+sh+"/approve", nil); st != 409 || !strings.Contains(string(b), "version_required") {
		t.Fatalf("approval with no version: %d %s", st, b)
	}
	if n, m := approved(), audits(); n != 0 || m != 0 {
		t.Fatalf("a refused approval wrote %d approvals and %d audits", n, m)
	}
	// B cannot approve B's own figures, even at the current version.
	cur := shiftVersion(t, w, f.base, sh)
	if st, b := w.call("POST", f.base+"/shifts/"+sh+"/approve", map[string]any{"version": cur}); st != 403 || !strings.Contains(string(b), "someone else approves it") {
		t.Fatalf("self approval: %d %s", st, b)
	}
	// A's fresh review approves exactly the 7 L variance and the ₹50 shortage, once.
	var out struct {
		Version     int
		Resolutions []struct{ Kind, Litres string }
	}
	st, b := a("POST", f.base+"/shifts/"+sh+"/approve", map[string]any{"version": cur})
	if st != 200 || json.Unmarshal(b, &out) != nil || out.Version != cur+1 {
		t.Fatalf("fresh approval: %d %s", st, b)
	}
	if n, m := approved(), audits(); n != 2 || m != 1 {
		t.Fatalf("fresh approval: %d approvals, %d audits", n, m)
	}
	if n := w.count(`SELECT count(*) FROM pump_resolutions WHERE shift_id = '` + sh + `' AND kind = 'variance' AND litres = 7 AND approved_by IS NOT NULL`); n != 1 {
		t.Fatal("the approved variance is not the 7 L one reviewed")
	}
	// The approval made earlier reads stale: approving again from before it is refused.
	if st, b := a("POST", f.base+"/shifts/"+sh+"/approve", map[string]any{"version": cur}); st != 409 {
		t.Fatalf("approval from before the last approval: %d %s", st, b)
	}
}
