package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/cookiejar"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"spjerp/internal/auth"
)

// TestReferenceCatalogues is the Duet D2.2 proof for the group's shared reference catalogues
// (migration 00097): one record per group across companies and the group route, parent rules,
// GST state code and PIN checks, upper-case codes kept as text, race-safe duplicate codes,
// look-alike names reported and saved only on confirmation, renamed names kept as aliases,
// optimistic versions, disable and reactivate, recycle and collision-safe restore, CSV export as
// inert text, history, and create rights only at the group. Synthetic data only.
func TestReferenceCatalogues(t *testing.T) {
	w := newBillingWorld(t)
	base := w.base + "/masters/ref"
	type entry struct {
		ID      string   `json:"id"`
		Code    string   `json:"code"`
		Name    string   `json:"name"`
		Ref     *string  `json:"ref"`
		Aliases []string `json:"aliases"`
		Active  bool     `json:"active"`
		Deleted bool     `json:"deleted"`
		Version int      `json:"version"`
		Parent  *struct{ ID, Code string }
	}
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/"+key, body), &e)
		return e
	}
	fails := func(want int, method, path string, body any, field string) {
		t.Helper()
		st, b := w.call(method, path, body)
		if st != want || (field != "" && !strings.Contains(string(b), field)) {
			t.Fatalf("%s %s: want %d naming %q, got %d %s", method, path, want, field, st, b)
		}
	}

	// The catalogues are listed with their rules.
	var cats struct {
		Catalogues []struct{ Key, Parent string } `json:"catalogues"`
	}
	decode(w.must(http.StatusOK, "GET", base, nil), &cats)
	if len(cats.Catalogues) < 19 {
		t.Fatalf("catalogues: %d", len(cats.Catalogues))
	}

	// Geography from country to village, police station and post office.
	in := create("countries", map[string]any{"code": "in", "name": "India"})
	if in.Code != "IN" {
		t.Fatalf("code not upper case: %s", in.Code)
	}
	fails(422, "POST", base+"/states", map[string]any{"code": "JH", "name": "Jharkhand", "ref": "20"}, "parentId")
	fails(422, "POST", base+"/states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID}, "ref")
	fails(422, "POST", base+"/states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "2O"}, "ref")
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20"})
	br := create("states", map[string]any{"code": "BR", "name": "Bihar", "parentId": in.ID, "ref": "10"})
	// A district cannot sit under a country.
	fails(422, "POST", base+"/districts", map[string]any{"code": "PLM", "name": "Palamu", "parentId": in.ID}, "parentId")
	plm := create("districts", map[string]any{"code": "PLM", "name": "Palamu", "parentId": jh.ID})
	blk := create("blocks", map[string]any{"code": "PLMBLK1", "name": "Chainpur", "parentId": plm.ID})
	vil := create("villages", map[string]any{"code": "V0042", "name": "रामपुर", "parentId": blk.ID})
	if vil.Name != "रामपुर" || vil.Code != "V0042" {
		t.Fatalf("Hindi name or code changed: %+v", vil)
	}
	create("police-stations", map[string]any{"code": "PS01", "name": "Chainpur thana", "parentId": plm.ID})
	fails(422, "POST", base+"/post-offices", map[string]any{"code": "PO1", "name": "Chainpur", "parentId": plm.ID, "ref": "022101"}, "ref")
	create("post-offices", map[string]any{"code": "PO1", "name": "Chainpur", "parentId": plm.ID, "ref": "822101"})
	fails(422, "POST", base+"/bank-branches", map[string]any{"code": "SBI001", "name": "Daltonganj"}, "code")

	// A code is unique per catalogue whatever its case, and two saves at once cannot both win.
	fails(422, "POST", base+"/states", map[string]any{"code": "jh", "name": "Jharkhand again", "parentId": in.ID, "ref": "20"}, "code")
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			st, _ := w.call("POST", base+"/payment-modes", map[string]any{"code": "UPI", "name": fmt.Sprintf("UPI transfer %d", i), "confirmLookalike": true})
			codes <- st
		}(i)
	}
	wg.Wait()
	close(codes)
	got := []int{}
	for c := range codes {
		got = append(got, c)
	}
	if !((got[0] == 201 && got[1] == 422) || (got[0] == 422 && got[1] == 201)) {
		t.Fatalf("two saves of one code: %v", got)
	}

	// A look-alike name elsewhere is reported first, and saved only on confirmation.
	st, b := w.call("POST", base+"/districts", map[string]any{"code": "PLM2", "name": "PALAMU", "parentId": br.ID})
	if st != http.StatusConflict || !strings.Contains(string(b), "lookalike") || !strings.Contains(string(b), plm.ID) {
		t.Fatalf("look-alike: %d %s", st, b)
	}
	create("districts", map[string]any{"code": "PLM2", "name": "PALAMU", "parentId": br.ID, "confirmLookalike": true})
	// The same name under the same parent is a duplicate, even when confirmed.
	fails(422, "POST", base+"/districts", map[string]any{"code": "PLM3", "name": "palamu", "parentId": jh.ID, "confirmLookalike": true}, "name")

	// Rename keeps the old name as another name; an older version is refused with the entry now.
	var up struct {
		Entry   entry `json:"entry"`
		Changed bool  `json:"changed"`
	}
	decode(w.must(http.StatusOK, "PUT", base+"/districts/"+plm.ID, map[string]any{"version": plm.Version, "name": "Palamu (Daltonganj)"}), &up)
	if up.Entry.Name != "Palamu (Daltonganj)" || len(up.Entry.Aliases) != 1 || up.Entry.Aliases[0] != "Palamu" || up.Entry.Version != plm.Version+1 {
		t.Fatalf("rename: %+v", up.Entry)
	}
	st, b = w.call("PUT", base+"/districts/"+plm.ID, map[string]any{"version": plm.Version, "name": "Stale"})
	if st != http.StatusConflict || !strings.Contains(string(b), "Palamu (Daltonganj)") {
		t.Fatalf("stale change: %d %s", st, b)
	}
	// A save that changes nothing records no edit.
	decode(w.must(http.StatusOK, "PUT", base+"/districts/"+plm.ID, map[string]any{"version": up.Entry.Version, "name": "Palamu (Daltonganj)"}), &up)
	if up.Changed || up.Entry.Version != plm.Version+1 {
		t.Fatalf("no-op save: %+v", up)
	}
	// The code and the parent are fixed.
	fails(422, "PUT", base+"/districts/"+plm.ID, map[string]any{"version": up.Entry.Version, "code": "NEW"}, "fixed")
	// The old name still finds it.
	if !strings.Contains(string(w.must(http.StatusOK, "GET", base+"/districts?q=Palamu&status=all", nil)), plm.ID) {
		t.Fatal("the old name does not find the district")
	}

	// A used entry is disabled, not deleted; a child cannot be reactivated under an inactive parent.
	decode(w.must(http.StatusOK, "PUT", base+"/blocks/"+blk.ID, map[string]any{"version": blk.Version, "active": false}), &up)
	fails(http.StatusConflict, "DELETE", base+"/blocks/"+blk.ID+fmt.Sprintf("?version=%d", up.Entry.Version), nil, "filed under it")
	var vnow entry
	decode(w.must(http.StatusOK, "PUT", base+"/villages/"+vil.ID, map[string]any{"version": vil.Version, "active": false}), &up)
	vnow = up.Entry
	fails(422, "PUT", base+"/villages/"+vil.ID, map[string]any{"version": vnow.Version, "active": true}, "parent")
	decode(w.must(http.StatusOK, "PUT", base+"/blocks/"+blk.ID, map[string]any{"version": up.Entry.Version + 0, "active": true}), &up)

	// An unused entry goes to the recycle bin; its code is then free; restoring it while another
	// entry holds the code is refused and it stays in the bin.
	w.must(http.StatusNoContent, "DELETE", base+"/villages/"+vil.ID+fmt.Sprintf("?version=%d", vnow.Version), nil)
	if !strings.Contains(string(w.must(http.StatusOK, "GET", base+"/villages?status=deleted", nil)), vil.ID) {
		t.Fatal("recycled village not listed")
	}
	again := create("villages", map[string]any{"code": "V0042", "name": "Rampur new", "parentId": blk.ID, "confirmLookalike": true})
	fails(http.StatusConflict, "POST", base+"/villages/"+vil.ID+"/restore", nil, "stays in the recycle bin")
	w.must(http.StatusNoContent, "DELETE", base+"/villages/"+again.ID+fmt.Sprintf("?version=%d", again.Version), nil)
	var restored entry
	decode(w.must(http.StatusOK, "POST", base+"/villages/"+vil.ID+"/restore", nil), &restored)
	if restored.Deleted || restored.Code != "V0042" {
		t.Fatalf("restore: %+v", restored)
	}

	// Export: every filtered row, codes as text, formulas inert.
	create("adjustment-reasons", map[string]any{"code": "007", "name": "=HYPERLINK(\"x\")"})
	csv := string(w.must(http.StatusOK, "GET", base+"/adjustment-reasons/export", nil))
	if !strings.Contains(csv, "007,") || !strings.Contains(csv, `"'=HYPERLINK(""x"")"`) {
		t.Fatalf("export: %s", csv)
	}

	// History records who changed what.
	hist := string(w.must(http.StatusOK, "GET", base+"/districts/"+plm.ID+"/history", nil))
	if !strings.Contains(hist, "master.reference_created") || !strings.Contains(hist, "master.reference_updated") || !strings.Contains(hist, "Palamu (Daltonganj)") {
		t.Fatalf("history: %s", hist)
	}

	// The same record from the group route and from another company of the group.
	other := uuid.New()
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM company_business_types WHERE company_id = $1 LIMIT 1`, w.co).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	insertCompany(t, w.pool, other, w.g, "RFO2", "Second synthetic company", typ)
	w.run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'admin' ON CONFLICT DO NOTHING`, other)
	for _, path := range []string{"/c/" + other.String() + "/masters/ref/states", "/g/" + w.g.String() + "/masters/ref/states"} {
		if b := string(w.must(http.StatusOK, "GET", path, nil)); !strings.Contains(b, jh.ID) || !strings.Contains(b, br.ID) {
			t.Fatalf("%s does not show the same states: %s", path, b)
		}
	}

	// A user with View and Create given in the company, not at the group, may look up but not add.
	hash, err := auth.HashPassword("Synthetic-Reference-1")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'REF_LOCAL', 'Synthetic local geography')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'master.geography' AND a.code = ANY('{VIEW,CREATE}')`, role)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'ref.local@example.invalid', 'Synthetic local', $2)`, user, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, w.co)
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, w.baseURL, "POST", "/auth/login", map[string]string{"email": "ref.local@example.invalid", "password": "Synthetic-Reference-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	if st, b := call(t, cl, w.baseURL, "GET", base+"/states", nil, nil); st != 200 || !strings.Contains(string(b), jh.ID) {
		t.Fatalf("local lookup: %d %s", st, b)
	}
	if st, b := call(t, cl, w.baseURL, "POST", base+"/states", map[string]any{"code": "UP", "name": "Uttar Pradesh", "parentId": in.ID, "ref": "09"}, nil); st != http.StatusForbidden {
		t.Fatalf("local create: %d %s", st, b)
	}
	if st, _ := call(t, cl, w.baseURL, "GET", base+"/brands", nil, nil); st != http.StatusForbidden {
		t.Fatalf("brands without the right: %d", st)
	}
	if st, _ := call(t, cl, w.baseURL, "GET", base+"/states/export", nil, nil); st != http.StatusForbidden {
		t.Fatalf("export without Download: %d", st)
	}
}
