package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/cookiejar"
	"strings"

	"github.com/google/uuid"

	"spjerp/internal/auth"
	"spjerp/internal/masters"
	"testing"
)

// geoPackage builds a synthetic India package ZIP. files maps a path to CSV text.
func geoPackage(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// upload posts a package ZIP to the preview route of the given masters base.
func (w *billingWorld) upload(base string, pkg []byte) (int, []byte) {
	w.t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("package", "SPJ-GEOGRAPHY-SYNTHETIC.zip")
	fw.Write(pkg)
	mw.Close()
	req, _ := http.NewRequest("POST", w.baseURL+"/api/v1"+base+"/geography/imports", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	res, err := geoClient.Do(req)
	if err != nil {
		w.t.Fatal(err)
	}
	defer res.Body.Close()
	var out bytes.Buffer
	out.ReadFrom(res.Body)
	return res.StatusCode, out.Bytes()
}

// TestGeo01IndiaGeography is the GEO-01 proof on synthetic data: state type, capital and additional
// capital; district short codes fixed once saved and searchable with the LGD code; preview counts
// per state and catalogue; existing IN and exact matches reused; empty fields filled and manual
// values, GST codes, PINs, ids and parents kept; bad and missing parents, conflicts, review files
// kept out of apply; police source and confidence and coordinate links shown; rights at the group;
// another group refused; a repeated apply changes nothing.
func TestGeo01IndiaGeography(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	type entry struct {
		ID                    string  `json:"id"`
		Code                  string  `json:"code"`
		Name                  string  `json:"name"`
		Ref                   *string `json:"ref"`
		StateKind             *string `json:"stateKind"`
		Capital               *string `json:"capital"`
		AdditionalCapital     *string `json:"additionalCapital"`
		AdditionalCapitalRole *string `json:"additionalCapitalRole"`
		ShortCode             *string `json:"shortCode"`
		LGDCode               *string `json:"lgdCode"`
		Version               int     `json:"version"`
		Parent                *struct{ Code string }
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/ref/"+key, body), &e)
		return e
	}
	fails := func(want int, method, path string, body any, field string) {
		t.Helper()
		st, b := w.call(method, path, body)
		if st != want || (field != "" && !strings.Contains(string(b), field)) {
			t.Fatalf("%s %s: want %d naming %q, got %d %s", method, path, want, field, st, b)
		}
	}

	// Manual masters saved before the import: IN, Jharkhand with its GST code, Palamu, a post office.
	in := create("countries", map[string]any{"code": "IN", "name": "India"})
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20", "stateKind": "state", "capital": "Ranchi", "capitalRole": "Capital"})
	if jh.StateKind == nil || *jh.StateKind != "STATE" || jh.Capital == nil {
		t.Fatalf("state fields not saved: %+v", jh)
	}
	fails(422, "POST", base+"/ref/states", map[string]any{"code": "BR", "name": "Bihar", "parentId": in.ID, "ref": "10", "stateKind": "PROVINCE"}, "stateKind")
	fails(422, "POST", base+"/ref/states", map[string]any{"code": "BR", "name": "Bihar", "parentId": in.ID, "ref": "10", "additionalCapital": "Gaya"}, "additionalCapitalRole")
	fails(422, "POST", base+"/ref/districts", map[string]any{"code": "X1", "name": "X", "parentId": jh.ID, "stateKind": "STATE"}, "stateKind")
	pal := create("districts", map[string]any{"code": "PALAMU", "name": "Palamu", "parentId": jh.ID, "shortCode": "jh-pal", "lgdCode": "347"})
	if pal.ShortCode == nil || *pal.ShortCode != "JH-PAL" {
		t.Fatalf("short code: %+v", pal)
	}
	fails(422, "POST", base+"/ref/districts", map[string]any{"code": "LATEHAR", "name": "Latehar", "parentId": jh.ID, "shortCode": "BR-LAT"}, "shortCode")
	fails(422, "POST", base+"/ref/districts", map[string]any{"code": "GARHWA", "name": "Garhwa", "parentId": jh.ID, "shortCode": "JH-PAL"}, "shortCode")
	create("post-offices", map[string]any{"code": "PO1", "name": "Daltonganj", "parentId": pal.ID, "ref": "822101"})

	// The short code is fixed once saved; the LGD code can be filled while empty.
	fails(422, "PUT", base+"/ref/districts/"+pal.ID, map[string]any{"version": pal.Version, "shortCode": "JH-PLM"}, "shortCode")
	var saved struct {
		Entry entry `json:"entry"`
	}
	decode(w.must(http.StatusOK, "PUT", base+"/ref/states/"+jh.ID, map[string]any{"version": jh.Version, "additionalCapital": "Dumka", "additionalCapitalRole": "Sub-capital"}), &saved)

	// Search by short code and by LGD code; lists stay paginated.
	var list struct {
		Entries []entry `json:"entries"`
		Total   int     `json:"total"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?q=JH-PAL&pageSize=1", nil), &list)
	if list.Total != 1 || list.Entries[0].ID != pal.ID {
		t.Fatalf("short code search: %+v", list)
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?q=347", nil), &list)
	if list.Total != 1 {
		t.Fatalf("LGD search: %+v", list)
	}

	// Existing state aliases, used to resolve a parent written as the alias.
	w.run(`UPDATE reference_entries SET aliases = aliases || '{झारखंड}' WHERE id = $1`, jh.ID)
	br := create("states", map[string]any{"code": "BR", "name": "Bihar", "parentId": in.ID, "ref": "10", "aliases": []string{"बिहार"}})

	root := "SPJ-GEOGRAPHY-INDIA-2026/"
	pkg := geoPackage(t, map[string]string{
		root + "01-countries.csv": "code,name,lgd_code,metadata_source_url,source_kind,source_id,local_name,previous_name\nIN,India,,https://example.invalid/in,LGD,IN,भारत,\n",
		root + "02-states.csv": "code,name,parent_code,gst_code,state_type,capital,capital_role,additional_capital,additional_capital_role,lgd_code,metadata_source_url,local_name,previous_name\n" +
			"JH,Jharkhand,IN,20,STATE,Ranchi,Capital,,,20,https://example.invalid/jh,,\n" +
			"BR,Bihar,IN,10,STATE,Patna,Capital,,,10,https://example.invalid/br,,\n" +
			"JK,Jammu and Kashmir,IN,01,UNION_TERRITORY,Srinagar,Summer capital,Jammu,Winter capital,1,https://example.invalid/jk,,\n",
		root + "03-districts.csv": "code,name,parent_code,state_code,short_code,lgd_code,local_name,previous_name\n" +
			"PALAMU,Palamu,झारखंड,JH,JH-PAL,347,,\nLATEHAR,Latehar,JH,JH,JH-LAT,349,,\nPATNA,Patna,BR,BR,BR-PAT,230,,\n" +
			"AURANGABAD,Aurangabad,बिहार,BR,BR-AUR,235,,\nNOWHERE,Nowhere,XX,XX,XX-NOW,999,,\nBADCODE,Bad,JH,JH,BR-BAD,998,,\n",
		root + "04-sub-districts.csv":                "code,name,parent_code,state_code,lgd_code\nSD1,Lesliganj,LATEHAR,JH,1001\n",
		root + "05-blocks.csv":                       "code,name,parent_code,state_code,lgd_code\nBLK1,Chainpur,PALAMU,JH,2001\nBLK2,Lost block,NOWHERE,XX,2002\n",
		root + "06-towns-cities.csv":                 "code,name,parent_code,state_code,lgd_code\nT1,Medininagar,PALAMU,JH,3001\n",
		root + "07-villages-panchayats.csv":          "code,name,parent_code,state_code,lgd_code,record_type,local_name,previous_name\nV-4001,Rampur,BLK1,JH,4001,VILLAGE,रामपुर,\nGP-4001,Rampur panchayat,BLK1,JH,4001,PANCHAYAT,,\n",
		root + "08-police-stations.csv":              "code,name,parent_code,state_code,source,confidence,source_url,source_kind,source_id,district_match\nPS1,Chainpur thana,PALAMU,JH,State police map 2025,MEDIUM,https://example.invalid/ps,MAP,PS1,PALAMU\n",
		root + "09-post-offices.csv":                 "code,name,parent_code,state_code,pin,link_basis,district_match\nPO1,Daltonganj,PALAMU,JH,822101,OFFICIAL,OFFICIAL\nPO2,Lesliganj,LATEHAR,JH,822118,COORDINATE,COORDINATE\nPO3,Wrong pin,PALAMU,JH,022101,OFFICIAL,OFFICIAL\n",
		root + "district-coverage.csv":               "state,districts\nJH,2\n",
		root + "state-coverage.csv":                  "state,rows\nJH,1\n",
		root + "regional-police-source-coverage.csv": "state,source\nJH,map\n",
		root + "validation.csv":                      "check,result\nrows,ok\n",
		root + "review/notes.csv":                    "reason,detail\nno code column,left for review\n",
	})
	_ = br

	// Preview writes nothing to the masters.
	before := w.count(`SELECT count(*) FROM reference_entries`)
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		Status  string `json:"status"`
		Summary struct {
			Rows, Additions, Existing, Enrichments, Conflicts, Review, CoordinateLinks int
			Counts                                                                     []struct {
				State, Catalogue string
				Conflicts        int
			}
			Notes []struct{ Action, Code, Reason, Source, Confidence, LinkBasis string }
		} `json:"summary"`
	}
	decode(b, &imp)
	s := imp.Summary
	// Data rows only. The review file and the four reports are counted and not staged.
	if s.Rows != 20 || s.Review != 1 || s.Conflicts != 4 || s.CoordinateLinks != 1 {
		t.Fatalf("preview totals: %+v", s)
	}
	// Existing: PALAMU. Enrichments: IN and BR gain aliases or LGD, JH its LGD, PO1 its link basis.
	if s.Existing != 1 || s.Enrichments != 4 || s.Additions != 11 {
		t.Fatalf("preview split: %+v", s)
	}
	if w.count(`SELECT count(*) FROM geography_import_rows`) != 20 {
		t.Fatal("review or report rows were staged")
	}
	police := false
	for _, n := range s.Notes {
		if strings.Contains(n.Source, "State police map 2025") && n.Confidence == "MEDIUM" {
			police = true
		}
	}
	if !police {
		t.Fatalf("police source and confidence not shown: %+v", s.Notes)
	}
	if w.count(`SELECT count(*) FROM reference_entries`) != before {
		t.Fatal("preview wrote masters")
	}

	// Apply: additions written, review row not written, conflicts not written.
	var applied struct {
		Status   string `json:"status"`
		RowsDone int    `json:"rowsDone"`
	}
	if st, b := w.call("POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": strings.Repeat("0", 64)}); st != http.StatusConflict {
		t.Fatalf("apply of another package: %d %s", st, b)
	}
	decode(w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256}), &applied)
	if applied.Status != "APPLIED" || applied.RowsDone != 20 {
		t.Fatalf("apply: %+v", applied)
	}
	var done struct {
		Summary struct {
			Applied *struct {
				Added, ExistingEnriched, SkippedConflict, SkippedConflicts, SkippedReview int
			} `json:"applied"`
		} `json:"summary"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/geography/imports/"+imp.ID, nil), &done)
	if done.Summary.Applied == nil || done.Summary.Applied.Added != 11 || done.Summary.Applied.ExistingEnriched != 5 || done.Summary.Applied.SkippedConflict != 5 || done.Summary.Applied.SkippedConflicts != 4 || done.Summary.Applied.SkippedReview != 1 {
		t.Fatalf("applied counts: %+v", done.Summary.Applied)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'village' AND lgd_code = '4001'`) != 2 {
		t.Fatal("village and panchayat with the same LGD code were not both kept")
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?q=BR-AUR", nil), &list)
	if list.Entries[0].Parent == nil || list.Entries[0].Parent.Code != "BR" {
		t.Fatalf("Bihar parent: %+v", list.Entries[0])
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?q=JH-PAL", nil), &list)
	if list.Entries[0].ID != pal.ID || list.Entries[0].Parent == nil || list.Entries[0].Parent.Code != "JH" {
		t.Fatalf("Jharkhand parent or Palamu id: %+v", list.Entries[0])
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE code IN ('PSX', 'NOWHERE', 'BADCODE', 'BLK2', 'PO3')`) != 0 {
		t.Fatal("a review, conflict or orphan row was written")
	}
	var jk entry
	decode(w.must(http.StatusOK, "GET", base+"/ref/states?q=JK", nil), &list)
	jk = list.Entries[0]
	if jk.AdditionalCapital == nil || *jk.AdditionalCapital != "Jammu" || jk.AdditionalCapitalRole == nil || *jk.AdditionalCapitalRole != "Winter capital" {
		t.Fatalf("additional capital: %+v", jk)
	}
	// Manual values and ids kept: Jharkhand keeps its id and the manual additional capital; PO1 keeps its PIN and id.
	decode(w.must(http.StatusOK, "GET", base+"/ref/states?q=JH", nil), &list)
	if list.Entries[0].ID != jh.ID || list.Entries[0].AdditionalCapital == nil || *list.Entries[0].AdditionalCapital != "Dumka" || *list.Entries[0].Ref != "20" {
		t.Fatalf("manual state changed: %+v", list.Entries[0])
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/post-offices?q=PO1", nil), &list)
	if *list.Entries[0].Ref != "822101" {
		t.Fatalf("PIN changed: %+v", list.Entries[0])
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?q=BR-AUR", nil), &list)
	if list.Total != 1 || list.Entries[0].Parent == nil || list.Entries[0].Parent.Code != "BR" {
		t.Fatalf("BR-AUR: %+v", list)
	}
	if w.count(`SELECT count(*) FROM audit_log WHERE action = 'master.geography_import_applied'`) != 1 {
		t.Fatal("apply not audited")
	}

	// A repeated preview and apply of the same package changes nothing.
	n := w.count(`SELECT count(*) FROM reference_entries`)
	st, b = w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("second preview: %d %s", st, b)
	}
	var again struct {
		ID      string                               `json:"id"`
		Summary struct{ Additions, Enrichments int } `json:"summary"`
	}
	decode(b, &again)
	if again.Summary.Additions != 0 || again.Summary.Enrichments != 0 {
		t.Fatalf("repeat preview: %+v", again.Summary)
	}
	var againSHA struct {
		SHA256 string `json:"sha256"`
	}
	decode(b, &againSHA)
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+again.ID+"/apply", map[string]string{"sha256": againSHA.SHA256})
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+again.ID+"/apply", map[string]string{"sha256": againSHA.SHA256})
	if w.count(`SELECT count(*) FROM reference_entries`) != n {
		t.Fatal("repeat apply changed the masters")
	}

	// A package whose saved values differ is a conflict and the saved value stays.
	st, b = w.upload(base, geoPackage(t, map[string]string{"states.csv": "code,name,parent_code,gst_code\nJH,Jharkhand,IN,21\n"}))
	var clash struct {
		Summary struct{ Conflicts int } `json:"summary"`
	}
	decode(b, &clash)
	if st != http.StatusCreated || clash.Summary.Conflicts != 1 {
		t.Fatalf("GST conflict: %d %s", st, b)
	}

	// The same record is read from the group route and from the company route.
	var g struct {
		Total int `json:"total"`
	}
	decode(w.must(http.StatusOK, "GET", "/g/"+w.g.String()+"/masters/ref/districts?q=JH-LAT", nil), &g)
	if g.Total != 1 {
		t.Fatalf("group route: %+v", g)
	}

	// Rights: a user without Create and Edit at the group cannot preview.
	if w.count(`SELECT count(*) FROM geography_imports`) != 3 {
		t.Fatalf("imports recorded: %d", w.count(`SELECT count(*) FROM geography_imports`))
	}

	// One shared record in a second company of the group, and the same in every financial year.
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM company_business_types WHERE company_id = $1 LIMIT 1`, w.co).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	other := uuid.New()
	insertCompany(t, w.pool, other, w.g, "GEO2", "Second synthetic company", typ)
	w.run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'admin' ON CONFLICT DO NOTHING`, other)
	w.run(`INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date) VALUES (gen_random_uuid(), $1, '2122', '2021-04-01', '2022-03-31') ON CONFLICT DO NOTHING`, w.co)
	for _, path := range []string{"/c/" + other.String() + "/masters/ref/districts?q=BR-AUR", w.base + "/masters/ref/districts?q=BR-AUR"} {
		if b := string(w.must(http.StatusOK, "GET", path, nil)); !strings.Contains(b, "AURANGABAD") {
			t.Fatalf("%s does not show the shared district: %s", path, b)
		}
	}
	// Paginated lists: page 2 of size 2 holds the next districts only.
	var p1, p2 struct {
		Entries []entry `json:"entries"`
		Total   int     `json:"total"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?pageSize=2&page=1", nil), &p1)
	decode(w.must(http.StatusOK, "GET", base+"/ref/districts?pageSize=2&page=2", nil), &p2)
	if p1.Total != 4 || len(p1.Entries) != 2 || len(p2.Entries) != 2 || p1.Entries[0].ID == p2.Entries[0].ID {
		t.Fatalf("pages: %+v %+v", p1, p2)
	}

	// Rights: View, Create and Edit given in the company, not at the group, cannot preview.
	hash, err := auth.HashPassword("Synthetic-Geography-1")
	if err != nil {
		t.Fatal(err)
	}
	role, user := uuid.New(), uuid.New()
	w.run(`INSERT INTO roles (id, group_id, code, name) VALUES ($1, $2, 'GEO_LOCAL', 'Synthetic local geography')`, role, w.g)
	w.run(`INSERT INTO role_permissions (role_id, resource_id, action_id)
		SELECT $1, r.id, a.id FROM resources r, actions a WHERE r.code = 'master.geography' AND a.code = ANY('{VIEW,CREATE,EDIT}')`, role)
	w.run(`INSERT INTO users (id, email, full_name, password_hash) VALUES ($1, 'geo.local@example.invalid', 'Synthetic local', $2)`, user, hash)
	w.run(`INSERT INTO role_assignments (id, user_id, role_id, company_id) VALUES ($1, $2, $3, $4)`, uuid.New(), user, role, w.co)
	admin := geoClient
	jar, _ := cookiejar.New(nil)
	geoClient = &http.Client{Jar: jar}
	if st, b := call(t, geoClient, w.baseURL, "POST", "/auth/login", map[string]string{"email": "geo.local@example.invalid", "password": "Synthetic-Geography-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	if st, b := w.upload(base, pkg); st != http.StatusForbidden {
		t.Fatalf("local preview: %d %s", st, b)
	}
	if st, b := call(t, geoClient, w.baseURL, "POST", base+"/geography/imports/"+imp.ID+"/apply", nil, nil); st != http.StatusForbidden {
		t.Fatalf("local apply: %d %s", st, b)
	}
	geoClient = admin

	// Another group sees none of this group's imports or masters.
	g2, co2 := uuid.New(), uuid.New()
	w.run(`INSERT INTO company_groups (id, code, name) VALUES ($1, $2, 'Other synthetic group')`, g2, freeGroupCode(t, w.pool))
	insertCompany(t, w.pool, co2, g2, "GEO3", "Other group company", uuid.Nil)
	w.run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'admin' ON CONFLICT DO NOTHING`, co2)
	if st, b := w.call("GET", "/c/"+co2.String()+"/masters/geography/imports/"+imp.ID, nil); st != http.StatusNotFound {
		t.Fatalf("other group read the import: %d %s", st, b)
	}
	if b := string(w.must(http.StatusOK, "GET", "/c/"+co2.String()+"/masters/ref/districts", nil)); strings.Contains(b, "AURANGABAD") {
		t.Fatalf("other group sees the district: %s", b)
	}
	if st, b := w.upload("/c/"+co2.String()+"/masters", pkg); st != http.StatusCreated || strings.Contains(string(b), `"existing":2`) {
		t.Fatalf("other group preview reused this group's rows: %d %s", st, b)
	}

	// An interrupted apply keeps its finished batches; the next apply resumes and writes each row once.
	defer masters.SetGeoBatchForTest(masters.SetGeoBatchForTest(4))
	st, b = w.upload(base, geoPackage(t, map[string]string{
		"blocks.csv": "code,name,parent_code,state_code\nIB1,Block one,LATEHAR,JH\nIB2,Block two,LATEHAR,JH\nIB3,Block three,LATEHAR,JH\nIB4,Block four,LATEHAR,JH\nIB5,Block five,LATEHAR,JH\nIB6,Block six,LATEHAR,JH\n",
	}))
	var part struct {
		ID     string `json:"id"`
		SHA256 string `json:"sha256"`
	}
	decode(b, &part)
	if st != http.StatusCreated {
		t.Fatalf("resume preview: %d %s", st, b)
	}
	pid := uuid.MustParse(part.ID)
	if err := masters.ApplyGeoImportForTest(t.Context(), w.pool, []uuid.UUID{w.co}, w.g, pid, 1); !masters.GeoApplyStopped(err) {
		t.Fatalf("interrupted apply: %v", err)
	}
	if n := w.count(`SELECT count(*) FROM reference_entries WHERE code LIKE 'IB%'`); n != 4 {
		t.Fatalf("after one batch: %d", n)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+part.ID+"/apply", map[string]string{"sha256": part.SHA256})
	if n := w.count(`SELECT count(*) FROM reference_entries WHERE code LIKE 'IB%'`); n != 6 {
		t.Fatalf("after resume: %d", n)
	}
	var status string
	w.pool.QueryRow(t.Context(), `SELECT status FROM geography_imports WHERE id = $1`, pid).Scan(&status)
	if status != "APPLIED" {
		t.Fatalf("resumed status %s", status)
	}
}

// TestGeo01SourceIdentity keeps official rows that share a name when the source codes differ, keeps
// a numeric police score, and still sends a repeated code, a repeated LGD code and a shared district
// name to conflict. Coordinate post offices are listed with parent and PIN.
func TestGeo01SourceIdentity(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	type entry struct {
		ID string `json:"id"`
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/ref/"+key, body), &e)
		return e
	}
	in := create("countries", map[string]any{"code": "IN", "name": "India"})
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20"})
	pal := create("districts", map[string]any{"code": "PALAMU", "name": "Palamu", "parentId": jh.ID})
	create("blocks", map[string]any{"code": "BLK1", "name": "Chainpur", "parentId": pal.ID})

	pkg := geoPackage(t, map[string]string{
		"07-villages-panchayats.csv": "code,name,parent_code,state_code,lgd_code,record_type\n" +
			"V-1,Rampur,BLK1,JH,11,VILLAGE\nV-2,Rampur,BLK1,JH,12,VILLAGE\nGP-1,Rampur,BLK1,JH,11,PANCHAYAT\nV-1,Rampur again,BLK1,JH,13,VILLAGE\n",
		"06-towns-cities.csv": "code,name,parent_code,state_code,lgd_code\nT1,Medininagar,PALAMU,JH,21\nT2,Medininagar,PALAMU,JH,22\n",
		"08-police-stations.csv": "code,name,parent_code,state_code,source,confidence\n" +
			"PS1,Chainpur thana,PALAMU,JH,State police map,0.87\nPS2,Bad score,PALAMU,JH,State police map,HIGHISH\n",
		"09-post-offices.csv": "code,name,parent_code,state_code,pin,link_basis,source_id\n" +
			"PO1,Daltonganj,PALAMU,JH,822101,COORDINATE,PO-SRC-1\nPO2,Daltonganj,PALAMU,JH,822102,OFFICIAL,PO-SRC-2\n",
		"03-districts.csv": "code,name,parent_code,state_code,short_code,lgd_code\nPALAMU2,Palamu,JH,JH,JH-PL2,348\nLATEHAR,Latehar,JH,JH,JH-LAT,349\nLATEHAR2,Latehar,JH,JH,JH-LT2,350\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		Summary struct {
			Additions, Conflicts int
			Notes                []struct{ Code, Reason, Confidence string }
			CoordinateNotes      []struct{ Code, Name, Parent, Pin, LinkBasis string }
		} `json:"summary"`
	}
	decode(b, &imp)
	if imp.Summary.Additions != 9 || imp.Summary.Conflicts != 4 {
		t.Fatalf("preview: %+v", imp.Summary)
	}
	reasons := map[string]string{}
	for _, n := range imp.Summary.Notes {
		reasons[n.Code] = n.Reason
		if n.Code == "PS1" && n.Confidence != "0.87" {
			t.Fatalf("numeric confidence: %+v", n)
		}
	}
	if !strings.Contains(reasons["V-1"], "never renames") || !strings.Contains(reasons["PS2"], "numeric") || !strings.Contains(reasons["LATEHAR2"], "same name") || !strings.Contains(reasons["PALAMU2"], "same name") {
		t.Fatalf("conflict reasons: %+v", reasons)
	}
	if len(imp.Summary.CoordinateNotes) != 1 || imp.Summary.CoordinateNotes[0].Code != "PO1" || imp.Summary.CoordinateNotes[0].Parent != "PALAMU" || imp.Summary.CoordinateNotes[0].Pin != "822101" {
		t.Fatalf("coordinate identity: %+v", imp.Summary.CoordinateNotes)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'village' AND lower(name) = 'rampur'`) != 3 {
		t.Fatal("same-name village, second village and panchayat were not kept")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'town' AND lower(name) = 'medininagar'`) != 2 {
		t.Fatal("same-name towns were not kept")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'post_office' AND lower(name) = 'daltonganj'`) != 2 {
		t.Fatal("same-name post offices were not kept")
	}
	var score string
	if err := w.pool.QueryRow(t.Context(), `SELECT confidence FROM reference_entries WHERE code = 'PS1'`).Scan(&score); err != nil || score != "0.87" {
		t.Fatalf("stored score %q %v", score, err)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE code IN ('PS2', 'PALAMU2', 'LATEHAR2')`) != 0 {
		t.Fatal("a conflict row was written")
	}
	n := w.count(`SELECT count(*) FROM reference_entries`)
	st, b = w.upload(base, pkg)
	var again struct {
		ID      string                               `json:"id"`
		SHA256  string                               `json:"sha256"`
		Summary struct{ Additions, Enrichments int } `json:"summary"`
	}
	decode(b, &again)
	if st != http.StatusCreated || again.Summary.Additions != 0 || again.Summary.Enrichments != 0 {
		t.Fatalf("repeat preview: %d %+v", st, again.Summary)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+again.ID+"/apply", map[string]string{"sha256": again.SHA256})
	if w.count(`SELECT count(*) FROM reference_entries`) != n {
		t.Fatal("repeat apply changed the masters")
	}
}

// TestGeo01DistrictMatchAndDuplicates maps the real post-office district_match, keeps the raw
// basis, district parent and PIN, and keeps manual duplicate protection beside official same names.
func TestGeo01DistrictMatchAndDuplicates(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	type entry struct {
		ID      string `json:"id"`
		Version int    `json:"version"`
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/ref/"+key, body), &e)
		return e
	}
	in := create("countries", map[string]any{"code": "IN", "name": "India"})
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20"})
	pal := create("districts", map[string]any{"code": "PALAMU", "name": "Palamu", "parentId": jh.ID})
	blk := create("blocks", map[string]any{"code": "BLK1", "name": "Chainpur", "parentId": pal.ID})

	pkg := geoPackage(t, map[string]string{
		"09-post-offices.csv": "code,name,parent_code,state_code,pin,source_kind,source_id,source_url,metadata_source_url,district_match,link_basis\n" +
			"PO9,Hussainabad,PALAMU,JH,822116,INDIA_POST,PO-SRC-9,https://example.invalid/po,https://example.invalid/meta,STATE_AND_COORDINATES,\n" +
			"PO8,Hussainabad,PALAMU,JH,822117,INDIA_POST,PO-SRC-8,https://example.invalid/po,https://example.invalid/meta,OFFICIAL,OFFICIAL\n" +
			"PO7,Unknown match,PALAMU,JH,822118,INDIA_POST,PO-SRC-7,https://example.invalid/po,https://example.invalid/meta,STATE_ONLY,\n" +
			"PO6,Kept official,PALAMU,JH,822119,INDIA_POST,PO-SRC-6,https://example.invalid/po,https://example.invalid/meta,STATE_AND_COORDINATES,OFFICIAL\n",
		"07-villages-panchayats.csv": "code,name,parent_code,state_code,lgd_code,record_type,source_id\n" +
			"V-10,Rampur,BLK1,JH,101,VILLAGE,VLG-10\n" +
			"V-11,Rampur,BLK1,JH,102,VILLAGE,VLG-11\n" +
			"V-12,Rampur,BLK1,JH,103,VILLAGE,VLG-10\n" +
			"V-13,No source,BLK1,JH,,VILLAGE,\n" +
			"V-14,No source,BLK1,JH,,VILLAGE,\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		Summary struct {
			Additions, Conflicts int
			Notes                []struct{ Code, Reason string }
			CoordinateNotes      []struct{ Code, Name, Parent, Pin, LinkBasis string }
		} `json:"summary"`
	}
	decode(b, &imp)
	if imp.Summary.Additions != 7 || imp.Summary.Conflicts != 2 {
		t.Fatalf("preview: %+v", imp.Summary)
	}
	reasons := map[string]string{}
	for _, n := range imp.Summary.Notes {
		reasons[n.Code] = n.Reason
	}
	if !strings.Contains(reasons["V-12"], "Source id VLG-10") || !strings.Contains(reasons["V-14"], "same name") {
		t.Fatalf("conflict reasons: %+v", reasons)
	}
	if len(imp.Summary.CoordinateNotes) != 1 || imp.Summary.CoordinateNotes[0].Code != "PO9" || imp.Summary.CoordinateNotes[0].Parent != "PALAMU" || imp.Summary.CoordinateNotes[0].Pin != "822116" || imp.Summary.CoordinateNotes[0].LinkBasis != "COORDINATE" {
		t.Fatalf("coordinate identity: %+v", imp.Summary.CoordinateNotes)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})

	var basis, source, pin, parent, name, id string
	if err := w.pool.QueryRow(t.Context(), `SELECT e.id::text, e.name, e.ref, p.code, e.link_basis, e.source
		FROM reference_entries e JOIN reference_entries p ON p.id = e.parent_id WHERE e.code = 'PO9'`).Scan(&id, &name, &pin, &parent, &basis, &source); err != nil {
		t.Fatal(err)
	}
	if name != "Hussainabad" || pin != "822116" || parent != "PALAMU" || basis != "COORDINATE" || !strings.Contains(source, "district_match=STATE_AND_COORDINATES") {
		t.Fatalf("post office PO9: %s %s %s %s %s", name, pin, parent, basis, source)
	}
	if err := w.pool.QueryRow(t.Context(), `SELECT COALESCE(link_basis, ''), source FROM reference_entries WHERE code = 'PO7'`).Scan(&basis, &source); err != nil || basis != "" || !strings.Contains(source, "district_match=STATE_ONLY") {
		t.Fatalf("unknown basis promoted: %q %q %v", basis, source, err)
	}
	if err := w.pool.QueryRow(t.Context(), `SELECT link_basis FROM reference_entries WHERE code = 'PO6'`).Scan(&basis); err != nil || basis != "OFFICIAL" {
		t.Fatalf("explicit link basis: %q %v", basis, err)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'village' AND lower(name) = 'rampur'`) != 2 {
		t.Fatal("official same-name villages were not kept")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE code = 'V-12'`) != 0 {
		t.Fatal("a repeated source id was written")
	}
	kept := id

	// Ordinary manual duplicates stay refused on create, edit and restore.
	manual := create("villages", map[string]any{"code": "VM1", "name": "Manual village", "parentId": blk.ID})
	if st, body := w.call("POST", base+"/ref/villages", map[string]any{"code": "VM2", "name": "Manual village", "parentId": blk.ID, "confirmLookalike": true}); st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "already") {
		t.Fatalf("manual create duplicate: %d %s", st, body)
	}
	other := create("villages", map[string]any{"code": "VM3", "name": "Other village", "parentId": blk.ID})
	if st, body := w.call("PUT", base+"/ref/villages/"+other.ID, map[string]any{"version": other.Version, "name": "Manual village", "confirmLookalike": true}); st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "already") {
		t.Fatalf("manual edit duplicate: %d %s", st, body)
	}
	w.must(http.StatusNoContent, "DELETE", fmt.Sprintf("%s/ref/villages/%s?version=%d", base, manual.ID, manual.Version), nil)
	create("villages", map[string]any{"code": "VM4", "name": "Manual village", "parentId": blk.ID})
	if st, body := w.call("POST", base+"/ref/villages/"+manual.ID+"/restore", nil); st != http.StatusConflict || !strings.Contains(string(body), "name") {
		t.Fatalf("manual restore duplicate: %d %s", st, body)
	}
	if st, body := w.call("POST", base+"/ref/villages", map[string]any{"code": "VM5", "name": "Rampur", "parentId": blk.ID, "confirmLookalike": true}); st != http.StatusUnprocessableEntity {
		t.Fatalf("manual name on an official village: %d %s", st, body)
	}
	var again string
	if err := w.pool.QueryRow(t.Context(), `SELECT id::text FROM reference_entries WHERE code = 'PO9'`).Scan(&again); err != nil || again != kept {
		t.Fatalf("post office id changed: %s %v", again, err)
	}
}

