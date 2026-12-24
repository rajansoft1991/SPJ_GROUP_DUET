package masters_test

// PARTY-01 database tests: the group Party identity. Real handlers, PostgreSQL with every migration
// applied (TEST_DATABASE_URL, skipped without it). Synthetic PANs and GSTINs only (valid shape and
// check character, made up for tests).

import (
	"net/http"
	"testing"
)

const (
	panS    = "AABCS1234F"
	gstinS1 = "20AABCS1234F1Z5" // Jharkhand
	gstinS2 = "10AABCS1234F1Z6" // Bihar
	panR    = "AAPFR5678K"
	gstinR  = "20AAPFR5678K1ZN"
)

func parties(out map[string]any) []map[string]any {
	list, _ := out["parties"].([]any)
	var res []map[string]any
	for _, e := range list {
		res = append(res, e.(map[string]any))
	}
	return res
}

func partyWorld(t *testing.T) *world {
	w := newWorld(t)
	w.um01Roles("pty", "master.party")
	appr := w.role(w.gA, "PTYAPPR", "master.party:VIEW", "master.party:APPROVE")
	w.user("ptyApprover", appr, "group")
	return w
}

// One party per PAN; a GSTIN needs and carries the PAN, with a valid check character; an
// unregistered party needs neither; never merged by name; group edit right; group B isolated.
func TestPartyIdentity(t *testing.T) {
	w := partyWorld(t)
	base := func(extra map[string]any) map[string]any {
		b := map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
			"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}}
		for k, v := range extra {
			b[k] = v
		}
		return b
	}
	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{base(map[string]any{"legalName": "S"}), "legalName"},
		{base(map[string]any{"pan": "ABCDE12345"}), "pan"},
		{base(map[string]any{"pan": "AABXS1234F"}), "pan"},                                                                            // 4th letter not a holder type
		{base(map[string]any{"pan": ""}), "gstins.0.gstin"},                                                                           // GSTIN without PAN
		{base(map[string]any{"pan": panR}), "gstins.0.gstin"},                                                                         // GSTIN of another PAN
		{base(map[string]any{"gstins": []map[string]any{{"gstin": "20AABCS1234F1Z4", "validFrom": "2019-04-01"}}}), "gstins.0.gstin"}, // check character
		{base(map[string]any{"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2016-01-01"}}}), "gstins.0.validFrom"},       // before GST
		{base(map[string]any{"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2099-01-01"}}}), "gstins.0.validFrom"},       // future
		{base(map[string]any{"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}, {"gstin": gstinS1, "validFrom": "2019-04-01"}}}), "gstins.1.gstin"},
	} {
		if st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	if st, _ := w.call("ptyCompanyEditor", http.MethodPost, w.a1, "/masters/parties", base(nil)); st != http.StatusForbidden {
		t.Fatalf("company-level editor: %d", st)
	}
	st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", base(nil))
	if st != http.StatusCreated || out["code"] != "PTY00001" {
		t.Fatalf("create: %d %v", st, out)
	}
	id := out["id"].(string)

	// Same PAN again, even with another GSTIN and name: refused, pointing at the party.
	if st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", base(map[string]any{"legalName": "Shiva Steel Bihar",
		"gstins": []map[string]any{{"gstin": gstinS2, "validFrom": "2020-01-01"}}})); st != http.StatusUnprocessableEntity || fieldOf(out, "pan") == "" {
		t.Fatalf("same PAN: %d %v", st, out)
	}
	// Same name, no PAN: allowed (never merged by name); unregistered party with neither.
	if st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Shiva Steel Private Limited"}); st != http.StatusCreated || out["code"] != "PTY00002" {
		t.Fatalf("same name unregistered: %d %v", st, out)
	}

	// Seen from A2 with its registration; found by GSTIN or PAN; group B sees nothing.
	st, out = w.call("ptyViewer", http.MethodGet, w.a2, "/masters/parties?q="+gstinS1, nil)
	if st != http.StatusOK || len(parties(out)) != 1 {
		t.Fatalf("by GSTIN: %d %v", st, out)
	}
	p := parties(out)[0]
	g := p["gstins"].([]any)[0].(map[string]any)
	if p["approval"] != "pending" || g["stateCode"] != "20" || g["validFrom"] != "2019-04-01" || g["cancelledFrom"] != nil {
		t.Fatalf("stored: %v", p)
	}
	if _, out := w.call("ptyViewer", http.MethodGet, w.a2, "/masters/parties?q="+panS, nil); len(parties(out)) != 1 {
		t.Fatalf("by PAN: %v", out)
	}
	if st, out := w.call("ptyOther", http.MethodGet, w.b1, "/masters/parties", nil); st != http.StatusOK || len(parties(out)) != 0 {
		t.Fatalf("group B: %d %v", st, out)
	}
	if st, _ := w.call("ptyOther", http.MethodPut, w.b1, "/masters/parties/"+id, map[string]any{"legalName": "Taken", "version": 1}); st != http.StatusNotFound {
		t.Fatalf("group B change: %d", st)
	}

	// Second registration of the same PAN in Bihar; the PAN is then fixed.
	st, out = w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/gstins", map[string]any{"gstin": gstinS2, "validFrom": "2020-01-01", "version": 1})
	if st != http.StatusCreated || len(out["gstins"].([]any)) != 2 {
		t.Fatalf("second GSTIN: %d %v", st, out)
	}
	v := int(out["version"].(float64))
	if st, out := w.call("ptyEditor", http.MethodPut, w.a1, "/masters/parties/"+id, map[string]any{"pan": panR, "version": v}); st != http.StatusUnprocessableEntity || fieldOf(out, "pan") == "" {
		t.Fatalf("PAN change with GSTINs: %d %v", st, out)
	}
	// Another party cannot take the GSTIN.
	_, out = w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Ram Traders", "pan": panR})
	ram := out["id"].(string)
	if st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+ram+"/gstins", map[string]any{"gstin": gstinS1, "validFrom": "2020-01-01", "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "gstin") == "" {
		t.Fatalf("foreign GSTIN: %d %v", st, out)
	}
	if st, out := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+ram+"/gstins", map[string]any{"gstin": gstinR, "validFrom": "2021-07-01", "version": 1}); st != http.StatusCreated {
		t.Fatalf("own GSTIN: %d %v", st, out)
	}
}

