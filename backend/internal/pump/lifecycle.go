package pump

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// ---------- Correction Mode: reopen, correct, reclose (Rajan's prompt of 31 Dec 2026) ----------

// A closed shift found wrong can be reopened for correction, with a reason, by someone who may
// approve the day. Everything its close posted is cancelled on today's date through the same
// machinery a take-back uses (receipts, invoices with their stock, the shift's journal), its lines
// forget their vouchers, and it reads Correction: it is edited like an open shift and closes again
// with the usual checks, posting under keys of the new round (roundKey, shiftJournalID), so nothing
// is posted twice. Each round keeps its reason, who reopened and reclosed it and when, and the
// shift's totals and vouchers before and after (pump_shift_corrections).
//
// Only the branch's latest standing shift is reopened, while its day is open and before the day
// manager has taken its cash, so later shifts' meter openings and cash never depend on what changes.

// shiftSnapshot is a shift's totals and posted vouchers, as kept on each correction round.
func shiftSnapshot(q *req, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	v, _, err := loadShift(q, tx, id, false)
	if err != nil {
		return nil, err
	}
	t := shiftTotals(v)
	out := map[string]any{"status": v.Status, "nozzleSale": tax.Money(t.nozzle), "cashLoading": tax.Money(t.loading), "duesReceipt": tax.Money(t.dues),
		"paymentMade": tax.Money(t.paid), "collectionTotal": tax.Money(t.nozzle + t.loading + t.dues), "grandTotal": tax.Money(t.nozzle + t.loading + t.dues - t.paid)}
	rows, err := tx.Query(q.ctx, `
		SELECT 'receipt', p.payment_no FROM payments p WHERE p.id IN (SELECT payment_id FROM pump_tenders WHERE shift_id = $1
		  UNION SELECT payment_id FROM pump_cash_lines WHERE shift_id = $1 UNION SELECT payment_id FROM pump_fleet_lines WHERE shift_id = $1)
		UNION ALL
		SELECT 'invoice', i.invoice_no FROM sales_invoices i WHERE i.id IN (SELECT invoice_id FROM pump_resolutions WHERE shift_id = $1
		  UNION SELECT invoice_id FROM pump_counter_sales WHERE shift_id = $1 UNION SELECT invoice_id FROM pump_credit_slips WHERE shift_id = $1)
		UNION ALL
		SELECT 'journal', j.entry_no FROM journal_entries j WHERE j.source = $2 AND j.source_id = ANY ($3) AND j.reversal_of IS NULL
		  AND NOT EXISTS (SELECT 1 FROM journal_entries r WHERE r.reversal_of = j.id)
		ORDER BY 1, 2`, id, SourcePumpShift, shiftJournalKeys(id, v.Round))
	if err != nil {
		return nil, err
	}
	vouchers := map[string][]string{"receipt": {}, "invoice": {}, "journal": {}}
	for rows.Next() {
		var kind string
		var no *string
		if err := rows.Scan(&kind, &no); err != nil {
			rows.Close()
			return nil, err
		}
		vouchers[kind] = append(vouchers[kind], deref(no))
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out["receipts"], out["invoices"], out["journals"] = vouchers["receipt"], vouchers["invoice"], vouchers["journal"]
	// FPR-04: the same documents by id, the shift's live journals by id, and the receipts'
	// allocations, so a later check compares what the shift posted by stable identifiers.
	invs, recs, err := shiftDocuments(q, tx, id)
	if err != nil {
		return nil, err
	}
	invIDs, recIDs := []string{}, []string{}
	for _, d := range invs {
		invIDs = append(invIDs, d.ID.String())
	}
	for _, d := range recs {
		recIDs = append(recIDs, d.ID.String())
	}
	jIDs, _, err := shiftJournals(q, tx, id, v.Round)
	if err != nil {
		return nil, err
	}
	if jIDs == nil {
		jIDs = []string{}
	}
	out["invoiceIds"], out["receiptIds"], out["journalIds"], out["allocations"] = invIDs, recIDs, jIDs, allocationsOf(recs)
	// FPR-11: the invoices' stock moves product by product (item, branch, godown, direction and
	// quantity), so a later check compares the original postings, not only their total.
	moves, err := shiftStockMoves(q, tx, id)
	if err != nil {
		return nil, err
	}
	out["stockMoves"] = moves
	// FP-17: each document's party, date and amount, and the record's generation, so a later check
	// verifies them against Common and knows every list is required.
	facts, err := shiftDocFacts(q, tx, id)
	if err != nil {
		return nil, err
	}
	out["docs"], out["evidence"] = facts, evidenceGen
	out["lines"] = map[string]int{"tenders": len(v.Tenders), "slips": len(v.Slips), "fleetLines": len(v.FleetLines), "cashLines": len(v.CashLines), "adjustments": len(v.Adjustments)}
	// Every row of every section, field by field, so a round's record shows what was added, deleted
	// and changed, not totals alone.
	rows2, err := snapshotRows(v)
	if err != nil {
		return nil, err
	}
	out["rows"] = rows2
	return out, nil
}

// snapshotSections are the parts of a shift a correction round records row by row.
var snapshotSections = []string{"header", "readings", "bills", "resolutions", "counterSales", "slips", "allocations", "tenders", "cashLines", "adjustments", "fleetLines", "rateReadings", "trip",
	"rateChanges", "declared", "settlement", "handovers"}

// sectionKeys are the fields that name a row of a section across saves: rows are matched by them,
// so reordering rows shows no change, and a row whose key is gone reads as deleted. Rows with the
// same key are matched in order. A section not listed is a single object.
var sectionKeys = map[string][]string{
	"readings": {"nozzleId"}, "bills": {"invoiceId", "lineNo"}, "resolutions": {"itemId", "kind"}, "counterSales": {"itemId"},
	"slips": {"slipNo"}, "allocations": {"tankId"}, "tenders": {"mopId", "mode"},
	"cashLines": {"kind", "customerId", "employeeId", "supplierId", "accountId", "expenseId"}, "adjustments": {"kind", "mopId"},
	"fleetLines": {"id"}, "rateReadings": {"nozzleId", "rateId"}, "rateChanges": {"rateId"}, "declared": {"field"},
	"settlement": {"salesman", "itemId"}, "handovers": {"stage", "from"},
}

func rowKey(sec string, row map[string]any) string {
	var b strings.Builder
	for _, k := range sectionKeys[sec] {
		v, _ := json.Marshal(row[k])
		b.Write(v)
		b.WriteByte('|')
	}
	return b.String()
}

// snapshotRows is each section of the shift as a list of rows (a single object as a list of one).
func snapshotRows(v shiftView) (map[string][]map[string]any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var all map[string]json.RawMessage
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, err
	}
	out := map[string][]map[string]any{}
	for _, sec := range snapshotSections {
		raw := all[sec]
		var list []map[string]any
		if err := json.Unmarshal(raw, &list); err != nil {
			var one map[string]any
			if json.Unmarshal(raw, &one) == nil && one != nil {
				list = []map[string]any{one}
			}
		}
		if list == nil {
			list = []map[string]any{}
		}
		out[sec] = list
	}
	// The cash counted and the opening cash are fields of the shift itself.
	out["cash"] = []map[string]any{{"openingCash": v.OpeningCash, "countedCash": v.CountedCash, "cashCount": v.CashCount}}
	return out, nil
}

