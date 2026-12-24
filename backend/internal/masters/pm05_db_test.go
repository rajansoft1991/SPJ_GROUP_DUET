package masters_test

// PM-05 database tests: product attributes as controlled lists. Real handlers, PostgreSQL with every
// migration applied (TEST_DATABASE_URL, skipped without it). Synthetic data only.

import (
	"net/http"
	"testing"
)

func valueID(t *testing.T, attr map[string]any, value string) string {
	t.Helper()
	for _, v := range attr["values"].([]any) {
		if m := v.(map[string]any); m["value"] == value {
			return m["id"].(string)
		}
	}
	t.Fatalf("no value %s in %v", value, attr)
	return ""
}

func productAttr(out map[string]any, code string) map[string]any {
	for _, e := range out["attributes"].([]any) {
		m := e.(map[string]any)
		if m["attribute"].(map[string]any)["code"] == code {
			return m
		}
	}
	return nil
}

// An attribute is defined once for the group with its values, for every product or one category. A
// product takes one value per attribute that applies to it, from the list only, and may change it
// after items are linked. Group B never sees group A's attributes.
func TestProductAttributes(t *testing.T) {
	w := pmWorld(t)
	w.um01Roles("pc", "master.product_category")
	cat := w.create("pcEditor", "/masters/product-categories", map[string]any{"code": "CEMENT", "name": "Cement"})
	cem := w.create("pmEditor", "/masters/products", map[string]any{"code": "CEM-PPC", "name": "PPC Cement", "kind": "goods", "hsn": "2523", "gstRate": "18", "unit": "KGS", "categoryId": cat})
	sugar := w.create("pmEditor", "/masters/products", map[string]any{"code": "SUGAR", "name": "Sugar", "kind": "goods", "hsn": "1701", "gstRate": "5", "unit": "KGS"})

	for _, c := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"code": "g", "name": "Grade", "values": []string{"43"}}, "code"},
		{map[string]any{"code": "GRADE", "name": "G", "values": []string{"43"}}, "name"},
		{map[string]any{"code": "GRADE", "name": "Grade", "values": []string{" "}}, "values"},
		{map[string]any{"code": "GRADE", "name": "Grade", "values": []string{"43", "43 "}}, "values"},
		{map[string]any{"code": "GRADE", "name": "Grade", "values": []string{"43"}, "categoryId": sugar}, "categoryId"},
	} {
		if st, out := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/attributes", c.body); st != http.StatusUnprocessableEntity || fieldOf(out, c.field) == "" {
			t.Fatalf("%v: %d %v", c.body, st, out)
		}
	}
	if st, _ := w.call("pmCompanyEditor", http.MethodPost, w.a1, "/masters/products/attributes", map[string]any{"code": "GRADE", "name": "Grade", "values": []string{"43"}}); st != http.StatusForbidden {
		t.Fatalf("company-level editor: %d", st)
	}
	st, grade := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/attributes", map[string]any{"code": "grade", "name": "Grade", "values": []string{"43", "53"}, "categoryId": cat})
	if st != http.StatusCreated || grade["category"].(map[string]any)["code"] != "CEMENT" || len(grade["values"].([]any)) != 2 {
		t.Fatalf("grade: %d %v", st, grade)
	}
	st, pack := w.call("pmEditor", http.MethodPost, w.a1, "/masters/products/attributes", map[string]any{"code": "QUALITY", "name": "Quality", "values": []string{"Premium", "Regular"}})
	if st != http.StatusCreated || pack["category"] != nil {
		t.Fatalf("quality: %d %v", st, pack)
	}
	gid, qid := grade["id"].(string), pack["id"].(string)

	// Sugar sees only Quality; the cement product sees both.
	if _, out := w.call("pmViewer", http.MethodGet, w.a2, "/masters/products/"+sugar+"/attributes", nil); len(out["attributes"].([]any)) != 1 || productAttr(out, "QUALITY") == nil {
		t.Fatalf("sugar: %v", out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+sugar+"/attributes", map[string]any{"values": map[string]string{gid: valueID(t, grade, "43")}}); st != http.StatusUnprocessableEntity || fieldOf(out, "values."+gid) == "" {
		t.Fatalf("grade on sugar: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+cem+"/attributes", map[string]any{"values": map[string]string{gid: valueID(t, pack, "Premium")}}); st != http.StatusUnprocessableEntity || fieldOf(out, "values."+gid) == "" {
		t.Fatalf("value of another attribute: %d %v", st, out)
	}
	st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+cem+"/attributes", map[string]any{"values": map[string]string{gid: valueID(t, grade, "43"), qid: valueID(t, pack, "Premium")}})
	if st != http.StatusOK || productAttr(out, "GRADE")["value"] != "43" || productAttr(out, "QUALITY")["value"] != "Premium" {
		t.Fatalf("set: %d %v", st, out)
	}

	// Add a value, make one inactive: the product keeps 43, cannot newly take an inactive value.
	st, grade = w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/attributes/"+gid, map[string]any{"values": []string{"OPC 53"}, "version": 1})
	if st != http.StatusOK || len(grade["values"].([]any)) != 3 {
		t.Fatalf("add value: %d %v", st, grade)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/attributes/"+gid+"/values/"+valueID(t, grade, "53"), map[string]any{"isActive": false}); st != http.StatusOK {
		t.Fatalf("value inactive: %d", st)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+cem+"/attributes", map[string]any{"values": map[string]string{gid: valueID(t, grade, "53")}}); st != http.StatusUnprocessableEntity {
		t.Fatalf("inactive value: %d %v", st, out)
	}
	if st, _ := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/attributes/"+gid, map[string]any{"name": "Cement grade", "version": 1}); st != http.StatusConflict {
		t.Fatalf("stale: %d", st)
	}
	// Quality cannot narrow to the Cement category once sugar, outside it, has a Quality value.
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+sugar+"/attributes", map[string]any{"values": map[string]string{qid: valueID(t, pack, "Regular")}}); st != http.StatusOK {
		t.Fatalf("sugar quality: %d %v", st, out)
	}
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/attributes/"+qid, map[string]any{"categoryId": cat, "version": 1}); st != http.StatusUnprocessableEntity || fieldOf(out, "categoryId") == "" {
		t.Fatalf("narrow with sugar outside: %d %v", st, out)
	}
	// Clearing a value.
	if st, out := w.call("pmEditor", http.MethodPut, w.a1, "/masters/products/"+cem+"/attributes", map[string]any{"values": map[string]string{qid: ""}}); st != http.StatusOK || productAttr(out, "QUALITY")["value"] != nil {
		t.Fatalf("clear: %d %v", st, out)
	}

	if st, out := w.call("pmOther", http.MethodGet, w.b1, "/masters/products/attributes", nil); st != http.StatusOK || len(out["attributes"].([]any)) != 0 {
		t.Fatalf("group B: %d %v", st, out)
	}
	_, out = w.call("pmViewer", http.MethodGet, w.a1, "/masters/products/"+cem+"/history", nil)
	n := 0
	for _, h := range out["history"].([]any) {
		if h.(map[string]any)["action"] == "master.product_attributes_changed" {
			n++
		}
	}
	if n != 2 {
		t.Fatalf("history: %v", out)
	}
}
