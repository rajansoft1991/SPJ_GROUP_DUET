package regression

// Administration: database backups (#28), the recycle bin with no hard deletes (#30), the master
// register (#34) and the Unit of Measure master with its history (#35), including the observation
// on repeated submission or editing during a slow Units save.

import (
	"net/http"
	"strings"
	"sync"
	"testing"
)

func TestPR28_BackupCreateListDownloadDelete(t *testing.T) {
	need(t)
	if env.pgBin == "" {
		t.Skip("SKIPPED: no pg_dump folder (set SPJ_PG_BIN); backups need PostgreSQL client tools")
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJT") + "/admin/backups"
	// Backups hold every company, so even a company administrator is refused.
	if st, _ := login(t, "priya@spj.local").status("GET", pre+"/", nil); st != http.StatusForbidden {
		t.Errorf("company admin listing backups: %d, want 403", st)
	}
	f := a.call("POST", pre+"/", nil, http.StatusCreated)
	name := f.P("name").S()
	if name == "" || f.P("size").F() <= 0 {
		t.Fatalf("backup: %s", f.S())
	}
	if !strings.Contains(a.get(pre+"/").S(), name) {
		t.Error("the new backup is not listed")
	}
	st, body, _ := a.raw("GET", pre+"/"+name+"/download", nil)
	if st != http.StatusOK || !strings.HasPrefix(string(body), "PGDMP") {
		t.Errorf("download: %d, starts %q, want a pg_dump custom archive", st, clip(body[:min(len(body), 5)]))
	}
	// A restore needs the word RESTORE typed; without it nothing happens.
	if st, code := a.status("POST", pre+"/"+name+"/restore", map[string]string{"confirm": "yes"}); st != http.StatusUnprocessableEntity {
		t.Errorf("restore without the confirmation word: %d %s, want 422", st, code)
	}
	if st, _ := a.status("GET", pre+"/..%2F..%2Fetc%2Fpasswd/download", nil); st == http.StatusOK {
		t.Error("a path outside the backup folder was served")
	}
	ok(t, a, "DELETE", pre+"/"+name, nil)
	if strings.Contains(a.get(pre+"/").S(), name) {
		t.Error("the deleted backup is still listed")
	}
}

func TestPR30_RecycleBinNoHardDeletes(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	item := mkItem(t, a, "SPJT", unique("RB"), "7306", "NOS", "500", "300", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	inv := mkInvoice(t, a, "SPJT", br("SPJT", "BHW"), cust, line{item, "7306", "NOS", "1", "500", "18"})
	ok(t, a, "DELETE", pre+"/sales/invoices/"+inv, nil)
	if n := scalar[int64](t, dbPool(t), `SELECT count(*) FROM sales_invoices WHERE id = $1 AND deleted_at IS NOT NULL`, inv); n != 1 {
		t.Fatalf("the deleted draft is not kept with a deletion mark (rows %d)", n)
	}
	if st, _ := a.status("GET", pre+"/sales/invoices/"+inv, nil); st != http.StatusNotFound {
		t.Errorf("opening a deleted draft: %d, want 404", st)
	}
	if !strings.Contains(a.get(pre+"/recycle-bin").S(), inv) {
		t.Fatal("the deleted draft is not in the recycle bin")
	}
	// Who may see the bin: a storekeeper may not.
	if st, _ := login(t, "store@spj.local").status("GET", pre+"/recycle-bin", nil); st != http.StatusForbidden {
		t.Errorf("storekeeper reading the recycle bin: %d, want 403", st)
	}
	ok(t, a, "POST", pre+"/recycle-bin/sales_invoice/"+inv+"/restore", nil)
	if s := a.get(pre + "/sales/invoices/" + inv).P("status").S(); s != "draft" {
		t.Errorf("restored invoice status %q, want draft", s)
	}
	if n := postings(t, inv); n != 0 {
		t.Errorf("delete and restore posted %d journal entries", n)
	}
}

func TestPR34_MasterRegister(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	d := a.get(co("SPJT") + "/masters/")
	if !strings.Contains(d.S(), "units") && !strings.Contains(d.S(), "Unit") {
		t.Errorf("the master register does not list units: %s", clip([]byte(d.S())))
	}
	// A user with no master right is refused.
	if st, _ := login(t, "cashier@spj.local").status("GET", co("SPJR")+"/masters/", nil); st != http.StatusForbidden {
		t.Errorf("cashier reading the master register: %d, want 403", st)
	}
}

func TestPR35_UnitsWithHistoryAndConcurrentSaves(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT") + "/masters/units"
	code := "R" + strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r
		}
		return 'Q'
	}, strings.ToUpper(unique("")))[:6]
	// Repeated submission of the same new unit: exactly one is made.
	var wg sync.WaitGroup
	sts := make([]int, 4)
	for i := range sts {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sts[i], _ = a.do("POST", pre, map[string]any{"code": code, "name": "Regression bundle"})
		}(i)
	}
	wg.Wait()
	made := 0
	for _, s := range sts {
		if s == http.StatusCreated || s == http.StatusOK {
			made++
		}
	}
	rows := scalar[int64](t, dbPool(t), `SELECT count(*) FROM units_of_measure WHERE code = $1`, code)
	t.Logf("OBSERVATION #35 repeated create: statuses %v, rows %d (reproduced if rows > 1)", sts, rows)
	if rows != 1 || made != 1 {
		t.Errorf("four submissions of one new unit made %d rows (%d successes), want 1", rows, made)
	}
	u := a.get(pre + "?q=" + code).P("units").Find("code", code)
	id, ver := u.P("id").S(), atoi(u.P("version").S())
	// Two edits at once from the same version: one wins, the other is told it changed.
	names := []string{"Regression bundle one", "Regression bundle two"}
	res := make([]int, 2)
	for i := range names {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			res[i], _ = a.do("PUT", pre+"/"+id, map[string]any{"name": names[i], "version": ver})
		}(i)
	}
	wg.Wait()
	wins := 0
	for _, s := range res {
		if s == http.StatusOK || s == http.StatusNoContent {
			wins++
		}
	}
	t.Logf("OBSERVATION #35 concurrent edit: statuses %v (reproduced if both succeed silently)", res)
	if wins != 1 {
		t.Errorf("two edits from one version: %d succeeded, want 1 (the other must get a conflict)", wins)
	}
	h := a.get(pre + "/" + id + "/history")
	if !strings.Contains(h.S(), "Regression bundle") {
		t.Errorf("unit history is missing the changes: %s", clip([]byte(h.S())))
	}
	if st, _ := a.status("PUT", pre+"/"+id, map[string]any{"name": "No version"}); st != http.StatusBadRequest {
		t.Errorf("an edit without a version: %d, want 400", st)
	}
}