// rowChange is one row added, deleted or changed in a correction round.
type rowChange struct {
	Section string            `json:"section"`
	Line    int               `json:"line"`         // the row's place (from 1) in the section after the round, or before it for a deleted row
	ID      string            `json:"id,omitempty"` // the row's id, where it keeps one across saves
	Action  string            `json:"action"`       // added, deleted or changed
	Fields  map[string][2]any `json:"fields,omitempty"`
	Row     map[string]any    `json:"row,omitempty"` // an added or deleted row as a whole
}

// rowChanges compares two snapshots' rows section by section. A row that keeps its id across saves
// (fleet lines) is matched by id; any other row by its place in its section, so a change shows as
// the fields of that line number that differ.
func rowChanges(before, after map[string][]map[string]any) []rowChange {
	out := []rowChange{}
	secs := append(append([]string{}, snapshotSections...), "cash")
	for _, sec := range secs {
		b, a := before[sec], after[sec]
		if b == nil && a == nil {
			continue // a section an older module version did not record
		}
		// Rows are paired in two passes: first a row with the same key and the same content (an
		// unchanged row, wherever it moved, even where keys repeat, as two salesmen's rows of one
		// mode), then the rest with the same key in order. A stable row id is part of the key.
		matched := map[int]bool{}
		pair := make([]int, len(a))
		for i := range pair {
			pair[i] = -1
		}
		for i, ar := range a {
			k, body := rowKey(sec, ar), canonical(ar)
			for j, br := range b {
				if !matched[j] && rowKey(sec, br) == k && canonical(br) == body {
					pair[i], matched[j] = j, true
					break
				}
			}
		}
		for i, ar := range a {
			if pair[i] >= 0 {
				continue
			}
			k := rowKey(sec, ar)
			for j, br := range b {
				if !matched[j] && rowKey(sec, br) == k {
					pair[i], matched[j] = j, true
					break
				}
			}
		}
		for i, ar := range a {
			j := pair[i]
			if j < 0 {
				out = append(out, rowChange{Section: sec, Line: i + 1, ID: str(ar["id"]), Action: "added", Row: ar})
				continue
			}
			if f := fieldDiff(b[j], ar); len(f) > 0 {
				out = append(out, rowChange{Section: sec, Line: i + 1, ID: str(ar["id"]), Action: "changed", Fields: f})
			}
		}
		for j, br := range b {
			if !matched[j] {
				out = append(out, rowChange{Section: sec, Line: j + 1, ID: str(br["id"]), Action: "deleted", Row: br})
			}
		}
	}
	return out
}

