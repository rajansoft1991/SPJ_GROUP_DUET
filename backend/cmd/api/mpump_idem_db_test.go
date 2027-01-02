//go:build !commononly

package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// TestMovingPumpIdempotentAdds is MP-07 on the server, synthetic data only. A line or money entry
// sent with an Idempotency-Key is one submission: a retry after a lost answer gets the first id
// (200) and saves nothing twice; the same key with another body is refused and saves nothing; an
// invalid key is refused; a request without a key is saved as before, so intentional equal entries
// stay possible.
func TestMovingPumpIdempotentAdds(t *testing.T) {
	m := newMPWorld(t)
	w := m.w
	m.setupMasters(t)
	today := time.Now().In(time.FixedZone("IST", 5*3600+1800)).Format("2006-01-02")
	q := "?branch=" + m.br
	w.must(200, "POST", m.base+"/mops/standard"+q, nil)
	var ms struct{ Mops []struct{ ID, Name string } }
	if err := json.Unmarshal(w.must(200, "GET", m.base+"/money-masters"+q, nil), &ms); err != nil {
		t.Fatal(err)
	}
	cash := ""
	for _, x := range ms.Mops {
		if x.Name == "Cash" {
			cash = x.ID
		}
	}
	w.must(201, "POST", m.base+"/fills", map[string]any{"unitId": m.tankerA, "qty": "3000"})
	day := w.field(w.must(201, "POST", m.base+"/days", m.dayBody(today, 1)), "id")
	w.must(204, "PUT", m.base+"/days/"+day+"/meters", map[string]any{"lines": []map[string]any{{"unitId": m.tankerA, "opening": "1000"}, {"unitId": m.tankerB, "opening": "500"}, {"unitId": m.fleetMeter, "opening": "0"}}})
	sh := w.field(w.must(201, "POST", m.base+"/days/"+day+"/shifts", map[string]any{"supervisorId": m.supervisor}), "id")
	var s struct{ Version int }
	json.Unmarshal(w.must(200, "GET", m.base+"/shifts/"+sh, nil), &s)
	w.must(200, "PUT", m.base+"/shifts/"+sh+"/tankers", map[string]any{"version": s.Version, "lines": []map[string]any{
		{"unitId": m.tankerA, "closing": "1110", "driverId": m.drvr}, {"unitId": m.tankerB, "closing": "500"}, {"unitId": m.fleetMeter, "closing": "0"}}})
	entries := func() int { return w.count(`SELECT count(*) FROM mpump_entries WHERE shift_id = '` + sh + `'`) }
	lines := func() int { return w.count(`SELECT count(*) FROM mpump_lines WHERE shift_id = '` + sh + `'`) }
	moves := func() int {
		return w.count(`SELECT count(*) FROM mpump_unit_moves WHERE source_id IN (SELECT id FROM mpump_lines WHERE shift_id = '` + sh + `')`)
	}

	// Money entry: one key, sent twice after a lost answer, is one entry.
	entry := map[string]any{"kind": "mop", "mopId": cash, "amount": "500"}
	key := uuid.NewString()
	st, b := w.callH("POST", m.base+"/shifts/"+sh+"/entries", entry, map[string]string{"Idempotency-Key": key})
	if st != http.StatusCreated {
		t.Fatalf("entry: %d %s", st, b)
	}
	first := w.field(b, "id")
	st, b = w.callH("POST", m.base+"/shifts/"+sh+"/entries", entry, map[string]string{"Idempotency-Key": key})
	if st != http.StatusOK || w.field(b, "id") != first || entries() != 1 {
		t.Fatalf("entry retry: %d %s, %d entries", st, b, entries())
	}
	// The same key with another body saves nothing.
	if st, b := w.callH("POST", m.base+"/shifts/"+sh+"/entries", map[string]any{"kind": "mop", "mopId": cash, "amount": "700"}, map[string]string{"Idempotency-Key": key}); st != http.StatusConflict ||
		!strings.Contains(string(b), "idempotency_mismatch") || entries() != 1 {
		t.Fatalf("same key, other entry: %d %s, %d entries", st, b, entries())
	}
	// An invalid key is refused; no key saves as before, and an equal entry on purpose is a new one.
	if st, b := w.callH("POST", m.base+"/shifts/"+sh+"/entries", entry, map[string]string{"Idempotency-Key": "not-a-key"}); st != http.StatusUnprocessableEntity || !strings.Contains(string(b), "idempotencyKey") || entries() != 1 {
		t.Fatalf("invalid key: %d %s", st, b)
	}
	w.must(201, "POST", m.base+"/shifts/"+sh+"/entries", entry)
	w.mustH(201, "POST", m.base+"/shifts/"+sh+"/entries", entry, uuid.NewString())
	if n := entries(); n != 3 {
		t.Fatalf("intentional equal entries: %d", n)
	}

	// Tanker line: a transfer sent twice with one key moves stock once.
	line := map[string]any{"kind": "transfer", "unitId": m.tankerA, "toUnitId": m.tankerB, "opening": "1100", "closing": "1110", "remarks": "Synthetic transfer"}
	lkey := uuid.NewString()
	lid := w.field(w.mustH(201, "POST", m.base+"/shifts/"+sh+"/lines", line, lkey), "id")
	nLines, nMoves := lines(), moves()
	st, b = w.callH("POST", m.base+"/shifts/"+sh+"/lines", line, map[string]string{"Idempotency-Key": lkey})
	if st != http.StatusOK || w.field(b, "id") != lid || lines() != nLines || moves() != nMoves {
		t.Fatalf("line retry: %d %s; lines %d to %d, moves %d to %d", st, b, nLines, lines(), nMoves, moves())
	}
}
