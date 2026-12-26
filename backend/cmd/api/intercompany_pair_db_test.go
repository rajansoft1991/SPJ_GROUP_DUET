package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// TestIntercompanyPair: one request identity creates one pair, each company confirms its own
// reference, and the pair matches only after both sides. No stock or ledger row is written.
func TestIntercompanyPair(t *testing.T) {
	w := newBillingWorld(t)
	other := uuid.New()
	var typ uuid.UUID
	if err := w.pool.QueryRow(t.Context(), `SELECT business_type_id FROM branch_business_types WHERE company_id = $1`, w.co).Scan(&typ); err != nil {
		t.Fatal(err)
	}
	insertCompany(t, w.pool, other, w.g, "BHO2", "Second identity company", typ)
	w.run(`INSERT INTO company_modules (company_id, module_id, enabled) SELECT $1, id, true FROM modules WHERE code = 'inventory'`, other)

	beforeMoves := w.count(`SELECT count(*) FROM stock_moves`)
	beforeJournals := w.count(`SELECT count(*) FROM journal_entries`)
	key := uuid.NewString()
	body := map[string]any{"targetCompanyId": other.String()}
	id := w.field(w.mustH(http.StatusCreated, "POST", w.base+"/intercompany/pairs", body, key), "id")
	again := w.field(w.mustH(http.StatusOK, "POST", w.base+"/intercompany/pairs", body, key), "id")
	if id != again || w.count(`SELECT count(*) FROM intercompany_pairs`) != 1 {
		t.Fatal("retry created another pair")
	}

	w.must(http.StatusOK, "POST", w.base+"/intercompany/pairs/"+id+"/confirm", map[string]any{"reference": "SRC-1"})
	var mid map[string]any
	if err := json.Unmarshal(w.must(http.StatusOK, "GET", w.base+"/intercompany/pairs", nil), &mid); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(w.must(http.StatusOK, "GET", w.base+"/intercompany/pairs", nil)), `"status":"open"`) {
		t.Fatalf("one side must stay unmatched: %v", mid)
	}
	target := "/c/" + other.String()
	w.must(http.StatusOK, "POST", target+"/intercompany/pairs/"+id+"/confirm", map[string]any{"reference": "TGT-1"})
	got := string(w.must(http.StatusOK, "GET", w.base+"/intercompany/pairs", nil))
	if !strings.Contains(got, `"status":"matched"`) || !strings.Contains(got, "SRC-1") || !strings.Contains(got, "TGT-1") {
		t.Fatalf("matched pair: %s", got)
	}
	if w.count(`SELECT count(*) FROM stock_moves`) != beforeMoves || w.count(`SELECT count(*) FROM journal_entries`) != beforeJournals {
		t.Fatal("the pair posted stock or books")
	}
}
