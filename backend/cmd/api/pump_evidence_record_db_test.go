//go:build !commononly

package main

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

// TestPumpEvidenceRecord is FP-17 on synthetic data. A retained-posting round's record must be a
// well-formed list of what the shift posted: wrong-type lists, a record that names neither the ids
// nor the numbers of a kind, malformed allocations, a missing list in a current-generation record,
// duplicate links, a document renumbered under the same id, and a document whose party, date or
// amount changed since the reopen each put the shift in recovery (inconsistent), refuse the reclose
// and change no record. A record of an older generation (numbers only) stays legitimate and is
// checked on what it holds; nothing is filled in for it. A zero-document correction stands.
func TestPumpEvidenceRecord(t *testing.T) {
	f := newFPRWorld(t)
	w := f.w
	ctx := context.Background()
	day := f.day(t, 3)
	sh := f.openShift(t, day, map[string]string{f.nozM: "0", f.nozD: "0"})
	f.sell(t, sh, "100", "200", 100, 200)
	w.must(200, "POST", f.base+"/shifts/"+sh+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	var raw string
	if err := w.pool.QueryRow(ctx, `SELECT before::text FROM pump_shift_corrections WHERE shift_id = $1 AND round = 1`, sh).Scan(&raw); err != nil {
		t.Fatal(err)
	}
	var rec map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &rec); err != nil {
		t.Fatal(err)
	}
	if string(rec["evidence"]) != "2" || !strings.Contains(string(rec["docs"]), "invoice|") || !strings.Contains(string(rec["docs"]), "|customer:") {
		t.Fatalf("the reopen did not record generation 2 with each document's party, date and amount: %s / %s", rec["evidence"], rec["docs"])
	}
	if v := f.view(t, sh); v.Recovery != nil {
		t.Fatalf("a standing correction reads recovery: %+v", v.Recovery)
	}
	var invM, noM string
	if err := w.pool.QueryRow(ctx, `SELECT i.id::text, i.invoice_no FROM pump_resolutions r JOIN sales_invoices i ON i.id = r.invoice_id WHERE r.shift_id = $1 AND r.item_id = $2`, sh, f.ms).Scan(&invM, &noM); err != nil {
		t.Fatal(err)
	}
	records := func() string {
		t.Helper()
		var s string
		if err := w.pool.QueryRow(ctx, `SELECT
			(SELECT string_agg(id::text || ':' || status || ':' || COALESCE(invoice_no, '') || ':' || total::text, ',' ORDER BY id) FROM sales_invoices WHERE company_id = $1) || '|' ||
			(SELECT string_agg(id::text || ':' || status, ',' ORDER BY id) FROM journal_entries WHERE company_id = $1) || '|' ||
			(SELECT string_agg(s.status || ':' || s.correction_round, ',' ORDER BY s.shift_no) FROM pump_shifts s WHERE s.company_id = $1)`, w.co).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	edit := func(expr string) string {
		return `UPDATE pump_shift_corrections SET before = ` + expr + ` WHERE shift_id = '` + sh + `' AND round = 1`
	}
	restore := edit(`'` + strings.ReplaceAll(raw, "'", "''") + `'::jsonb`)
	firstInvID := func() string {
		var ids []string
		_ = json.Unmarshal(rec["invoiceIds"], &ids)
		return ids[0]
	}()
	cases := []struct {
		name, want  string
		break_, fix []string
	}{
		{"receipt ids of the wrong type", "receipt ids is not a list", []string{edit(`jsonb_set(before, '{receiptIds}', '"not a list"')`)}, nil},
		{"receipt ids holding a number", "receipt ids holds an entry that is not text", []string{edit(`jsonb_set(before, '{receiptIds}', '[1]')`)}, nil},
		{"both receipt keys missing", "has no receipt ids", []string{edit(`before - 'receiptIds' - 'receipts'`)}, nil},
		{"allocations not a list", "receipt allocations is not a list", []string{edit(`jsonb_set(before, '{allocations}', '{"a": 1}')`)}, nil},
		{"allocations malformed", "receipt allocations cannot be read", []string{edit(`jsonb_set(before, '{allocations}', '["garbage"]')`)}, nil},
		{"stock moves omitted", "has no stock moves", []string{edit(`before - 'stockMoves'`)}, nil},
		{"a duplicate link", "names " + firstInvID + " twice", []string{edit(`jsonb_set(before, '{invoiceIds}', (before -> 'invoiceIds') || to_jsonb('` + firstInvID + `'::text))`)}, nil},
		{"a number recorded for the same id differs", "keep their ids but their numbers changed", []string{edit(`jsonb_set(before, '{invoices}', (before -> 'invoices') - '` + noM + `' || '["OTHER-NO"]'::jsonb)`)}, nil},
		{"a document's amount changed in Common", "amount 10000.00 to 9000.00",
			[]string{`ALTER TABLE sales_invoices DISABLE TRIGGER USER`, `UPDATE sales_invoices SET total = 9000 WHERE id = '` + invM + `'`},
			[]string{`UPDATE sales_invoices SET total = 10000 WHERE id = '` + invM + `'`, `ALTER TABLE sales_invoices ENABLE TRIGGER USER`}},
		{"a document's date changed in Common", "date ",
			[]string{`ALTER TABLE sales_invoices DISABLE TRIGGER USER`, `UPDATE sales_invoices SET invoice_date = invoice_date - 1 WHERE id = '` + invM + `'`},
			[]string{`UPDATE sales_invoices SET invoice_date = invoice_date + 1 WHERE id = '` + invM + `'`, `ALTER TABLE sales_invoices ENABLE TRIGGER USER`}},
		{"a recorded party differs", ": party", []string{edit(`jsonb_set(before, '{docs}', (SELECT jsonb_agg(CASE WHEN e LIKE 'invoice|` + invM + `|%' THEN regexp_replace(e, '\|customer:[^|]*\|', '|customer:00000000-0000-0000-0000-000000000000|') ELSE e END) FROM jsonb_array_elements_text(before -> 'docs') e))`)}, nil},
		{"a docs entry that cannot be read", "cannot be read: broken", []string{edit(`jsonb_set(before, '{docs}', (before -> 'docs') || '["broken"]'::jsonb)`)}, nil},
		// FP-21: exactly one readable fact of the right kind per recorded document, none for others.
		{"docs emptied", "has no party, date and amount for the invoice", []string{edit(`jsonb_set(before, '{docs}', '[]')`)}, nil},
		{"a receipt's fact missing", "has no party, date and amount for the receipt", []string{edit(`jsonb_set(before, '{docs}', (SELECT COALESCE(jsonb_agg(e), '[]') FROM jsonb_array_elements_text(before -> 'docs') e WHERE e NOT LIKE 'receipt|%'))`)}, nil},
		{"an extra fact for an unlisted document", "facts for documents it does not list", []string{edit(`jsonb_set(before, '{docs}', (before -> 'docs') || '["invoice|00000000-0000-0000-0000-0000000000aa|X-1|customer:00000000-0000-0000-0000-000000000001|2027-01-01|1.00"]'::jsonb)`)}, nil},
		{"the same id twice with another amount", "names a document more than once: " + invM, []string{edit(`jsonb_set(before, '{docs}', (before -> 'docs') || (SELECT to_jsonb(regexp_replace(e, '\|[^|]*$', '|1.00')) FROM jsonb_array_elements_text(before -> 'docs') e WHERE e LIKE 'invoice|` + invM + `|%'))`)}, nil},
		{"a recorded amount differs", "amount 1.00 to 10000.00", []string{edit(`jsonb_set(before, '{docs}', (SELECT jsonb_agg(CASE WHEN e LIKE 'invoice|` + invM + `|%' THEN regexp_replace(e, '\|[^|]*$', '|1.00') ELSE e END) FROM jsonb_array_elements_text(before -> 'docs') e))`)}, nil},
		{"an invoice's fact recorded as a receipt", "call it a receipt", []string{edit(`jsonb_set(before, '{docs}', (SELECT jsonb_agg(CASE WHEN e LIKE 'invoice|` + invM + `|%' THEN 'receipt' || substr(e, 8) ELSE e END) FROM jsonb_array_elements_text(before -> 'docs') e))`)}, nil},
		{"a generation marker as text", "generation marker that cannot be read", []string{edit(`jsonb_set(before, '{evidence}', '"2"')`)}, nil},
		{"a generation never written", "generation marker that cannot be read: 3", []string{edit(`jsonb_set(before, '{evidence}', '3')`)}, nil},
		{"a fractional generation", "generation marker that cannot be read: 2.5", []string{edit(`jsonb_set(before, '{evidence}', '2.5')`)}, nil},
		{"a bad marker hiding a missing list", "has no stock moves", []string{edit(`jsonb_set(before - 'stockMoves', '{evidence}', '"old"')`)}, nil},
		{"a wrong journal number under the right id", "journal keeps its id but its number differs", []string{edit(`jsonb_set(before, '{journals}', '["JV-WRONG"]')`)}, nil},
	}
	for _, c := range cases {
		for _, q := range c.break_ {
			w.run(q)
		}
		pre := records()
		v := f.view(t, sh)
		if v.Status != "correction" || v.Recovery == nil || v.Recovery.Cause != "inconsistent" || !strings.Contains(v.Recovery.Message+strings.Join(v.Recovery.Reasons, " "), c.want) {
			t.Fatalf("%s: shift shows %+v", c.name, v.Recovery)
		}
		if st, b := w.call("POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh)); st != 409 || !strings.Contains(string(b), "recovery_required") {
			t.Fatalf("%s: reclose %d %s", c.name, st, b)
		}
		if post := records(); post != pre {
			t.Fatalf("%s: a refused step changed a record:\n%s\n%s", c.name, pre, post)
		}
		for _, q := range c.fix {
			w.run(q)
		}
		w.run(restore)
		if v := f.view(t, sh); v.Recovery != nil {
			t.Fatalf("%s: put right, still %+v", c.name, v.Recovery)
		}
	}

	// An older record (written before FPR-04: numbers only, no ids, allocations, stock moves,
	// documents or generation) is legitimate as written: checked on its numbers, not filled in.
	w.run(edit(`before - 'evidence' - 'docs' - 'stockMoves' - 'invoiceIds' - 'receiptIds' - 'journalIds' - 'allocations'`))
	if v := f.view(t, sh); v.Recovery != nil {
		t.Fatalf("a legacy numbers-only record reads recovery: %+v", v.Recovery)
	}
	// Checked on what it holds: a recorded number no longer linked is still caught.
	w.run(edit(`jsonb_set(before, '{invoices}', (before -> 'invoices') - '` + noM + `')`))
	if v := f.view(t, sh); v.Recovery == nil || v.Recovery.Cause != "inconsistent" {
		t.Fatalf("a legacy record with a wrong number list stands: %+v", v.Recovery)
	}
	// With neither ids nor numbers for invoices, an older record is incomplete too.
	w.run(edit(`before - 'invoices'`))
	if v := f.view(t, sh); v.Recovery == nil || !strings.Contains(v.Recovery.Message+strings.Join(v.Recovery.Reasons, " "), "does not name the shift's invoices") {
		t.Fatalf("a record naming no invoices stands: %+v", v.Recovery)
	}
	w.run(restore)
	w.must(200, "POST", f.base+"/shifts/"+sh+"/close", closeBody(t, w, f.base, sh))

	// A genuine zero-document correction: generation 2, empty lists, and it stands.
	sh2 := f.openShift(t, day, nil)
	f.sell(t, sh2, "100", "200", 0, 0)
	w.must(200, "POST", f.base+"/shifts/"+sh2+"/reopen", map[string]any{"reason": "Supervisor name was wrong"})
	var docs, gen string
	if err := w.pool.QueryRow(ctx, `SELECT (before -> 'docs')::text, (before -> 'evidence')::text FROM pump_shift_corrections WHERE shift_id = $1`, sh2).Scan(&docs, &gen); err != nil || docs != "[]" || gen != "2" {
		t.Fatalf("zero-document record: docs %s gen %s %v", docs, gen, err)
	}
	if v := f.view(t, sh2); v.Recovery != nil {
		t.Fatalf("a zero-document correction reads recovery: %+v", v.Recovery)
	}
	w.must(200, "POST", f.base+"/shifts/"+sh2+"/close", closeBody(t, w, f.base, sh2))
}