// canonical is a row's content as JSON with its keys sorted (encoding/json sorts map keys).
func canonical(row map[string]any) string {
	b, _ := json.Marshal(row)
	return string(b)
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// fieldDiff is each field whose value differs between two rows (a row's own id aside), before and after.
func fieldDiff(b, a map[string]any) map[string][2]any {
	out := map[string][2]any{}
	seen := map[string]bool{}
	for k, av := range a {
		seen[k] = true
		if k == "id" {
			continue
		}
		if bv, ok := b[k]; !ok || !sameJSON(bv, av) {
			out[k] = [2]any{b[k], av}
		}
	}
	for k, bv := range b {
		if !seen[k] && k != "id" && bv != nil {
			out[k] = [2]any{bv, nil}
		}
	}
	return out
}

func sameJSON(x, y any) bool {
	bx, _ := json.Marshal(x)
	by, _ := json.Marshal(y)
	return string(bx) == string(by)
}

// snapshotRowsOf reads the rows back from a stored snapshot.
func snapshotRowsOf(raw []byte) map[string][]map[string]any {
	var s struct {
		Rows map[string][]map[string]any `json:"rows"`
	}
	_ = json.Unmarshal(raw, &s)
	return s.Rows
}

// reopenShift answers POST /pump/shifts/{shiftID}/reopen with a reason: the shift is reopened for
// correction.
func (h *Handler) reopenShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 250 {
		reply(w, r, fieldErrors{"reason": "Say what is to be corrected, in 3 to 250 characters."})
		return
	}
	q := begin(r)
	var out shiftView
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var s struct {
			branch       uuid.UUID
			no, round    int
			status       string
			dayOpen      bool
			cashAccepted bool
		}
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, s.shift_no, s.correction_round, s.status, d.status IN ('open', 'correction'),
			EXISTS (SELECT 1 FROM pump_cash_handovers h WHERE h.shift_id = s.id AND h.stage = 'day' AND h.accepted_at IS NOT NULL)
			FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1 FOR UPDATE OF s`, id).
			Scan(&s.branch, &s.no, &s.round, &s.status, &s.dayOpen, &s.cashAccepted); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, s.branch) {
			return errNoAccess
		}
		switch {
		case s.status == "recovery":
			return recoveryRequired(s.no)
		case s.status == "correction":
			return problem(http.StatusConflict, "in_correction", "This shift is already open for correction.")
		case s.status == "reversed":
			return problem(http.StatusConflict, "reversed", "This shift was taken back; its correcting shift is corrected instead.")
		case s.status != "closed":
			return problem(http.StatusConflict, "shift_open", "This shift is still open; correct it and save it.")
		case !s.dayOpen:
			return problem(http.StatusConflict, "day_closed", "The day of this shift is closed; reopen the day for correction first.")
		}
		// Rajan's rule (31 Dec 2026, "Haan, pehle ki bhi" and "Meter changes nhi hoti paise ka sudhar
		// hota hai"): an earlier shift may be corrected too, alone. Only its money is corrected: its meter
		// readings and tank allocations stay (metersLocked), so the shifts after it, whose openings
		// follow its closings, are not touched.
		// Rajan's rules (31 Dec 2026, "Asli pump din par" and "puarane sale ko hi sudhar kar entry
		// krenge"): the posted vouchers stay and are corrected in place on the shift's own pump day once
		// Common can amend them (C-AMEND-1); nothing is reversed or posted again. A pump day in closed
		// books is refused before anything changes, so nothing is ever moved to another date.
		var pumpDay time.Time
		if err := tx.QueryRow(q.ctx, `SELECT d.day FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id WHERE s.id = $1`, id).Scan(&pumpDay); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, pumpDay); err != nil {
			var locked *ledger.LockedError
			if errors.As(err, &locked) {
				return problem(http.StatusConflict, "pump_day_closed", fmt.Sprintf("The shift's postings are corrected on its pump day, %s, and the books are closed up to %s; reopen that year first, then correct the shift.",
					pumpDay.Format("02 Jan 2006"), locked.Through.Format("02 Jan 2006")))
			}
			return err
		}
		today := tax.Today()
		if err := ledger.CheckOpen(q.ctx, tx, q.company, today); err != nil {
			return err
		}
		if _, err := reopenOne(q, tx, id, s.no, reason, today, uuid.Nil); err != nil {
			return err
		}
		out, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// reopenOne reopens one closed shift for correction: its totals, rows and posted vouchers (by id)
// are kept as the round's before, with vouchersKept; nothing it posted is cancelled and its day
// handover stays; it reads Correction with the next round. cause names the earlier shift whose
// correction pulled this one in, if any.
func reopenOne(q *req, tx pgx.Tx, id uuid.UUID, no int, reason string, today time.Time, cause uuid.UUID) (takenBack, error) {
	// Rajan's rule (31 Dec 2026): a posted sale is corrected in place, on its pump day, keeping its
	// voucher. So a reopen cancels nothing: the first close's invoices, receipts, stock and journal
	// stay posted and linked, and the shift's posted entries stay as they are until Common can amend
	// a posted voucher in place (C-AMEND-1). What does not touch a posting (Shift Details, declared
	// reasons, handovers) can be corrected meanwhile, and the reclose posts nothing.
	var round int
	if err := tx.QueryRow(q.ctx, `SELECT correction_round FROM pump_shifts WHERE id = $1`, id).Scan(&round); err != nil {
		return takenBack{}, err
	}
	before, err := shiftSnapshot(q, tx, id)
	if err != nil {
		return takenBack{}, err
	}
	before["vouchersKept"] = true
	if cause != uuid.Nil {
		before["followsShift"] = cause.String()
	}
	round++
	b, _ := json.Marshal(before)
	if _, err := tx.Exec(q.ctx, `INSERT INTO pump_shift_corrections (company_id, shift_id, round, reason, before, opened_by) VALUES ($1, $2, $3, $4, $5, $6)`,
		q.company, id, round, trimTo(reason, 250), b, q.p.UserID); err != nil {
		return takenBack{}, err
	}
	if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET status = 'correction', correction_round = $2, version = version + 1 WHERE id = $1`, id, round); err != nil {
		return takenBack{}, err
	}
	q.audit(tx, "shift_reopened", "pump_shift", id.String(), map[string]any{"shiftNo": no, "round": round, "reason": reason, "vouchersKept": true})
	return takenBack{Receipts: []string{}, Invoices: []string{}}, nil
}

