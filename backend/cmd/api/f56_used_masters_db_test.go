package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestUsedReferenceMastersStay is the T22 proof that a group reference entry used by a
// company item or employee cannot go to the recycle bin, while an unused entry can be
// recycled and restored. Synthetic data only.
func TestUsedReferenceMastersStay(t *testing.T) {
	w := newBillingWorld(t, "hr")
	base := w.base + "/masters/ref"
	type entry struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Name    string `json:"name"`
		Version int    `json:"version"`
		Deleted bool   `json:"deleted"`
	}
	create := func(key string, body map[string]any) entry {
		t.Helper()
		var e entry
		if err := json.Unmarshal(w.must(http.StatusCreated, "POST", base+"/"+key, body), &e); err != nil {
			t.Fatal(err)
		}
		return e
	}

	hsn := create("hsn-sac", map[string]any{"code": "8418", "name": "Refrigerators", "ref": "18"})
	st, raw := w.call("DELETE", fmt.Sprintf("%s/hsn-sac/%s?version=%d", base, hsn.ID, hsn.Version), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "in_use") {
		t.Fatalf("used HSN recycled: %d %s", st, raw)
	}

	other := uuid.New()
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM company_business_types WHERE company_id = $1 LIMIT 1`, w.co).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	insertCompany(t, w.pool, other, w.g, "F562", "Second synthetic company", typ)
	w.run(`INSERT INTO items (id, company_id, code, name, kind, hsn_code, unit, sale_price, purchase_price, gst_rate, reorder_level)
		VALUES ($1, $2, 'F56O1', 'Other company goods', 'goods', '8420', 'NOS', 10, 5, 18, 0)`, uuid.New(), other)
	otherHSN := create("hsn-sac", map[string]any{"code": "8420", "name": "Other company HSN", "ref": "18"})
	st, raw = w.call("DELETE", fmt.Sprintf("%s/hsn-sac/%s?version=%d", base, otherHSN.ID, otherHSN.Version), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "in_use") {
		t.Fatalf("HSN used only in the other company recycled: %d %s", st, raw)
	}

	unused := create("hsn-sac", map[string]any{"code": "8419", "name": "Unused heaters", "ref": "18"})
	w.must(http.StatusNoContent, "DELETE", fmt.Sprintf("%s/hsn-sac/%s?version=%d", base, unused.ID, unused.Version), nil)
	var restored entry
	if err := json.Unmarshal(w.must(http.StatusOK, "POST", base+"/hsn-sac/"+unused.ID+"/restore", nil), &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Deleted || restored.Code != "8419" {
		t.Fatalf("unused HSN restore: %+v", restored)
	}

	dept := create("departments", map[string]any{"code": "ACC", "name": "Accounts"})
	desig := create("designations", map[string]any{"code": "CLK", "name": "Clerk", "parentId": dept.ID})
	w.must(http.StatusCreated, "POST", w.base+"/hr/employees", map[string]any{
		"code": "F56D1", "name": "Synthetic clerk", "branchId": w.br.String(),
		"designation": "Clerk", "department": "Accounts", "joiningDate": w.day,
	})
	st, raw = w.call("DELETE", fmt.Sprintf("%s/departments/%s?version=%d", base, dept.ID, dept.Version), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "in_use") {
		t.Fatalf("used department recycled: %d %s", st, raw)
	}
	st, raw = w.call("DELETE", fmt.Sprintf("%s/designations/%s?version=%d", base, desig.ID, desig.Version), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "in_use") {
		t.Fatalf("used designation recycled: %d %s", st, raw)
	}

	var renamed struct {
		Entry entry `json:"entry"`
	}
	if err := json.Unmarshal(w.must(http.StatusOK, "PUT", base+"/departments/"+dept.ID, map[string]any{
		"version": dept.Version, "name": "Accounts office",
	}), &renamed); err != nil {
		t.Fatal(err)
	}
	if renamed.Entry.Version == 0 || renamed.Entry.Name != "Accounts office" {
		t.Fatalf("department rename: %+v", renamed.Entry)
	}
	st, raw = w.call("DELETE", fmt.Sprintf("%s/departments/%s?version=%d", base, dept.ID, renamed.Entry.Version), nil)
	if st != http.StatusConflict || !strings.Contains(string(raw), "in_use") {
		t.Fatalf("renamed department recycled while employees still use the old name: %d %s", st, raw)
	}

	free := create("departments", map[string]any{"code": "STO", "name": "Stores"})
	w.must(http.StatusNoContent, "DELETE", fmt.Sprintf("%s/departments/%s?version=%d", base, free.ID, free.Version), nil)
	if err := json.Unmarshal(w.must(http.StatusOK, "POST", base+"/departments/"+free.ID+"/restore", nil), &restored); err != nil {
		t.Fatal(err)
	}
	if restored.Deleted || restored.Code != "STO" {
		t.Fatalf("unused department restore: %+v", restored)
	}
}
