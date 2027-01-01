package pump

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FPR-04: a retained-posting correction is trusted only while the shift's own postings still stand.
// The round's record (written when the shift was reopened) names the invoices, receipts, receipt
// allocations and journal the shift had posted; the check compares them with what the shift's rows
// link to now and what Common holds for each. Nothing is inferred from a missing reference and
// nothing is changed: an inconsistency refuses the reclose and the settlement and says why, and the
// records stay as they are until they are put right under the approved Common contract.

// shiftLinksSQL are the documents a shift's rows link to, by kind.
const shiftInvoiceLinks = `SELECT invoice_id FROM pump_resolutions WHERE shift_id = $1 AND invoice_id IS NOT NULL
	UNION SELECT invoice_id FROM pump_counter_sales WHERE shift_id = $1 AND invoice_id IS NOT NULL
	UNION SELECT invoice_id FROM pump_credit_slips WHERE shift_id = $1 AND invoice_id IS NOT NULL`
const shiftReceiptLinks = `SELECT payment_id FROM pump_tenders WHERE shift_id = $1 AND payment_id IS NOT NULL
	UNION SELECT payment_id FROM pump_cash_lines WHERE shift_id = $1 AND payment_id IS NOT NULL
	UNION SELECT payment_id FROM pump_fleet_lines WHERE shift_id = $1 AND payment_id IS NOT NULL`

// shiftDoc is one document the shift links to, with what Common holds for it.
type shiftDoc struct {
	ID        uuid.UUID
	No        string
	Status    string
	Journal   bool // a live journal of the document stands
	StockOK   bool // its stock moves match its goods lines (invoices; receipts have none)
	SharedBy  int  // the other shifts whose rows link the same document
	Allocated []string
}

// shiftDocuments reads the documents a shift links to now.
func shiftDocuments(q *req, tx pgx.Tx, id uuid.UUID) (invoices, receipts []shiftDoc, err error) {
	rows, err := tx.Query(q.ctx, `
		SELECT i.id, COALESCE(i.invoice_no, ''), i.status,
		       EXISTS (SELECT 1 FROM journal_entries j WHERE j.source = 'sales.invoice' AND j.source_id = i.id AND j.status = 'posted' AND j.reversal_of IS NULL
		               AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = j.id)),
		       COALESCE((SELECT sum(m.qty) FROM stock_moves m WHERE m.doc_type = 'sales.invoice' AND m.doc_id = i.id), 0) =
		       -COALESCE((SELECT sum(l.quantity) FROM sales_invoice_lines l JOIN items it ON it.id = l.item_id WHERE l.invoice_id = i.id AND it.kind = 'goods'), 0),
		       (SELECT count(DISTINCT x.shift_id) FROM (SELECT shift_id FROM pump_resolutions WHERE invoice_id = i.id UNION ALL SELECT shift_id FROM pump_counter_sales WHERE invoice_id = i.id
		          UNION ALL SELECT shift_id FROM pump_credit_slips WHERE invoice_id = i.id) x WHERE x.shift_id <> $1)::int
		  FROM sales_invoices i WHERE i.id IN (`+shiftInvoiceLinks+`) ORDER BY i.id`, id)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var d shiftDoc
		if err := rows.Scan(&d.ID, &d.No, &d.Status, &d.Journal, &d.StockOK, &d.SharedBy); err != nil {
			rows.Close()
			return nil, nil, err
		}
		invoices = append(invoices, d)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(q.ctx, `
		SELECT p.id, COALESCE(p.payment_no, ''), p.status,
		       EXISTS (SELECT 1 FROM journal_entries j WHERE j.source = 'finance.payment' AND j.source_id = p.id AND j.status = 'posted' AND j.reversal_of IS NULL
		               AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = j.id)),
		       (SELECT count(DISTINCT x.shift_id) FROM (SELECT shift_id FROM pump_tenders WHERE payment_id = p.id UNION ALL SELECT shift_id FROM pump_cash_lines WHERE payment_id = p.id
		          UNION ALL SELECT shift_id FROM pump_fleet_lines WHERE payment_id = p.id) x WHERE x.shift_id <> $1)::int,
		       COALESCE((SELECT array_agg(COALESCE(i.invoice_no, a.doc_id::text) || ':' || a.amount::text ORDER BY i.invoice_no, a.doc_id) FROM payment_allocations a
		          LEFT JOIN sales_invoices i ON i.id = a.doc_id WHERE a.payment_id = p.id), '{}')
		  FROM payments p WHERE p.id IN (`+shiftReceiptLinks+`) ORDER BY p.id`, id)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		d := shiftDoc{StockOK: true}
		if err := rows.Scan(&d.ID, &d.No, &d.Status, &d.Journal, &d.SharedBy, &d.Allocated); err != nil {
			rows.Close()
			return nil, nil, err
		}
		receipts = append(receipts, d)
	}
	rows.Close()
	return invoices, receipts, rows.Err()
}