// recoveryMessage says what a shift in recovery is, by what its round's record shows.
func recoveryMessage(cause string) string {
	why := "Its correction round has no record that its postings were kept"
	if cause == "legacy_reversed" {
		why = "It was reopened under an earlier version, which cancelled its posted invoices and receipts and reversed its journal"
	}
	return why + ", so nothing of it is posted now. It counts in no posted total, does not reclose and is not settled against or handed over. Its meters and tank litres stay as read, and the branch carries on with new shifts and days (Rajan, 1 Jan 2027). Its vouchers, cancelled documents, reversed journals and history are kept as they are. Putting its postings back waits on the approved Common contract (C-AMEND-1)."
}

// recoveryRequired refuses a step on a shift in recovery.
func recoveryRequired(no int) error {
	return problem(http.StatusConflict, "recovery_required", fmt.Sprintf("Shift %d needs recovery: it was reopened without its postings kept, so nothing of it is posted. Putting its postings back waits on the approved Common contract (C-AMEND-1); until then it is not reclosed, settled against or handed over.", no))
}

// postingsKept reports whether a shift's correction round is a retained-posting round, by its own
// audited record (vouchersKept, written by every reopen since FPR-01). A record that is not an object
// (malformed evidence, FPR-11) is not one.
func postingsKept(q *req, tx pgx.Tx, id uuid.UUID, round int) (bool, error) {
	var kept bool
	err := tx.QueryRow(q.ctx, `SELECT COALESCE((SELECT CASE WHEN jsonb_typeof(before) = 'object' THEN before -> 'vouchersKept' = 'true'::jsonb ELSE false END FROM pump_shift_corrections WHERE shift_id = $1 AND round = $2), false)`, id, round).Scan(&kept)
	return kept, err
}