// TestGeo01PostalIdentity uses the real post-office header. Distinct PO- identities may share a
// name in one district. A repeated postal identity and a generic code stay conflicts.
func TestGeo01PostalIdentity(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	type entry struct {
		ID string `json:"id"`
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/ref/"+key, body), &e)
		return e
	}
	in := create("countries", map[string]any{"code": "IN", "name": "India"})
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20"})
	pal := create("districts", map[string]any{"code": "PALAMU", "name": "Palamu", "parentId": jh.ID})

	const first = "PO-6668DB10A492623EB2F95D5B"
	const second = "PO-AAAAAAAAAAAAAAAAAAAAAAAA"
	pkg := geoPackage(t, map[string]string{
		"09-post-offices.csv": "code,name,parent_code,ref,office_type,delivery,state_code,source_state,source_district,circle,region,division,district_match\n" +
			first + ",Hussainabad,PALAMU,822116,S.O,Delivery,JH,JH,PALAMU,BIHAR,RANCHI,PALAMU,STATE_AND_COORDINATES\n" +
			second + ",Hussainabad,PALAMU,822117,B.O,Non Delivery,JH,JH,PALAMU,BIHAR,RANCHI,PALAMU,OFFICIAL\n" +
			first + ",Hussainabad again,PALAMU,822118,S.O,Delivery,JH,JH,PALAMU,BIHAR,RANCHI,PALAMU,OFFICIAL\n" +
			"PO1,Generic office,PALAMU,822119,S.O,Delivery,JH,JH,PALAMU,BIHAR,RANCHI,PALAMU,OFFICIAL\n" +
			"PO2,Generic office,PALAMU,822120,B.O,Delivery,JH,JH,PALAMU,BIHAR,RANCHI,PALAMU,OFFICIAL\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		Summary struct {
			Additions, Conflicts int
			Notes                []struct{ Code, Reason string }
			CoordinateNotes      []struct{ Code, Parent, Pin, LinkBasis string }
		} `json:"summary"`
	}
	decode(b, &imp)
	if imp.Summary.Additions != 3 || imp.Summary.Conflicts != 2 {
		t.Fatalf("preview: %+v", imp.Summary)
	}
	reasons := map[string]string{}
	for _, n := range imp.Summary.Notes {
		reasons[n.Code] = n.Reason
	}
	if reasons[first] == "" || !strings.Contains(reasons["PO2"], "same name") {
		t.Fatalf("conflict reasons: %+v", reasons)
	}
	if len(imp.Summary.CoordinateNotes) != 1 || imp.Summary.CoordinateNotes[0].Code != first || imp.Summary.CoordinateNotes[0].Parent != "PALAMU" || imp.Summary.CoordinateNotes[0].Pin != "822116" || imp.Summary.CoordinateNotes[0].LinkBasis != "COORDINATE" {
		t.Fatalf("coordinate identity: %+v", imp.Summary.CoordinateNotes)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})

	var name, pin, parent, basis, source, sourceID string
	if err := w.pool.QueryRow(t.Context(), `SELECT e.name, e.ref, p.code, e.link_basis, e.source, COALESCE(e.source_id, '')
		FROM reference_entries e JOIN reference_entries p ON p.id = e.parent_id WHERE e.code = $1`, first).Scan(&name, &pin, &parent, &basis, &source, &sourceID); err != nil {
		t.Fatal(err)
	}
	if name != "Hussainabad" || pin != "822116" || parent != "PALAMU" || basis != "COORDINATE" || sourceID != first || !strings.Contains(source, "district_match=STATE_AND_COORDINATES") {
		t.Fatalf("postal row: %s %s %s %s %s %s", name, pin, parent, basis, sourceID, source)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'post_office' AND lower(name) = 'hussainabad'`) != 2 {
		t.Fatal("same-name postal rows were not kept")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE code IN ('PO2') OR name = 'Hussainabad again'`) != 0 {
		t.Fatal("a repeated or generic conflict row was written")
	}
	if st, body := w.call("POST", base+"/ref/post-offices", map[string]any{"code": "POMAN", "name": "Hussainabad", "parentId": pal.ID, "ref": "822121", "confirmLookalike": true}); st != http.StatusUnprocessableEntity || !strings.Contains(string(body), "already") {
		t.Fatalf("manual post office duplicate: %d %s", st, body)
	}
}

