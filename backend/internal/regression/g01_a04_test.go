package regression

import (
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestG01_A04_RepeatWritesKeepTheFirstDocument covers a repeated save and a repeated CSV import.
// The same key with the same body returns the first document. The same key with a changed body
// is refused and the first document stays. A different key may make a second document.
// Reference stays optional.
func TestG01_A04_RepeatWritesKeepTheFirstDocument(t *testing.T) {
	need(t)
	if !fixPresent(t, "backend/internal/sales/invoices.go", "idem.Hold") {
		baselineA04(t)
		return
	}
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	ho := br("SPJT", "HO")
	item := mkItem(t, a, "SPJT", unique("R4"), "7306", "NOS", "100", "60", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	body := map[string]any{
		"branchId": ho, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"notes": "first save", "lines": lines(line{item, "7306", "NOS", "1", "100", "18"}),
	}
	key := uuid.NewString()
	st, raw := a.callKey("POST", pre+"/sales/invoices", key, body)
	if st != http.StatusCreated {
		t.Fatalf("first save: %d %s", st, clip(raw))
	}
	id := decode(t, raw).P("id").S()
	st, raw = a.callKey("POST", pre+"/sales/invoices", key, body)
	if st != http.StatusOK || decode(t, raw).P("id").S() != id {
		t.Fatalf("same key and body: %d %s, want the first invoice %s", st, clip(raw), id)
	}
	changed := map[string]any{
		"branchId": ho, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"notes": "edited retry", "lines": lines(line{item, "7306", "NOS", "2", "100", "18"}),
	}
	st, raw = a.callKey("POST", pre+"/sales/invoices", key, changed)
	if st != http.StatusConflict || decode(t, raw).P("error.code").S() != "idempotency_mismatch" {
		t.Fatalf("edited retry: %d %s, want 409 idempotency_mismatch", st, clip(raw))
	}
	got := a.get(pre + "/sales/invoices/" + id)
	if got.P("invoice.notes").S() != "first save" && got.P("notes").S() != "first save" {
		t.Errorf("edited retry changed the first invoice: %s", clip([]byte(got.S())))
	}

	key2 := uuid.NewString()
	var mu sync.Mutex
	ids := map[string]int{}
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, raw := a.callKey("POST", pre+"/sales/invoices", key2, body)
			if st != http.StatusCreated && st != http.StatusOK {
				t.Errorf("concurrent retry: %d %s", st, clip(raw))
				return
			}
			mu.Lock()
			ids[decode(t, raw).P("id").S()]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if len(ids) != 1 {
		t.Errorf("concurrent retries made %d invoices, want 1", len(ids))
	}

	code := a.get(pre+"/inventory/items").P("items").Find("id", item).P("code").S()
	custCode := a.get(pre+"/sales/customers").P("items").Find("id", cust).P("code").S()
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1," + demoCode("SPJT", "HO") + "," + custCode + ",," + today() + ",,,,retry," + code + ",,,1,,,,\n"
	before := a.get(pre + "/sales/invoices").P("counts.draft").F()
	ikey := uuid.NewString()
	st, raw = a.callKey("POST", pre+"/sales/invoices/import", ikey, map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK {
		t.Fatalf("import commit: %d %s", st, clip(raw))
	}
	rows := decode(t, raw).P("invoices").Arr()
	if len(rows) == 0 || rows[0].P("id").S() == "" {
		t.Fatalf("import with no reference saved no invoice: %s", clip(raw))
	}
	first := rows[0].P("id").S()
	st, raw = a.callKey("POST", pre+"/sales/invoices/import", ikey, map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK || decode(t, raw).P("invoices").Arr()[0].P("id").S() != first {
		t.Fatalf("import retry: %d %s, want invoice %s", st, clip(raw), first)
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 1 {
		t.Fatalf("import retry left %v new drafts, want 1", n)
	}
	edited := strings.Replace(csv, ",,,1,,,,", ",,,2,,,,", 1)
	st, raw = a.callKey("POST", pre+"/sales/invoices/import", ikey, map[string]any{"csv": edited, "commit": true})
	if st != http.StatusConflict {
		t.Fatalf("edited import retry: %d %s, want 409", st, clip(raw))
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 1 {
		t.Fatalf("edited import retry changed the draft count by %v, want 1", n)
	}
	st, raw = a.callKey("POST", pre+"/sales/invoices/import", uuid.NewString(), map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK || decode(t, raw).P("committed").S() != "true" {
		t.Fatalf("second import with a new key: %d %s", st, clip(raw))
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 2 {
		t.Fatalf("a new key with the same rows made %v drafts, want 2: %s", n, clip(raw))
	}

	ckey := uuid.NewString()
	before = a.get(pre + "/sales/invoices").P("counts.draft").F()
	var wg2 sync.WaitGroup
	seen := map[string]int{}
	for i := 0; i < 4; i++ {
		wg2.Add(1)
		go func() {
			defer wg2.Done()
			st, raw := a.callKey("POST", pre+"/sales/invoices/import", ckey, map[string]any{"csv": csv, "commit": true})
			if st != http.StatusOK {
				t.Errorf("concurrent import: %d %s", st, clip(raw))
				return
			}
			mu.Lock()
			seen[decode(t, raw).P("invoices").Arr()[0].P("id").S()]++
			mu.Unlock()
		}()
	}
	wg2.Wait()
	if len(seen) != 1 {
		t.Errorf("concurrent import retries returned %d invoices, want 1", len(seen))
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 1 {
		t.Errorf("concurrent import retries made %v drafts, want 1", n)
	}
}

func baselineA04(t *testing.T) {
	t.Helper()
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	ho := br("SPJT", "HO")
	item := mkItem(t, a, "SPJT", unique("R4"), "7306", "NOS", "100", "60", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	body := map[string]any{
		"branchId": ho, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"notes": "first save", "lines": lines(line{item, "7306", "NOS", "1", "100", "18"}),
	}
	key := uuid.NewString()
	st, raw := a.callKey("POST", pre+"/sales/invoices", key, body)
	if st != http.StatusCreated {
		t.Fatalf("baseline first save: %d %s", st, clip(raw))
	}
	id := decode(t, raw).P("id").S()
	changed := map[string]any{
		"branchId": ho, "customerId": cust, "invoiceDate": today(), "dueDate": today(),
		"notes": "edited retry", "lines": lines(line{item, "7306", "NOS", "2", "100", "18"}),
	}
	st, raw = a.callKey("POST", pre+"/sales/invoices", key, changed)
	if st != http.StatusOK || decode(t, raw).P("id").S() != id {
		t.Fatalf("baseline edited retry: %d %s, want the old answer that returns the first invoice", st, clip(raw))
	}
	got := a.get(pre + "/sales/invoices/" + id)
	if got.P("invoice.notes").S() != "first save" && got.P("notes").S() != "first save" {
		t.Errorf("baseline edited retry changed the first invoice: %s", clip([]byte(got.S())))
	}
	code := a.get(pre+"/inventory/items").P("items").Find("id", item).P("code").S()
	custCode := a.get(pre+"/sales/customers").P("items").Find("id", cust).P("code").S()
	csv := "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
		"K1," + demoCode("SPJT", "HO") + "," + custCode + ",," + today() + ",,,,retry," + code + ",,,1,,,,\n"
	before := a.get(pre + "/sales/invoices").P("counts.draft").F()
	a.call("POST", pre+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, http.StatusOK)
	a.call("POST", pre+"/sales/invoices/import", map[string]any{"csv": csv, "commit": true}, http.StatusOK)
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 2 {
		t.Errorf("baseline repeated import made %v drafts, want the old duplicate of 2", n)
	}
}
