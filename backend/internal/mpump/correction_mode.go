package mpump

// MP-15: Shift Correction Mode keeps what the shift posted. Rajan's rule (C-AMEND-1) is that a wrong
// sale is corrected in place: the same invoice, number and journal. On reopen nothing is reversed any
// more; the shift's postings stay posted and linked, and what they say is kept with the round as two
// signatures: the litres it moved (stock) and everything it posted (posting). Amending a posted
// voucher needs Common's amendment contract (#140), which this branch does not carry
// (amendSupported). So here every change made in correction that would change what the shift posted is
// refused before it is kept, and the reclose posts nothing; Tanker Detail notes, drivers and other
// entries that change no posting still save. With the contract (integration patch) rates, billed
// amounts and money are amended in place at the reclose, and a change of litres is refused at once.
// A round opened before this change (its postings reversed) still recloses by posting afresh.

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// amendSupported: whether this build can amend a posted invoice and journal in place.
func amendSupported() bool { return false }

// correctionSave tells the screen what a correction can change here, and why not.
type correctionSave struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

func correctionSaveOf() correctionSave {
	if amendSupported() {
		return correctionSave{Supported: true, Reason: "Rates, billed amounts and money are corrected in place. A change of litres (a delivery, its billed or actual quantity, a flush, a shortage or an excess) needs Common's amendment of a posted stock adjustment, which is not available yet."}
	}
	return correctionSave{Reason: "What this shift posted stays posted: correcting the same invoice and journal in place needs Common's amendment of posted vouchers (C-AMEND-1), which is not in this build. Entries that change no posting can be corrected; anything else is refused with nothing changed."}
}

// lineKeys names each line of the shift, active or cancelled, by what it moved rather than by its row:
// a delivery cancelled and entered again with a new billed rate keeps its key, so it keeps its invoice.
func lineKeys(q *req, tx pgx.Tx, shift uuid.UUID) (map[uuid.UUID]string, error) {
	rows, err := tx.Query(q.ctx, `SELECT id, concat_ws(':', kind, unit_id, item_id, (COALESCE(opening, -1) * 1000)::bigint, (COALESCE(closing, -1) * 1000)::bigint, (qty * 1000)::bigint,
		(COALESCE(billed_qty, 0) * 1000)::bigint, COALESCE(customer_id::text, ''), COALESCE(employee_id::text, ''), COALESCE(disposal, '')) FROM mpump_lines WHERE shift_id = $1`, shift)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]string{}
	for rows.Next() {
		var id uuid.UUID
		var k string
		if err := rows.Scan(&id, &k); err != nil {
			rows.Close()
			return nil, err
		}
		out[id] = k
	}
	rows.Close()
	return out, rows.Err()
}

// stockSignature: every litre that moved, by line key.
func stockSignature(q *req, tx pgx.Tx, shift uuid.UUID, p *plan) (string, error) {
	parts, err := stockParts(q, tx, shift, p)
	if err != nil {
		return "", err
	}
	return digest(parts), nil
}

func stockParts(q *req, tx pgx.Tx, shift uuid.UUID, p *plan) ([]string, error) {
	keys, err := lineKeys(q, tx, shift)
	if err != nil {
		return nil, err
	}
	var parts []string
	for _, i := range p.invoices {
		parts = append(parts, fmt.Sprintf("inv:%s:%s:%s:%d", keys[i.line], i.customer, i.item, i.billedQty))
	}
	for _, a := range p.adjs {
		parts = append(parts, fmt.Sprintf("adj:%s:%s:%s:%s:%d", a.kind, keys[a.source], a.unit, a.item, a.qty))
	}
	rows, err := tx.Query(q.ctx, `SELECT id FROM mpump_lines WHERE shift_id = $1 AND status = 'active' AND (kind IN ('delivery', 'shortage', 'excess') OR (kind = 'test' AND disposal = 'flush'))`, shift)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		parts = append(parts, "move:"+keys[id])
	}
	return parts, nil
}

