package regression

// Organisation: company without head office or branch, then explicit mapping (#24, #25, #29),
// group menus (#26), the optional explicit head office and its safeguards (#33), and the
// observation on a Hindi head office reason (#33).

import (
	"net/http"
	"strings"
	"testing"
)

// typeID finds a business type's id in the group tree.
func typeID(t *testing.T, g J, code string) string {
	t.Helper()
	for _, c := range g.P("categories").Arr() {
		for _, s := range c.P("subCategories").Arr() {
			if ty := s.P("types").Find("code", code); ty.Exists() {
				return ty.P("id").S()
			}
		}
	}
	t.Fatalf("business type %s not found", code)
	return ""
}

func TestPR29_CompanyWithoutHeadOfficeThenExplicitMapping(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	grp := co("SPJT") + "/admin/group"
	g := a.get(grp + "/")
	wh := typeID(t, g, "WHOLESALE")
	code := unique("Q")[:6]
	id := a.call("POST", grp+"/companies", map[string]any{"code": code, "legalName": "Regression Org " + code + " Private Limited",
		"shortName": "Regression " + code, "fiscalYearStart": 4, "typeIds": []string{wh}, "primaryTypeId": wh}, http.StatusCreated).P("id").S()
	branches := a.get(grp + "/companies/" + id + "/branches")
	if n := branches.P("branches").Len(); n != 0 {
		t.Fatalf("a company made without a head office has %d branches, want 0", n)
	}
	// A location made at group level and mapped to the company becomes its branch, not its head office.
	lc := unique("L")[:4]
	a.call("POST", grp+"/locations", map[string]any{"code": lc, "name": "Regression depot " + lc,
		"address":    map[string]string{"line1": "5 Test Road", "city": "Ranchi", "state": "Jharkhand", "postalCode": "834001"},
		"companyIds": []string{id}}, http.StatusCreated)
	bl := a.get(grp + "/companies/" + id + "/branches").P("branches")
	if bl.Len() != 1 {
		t.Fatalf("branches after mapping one location: %d, want 1: %s", bl.Len(), clip([]byte(bl.S())))
	}
	if k := bl.Arr()[0].P("kind").S(); k == "head_office" {
		t.Error("mapping a location made it the head office")
	}
	if ho := a.get(grp + "/head-offices").S(); strings.Contains(ho, id) && strings.Contains(ho, lc) {
		t.Logf("head offices: %s", clip([]byte(ho)))
	}
	// A branch added to the company directly is not a head office either.
	b2 := a.call("POST", grp+"/companies/"+id+"/branches", map[string]any{"code": unique("M")[:4], "name": "Regression shop", "kind": "branch",
		"address": map[string]string{"line1": "6 Test Road", "city": "Patna", "state": "Bihar", "postalCode": "800001"}}, http.StatusCreated)
	if !b2.P("id").Exists() {
		t.Fatalf("adding a branch: %s", b2.S())
	}
	for _, b := range a.get(grp + "/companies/" + id + "/branches").P("branches").Arr() {
		if b.P("kind").S() == "head_office" {
			t.Errorf("branch %s became head office without a choice", b.P("code").S())
		}
	}
}

func TestPR33_ExplicitHeadOfficeSafeguards(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	grp := co("SPJT") + "/admin/group"
	wh := typeID(t, a.get(grp+"/"), "WHOLESALE")
	code := unique("H")[:6]
	id := a.call("POST", grp+"/companies", map[string]any{"code": code, "legalName": "Regression HO " + code + " Private Limited",
		"shortName": "Regression " + code, "fiscalYearStart": 4, "typeIds": []string{wh}, "primaryTypeId": wh}, http.StatusCreated).P("id").S()
	add := func(state, city string) string {
		return a.call("POST", grp+"/companies/"+id+"/branches", map[string]any{"code": unique("X")[:4], "name": "Regression " + city, "kind": "branch",
			"address": map[string]string{"line1": "7 Test Road", "city": city, "state": state, "postalCode": "834001"}}, http.StatusCreated).P("id").S()
	}
	b1, b2 := add("Jharkhand", "Ranchi"), add("Jharkhand", "Dhanbad")
	classify := func(b string, body map[string]any) (int, string) {
		return a.status("PUT", grp+"/companies/"+id+"/branches/"+b+"/classification", body)
	}
	// Only an administrator may designate.
	arjun := login(t, "arjun@spj.local")
	if st, _ := arjun.status("PUT", grp+"/companies/"+id+"/branches/"+b1+"/classification", map[string]any{"kind": "head_office"}); st != http.StatusForbidden {
		t.Errorf("a sales manager designating a head office: %d, want 403", st)
	}
	if st, code := classify(b1, map[string]any{"kind": "head_office", "reason": "Main office"}); st != http.StatusOK {
		t.Fatalf("making the first branch head office: %d %s", st, code)
	}
	// A second head office needs the current one named; nothing changes otherwise.
	st, ecode := classify(b2, map[string]any{"kind": "head_office"})
	if st != http.StatusConflict {
		t.Errorf("a second head office without naming the current one: %d %s, want 409", st, ecode)
	}
	if n := scalar[int64](t, dbPool(t), `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office'`, id); n != 1 {
		t.Errorf("head offices after the refused move: %d, want 1", n)
	}
	if st, code := classify(b2, map[string]any{"kind": "head_office", "replaceHeadOfficeId": b1, "reason": "Moved"}); st != http.StatusOK {
		t.Errorf("moving the head office: %d %s", st, code)
	}
	if st, code := classify(b2, map[string]any{"kind": "branch", "reason": "No head office now"}); st != http.StatusOK {
		t.Errorf("making the head office a branch: %d %s", st, code)
	}
	if n := scalar[int64](t, dbPool(t), `SELECT count(*) FROM branches WHERE company_id = $1 AND kind = 'head_office'`, id); n != 0 {
		t.Errorf("head offices after the change back: %d, want 0 (head office is optional)", n)
	}
	if n := scalar[int64](t, dbPool(t), `SELECT count(*) FROM audit_log WHERE entity_id = ANY($1) AND action = 'settings.branch_classification'`, []string{b1, b2}); n < 3 {
		t.Errorf("head office changes in the audit log: %d, want at least 3", n)
	}

	// Observation #33: the reason limit counts bytes, so a Hindi reason under 300 letters can be refused.
	hindi := strings.Repeat("मुख्य कार्यालय ", 10) // 150 letters, 420 bytes in UTF-8
	st, ecode = classify(b1, map[string]any{"kind": "head_office", "reason": strings.TrimSpace(hindi)})
	switch {
	case st == http.StatusUnprocessableEntity:
		t.Logf("OBSERVATION #33 REPRODUCED: a %d-letter Hindi reason (%d bytes) was refused as over 300 characters (%d %s)",
			len([]rune(strings.TrimSpace(hindi))), len(strings.TrimSpace(hindi)), st, ecode)
	case st == http.StatusOK:
		t.Logf("OBSERVATION #33 NOT REPRODUCED: the Hindi reason was accepted")
		classify(b1, map[string]any{"kind": "branch", "reason": "Undo the observation check"})
	default:
		t.Logf("OBSERVATION #33 INCONCLUSIVE: %d %s", st, ecode)
	}
}
