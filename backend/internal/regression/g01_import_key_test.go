package regression

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"sync"
	"testing"

	"github.com/google/uuid"
)

// TestG01_ImportKey requires one import key on a sales invoice or purchase bill CSV commit.
// Preview stays key-free. Reference stays optional. A missing key is refused and saves nothing.
func TestG01_ImportKey(t *testing.T) {
	need(t)
	a := login(t, "admin@spj.local")
	pre := co("SPJT")
	item := mkItem(t, a, "SPJT", unique("IK"), "7306", "NOS", "100", "60", "18")
	cust := mkCustomer(t, a, "SPJT", "27")
	sup := mkSupplier(t, a, "SPJT", "27")
	var itemCode, custCode, supCode string
	if err := dbPool(t).QueryRow(context.Background(), `SELECT code FROM items WHERE id=$1`, item).Scan(&itemCode); err != nil {
		t.Fatal(err)
	}
	if err := dbPool(t).QueryRow(context.Background(), `SELECT code FROM customers WHERE id=$1`, cust).Scan(&custCode); err != nil {
		t.Fatal(err)
	}
	if err := dbPool(t).QueryRow(context.Background(), `SELECT code FROM suppliers WHERE id=$1`, sup).Scan(&supCode); err != nil {
		t.Fatal(err)
	}
	salesCSV := func(qty string) string {
		return "Invoice key,Branch code,Customer code,Customer GSTIN,Invoice date,Due date,Place of supply,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
			"K1," + demoCode("SPJT", "HO") + "," + custCode + ",," + today() + ",,,,key," + itemCode + ",,," + qty + ",,,,\n"
	}
	billCSV := func(no, qty string) string {
		return "Bill key,Branch code,Supplier code,Supplier GSTIN,Supplier invoice no,Supplier invoice date,Bill date,Due date,Place of supply,Reverse charge,Reference,Notes,Item code,Description,HSN/SAC,Quantity,Unit,Rate,Discount %,GST %\n" +
			"B1," + demoCode("SPJT", "HO") + "," + supCode + ",," + no + "," + today() + ",,,,N,,," + itemCode + ",,," + qty + ",,60,,18\n"
	}

	if baselineAPI() {
		before := a.get(pre + "/sales/invoices").P("counts.draft").F()
		a.call("POST", pre+"/sales/invoices/import", map[string]any{"csv": salesCSV("1"), "commit": true}, http.StatusOK)
		a.call("POST", pre+"/sales/invoices/import", map[string]any{"csv": salesCSV("1"), "commit": true}, http.StatusOK)
		if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 2 {
			t.Errorf("baseline sales import without a key made %v drafts, want the old duplicate of 2", n)
		}
		bills := billCSV(unique("SI"), "1")
		before = a.get(pre + "/purchase/bills").P("counts.draft").F()
		a.call("POST", pre+"/purchase/bills/import", map[string]any{"csv": bills, "commit": true}, http.StatusOK)
		st, raw := a.do("POST", pre+"/purchase/bills/import", map[string]any{"csv": bills, "commit": true})
		t.Logf("baseline purchase import without a key: second commit %d %s; drafts changed by %v", st, clip(raw), a.get(pre+"/purchase/bills").P("counts.draft").F()-before)
		return
	}

	salesPath := pre + "/sales/invoices/import"
	billPath := pre + "/purchase/bills/import"
	checkImportKey(t, a, salesPath, pre+"/sales/invoices", salesCSV("1"), salesCSV("2"), salesCSV("1"))
	billNo := unique("SI")
	checkImportKey(t, a, billPath, pre+"/purchase/bills", billCSV(billNo, "1"), billCSV(billNo, "2"), billCSV(unique("SI"), "1"))

	// A deliberate new sales import uses a new key and may save the same optional-reference rows again.
	before := a.get(pre + "/sales/invoices").P("counts.draft").F()
	st, raw := a.callKey("POST", salesPath, uuid.NewString(), map[string]any{"csv": salesCSV("1"), "commit": true})
	if st != http.StatusOK {
		t.Fatalf("new sales import key: %d %s", st, clip(raw))
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - before; n != 1 {
		t.Errorf("new sales import key saved %v drafts, want 1", n)
	}
	before = a.get(pre + "/purchase/bills").P("counts.draft").F()
	st, raw = a.callKey("POST", billPath, uuid.NewString(), map[string]any{"csv": billCSV(unique("SI"), "1"), "commit": true})
	if st != http.StatusOK {
		t.Fatalf("new purchase import key: %d %s", st, clip(raw))
	}
	if n := a.get(pre+"/purchase/bills").P("counts.draft").F() - before; n != 1 {
		t.Errorf("new purchase import key saved %v drafts, want 1", n)
	}

	// The same key on the other import is a different operation. Nothing new is saved.
	key := uuid.NewString()
	beforeInv := a.get(pre + "/sales/invoices").P("counts.draft").F()
	beforeBill := a.get(pre + "/purchase/bills").P("counts.draft").F()
	st, raw = a.callKey("POST", salesPath, key, map[string]any{"csv": salesCSV("1"), "commit": true})
	if st != http.StatusOK {
		t.Fatalf("sales commit for the cross-operation check: %d %s", st, clip(raw))
	}
	st, raw = a.callKey("POST", billPath, key, map[string]any{"csv": billCSV(unique("SI"), "1"), "commit": true})
	if st != http.StatusConflict {
		t.Errorf("purchase commit with a sales import key: %d %s, want 409", st, clip(raw))
	}
	if n := a.get(pre+"/sales/invoices").P("counts.draft").F() - beforeInv; n != 1 {
		t.Errorf("cross-operation sales drafts changed by %v, want 1", n)
	}
	if n := a.get(pre+"/purchase/bills").P("counts.draft").F() - beforeBill; n != 0 {
		t.Errorf("cross-operation purchase drafts changed by %v, want 0", n)
	}
}

func checkImportKey(t *testing.T, a *client, path, list, csv, edited, parallel string) {
	t.Helper()
	before := a.get(list).P("counts.draft").F()
	preview, raw := a.do("POST", path, map[string]any{"csv": csv, "commit": false})
	if preview != http.StatusOK {
		t.Fatalf("%s preview without a key: %d %s", path, preview, clip(raw))
	}
	if n := a.get(list).P("counts.draft").F() - before; n != 0 {
		t.Fatalf("%s preview changed drafts by %v", path, n)
	}
	for _, bad := range []struct {
		name string
		send func() (int, []byte)
	}{
		{"missing", func() (int, []byte) { return a.do("POST", path, map[string]any{"csv": csv, "commit": true}) }},
		{"blank", func() (int, []byte) {
			return a.callKey("POST", path, "   ", map[string]any{"csv": csv, "commit": true})
		}},
		{"malformed", func() (int, []byte) {
			return a.callKey("POST", path, "not-a-key", map[string]any{"csv": csv, "commit": true})
		}},
		{"zero", func() (int, []byte) {
			return a.callKey("POST", path, uuid.Nil.String(), map[string]any{"csv": csv, "commit": true})
		}},
		{"duplicate", func() (int, []byte) { return callTwoKeys(t, a, path, csv) }},
	} {
		st, body := bad.send()
		if st != http.StatusUnprocessableEntity {
			t.Errorf("%s %s key: %d %s, want 422", path, bad.name, st, clip(body))
		}
	}
	if n := a.get(list).P("counts.draft").F() - before; n != 0 {
		t.Fatalf("%s refused commits changed drafts by %v, want 0", path, n)
	}

	key := uuid.NewString()
	st, raw := a.callKey("POST", path, key, map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK || decode(t, raw).P("committed").S() != "true" {
		t.Fatalf("%s commit: %d %s", path, st, clip(raw))
	}
	// A lost response is the same request again. The first outcome is returned.
	st, raw = a.callKey("POST", path, key, map[string]any{"csv": csv, "commit": true})
	if st != http.StatusOK || decode(t, raw).P("committed").S() != "true" {
		t.Fatalf("%s lost-response retry: %d %s", path, st, clip(raw))
	}
	if n := a.get(list).P("counts.draft").F() - before; n != 1 {
		t.Fatalf("%s repeat saved %v drafts, want 1", path, n)
	}
	st, raw = a.callKey("POST", path, key, map[string]any{"csv": edited, "commit": true})
	if st != http.StatusConflict {
		t.Fatalf("%s changed payload: %d %s, want 409", path, st, clip(raw))
	}
	if n := a.get(list).P("counts.draft").F() - before; n != 1 {
		t.Fatalf("%s changed payload changed drafts by %v, want 1", path, n)
	}

	ckey := uuid.NewString()
	before = a.get(list).P("counts.draft").F()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, raw := a.callKey("POST", path, ckey, map[string]any{"csv": parallel, "commit": true})
			if st != http.StatusOK {
				t.Errorf("%s parallel commit: %d %s", path, st, clip(raw))
			}
		}()
	}
	wg.Wait()
	if n := a.get(list).P("counts.draft").F() - before; n != 1 {
		t.Errorf("%s parallel commits saved %v drafts, want 1", path, n)
	}
}

func callTwoKeys(t *testing.T, c *client, path, csv string) (int, []byte) {
	t.Helper()
	buf, err := json.Marshal(map[string]any{"csv": csv, "commit": true})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequest(http.MethodPost, c.base+path, bytes.NewReader(buf))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Requested-With", "regression")
	req.Header.Add("Idempotency-Key", uuid.NewString())
	req.Header.Add("Idempotency-Key", uuid.NewString())
	if c.branch != "" {
		req.Header.Set("X-Branch-ID", c.branch)
	}
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, out
}
