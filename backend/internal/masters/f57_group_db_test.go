package masters_test

import (
	"net/http"
	"testing"
)

// F57: group masters open with no company, branch or financial year chosen.
func TestF57GroupMasters(t *testing.T) {
	w := newWorld(t)

	status, out := w.callGroup("groupEditor", http.MethodGet, w.gA, "/masters", nil)
	masters, _ := out["masters"].([]any)
	if status != http.StatusOK || len(masters) != 1 {
		t.Fatalf("group editor dashboard: %d %v", status, out)
	}
	status, out = w.callGroup("groupEditor", http.MethodPost, w.gA, "/masters/units", map[string]any{"code": "GRPU", "name": "Group unit"})
	if status != http.StatusCreated {
		t.Fatalf("group editor add: %d %v", status, out)
	}
	status, out = w.callGroup("groupEditor", http.MethodGet, w.gA, "/masters/units?status=all&q=GRPU", nil)
	if status != http.StatusOK || can(out)["create"] != true || can(out)["edit"] != true {
		t.Fatalf("group editor units: %d %v", status, can(out))
	}

	status, out = w.callGroup("companyEditor", http.MethodGet, w.gA, "/masters/units", nil)
	if status != http.StatusOK || can(out)["create"] != false || can(out)["edit"] != false {
		t.Fatalf("company-only user: %d %v", status, can(out))
	}
	if status, _ := w.callGroup("companyEditor", http.MethodPost, w.gA, "/masters/units", map[string]any{"code": "NOPE", "name": "No"}); status != http.StatusForbidden {
		t.Fatalf("company-only user edited a group master: %d", status)
	}

	if status, _ := w.callGroup("viewer", http.MethodGet, w.gA, "/masters/units", nil); status != http.StatusOK {
		t.Fatalf("viewer list: %d", status)
	}
	if status, _ := w.callGroup("viewer", http.MethodPost, w.gA, "/masters/units", map[string]any{"code": "VIEW", "name": "View"}); status != http.StatusForbidden {
		t.Fatalf("viewer added a unit: %d", status)
	}

	if status, _ := w.callGroup("otherGroup", http.MethodGet, w.gA, "/masters", nil); status != http.StatusForbidden {
		t.Fatalf("other group opened group A: %d", status)
	}
	if status, _ := w.callGroup("groupEditor", http.MethodGet, w.gB, "/masters", nil); status != http.StatusForbidden {
		t.Fatalf("group A editor opened group B: %d", status)
	}
	if status, _ := w.callGroup("itemsOnly", http.MethodGet, w.gA, "/masters", nil); status != http.StatusForbidden {
		t.Fatalf("item right opened group masters: %d", status)
	}
	prod := w.role(w.gA, "PRODEDIT", "master.product:VIEW", "master.product:CREATE", "master.product:EDIT")
	w.user("prodEditor", prod, "group")
	if status, _ := w.callGroup("prodEditor", http.MethodGet, w.gA, "/masters/products", nil); status != http.StatusOK {
		t.Fatalf("product list on the group route: %d", status)
	}
	if status, _ := w.callGroup("prodEditor", http.MethodGet, w.gA, "/masters/products/link-review", nil); status == http.StatusOK {
		t.Fatalf("item linking stayed on the group route: %d", status)
	}
}
