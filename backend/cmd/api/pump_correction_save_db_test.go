//go:build !commononly

package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// TestPumpCorrectionSaveGuard is FP-28 on this branch's own base: the shift in correction tells the
// screen that its correction save is not supported here and why, and names the rows a correction
// would change (the invoice of each summary sale, the receipt of each tender, each cash line). A save
// carrying a correction is refused as amend_pending with nothing changed; an open shift refuses a
// correction outright.
func TestPumpCorrectionSaveGuard(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	if st, b := w.call("PUT", f.base+"/shifts/"+sh, map[string]any{"version": shiftVersion(t, w, f.base, sh),
		"corrections": map[string]any{"requestKey": "synthetic", "reason": "x", "countedCash": "1"}}); st != 422 || !strings.Contains(string(b), "not_in_correction") {
		t.Fatalf("a correction on an open shift: %d %s", st, b)
	}
	f.sell(t, sh, "10", "0", 10, 0)
	type view struct {
		Version        int
		Round          int `json:"correctionRound"`
		CorrectionSave struct {
			Supported bool
			Reason    string
		}
		Resolutions []struct{ InvoiceID *string }
		Tenders     []struct{ ReceiptID *string }
	}
	var closed view
	json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh, nil), &closed)
	if closed.CorrectionSave.Reason != "" || closed.CorrectionSave.Supported {
		t.Fatalf("a closed shift offers no correction save: %+v", closed.CorrectionSave)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Meter slip read wrong"})
	var v view
	json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh, nil), &v)
	if v.CorrectionSave.Supported || !strings.Contains(v.CorrectionSave.Reason, "C-AMEND-1") {
		t.Fatalf("the guard: %+v", v.CorrectionSave)
	}
	if len(v.Resolutions) == 0 || v.Resolutions[0].InvoiceID == nil || len(v.Tenders) == 0 || v.Tenders[0].ReceiptID == nil {
		t.Fatalf("the rows a correction names: %+v %+v", v.Resolutions, v.Tenders)
	}
	var before string
	if err := w.pool.QueryRow(t.Context(), `SELECT (SELECT string_agg(total::text || ':' || version, ',') FROM sales_invoices WHERE company_id = $1) || '|' ||
		(SELECT version FROM pump_shifts WHERE id = $2)::text`, w.co, sh).Scan(&before); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"version": v.Version, "corrections": map[string]any{"requestKey": "8f3b2d4e-0000-4000-8000-000000000001", "reason": "Meter slip corrected",
		"summarySales": []map[string]any{{"invoiceId": *v.Resolutions[0].InvoiceID, "litres": "15", "rate": "100"}},
		"receipts":     []map[string]any{{"receiptId": *v.Tenders[0].ReceiptID, "amount": "1500"}}}}
	// FP-31: a correction names the version and the correction round it was opened at; either one
	// moved is refused before anything else, with nothing changed.
	for _, c := range []struct {
		what    string
		version int
		round   any
	}{{"no round", v.Version, nil}, {"another round", v.Version, v.Round + 1}, {"an older version", v.Version - 1, v.Round}} {
		stale := map[string]any{"version": c.version, "corrections": body["corrections"]}
		if c.round != nil {
			stale["correctionRound"] = c.round
		}
		if st, b := w.call("PUT", f.base+"/shifts/"+sh, stale); st != 409 || !strings.Contains(string(b), "changed_meanwhile") {
			t.Fatalf("a correction with %s: %d %s", c.what, st, b)
		}
	}
	body["correctionRound"] = v.Round
	if st, b := w.call("PUT", f.base+"/shifts/"+sh, body); st != 409 || !strings.Contains(string(b), "amend_pending") {
		t.Fatalf("a correction save here: %d %s", st, b)
	}
	var after string
	if err := w.pool.QueryRow(t.Context(), `SELECT (SELECT string_agg(total::text || ':' || version, ',') FROM sales_invoices WHERE company_id = $1) || '|' ||
		(SELECT version FROM pump_shifts WHERE id = $2)::text`, w.co, sh).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Fatalf("the refused save changed something: %s vs %s", before, after)
	}
	// FP-34: what became of a save is asked by its exact key. On this branch no correction can have
	// been saved: not found, with the shift's version and round to compare with.
	var st struct {
		Found   bool
		Version int
		Round   int `json:"correctionRound"`
	}
	json.Unmarshal(w.must(200, "GET", f.base+"/shifts/"+sh+"/correction-status?requestKey=8f3b2d4e-0000-4000-8000-000000000001", nil), &st)
	if st.Found || st.Version != v.Version || st.Round != v.Round {
		t.Fatalf("correction status: %+v (shift version %d round %d)", st, v.Version, v.Round)
	}
	if code, b := w.call("GET", f.base+"/shifts/"+sh+"/correction-status?requestKey=not-a-key", nil); code != 422 {
		t.Fatalf("a malformed key: %d %s", code, b)
	}
	// FP-35: the release settles it under the shift's lock. A version the shift is not at yet is
	// refused; at the same version the shift moves on by one with an audit row, and the save that was
	// sent at the old version is then refused by the version check; an older version changes nothing.
	rel := func(version int) (int, []byte) {
		return w.call("POST", f.base+"/shifts/"+sh+"/correction-release", map[string]any{"requestKey": "8f3b2d4e-0000-4000-8000-000000000001", "version": version})
	}
	if code, b := rel(v.Version + 1); code != 409 {
		t.Fatalf("a release ahead of the shift: %d %s", code, b)
	}
	code, b := rel(v.Version)
	var released struct {
		Found    bool
		Released bool
		Version  int
	}
	json.Unmarshal(b, &released)
	if code != 200 || released.Found || !released.Released || released.Version != v.Version+1 {
		t.Fatalf("the release: %d %s", code, b)
	}
	if got := shiftVersion(t, w, f.base, sh); got != v.Version+1 {
		t.Fatalf("shift version after release: %d", got)
	}
	var audits int
	if err := w.pool.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE action = 'pump.correction_released' AND entity_id = $1`, sh).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("release audit rows: %d %v", audits, err)
	}
	if st, b := w.call("PUT", f.base+"/shifts/"+sh, body); st != 409 || !strings.Contains(string(b), "changed_meanwhile") {
		t.Fatalf("the released save arriving late: %d %s", st, b)
	}
	code, b = rel(v.Version)
	released.Released = false
	json.Unmarshal(b, &released)
	if code != 200 || released.Released || shiftVersion(t, w, f.base, sh) != v.Version+1 {
		t.Fatalf("a second release: %d %s", code, b)
	}
	if code, b := w.call("POST", f.base+"/shifts/"+sh+"/correction-release", map[string]any{"requestKey": "8f3b2d4e-0000-4000-8000-000000000001"}); code != 422 {
		t.Fatalf("a release without its version: %d %s", code, b)
	}
}