// TestGeo01ApplyReviewRows keeps review rows out of the masters and counts them apart from conflicts.
func TestGeo01ApplyReviewRows(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	pkg := geoPackage(t, map[string]string{
		"01-countries.csv": "code,name\nIN,India\n",
		"review/notes.csv": "reason,detail\nno code column,left for review\nsecond note,also review\n",
		"review/extra.csv": "reason\nthird review row\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string `json:"id"`
		SHA256  string `json:"sha256"`
		Summary struct {
			Rows, Additions, Conflicts, Review int
		} `json:"summary"`
	}
	decode(b, &imp)
	if imp.Summary.Rows != 1 || imp.Summary.Additions != 1 || imp.Summary.Conflicts != 0 || imp.Summary.Review != 3 {
		t.Fatalf("preview: %+v", imp.Summary)
	}
	if w.count(`SELECT count(*) FROM geography_import_rows`) != 1 {
		t.Fatal("a review row was staged")
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})
	var done struct {
		Summary struct {
			Applied *struct {
				Added, ExistingEnriched, SkippedConflict, SkippedConflicts, SkippedReview int
			} `json:"applied"`
		} `json:"summary"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/geography/imports/"+imp.ID, nil), &done)
	if done.Summary.Applied == nil || done.Summary.Applied.Added != 1 || done.Summary.Applied.SkippedConflicts != 0 || done.Summary.Applied.SkippedReview != 3 || done.Summary.Applied.SkippedConflict != 3 {
		t.Fatalf("applied counts: %+v", done.Summary.Applied)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'country' AND code = 'IN'`) != 1 {
		t.Fatal("country was not written")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE name ILIKE '%review%'`) != 0 {
		t.Fatal("a review row was written")
	}

	// An older stored summary kept only the combined skip count. Reading it splits the counts.
	w.run(`UPDATE geography_imports SET summary = jsonb_set(summary, '{applied}', (summary->'applied') - 'skippedConflicts' - 'skippedReview') WHERE id = $1`, imp.ID)
	decode(w.must(http.StatusOK, "GET", base+"/geography/imports/"+imp.ID, nil), &done)
	if done.Summary.Applied == nil || done.Summary.Applied.SkippedConflict != 3 || done.Summary.Applied.SkippedConflicts != 0 || done.Summary.Applied.SkippedReview != 3 {
		t.Fatalf("old summary: %+v", done.Summary.Applied)
	}
}

// TestGeo01ApplyTimeConflict marks a staged addition as a conflict when the saved row changes after preview.
func TestGeo01ApplyTimeConflict(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	type entry struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		decode(w.must(http.StatusCreated, "POST", base+"/ref/"+key, body), &e)
		return e
	}
	in := create("countries", map[string]any{"code": "IN", "name": "India"})
	jh := create("states", map[string]any{"code": "JH", "name": "Jharkhand", "parentId": in.ID, "ref": "20", "stateKind": "STATE", "capital": "Ranchi", "capitalRole": "Capital"})
	pal := create("districts", map[string]any{"code": "PALAMU", "name": "Palamu", "parentId": jh.ID, "shortCode": "JH-PAL", "lgdCode": "347"})
	blk := create("blocks", map[string]any{"code": "BLK1", "name": "Chainpur", "parentId": pal.ID})
	pkg := geoPackage(t, map[string]string{
		"07-villages-panchayats.csv": "code,name,parent_code,lgd_code,record_type\nV-9001,Rampur,BLK1,9001,VILLAGE\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID      string                                     `json:"id"`
		SHA256  string                                     `json:"sha256"`
		Summary struct{ Additions, Conflicts, Review int } `json:"summary"`
	}
	decode(b, &imp)
	if imp.Summary.Additions != 1 || imp.Summary.Conflicts != 0 || imp.Summary.Review != 0 {
		t.Fatalf("preview: %+v", imp.Summary)
	}
	saved := create("villages", map[string]any{"code": "V-9001", "name": "Other village", "parentId": blk.ID, "lgdCode": "9001"})
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})
	var done struct {
		Summary struct {
			Applied *struct {
				Added, ExistingEnriched, SkippedConflict, SkippedConflicts, SkippedReview int
			} `json:"applied"`
		} `json:"summary"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/geography/imports/"+imp.ID, nil), &done)
	if done.Summary.Applied == nil || done.Summary.Applied.Added != 0 || done.Summary.Applied.SkippedConflicts != 1 || done.Summary.Applied.SkippedReview != 0 || done.Summary.Applied.SkippedConflict != 1 {
		t.Fatalf("applied counts: %+v", done.Summary.Applied)
	}
	var name string
	if err := w.pool.QueryRow(t.Context(), `SELECT name FROM reference_entries WHERE id = $1`, saved.ID).Scan(&name); err != nil || name != "Other village" {
		t.Fatalf("saved village changed: %s %v", name, err)
	}
	if w.count(`SELECT count(*) FROM geography_import_rows WHERE action = 'CONFLICT' AND applied`) != 1 {
		t.Fatal("the apply-time conflict was not recorded")
	}
}

// TestGeo01RepeatAddsNothing applies the same package twice and checks that no duplicate row is added.
func TestGeo01RepeatAddsNothing(t *testing.T) {
	w := newBillingWorld(t)
	geoClient = geoLogin(t, w.baseURL)
	base := w.base + "/masters"
	decode := func(b []byte, v any) {
		t.Helper()
		if err := json.Unmarshal(b, v); err != nil {
			t.Fatalf("%v: %s", err, b)
		}
	}
	pkg := geoPackage(t, map[string]string{
		"01-countries.csv":           "code,name\nIN,India\n",
		"02-states.csv":              "code,name,parent_code,gst_code,state_type,capital,capital_role\nJH,Jharkhand,IN,20,STATE,Ranchi,Capital\n",
		"03-districts.csv":           "code,name,parent_code,short_code,lgd_code\nPALAMU,Palamu,JH,JH-PAL,347\n",
		"05-blocks.csv":              "code,name,parent_code\nBLK1,Chainpur,PALAMU\n",
		"07-villages-panchayats.csv": "code,name,parent_code,lgd_code,record_type\nV-4001,Rampur,BLK1,4001,VILLAGE\nGP-4001,Rampur panchayat,BLK1,4001,PANCHAYAT\n",
		"review/notes.csv":           "reason\nleft for review\n",
	})
	st, b := w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("preview: %d %s", st, b)
	}
	var imp struct {
		ID     string `json:"id"`
		SHA256 string `json:"sha256"`
	}
	decode(b, &imp)
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+imp.ID+"/apply", map[string]string{"sha256": imp.SHA256})
	n := w.count(`SELECT count(*) FROM reference_entries WHERE deleted_at IS NULL`)
	if w.count(`SELECT count(*) FROM (SELECT catalogue, upper(code) FROM reference_entries WHERE deleted_at IS NULL GROUP BY 1, 2 HAVING count(*) > 1) d`) != 0 {
		t.Fatal("first apply wrote a duplicate code")
	}
	st, b = w.upload(base, pkg)
	if st != http.StatusCreated {
		t.Fatalf("repeat preview: %d %s", st, b)
	}
	var again struct {
		ID      string                                                            `json:"id"`
		SHA256  string                                                            `json:"sha256"`
		Summary struct{ Additions, Enrichments, Existing, Conflicts, Review int } `json:"summary"`
	}
	decode(b, &again)
	if again.Summary.Additions != 0 || again.Summary.Enrichments != 0 || again.Summary.Existing != 6 || again.Summary.Conflicts != 0 || again.Summary.Review != 1 {
		t.Fatalf("repeat preview: %+v", again.Summary)
	}
	w.must(http.StatusOK, "POST", base+"/geography/imports/"+again.ID+"/apply", map[string]string{"sha256": again.SHA256})
	var done struct {
		Summary struct {
			Applied *struct {
				Added, ExistingEnriched, SkippedConflict, SkippedConflicts, SkippedReview int
			} `json:"applied"`
		} `json:"summary"`
	}
	decode(w.must(http.StatusOK, "GET", base+"/geography/imports/"+again.ID, nil), &done)
	if done.Summary.Applied == nil || done.Summary.Applied.Added != 0 || done.Summary.Applied.ExistingEnriched != 6 || done.Summary.Applied.SkippedConflicts != 0 || done.Summary.Applied.SkippedReview != 1 {
		t.Fatalf("repeat apply: %+v", done.Summary.Applied)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE deleted_at IS NULL`) != n {
		t.Fatal("repeat apply changed the masters")
	}
	if w.count(`SELECT count(*) FROM (SELECT catalogue, upper(code) FROM reference_entries WHERE deleted_at IS NULL GROUP BY 1, 2 HAVING count(*) > 1) d`) != 0 {
		t.Fatal("repeat apply wrote a duplicate code")
	}
}

var geoClient *http.Client

// geoLogin signs in again as the synthetic super admin, for multipart uploads.
func geoLogin(t *testing.T, baseURL string) *http.Client {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	cl := &http.Client{Jar: jar}
	if st, b := call(t, cl, baseURL, "POST", "/auth/login", map[string]string{"email": "admin.docid@example.invalid", "password": "Synthetic-Doc-Identity-1"}, nil); st != 200 {
		t.Fatalf("login: %d %s", st, b)
	}
	return cl
}