// A registration's cancellation date is recorded once and never rewritten; a wrong registration is
// made inactive. A separate master approver approves; any change to the legal name, PAN or a
// registration sends the party back; the submitter never approves.
func TestPartyGSTHistoryAndApproval(t *testing.T) {
	w := partyWorld(t)
	both := w.role(w.gA, "PTYBOTH", "master.party:VIEW", "master.party:CREATE", "master.party:EDIT", "master.party:APPROVE")
	w.user("ptyMakerChecker", both, "group")
	_, out := w.call("ptyMakerChecker", http.MethodPost, w.a1, "/masters/parties", map[string]any{"legalName": "Shiva Steel Private Limited", "pan": panS,
		"gstins": []map[string]any{{"gstin": gstinS1, "validFrom": "2019-04-01"}}})
	id := out["id"].(string)
	if st, _ := w.call("ptyMakerChecker", http.MethodPost, w.a1, "/masters/parties/"+id+"/approve", map[string]any{"version": 1}); st != http.StatusForbidden {
		t.Fatalf("own approve: %d", st)
	}
	if st, _ := w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/approve", map[string]any{"version": 1}); st != http.StatusForbidden {
		t.Fatalf("editor approve: %d", st)
	}
	st, out := w.call("ptyApprover", http.MethodPost, w.a1, "/masters/parties/"+id+"/approve", map[string]any{"version": 1})
	if st != http.StatusOK || out["approval"] != "approved" || out["approvedBy"] == nil {
		t.Fatalf("approve: %d %v", st, out)
	}
	v := int(out["version"].(float64))
	gid := out["gstins"].([]any)[0].(map[string]any)["id"].(string)

	// A trade name change keeps it approved.
	st, out = w.call("ptyEditor", http.MethodPut, w.a1, "/masters/parties/"+id, map[string]any{"tradeName": "Shiva Steels", "version": v})
	if st != http.StatusOK || out["approval"] != "approved" {
		t.Fatalf("trade name: %d %v", st, out)
	}
	v = int(out["version"].(float64))
	// Cancellation: before valid-from refused; recorded; never rewritten.
	upath := "/masters/parties/" + id + "/gstins/" + gid
	if st, out := w.call("ptyEditor", http.MethodPut, w.a1, upath, map[string]any{"cancelledFrom": "2019-01-01", "version": v}); st != http.StatusUnprocessableEntity || fieldOf(out, "cancelledFrom") == "" {
		t.Fatalf("cancel before start: %d %v", st, out)
	}
	st, out = w.call("ptyEditor", http.MethodPut, w.a1, upath, map[string]any{"cancelledFrom": "2024-03-31", "version": v})
	if st != http.StatusOK || out["approval"] != "pending" || out["gstins"].([]any)[0].(map[string]any)["cancelledFrom"] != "2024-03-31" {
		t.Fatalf("cancel: %d %v", st, out)
	}
	v = int(out["version"].(float64))
	if st, out := w.call("ptyEditor", http.MethodPut, w.a1, upath, map[string]any{"cancelledFrom": "2024-06-30", "version": v}); st != http.StatusUnprocessableEntity || fieldOf(out, "cancelledFrom") == "" {
		t.Fatalf("rewrite cancel: %d %v", st, out)
	}
	// Reject with a reason; the editor sends it again; approved again.
	st, out = w.call("ptyApprover", http.MethodPost, w.a1, "/masters/parties/"+id+"/reject", map[string]any{"reason": "Attach the cancellation order", "version": v})
	if st != http.StatusOK || out["rejectionReason"] != "Attach the cancellation order" {
		t.Fatalf("reject: %d %v", st, out)
	}
	st, out = w.call("ptyEditor", http.MethodPost, w.a1, "/masters/parties/"+id+"/submit", map[string]any{"version": int(out["version"].(float64))})
	if st != http.StatusOK || out["approval"] != "pending" || out["submittedByYou"] != true {
		t.Fatalf("submit: %d %v", st, out)
	}
	if st, out := w.call("ptyMakerChecker", http.MethodPost, w.a1, "/masters/parties/"+id+"/approve", map[string]any{"version": int(out["version"].(float64))}); st != http.StatusOK {
		t.Fatalf("approve by the original maker, now not the submitter: %d %v", st, out)
	}
	// The database never rewrites a registration's dates.
	if _, err := w.pool.Exec(t.Context(), `UPDATE party_gstins SET valid_from = '2018-01-01' WHERE id = $1`, gid); err == nil {
		t.Fatal("database rewrote valid_from")
	}

	_, out = w.call("ptyViewer", http.MethodGet, w.a1, "/masters/parties/"+id+"/history", nil)
	seen := map[string]int{}
	for _, h := range out["history"].([]any) {
		seen[h.(map[string]any)["action"].(string)]++
	}
	if seen["master.party_created"] != 1 || seen["master.party_approved"] != 2 || seen["master.party_rejected"] != 1 || seen["master.party_gstin_changed"] != 1 {
		t.Fatalf("history: %v", seen)
	}
}