// shiftJournals are the shift's own live journals under every round's key.
func shiftJournals(q *req, tx pgx.Tx, id uuid.UUID, round int) (ids []string, nos []string, err error) {
	rows, err := tx.Query(q.ctx, `SELECT j.id::text, j.entry_no FROM journal_entries j WHERE j.source = $1 AND j.source_id = ANY ($2) AND j.status = 'posted' AND j.reversal_of IS NULL
		AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = j.id) ORDER BY j.entry_no`, SourcePumpShift, shiftJournalKeys(id, round))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var i string
		var no *string
		if err := rows.Scan(&i, &no); err != nil {
			return nil, nil, err
		}
		ids, nos = append(ids, i), append(nos, deref(no))
	}
	return ids, nos, rows.Err()
}

// allocationsOf lists the receipts' allocations as "receipt>invoice:amount".
func allocationsOf(receipts []shiftDoc) []string {
	out := []string{}
	for _, r := range receipts {
		for _, a := range r.Allocated {
			out = append(out, r.No+">"+a)
		}
	}
	sort.Strings(out)
	return out
}

// postingEvidence checks a shift in correction against what it actually posted. It answers the
// reasons the round cannot be trusted as a retained-posting correction, none when it can.
func postingEvidence(q *req, tx pgx.Tx, id uuid.UUID, round int) ([]string, error) {
	var raw []byte
	err := tx.QueryRow(q.ctx, `SELECT before FROM pump_shift_corrections WHERE shift_id = $1 AND round = $2`, id, round).Scan(&raw)
	if err == pgx.ErrNoRows {
		return []string{fmt.Sprintf("Correction round %d has no record of what the shift had posted.", round)}, nil
	} else if err != nil {
		return nil, err
	}
	var before map[string]json.RawMessage
	if err := json.Unmarshal(raw, &before); err != nil {
		return []string{fmt.Sprintf("Correction round %d's record cannot be read.", round)}, nil
	}
	if string(before["vouchersKept"]) != "true" {
		if _, ok := before["cancelled"]; ok {
			return []string{fmt.Sprintf("Correction round %d was opened by an earlier version, which cancelled the shift's postings.", round)}, nil
		}
		return []string{fmt.Sprintf("Correction round %d has no record that the shift's postings were kept.", round)}, nil
	}
	list := func(key string) ([]string, bool) {
		v, ok := before[key]
		if !ok {
			return nil, false
		}
		var s []string
		_ = json.Unmarshal(v, &s)
		sort.Strings(s)
		return s, true
	}
	invoices, receipts, err := shiftDocuments(q, tx, id)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, kind := range []struct {
		name string
		docs []shiftDoc
	}{{"Invoice", invoices}, {"Receipt", receipts}} {
		for _, d := range kind.docs {
			switch {
			case d.Status != "posted":
				out = append(out, fmt.Sprintf("%s %s is %s.", kind.name, orNo(d), d.Status))
			case !d.Journal:
				out = append(out, fmt.Sprintf("%s %s has no live journal.", kind.name, orNo(d)))
			case !d.StockOK:
				out = append(out, fmt.Sprintf("%s %s's stock does not match its lines.", kind.name, orNo(d)))
			}
			if d.SharedBy > 0 {
				out = append(out, fmt.Sprintf("%s %s is linked by another shift too.", kind.name, orNo(d)))
			}
		}
	}
	// What the round recorded against what the rows link to now: by id where the record has them,
	// otherwise by number.
	compare := func(what string, idKey, noKey, table, noCol string, docs []shiftDoc) {
		cur := []string{}
		useIDs := false
		rec, ok := list(idKey)
		if ok {
			useIDs = true
		} else if rec, ok = list(noKey); !ok {
			return
		}
		for _, d := range docs {
			if useIDs {
				cur = append(cur, d.ID.String())
			} else {
				cur = append(cur, d.No)
			}
		}
		sort.Strings(cur)
		if missing, extra := diff(rec, cur); len(missing)+len(extra) > 0 {
			if len(missing) > 0 {
				names := missing
				if useIDs {
					if names, err = docNames(q, tx, table, noCol, missing); err != nil {
						return
					}
				}
				out = append(out, fmt.Sprintf("%s recorded when the shift was reopened are no longer linked: %s.", what, strings.Join(names, ", ")))
			}
			if len(extra) > 0 {
				out = append(out, fmt.Sprintf("%s linked now were not recorded when the shift was reopened: %s.", what, label(extra, docs, useIDs)))
			}
		}
	}
	compare("Invoices", "invoiceIds", "invoices", "sales_invoices", "invoice_no", invoices)
	compare("Receipts", "receiptIds", "receipts", "payments", "payment_no", receipts)
	if err != nil {
		return nil, err
	}
	ids, nos, err := shiftJournals(q, tx, id, round)
	if err != nil {
		return nil, err
	}
	recJ, byID := list("journalIds")
	if !byID {
		recJ, _ = list("journals")
	}
	cur := nos
	if byID {
		cur = ids
	}
	sort.Strings(cur)
	if missing, extra := diff(recJ, cur); len(missing) > 0 || len(extra) > 0 {
		if len(missing) > 0 {
			out = append(out, fmt.Sprintf("The shift's journal recorded when it was reopened is reversed or missing (%d).", len(missing)))
		}
		if len(extra) > 0 {
			out = append(out, fmt.Sprintf("The shift has %d live journal(s) not recorded when it was reopened.", len(extra)))
		}
	}
	if rec, ok := list("allocations"); ok {
		if missing, extra := diff(rec, allocationsOf(receipts)); len(missing)+len(extra) > 0 {
			out = append(out, "The receipts' allocations to invoices differ from those recorded when the shift was reopened.")
		}
	}
	return out, nil
}

