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
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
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
		// A posted shift journal cannot be amended to no lines (Common refuses an empty journal), so a
		// change that leaves the shift with none is refused now, while the shift can still reclose.
		has, err := amendedJournalExists(q, tx, shift)
		if err != nil {
			return err
		}
		if len(p.journalLines(branch)) == 0 && has {
			return problem(http.StatusConflict, "journal_amend_empty", "After this change the shift's posted journal would have no lines left, and Common cannot amend a posted journal to no lines. Nothing was changed; the shift can be reclosed as it is.")
		}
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

// correctLine answers POST /mpump/lines/{lineID}/correct: in a kept correction round, a posted
// delivery's rates and billed figures are corrected on the same line, in one step, so its key, its
// litres and its invoice stay (MP-15). A change of the billed or actual quantity changes litres and is
// refused by checkKept (stock_amend_missing); on a build without Common's amendment any change is
// refused (amend_pending). Nothing is kept from a refused correction.
//
// MP-18: the correction is one operation. The shift is locked first and the line reread under it
// (the same order as every other shift change), and the request names the shift version and the
// correction round it was made on, with its own key. A retry of the same correction by the same
// operator answers the first result once; the same key with another payload or operator, a version
// or round that moved, a line of another shift, a cancelled line or a round whose postings were
// reversed (legacy) is refused. The line, the version step, the key's record and the audit are
// written in one transaction, and the line update must touch exactly one row.
func (h *Handler) correctLine(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "lineID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		RateType       string  `json:"rateType"`
		Rate           tax.Dec `json:"rate"`
		BilledRateType string  `json:"billedRateType"`
		BilledRate     tax.Dec `json:"billedRate"`
		BilledQty      tax.Dec `json:"billedQty"`
		BilledAmount   tax.Dec `json:"billedAmount"`
		Reason         string  `json:"reason"`
		Version        *int    `json:"version"`
		Round          *int    `json:"round"`
		RequestKey     string  `json:"requestKey"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	f := fieldErrors{}
	if n := len([]rune(reason)); n < 3 || n > 250 {
		f["reason"] = "Give the reason for the correction, 3 to 250 characters."
	}
	key, kerr := uuid.Parse(strings.TrimSpace(in.RequestKey))
	if kerr != nil {
		f["requestKey"] = "The correction needs its request key."
	}
	if in.Version == nil || in.Round == nil {
		f["version"] = "The correction names the shift version and correction round it was made on."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	// MP-21: the request's identity is what it changes, not the version it was sent at: a retry of a
	// saved correction answers its result even if the screen read a newer version meanwhile. The
	// version and round are checked only for a correction not yet saved.
	payload, _ := json.Marshal(map[string]any{"line": id, "rateType": orDay(in.RateType), "rate": strings.TrimSpace(string(in.Rate)), "billedRateType": orDay(in.BilledRateType),
		"billedRate": strings.TrimSpace(string(in.BilledRate)), "billedQty": strings.TrimSpace(string(in.BilledQty)), "billedAmount": strings.TrimSpace(string(in.BilledAmount)),
		"reason": reason})
	hash := fmt.Sprintf("%x", sha256.Sum256(payload))
	// MP-24: a record saved before Round 8 named the version and round in its identity; a retry of it
	// (the same frozen request) is still recognised by that identity.
	legacyPayload, _ := json.Marshal(map[string]any{"line": id, "rateType": orDay(in.RateType), "rate": strings.TrimSpace(string(in.Rate)), "billedRateType": orDay(in.BilledRateType),
		"billedRate": strings.TrimSpace(string(in.BilledRate)), "billedQty": strings.TrimSpace(string(in.BilledQty)), "billedAmount": strings.TrimSpace(string(in.BilledAmount)),
		"reason": reason, "version": *in.Version, "round": *in.Round})
	legacy := fmt.Sprintf("%x", sha256.Sum256(legacyPayload))
	q := begin(r)
	var out map[string]any
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var shift uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT shift_id FROM mpump_lines WHERE id = $1 AND company_id = $2`, id, q.company).Scan(&shift); err != nil {
			return err
		}
		// The shift first, locked; then everything about the line is read again under that lock.
		branch, day, shiftStatus, version, err := shiftOf(q, tx, shift, authz.Edit, true)
		if err != nil {
			return err
		}
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT correction_round FROM mpump_shifts WHERE id = $1`, shift).Scan(&round); err != nil {
			return err
		}
		var prior struct {
			actor uuid.UUID
			hash  string
			line  uuid.UUID
			round int
			res   []byte
		}
		switch err := tx.QueryRow(q.ctx, `SELECT actor, payload_hash, line_id, round, result FROM mpump_line_corrections WHERE company_id = $1 AND request_key = $2`, q.company, key).
			Scan(&prior.actor, &prior.hash, &prior.line, &prior.round, &prior.res); {
		case err == nil:
			// MP-24: a retry is the same request: the same operator, line, figures and the round it
			// was saved in. A key of an earlier round is never answered as a new edit of this round.
			if prior.actor != q.p.UserID || (prior.hash != hash && prior.hash != legacy) || prior.line != id || prior.round != *in.Round {
				return problem(http.StatusConflict, "request_conflict", "This request key was already used for another correction. Nothing was changed.")
			}
			if prior.round != round {
				return problem(http.StatusConflict, "earlier_round", fmt.Sprintf("This correction was saved earlier, in correction round %d; the shift is now in round %d. Nothing was changed now: the delivery shows what was saved then.", prior.round, round))
			}
			_ = json.Unmarshal(prior.res, &out)
			out["replay"] = true
			return nil
		case !errors.Is(err, pgx.ErrNoRows):
			return err
		}
		if shiftStatus != "correction" {
			return problem(http.StatusConflict, "not_in_correction", "A posted delivery is corrected only while its shift is in correction; an open shift's line is cancelled and entered again.")
		}
		if *in.Version != version || *in.Round != round {
			return problem(http.StatusConflict, "changed_meanwhile", "Someone saved this shift after you opened it. Nothing was changed; open it again and repeat the correction.")
		}
		kept, err := keptOf(q, tx, shift, round)
		if err != nil {
			return err
		}
		if !kept.Kept {
			return problem(http.StatusConflict, "not_kept_round", "This correction round reversed the shift's postings (an older reopen), so a delivery is cancelled and entered again instead. Nothing was changed.")
		}
		var kind, status string
		var item uuid.UUID
		var qty, oldRate, oldBilled, oldBilledQty, oldBilledRate int64
		var oldType, oldBilledType string
		if err := tx.QueryRow(q.ctx, `SELECT kind, status, item_id, (qty * 1000)::bigint, COALESCE((rate * 100)::bigint, 0), COALESCE((billed_amount * 100)::bigint, 0), COALESCE((billed_qty * 1000)::bigint, 0),
			COALESCE(rate_type, ''), COALESCE(billed_rate_type, ''), COALESCE((billed_rate * 100)::bigint, 0)
			FROM mpump_lines WHERE id = $1 AND shift_id = $2 AND company_id = $3 FOR UPDATE`, id, shift, q.company).
			Scan(&kind, &status, &item, &qty, &oldRate, &oldBilled, &oldBilledQty, &oldType, &oldBilledType, &oldBilledRate); err != nil {
			return err
		}
		if kind != "delivery" || status != "active" {
			return problem(http.StatusConflict, "not_correctable", "Only an active delivery's rates and billed figures are corrected here.")
		}
		var dayRate int64
		if err := tx.QueryRow(q.ctx, `SELECT (rate * 100)::bigint FROM mpump_day_rates WHERE day_id = $1 AND item_id = $2`, day, item).Scan(&dayRate); err != nil {
			return err
		}
		canManual := q.branchAllowed(ResShift, authz.Approve, branch)
		// MP-22: a manual rate already on the line, sent back unchanged, is kept without APPROVE (the
		// operator corrects the other side only); a new or changed manual rate needs APPROVE.
		unchanged := func(t string, in tax.Dec, oldT string, old int64) bool {
			r, err := tax.ParseFixed(strings.TrimSpace(string(in)), tax.ScaleMoney)
			return t == "manual" && oldT == "manual" && err == nil && r == old
		}
		rate, msg := rateOf(orDay(in.RateType), dayRate, in.Rate, canManual || unchanged(orDay(in.RateType), in.Rate, oldType, oldRate))
		if msg != "" {
			f["rateType"] = msg
		}
		bRate, msg := rateOf(orDay(in.BilledRateType), dayRate, in.BilledRate, canManual || unchanged(orDay(in.BilledRateType), in.BilledRate, oldBilledType, oldBilledRate))
		if msg != "" {
			f["billedRateType"] = msg
		}
		if len(f) > 0 {
			return f
		}
		qtyIn := in.BilledQty
		if strings.TrimSpace(string(qtyIn)) == "" && strings.TrimSpace(string(in.BilledAmount)) == "" {
			qtyIn = tax.Dec(litres(oldBilledQty))
		}
		bq, ba, msg := billed(qtyIn, in.BilledAmount, bRate)
		if msg != "" {
			return fieldErrors{"billedQty": msg}
		}
		amount := amountOf(qty, rate)
		tag, err := tx.Exec(q.ctx, `UPDATE mpump_lines SET rate_type = $3, rate = $4::numeric, amount = $5::numeric, billed_rate_type = $6, billed_rate = $7::numeric,
			billed_qty = $8::numeric, billed_amount = $9::numeric, difference = $10::numeric WHERE id = $1 AND shift_id = $2 AND status = 'active'`,
			id, shift, orDay(in.RateType), tax.Money(rate), tax.Money(amount), orDay(in.BilledRateType), tax.Money(bRate), tax.FormatFixed(bq, tax.ScaleQty), tax.Money(ba), tax.Money(amount-ba))
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return problem(http.StatusConflict, "row_changed", "The delivery changed while it was being corrected. Nothing was changed; open the shift again.")
		}
		if err := bumpShift(q, tx, shift); err != nil {
			return err
		}
		out = map[string]any{"id": id, "rate": tax.Money(rate), "billedRate": tax.Money(bRate), "billedQty": tax.FormatFixed(bq, tax.ScaleQty), "billedAmount": tax.Money(ba),
			"version": version + 1, "round": round}
		res, _ := json.Marshal(out)
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_line_corrections (company_id, branch_id, request_key, line_id, shift_id, round, actor, payload_hash, result)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, q.company, branch, key, id, shift, round, q.p.UserID, hash, res); err != nil {
			return err
		}
		q.audit(tx, "line_corrected", "mpump_line", id.String(), map[string]any{"reason": reason, "requestKey": key, "round": round,
			"before": map[string]any{"rate": tax.Money(oldRate), "billedAmount": tax.Money(oldBilled), "billedQty": tax.FormatFixed(oldBilledQty, tax.ScaleQty)}, "after": out})
		out["replay"] = false
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// amendedJournalExists: the shift's close posted a shift journal that is still live. A failed read
// is an error, never "no journal" (MP-20).
func amendedJournalExists(q *req, tx pgx.Tx, shift uuid.UUID) (bool, error) {
	var ok bool
	err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_postings WHERE shift_id = $1 AND kind = 'journal' AND reversed_at IS NULL)`, shift).Scan(&ok)
	return ok, err
}