// postingSignature: everything the shift posts, the litres and every amount and journal line.
func postingSignature(q *req, tx pgx.Tx, shift, branch uuid.UUID, p *plan) (string, error) {
	parts, err := stockParts(q, tx, shift, p)
	if err != nil {
		return "", err
	}
	for _, i := range p.invoices {
		parts = append(parts, fmt.Sprintf("amt:%s:%s:%d:%d:%d", i.customer, i.item, i.rate, i.billedAmt, i.total))
	}
	for _, l := range p.journalLines(branch) {
		parts = append(parts, fmt.Sprintf("jl:%v:%s:%s:%d:%d:%s", l.Account, l.Key, l.Branch, l.Debit, l.Credit, l.Narration))
	}
	return digest(parts), nil
}

func digest(parts []string) string {
	sort.Strings(parts)
	return fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(parts, "|"))))
}

// keptRecord is what a kept correction round recorded at the reopen.
type keptRecord struct {
	Kept      bool   `json:"kept"`
	Signature string `json:"signature"` // stock
	Posting   string `json:"posting"`
}

func keptOf(q *req, tx pgx.Tx, shift uuid.UUID, round int) (keptRecord, error) {
	var raw []byte
	var rec keptRecord
	err := tx.QueryRow(q.ctx, `SELECT reversed FROM mpump_corrections WHERE level = 'shift' AND record_id = $1 AND round = $2`, shift, round).Scan(&raw)
	if err == pgx.ErrNoRows {
		return rec, nil
	}
	if err != nil {
		return rec, err
	}
	_ = json.Unmarshal(raw, &rec)
	return rec, nil
}

// keepRound records a kept round at the reopen: nothing is reversed.
func keepRound(q *req, tx pgx.Tx, shift, branch uuid.UUID) (map[string]any, error) {
	_, p, err := reconcile(q, tx, shift, branch)
	if err != nil {
		return nil, err
	}
	sig, err := stockSignature(q, tx, shift, p)
	if err != nil {
		return nil, err
	}
	post, err := postingSignature(q, tx, shift, branch, p)
	if err != nil {
		return nil, err
	}
	return map[string]any{"kept": true, "signature": sig, "posting": post, "invoices": []string{}, "adjustments": []string{}}, nil
}

// checkKept runs after a change to a shift in a kept correction round, before it is committed: a change
// this build cannot carry into the posted vouchers is refused, and the whole change rolls back.
func checkKept(q *req, tx pgx.Tx, shift uuid.UUID) error {
	var status string
	var round int
	var branch uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT status, correction_round, branch_id FROM mpump_shifts WHERE id = $1`, shift).Scan(&status, &round, &branch); err != nil {
		return err
	}
	if status != "correction" {
		return nil
	}
	rec, err := keptOf(q, tx, shift, round)
	if err != nil || !rec.Kept {
		return err
	}
	_, p, err := reconcile(q, tx, shift, branch)
	if err != nil {
		return err
	}
	stock, err := stockSignature(q, tx, shift, p)
	if err != nil {
		return err
	}
	if stock != rec.Signature {
		return problem(http.StatusConflict, "stock_amend_missing", "This change would change the litres the shift posted (a delivery, its billed or actual quantity, a flush, a shortage or an excess). "+
			"Common cannot yet amend a posted stock adjustment or a unit's stock, so nothing was changed. The shift keeps what it posted and can be reclosed as it is.")
	}
	if amendSupported() {
		return nil
	}
	post, err := postingSignature(q, tx, shift, branch, p)
	if err != nil {
		return err
	}
	if post != rec.Posting {
		return problem(http.StatusConflict, "amend_pending", "This change would change what the shift posted. The posted invoice and journal are corrected in place once Common can amend a posted voucher (C-AMEND-1), which is not in this build, so nothing was changed. The shift keeps what it posted and can be reclosed as it is.")
	}
	return nil
}

// recloseKept recloses a kept round. Here (no amendment contract) what the shift posts must be what it
// posted: checkKept refused every change that would differ, so nothing is posted again.
func recloseKept(q *req, tx pgx.Tx, shift, branch uuid.UUID, date time.Time, round int, p *plan, kept keptRecord) ([]string, error) {
	post, err := postingSignature(q, tx, shift, branch, p)
	if err != nil {
		return nil, err
	}
	if post != kept.Posting {
		return nil, problem(http.StatusConflict, "amend_pending", "What this shift would post differs from what it posted, and this build cannot amend a posted voucher (C-AMEND-1). Nothing was changed.")
	}
	return []string{}, nil
}
