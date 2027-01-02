package main

import (
	"archive/zip"
	"bytes"
	"fmt"
	"os"
	"testing"

	"spjerp/internal/masters"
)

// TestGeo01FullSizeImport rehearses the validated row counts through the command path.
// It runs only when GEO_FULL=1, because the package has 1,114,600 data rows.
func TestGeo01FullSizeImport(t *testing.T) {
	if os.Getenv("GEO_FULL") != "1" {
		t.Skip("set GEO_FULL=1 for the full-size rehearsal")
	}
	w := newBillingWorld(t)
	var group string
	if err := w.pool.QueryRow(t.Context(), `SELECT code FROM company_groups WHERE id = $1`, w.g).Scan(&group); err != nil {
		t.Fatal(err)
	}
	path := t.TempDir() + "/SPJ-GEOGRAPHY-INDIA-2026.zip"
	writeFullGeoZip(t, path)
	var preview bytes.Buffer
	if err := masters.RunGeographyImport(t.Context(), w.pool, group, path, "", false, &preview); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(preview.Bytes(), []byte(`"rows": 1114600`)) && !bytes.Contains(preview.Bytes(), []byte(`"rows":1114600`)) {
		t.Fatalf("preview rows: %s", preview.Bytes()[:min(400, preview.Len())])
	}
	var apply bytes.Buffer
	if err := masters.RunGeographyImport(t.Context(), w.pool, group, path, "Rehearsal", true, &apply); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'village'`) != 919603 {
		t.Fatal("village and panchayat rows were not all written")
	}
	if w.count(`SELECT count(*) FROM reference_entries WHERE catalogue = 'village' AND lgd_code = '1'`) != 2 {
		t.Fatal("overlapping LGD code 1 was not kept for both record types")
	}
	// Same package again: preview finds only existing rows, apply changes nothing.
	n := w.count(`SELECT count(*) FROM reference_entries`)
	var again bytes.Buffer
	if err := masters.RunGeographyImport(t.Context(), w.pool, group, path, "", false, &again); err != nil {
		t.Fatal(err)
	}
	if err := masters.RunGeographyImport(t.Context(), w.pool, group, path, "Rehearsal", true, &again); err != nil {
		t.Fatal(err)
	}
	if w.count(`SELECT count(*) FROM reference_entries`) != n {
		t.Fatal("replay changed the masters")
	}
}

func writeFullGeoZip(t *testing.T, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	add := func(name, body string) {
		w, err := z.Create("SPJ-GEOGRAPHY-INDIA-2026/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("01-countries.csv", "code,name\nIN,India\n")
	add("02-states.csv", "code,name,parent_code,gst_code,state_type,capital,capital_role\nJH,Jharkhand,IN,20,STATE,Ranchi,Capital\nBR,Bihar,IN,10,STATE,Patna,Capital\n")
	add("03-districts.csv", "code,name,parent_code,short_code,lgd_code\nPALAMU,Palamu,JH,JH-PAL,347\nPATNA,Patna,BR,BR-PAT,230\n")
	add("05-blocks.csv", "code,name,parent_code\nBLKJ,Chainpur,PALAMU\nBLKB,Phulwari,PATNA\n")
	vw, err := z.Create("SPJ-GEOGRAPHY-INDIA-2026/07-villages-panchayats.csv")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(vw, "code,name,parent_code,lgd_code,record_type")
	const villages = 919603
	for i := 1; i <= villages; i++ {
		if i <= 459802 {
			fmt.Fprintf(vw, "V-%d,Village %d,BLKJ,%d,VILLAGE\n", i, i, i)
		} else {
			lgd := i - 459802
			fmt.Fprintf(vw, "GP-%d,Panchayat %d,BLKB,%d,PANCHAYAT\n", lgd, lgd, lgd)
		}
	}
	// 1 country + 2 states + 2 districts + 2 blocks + 919603 villages = 919610. Post offices fill the package to 1,114,600.
	pw, err := z.Create("SPJ-GEOGRAPHY-INDIA-2026/09-post-offices.csv")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintln(pw, "code,name,parent_code,pin")
	need := 1114600 - 919610
	for i := 1; i <= need; i++ {
		fmt.Fprintf(pw, "PO%d,Office %d,PALAMU,%06d\n", i, i, 100000+i%899999)
	}
	add("district-coverage.csv", "state,districts\nJH,1\n")
	add("validation.csv", "check,result\nrows,ok\n")
	add("review/notes.csv", "reason\nleft for review\n")
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