// closableCorrections counts a day's shifts in correction that can still reclose: a correction
// that needs recovery cannot, so it keeps neither the next shift nor the day waiting (FPR-12).
func closableCorrections(q *req, tx pgx.Tx, day uuid.UUID) (int, error) {
	rows, err := tx.Query(q.ctx, `SELECT id FROM pump_shifts WHERE day_id = $1 AND status = 'correction'`, day)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return 0, err
	}
	n := 0
	for _, id := range ids {
		v, err := shiftRecovery(q, tx, id)
		if err != nil {
			return 0, err
		}
		if v == nil {
			n++
		}
	}
	return n, nil
}

// amendPending is the refusal of a change to a posted shift's entries while Common cannot amend a
// posted voucher in place (C-AMEND-1).
func amendPending() error {
	return problem(http.StatusConflict, "amend_pending", "This shift's sale, money and meters are posted. Rajan's rule is to correct the same posted vouchers in place, which waits on Common's amendment of posted vouchers (C-AMEND-1); until then they stay as posted. Shift Details, declared reasons and handovers can be corrected.")
}

// shiftJournalKeys are the source ids a shift's journal may stand under: the first close's and each
// correction round's (a reclose that posts nothing leaves the journal under the key that posted it).
func shiftJournalKeys(id uuid.UUID, round int) []uuid.UUID {
	keys := make([]uuid.UUID, 0, round+1)
	for r := 0; r <= round; r++ {
		keys = append(keys, shiftJournalID(id, r))
	}
	return keys
}