// correctionStatus (MP-23) answers what became of a delivery correction whose answer was lost, by its
// exact request key, for the operator who sent it, with the view right at the shift's branch (the
// screen must be able to settle a hold even after the edit right was withdrawn). It changes nothing.
// found is the record with that key (the round it was saved in and its result); otherwise the shift's
// version and round and the line's status show whether it can still be saved: a correction is sent at
// one version and round, so once either moved, or the line is no longer an active delivery, it was not,
// and will not be, saved.
func (h *Handler) correctionStatus(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "lineID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	key, err := uuid.Parse(r.URL.Query().Get("requestKey"))
	if err != nil {
		reply(w, r, problem(http.StatusUnprocessableEntity, "invalid", "Send the request key of the correction as a UUID."))
		return
	}
	q := begin(r)
	out := map[string]any{"found": false}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var shift uuid.UUID
		var status, kind string
		if err := tx.QueryRow(q.ctx, `SELECT shift_id, status, kind FROM mpump_lines WHERE id = $1 AND company_id = $2`, id, q.company).Scan(&shift, &status, &kind); err != nil {
			return err
		}
		_, _, shiftStatus, version, err := shiftOf(q, tx, shift, authz.View, false)
		if err != nil {
			return err
		}
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT correction_round FROM mpump_shifts WHERE id = $1`, shift).Scan(&round); err != nil {
			return err
		}
		out["version"], out["round"], out["shiftStatus"], out["lineActive"] = version, round, shiftStatus, status == "active" && kind == "delivery"
		var savedRound int
		var res json.RawMessage
		err = tx.QueryRow(q.ctx, `SELECT round, result FROM mpump_line_corrections WHERE company_id = $1 AND request_key = $2 AND actor = $3 AND line_id = $4`, q.company, key, q.p.UserID, id).Scan(&savedRound, &res)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out["found"], out["savedRound"], out["result"] = true, savedRound, res
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