func orNo(d shiftDoc) string {
	if d.No != "" {
		return d.No
	}
	return "(unnumbered)"
}

// diff answers what is in a and not in b, and what is in b and not in a (multisets, sorted).
func diff(a, b []string) (missing, extra []string) {
	count := map[string]int{}
	for _, x := range a {
		count[x]++
	}
	for _, x := range b {
		count[x]--
	}
	for k, n := range count {
		for ; n > 0; n-- {
			missing = append(missing, k)
		}
		for ; n < 0; n++ {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	return
}

// docNames names documents by id, with their state, as Common holds them now.
func docNames(q *req, tx pgx.Tx, table, noCol string, ids []string) ([]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT k, COALESCE((SELECT COALESCE(d.`+noCol+`, '(unnumbered)') || ' (' || d.status || ')' FROM `+table+` d WHERE d.id::text = k), 'a document no longer in Common')
		FROM unnest($1::text[]) AS k ORDER BY k`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (string, error) {
		var k, n string
		err := r.Scan(&k, &n)
		return n, err
	})
}

// label names documents by number where an id is known to the shift.
func label(keys []string, docs []shiftDoc, byID bool) string {
	if !byID {
		return strings.Join(keys, ", ")
	}
	no := map[string]string{}
	for _, d := range docs {
		no[d.ID.String()] = orNo(d)
	}
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		if n, ok := no[k]; ok {
			out = append(out, n)
		} else {
			out = append(out, "a document no longer linked")
		}
	}
	return strings.Join(out, ", ")
}

// inconsistentRecovery refuses a step on a shift whose retained postings do not stand as recorded.
func inconsistentRecovery(no int, reasons []string) error {
	return problem(409, "recovery_required", fmt.Sprintf("Shift %d needs recovery: its postings do not stand as recorded when it was reopened. %s Nothing was changed; putting them right waits on the approved Common contract (C-AMEND-1).", no, strings.Join(reasons, " ")))
}