// metersLocked reports whether a shift in correction has a standing shift after it at the branch:
// then its meter readings and tank allocations stay as they are and only its money is corrected.
func metersLocked(q *req, tx pgx.Tx, id uuid.UUID) (bool, error) {
	var locked bool
	err := tx.QueryRow(q.ctx, `SELECT s.status = 'correction' AND EXISTS (SELECT 1 FROM pump_shifts l WHERE l.branch_id = s.branch_id AND l.id <> s.id
		AND l.status <> 'reversed' AND l.opened_at > s.opened_at) FROM pump_shifts s WHERE s.id = $1`, id).Scan(&locked)
	return locked, err
}

// closeCorrection records the end of a shift's correction round as it closes again.
func closeCorrection(q *req, tx pgx.Tx, id uuid.UUID, round int) error {
	after, err := shiftSnapshot(q, tx, id)
	if err != nil {
		return err
	}
	// The round's changes, row by row and field by field, against what the shift held when reopened.
	var beforeRaw []byte
	if err := tx.QueryRow(q.ctx, `SELECT before FROM pump_shift_corrections WHERE shift_id = $1 AND round = $2`, id, round).Scan(&beforeRaw); err != nil {
		return err
	}
	if br := snapshotRowsOf(beforeRaw); br != nil {
		if ar, ok := after["rows"].(map[string][]map[string]any); ok {
			after["changes"] = rowChanges(br, ar)
		}
	}
	b, _ := json.Marshal(after)
	tag, err := tx.Exec(q.ctx, `UPDATE pump_shift_corrections SET after = $3, closed_by = $4, closed_at = now() WHERE shift_id = $1 AND round = $2 AND closed_at IS NULL`,
		id, round, b, q.p.UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("fuel station: shift %s has no open correction round %d", id, round)
	}
	q.audit(tx, "shift_reclosed", "pump_shift", id.String(), map[string]any{"round": round, "changes": after["changes"], "receipts": after["receipts"], "invoices": after["invoices"], "journals": after["journals"]})
	return nil
}

// correctionRound is one correction round of a shift, as its history shows it.
type correctionRound struct {
	Round    int             `json:"round"`
	Reason   string          `json:"reason"`
	OpenedBy string          `json:"openedBy"`
	OpenedAt string          `json:"openedAt"`
	ClosedBy *string         `json:"closedBy"`
	ClosedAt *string         `json:"closedAt"`
	Before   json.RawMessage `json:"before"`
	After    json.RawMessage `json:"after"`
}

func loadCorrections(q *req, tx pgx.Tx, id uuid.UUID) ([]correctionRound, error) {
	rows, err := tx.Query(q.ctx, `SELECT c.round, c.reason, ou.full_name, to_char(c.opened_at AT TIME ZONE 'Asia/Kolkata', 'DD Mon YYYY HH24:MI'), cu.full_name,
		to_char(c.closed_at AT TIME ZONE 'Asia/Kolkata', 'DD Mon YYYY HH24:MI'), CASE WHEN jsonb_typeof(c.before) = 'object' THEN c.before - 'rows' END, CASE WHEN jsonb_typeof(c.after) = 'object' THEN c.after - 'rows' END
		FROM pump_shift_corrections c JOIN users ou ON ou.id = c.opened_by LEFT JOIN users cu ON cu.id = c.closed_by WHERE c.shift_id = $1 ORDER BY c.round`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (correctionRound, error) {
		var x correctionRound
		return x, r.Scan(&x.Round, &x.Reason, &x.OpenedBy, &x.OpenedAt, &x.ClosedBy, &x.ClosedAt, &x.Before, &x.After)
	})
	if out == nil {
		out = []correctionRound{}
	}
	return out, err
}

// versionCheck refuses a write from a form read at another version of the shift (a second tab, or a
// section saved meanwhile): the person opens the shift again and repeats the change. A form that
// sends no version is refused too, so a stale write is never taken silently.
func versionCheck(sent *int, current int) error {
	if sent == nil {
		return problem(http.StatusConflict, "version_required", "Open the shift again and repeat your change: the form did not say which version of the shift it was read at.")
	}
	if *sent != current {
		return problem(http.StatusConflict, "changed_meanwhile", "Someone else saved this shift. Open it again and repeat your change.")
	}
	return nil
}
