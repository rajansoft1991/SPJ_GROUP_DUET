package regression

// Organisation: company without head office or branch, then explicit mapping (#24, #25, #29),
// group menus (#26), the optional explicit head office and its safeguards (#33), and a Hindi
// head-office reason counted in characters (#33).

import (
	"net/http"
	"os"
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
	code := code4("Q")
	id := a.call("POST", grp+"/companies", map[string]any{"code": code, "legalName": "Regression Org " + code + " Private Limited",
		"shortName": "Regression " + code, "fiscalYearStart": 4, "typeIds": []string{wh}, "primaryTypeId": wh}, http.StatusCreated).P("id").S()
	branches := a.get(grp + "/companies/" + id + "/branches")
	if n := branches.P("branches").Len(); n != 0 {
		t.Fatalf("a company made without a head office has %d branches, want 0", n)
	}
	// A location made at group level and mapped to the company becomes its branch, not its head office.
	lc := code4("L")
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
	b2 := a.call("POST", grp+"/companies/"+id+"/branches", map[string]any{"code": code4("M"), "name": "Regression shop", "kind": "branch",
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
	code := code4("H")
	id := a.call("POST", grp+"/companies", map[string]any{"code": code, "legalName": "Regression HO " + code + " Private Limited",
		"shortName": "Regression " + code, "fiscalYearStart": 4, "typeIds": []string{wh}, "primaryTypeId": wh}, http.StatusCreated).P("id").S()
	add := func(state, city string) string {
		return a.call("POST", grp+"/companies/"+id+"/branches", map[string]any{"code": code4("X"), "name": "Regression " + city, "kind": "branch",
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

	// A Hindi reason under 300 characters is accepted even when its UTF-8 bytes exceed 300.
	// The same suite also runs against the pre-B02 baseline, which still counts bytes.
	hindi := strings.TrimSpace(strings.Repeat("मुख्य कार्यालय ", 10)) // 149 letters, over 300 bytes
	if n := len([]rune(hindi)); n > 300 || len(hindi) <= 300 {
		t.Fatalf("Hindi fixture: %d letters, %d bytes", n, len(hindi))
	}
	st, ecode = classify(b1, map[string]any{"kind": "head_office", "reason": hindi})
	if reasonCountedInCharacters(t) {
		if st != http.StatusOK {
			t.Errorf("a %d-letter Hindi reason (%d bytes): %d %s, want 200", len([]rune(hindi)), len(hindi), st, ecode)
		} else if st, ecode := classify(b1, map[string]any{"kind": "branch", "reason": "Undo the Hindi reason check"}); st != http.StatusOK {
			t.Errorf("undoing the Hindi head office check: %d %s", st, ecode)
		}
		tooLong := strings.Repeat("क", 301)
		if st, ecode := classify(b1, map[string]any{"kind": "head_office", "reason": tooLong}); st != http.StatusUnprocessableEntity {
			t.Errorf("a 301-letter Hindi reason: %d %s, want 422", st, ecode)
		}
	} else {
		switch {
		case st == http.StatusUnprocessableEntity:
			t.Logf("OBSERVATION #33 REPRODUCED: a %d-letter Hindi reason (%d bytes) was refused as over 300 characters (%d %s)",
				len([]rune(hindi)), len(hindi), st, ecode)
		case st == http.StatusOK:
			t.Logf("OBSERVATION #33 NOT REPRODUCED: the Hindi reason was accepted")
			classify(b1, map[string]any{"kind": "branch", "reason": "Undo the observation check"})
		default:
			t.Logf("OBSERVATION #33 INCONCLUSIVE: %d %s", st, ecode)
		}
	}
}

// reasonCountedInCharacters reports whether the API under test counts a head-office reason in
// characters. The runner names the API explicitly. An unnamed API is checked strictly.
func reasonCountedInCharacters(t *testing.T) bool {
	t.Helper()
	return regressionAPIRole(t) != "baseline"
}

func TestRegressionAPIRoleDefaultsToCandidate(t *testing.T) {
	t.Setenv("SPJ_REGRESSION_API_ROLE", "")
	if regressionAPIRole(t) != "candidate" {
		t.Fatal("an unnamed API was not checked as the candidate")
	}
	t.Setenv("SPJ_REGRESSION_API_ROLE", "baseline")
	if regressionAPIRole(t) != "baseline" {
		t.Fatal("the baseline designation was ignored")
	}
}

func regressionAPIRole(t *testing.T) string {
	t.Helper()
	switch role := os.Getenv("SPJ_REGRESSION_API_ROLE"); role {
	case "", "candidate":
		return "candidate"
	case "baseline":
		return "baseline"
	default:
		t.Fatalf("SPJ_REGRESSION_API_ROLE %q is not baseline or candidate", role)
		return ""
	}
}

// #7 and #26: the six-level tree (group, category, sub-category, type, company, branch) and each
// classification level kept as its own list; a node in use cannot be removed, an unused one goes to
// the group recycle bin and comes back.
func TestPR07_SixLevelTreeAndGroupLevels(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	grp := co("SPJT") + "/admin/group"
	g := a.get(grp + "/")
	if g.P("companies").Len() < 5 || g.P("categories").Len() < 3 {
		t.Fatalf("group tree: %d companies, %d categories", g.P("companies").Len(), g.P("categories").Len())
	}
	cat := a.call("POST", grp+"/nodes", map[string]any{"level": "category", "code": "REG_" + unique("C")[:5], "name": "Regression category"}, http.StatusCreated).P("id").S()
	sub := a.call("POST", grp+"/nodes", map[string]any{"level": "subCategory", "parentId": cat, "code": "REG_" + unique("S")[:5], "name": "Regression sub-category"}, http.StatusCreated).P("id").S()
	typ := a.call("POST", grp+"/nodes", map[string]any{"level": "type", "parentId": sub, "code": "REG_" + unique("T")[:5], "name": "Regression type"}, http.StatusCreated).P("id").S()
	// A type cannot hang directly under a category.
	if st, _ := a.status("POST", grp+"/nodes", map[string]any{"level": "type", "parentId": cat, "code": "REG_" + unique("B")[:5], "name": "Bad"}); st < 400 {
		t.Errorf("a type under a category: %d, want a refusal", st)
	}
	// A type in use by a company cannot be removed.
	if st, _ := a.status("DELETE", grp+"/nodes/type/"+typeID(t, g, "WHOLESALE"), nil); st < 400 {
		t.Errorf("removing a type in use: %d, want a refusal", st)
	}
	ok(t, a, "DELETE", grp+"/nodes/type/"+typ, nil)
	bin := a.get(grp + "/recycle-bin")
	if !strings.Contains(bin.S(), typ) {
		t.Fatalf("the removed type is not in the group recycle bin: %s", clip([]byte(bin.S())))
	}
	ok(t, a, "POST", grp+"/recycle-bin/type/"+typ+"/restore", nil)
	found := false
	for _, c := range a.get(grp + "/").P("categories").Arr() {
		if c.P("id").S() == cat && strings.Contains(c.S(), typ) {
			found = true
		}
	}
	if !found {
		t.Error("the restored type is not back under its sub-category")
	}
	// Only group administrators edit the tree.
	if st, _ := login(t, "priya@spj.local").status("POST", grp+"/nodes", map[string]any{"level": "category", "code": "REG_" + unique("P")[:5], "name": "No"}); st != http.StatusForbidden {
		t.Errorf("a company admin adding a category: %d, want 403", st)
	}
}
