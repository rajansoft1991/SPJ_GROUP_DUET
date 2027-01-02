package pump

import (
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

// ---------- Cash handover: salesman → shift manager → day manager ----------

// Cash moves hand to hand before it is banked. While a shift is open, each salesman hands their cash
// to the shift manager, who counts it on the spot: the handover records the salesman, the amount
// they handed over, what the manager counted, when, and why the two differ if they do. The shift
// closes only once those counts add up to the drawer's counted cash. A closed shift's cash then goes
// from the shift manager to the day manager, who accepts it with their own count; the day closes
// only once every closed shift's cash is accepted.

type handoverRow struct {
	ID         uuid.UUID  `json:"id"`
	ShiftID    uuid.UUID  `json:"shiftId"`
	ShiftNo    int        `json:"shiftNo"`
	Stage      string     `json:"stage"` // salesman: to the shift manager; day: to the day manager
	From       string     `json:"from"`
	To         string     `json:"to"`
	ToUserID   uuid.UUID  `json:"toUserId"`
	Amount     string     `json:"amount"`
	HandedAt   time.Time  `json:"handedAt"`
	Counted    *string    `json:"counted"`
	AcceptedAt *time.Time `json:"acceptedAt"`
	Difference *string    `json:"difference"`
	Note       *string    `json:"note"` // why the count differs
	// A difference: who is responsible, and its approved resolution.
	Responsible           *string    `json:"responsible"`
	ResponsibleEmployeeID *uuid.UUID `json:"responsibleEmployeeId"` // the employee a shortage is recovered from, when one was chosen
	Resolution            *string    `json:"resolution"`            // recover, write_off or excess_income
	ResolutionNote        *string    `json:"resolutionNote"`
	ResolvedBy            *string    `json:"resolvedBy"`
	ResolvedAt            *time.Time `json:"resolvedAt"`
	EntryNo               *string    `json:"entryNo"` // the journal the resolution posted
}

const handoverSelect = `SELECT h.id, h.shift_id, s.shift_no, h.stage, h.from_name, u.full_name, h.to_user, h.amount::text, h.handed_at, h.counted::text, h.accepted_at, h.difference::text, h.note,
	COALESCE(em.code || ' ' || em.name, h.responsible_name), h.responsible_employee_id, h.resolution, h.resolution_note, ru.full_name, h.resolved_at, j.entry_no
	FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id JOIN users u ON u.id = h.to_user
	LEFT JOIN employees em ON em.id = h.responsible_employee_id LEFT JOIN users ru ON ru.id = h.resolved_by
	LEFT JOIN journal_entries j ON j.source = 'pump.cashdiff' AND j.source_id = h.id AND j.reversal_of IS NULL`

func scanHandovers(rows pgx.Rows) ([]handoverRow, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (handoverRow, error) {
		var x handoverRow
		return x, r.Scan(&x.ID, &x.ShiftID, &x.ShiftNo, &x.Stage, &x.From, &x.To, &x.ToUserID, &x.Amount, &x.HandedAt, &x.Counted, &x.AcceptedAt, &x.Difference, &x.Note,
			&x.Responsible, &x.ResponsibleEmployeeID, &x.Resolution, &x.ResolutionNote, &x.ResolvedBy, &x.ResolvedAt, &x.EntryNo)
	})
}

// salesmanHandover records a salesman's cash taken by the shift manager (the person saving it), with
// the manager's count. FP-26: a correction for the same salesman names the handover it replaces
// (replaces), and is refused if that is no longer the one on record, or if a difference on it was
// resolved or posted. A request key makes a lost answer safe to retry: the same key returns what it
// saved, or says a newer handover replaced it, and writes nothing again.
func (h *Handler) salesmanHandover(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Salesman string  `json:"salesman"`
		Amount   tax.Dec `json:"amount"`  // what the salesman handed over
		Counted  tax.Dec `json:"counted"` // what the shift manager counted
		Note     string  `json:"note"`    // why they differ
		// FP-26
		RequestKey string `json:"requestKey"` // this submit's identity
		Replaces   string `json:"replaces"`   // the handover on screen being corrected; empty for the salesman's first
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	amount, counted := money(in.Amount, f, "amount"), money(in.Counted, f, "counted")
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 200 {
		f["note"] = "Use up to 200 characters."
	} else if _, bad := f["counted"]; !bad && counted != amount && len([]rune(note)) < 3 {
		f["note"] = "The count differs from what was handed over; say why."
	}
	var reqKey, replaces *uuid.UUID
	if k := strings.TrimSpace(in.RequestKey); k != "" {
		if u, err := uuid.Parse(k); err != nil {
			f["requestKey"] = "The request identity is not valid."
		} else {
			reqKey = &u
		}
	}
	if k := strings.TrimSpace(in.Replaces); k != "" {
		if u, err := uuid.Parse(k); err != nil {
			f["replaces"] = "The handover being corrected is not valid."
		} else {
			replaces = &u
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID     uuid.UUID `json:"id"`
		Replay bool      `json:"replay"`
	}
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_shifts WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return errNoAccess
		}
		// An exact retry: what that request saved, or word that it was replaced since. Nothing is written.
		if reqKey != nil {
			var was struct {
				handover       uuid.UUID
				salesman, note string
				amount, count  int64
			}
			err := tx.QueryRow(q.ctx, `SELECT handover_id, salesman, (amount * 100)::bigint, (counted * 100)::bigint, COALESCE(note, '')
				FROM pump_handover_requests WHERE shift_id = $1 AND request_key = $2`, id, *reqKey).Scan(&was.handover, &was.salesman, &was.amount, &was.count, &was.note)
			if err == nil {
				if !strings.EqualFold(strings.TrimSpace(was.salesman), strings.TrimSpace(in.Salesman)) || was.amount != amount || was.count != counted || was.note != note {
					return problem(http.StatusConflict, "request_conflict", "This request was already used for another handover; nothing was saved.")
				}
				var live bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_cash_handovers WHERE id = $1)`, was.handover).Scan(&live); err != nil {
					return err
				}
				if !live {
					return problem(http.StatusConflict, "handover_replaced", "This handover was saved, and a newer handover for "+was.salesman+" has replaced it since. Nothing was saved again; open the shift to see the current one.")
				}
				out.ID, out.Replay = was.handover, true
				return nil
			} else if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if status != "open" && status != "correction" {
			return problem(http.StatusConflict, "shift_closed", "A salesman hands cash over while the shift is open.")
		}
		var name string
		err := tx.QueryRow(q.ctx, `SELECT n FROM (SELECT operator AS n FROM pump_readings WHERE shift_id = $1 AND operator IS NOT NULL
			UNION SELECT salesman FROM pump_reading_handovers WHERE shift_id = $1) x WHERE lower(btrim(n)) = lower(btrim($2)) LIMIT 1`, id, in.Salesman).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return fieldErrors{"salesman": "Name a salesman given on this shift's readings."}
		} else if err != nil {
			return err
		}
		// A deliberate correction replaces exactly the handover on screen, and only while nothing stands on it.
		var current *uuid.UUID
		var settled bool
		var cur uuid.UUID
		err = tx.QueryRow(q.ctx, `SELECT id, (resolved_at IS NOT NULL OR resolution IS NOT NULL) FROM pump_cash_handovers
			WHERE shift_id = $1 AND stage = 'salesman' AND lower(from_name) = lower($2) FOR UPDATE`, id, name).Scan(&cur, &settled)
		if err == nil {
			current = &cur
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		switch {
		case current != nil && (replaces == nil || *replaces != *current):
			return problem(http.StatusConflict, "handover_changed", name+"'s handover on record is not the one on your screen (it was saved or corrected meanwhile). Nothing was saved; open the shift again and correct the current one.")
		case current == nil && replaces != nil:
			return problem(http.StatusConflict, "handover_changed", name+"'s handover on your screen is no longer on record. Nothing was saved; open the shift again.")
		case current != nil && settled:
			return problem(http.StatusConflict, "handover_settled", "The difference on "+name+"'s handover was already resolved, so it cannot be replaced here.")
		}
		if current != nil {
			if _, err := tx.Exec(q.ctx, `DELETE FROM pump_cash_handovers WHERE id = $1`, *current); err != nil {
				return err
			}
		}
		if err := tx.QueryRow(q.ctx, `INSERT INTO pump_cash_handovers (company_id, shift_id, stage, from_name, to_user, amount, counted, accepted_at, note)
			VALUES ($1, $2, 'salesman', $3, $4, $5::numeric / 100, $6::numeric / 100, now(), NULLIF($7, '')) RETURNING id`, q.company, id, name, q.p.UserID, amount, counted, note).Scan(&out.ID); err != nil {
			return err
		}
		if reqKey != nil {
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_handover_requests (company_id, shift_id, request_key, handover_id, salesman, amount, counted, note, created_by)
				VALUES ($1, $2, $3, $4, $5, $6::numeric / 100, $7::numeric / 100, NULLIF($8, ''), $9)`, q.company, id, *reqKey, out.ID, name, amount, counted, note, q.p.UserID); err != nil {
				return err
			}
		}
		detail := map[string]any{"salesman": name, "amount": tax.Money(amount), "counted": tax.Money(counted), "note": note}
		if current != nil {
			detail["replaced"] = current.String()
		}
		q.audit(tx, "cash_handed_over", "pump_shift", id.String(), detail)
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out.Replay {
		httpx.JSON(w, http.StatusOK, out)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// dayHandover hands a closed shift's cash from the shift manager (the person saving it) to the day
// manager named, who accepts it with their own count.
func (h *Handler) dayHandover(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Amount   tax.Dec `json:"amount"`
		ToUserID string  `json:"toUserId"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	amount := money(in.Amount, f, "amount")
	to, err := uuid.Parse(in.ToUserID)
	if err != nil {
		f["toUserId"] = "Choose the day manager who takes the cash."
	} else if to == begin(r).p.UserID {
		f["toUserId"] = "Hand the cash to someone else: the day manager."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status, dayStatus string
		if err := tx.QueryRow(q.ctx, `SELECT d.status FROM pump_days d JOIN pump_shifts s ON s.day_id = d.id WHERE s.id = $1 FOR SHARE OF d`, id).Scan(&dayStatus); err != nil {
			return err
		}
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_shifts WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return errNoAccess
		}
		if status != "closed" {
			return problem(http.StatusConflict, "shift_open", "A shift's cash goes to the day manager once the shift is closed.")
		}
		if dayStatus != "open" && dayStatus != "correction" {
			return problem(http.StatusConflict, "day_closed", "The day of this shift is closed; its cash handovers are not changed.")
		}
		var accepted bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'day' AND accepted_at IS NOT NULL)`, id).Scan(&accepted); err != nil {
			return err
		}
		if accepted {
			return problem(http.StatusConflict, "already_accepted", "The day manager has already accepted this shift's cash.")
		}
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT status = 'active' FROM users WHERE id = $1`, to).Scan(&active); err != nil || !active {
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			return fieldErrors{"toUserId": "Choose an active user as the day manager."}
		}
		var me string
		if err := tx.QueryRow(q.ctx, `SELECT full_name FROM users WHERE id = $1`, q.p.UserID).Scan(&me); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'day'`, id); err != nil {
			return err
		}
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_cash_handovers (id, company_id, shift_id, stage, from_name, from_user, to_user, amount)
			VALUES ($1, $2, $3, 'day', $4, $5, $6, $7::numeric / 100)`, out.ID, q.company, id, me, q.p.UserID, to, amount); err != nil {
			return err
		}
		q.audit(tx, "cash_handed_to_day", "pump_shift", id.String(), map[string]any{"to": to, "amount": tax.Money(amount)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// acceptHandover is the day manager taking a shift's cash: only the person it was handed to, with
// the right to approve the day, accepts it with their count and, if it differs, why.
func (h *Handler) acceptHandover(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "handoverID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Counted     tax.Dec `json:"counted"`
		Note        string  `json:"note"`
		Responsible string  `json:"responsible"` // who answers for a difference: a person's name
		EmployeeID  string  `json:"employeeId"`  // or the employee, when a shortage is to be recovered through payroll
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	counted := money(in.Counted, f, "counted")
	responsible := strings.TrimSpace(in.Responsible)
	var employee *uuid.UUID
	if in.EmployeeID != "" {
		if e, err := uuid.Parse(in.EmployeeID); err != nil {
			f["employeeId"] = "Choose the employee."
		} else {
			employee = &e
		}
	}
	if len([]rune(responsible)) > 80 {
		f["responsible"] = "Use up to 80 characters."
	}
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 200 {
		f["note"] = "Use up to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		if err := handoverGate(q, tx, id); err != nil {
			return err
		}
		var to uuid.UUID
		var branch uuid.UUID
		var amount int64
		var stage string
		var accepted bool
		if err := tx.QueryRow(q.ctx, `SELECT h.to_user, s.branch_id, (h.amount * 100)::bigint, h.stage, h.accepted_at IS NOT NULL
			FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id WHERE h.id = $1 FOR UPDATE OF h`, id).Scan(&to, &branch, &amount, &stage, &accepted); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) || stage != "day" {
			return errNoAccess
		}
		if to != q.p.UserID {
			return problem(http.StatusForbidden, "not_receiver", "Only the day manager it was handed to accepts this cash.")
		}
		if accepted {
			return problem(http.StatusConflict, "already_accepted", "This cash is already accepted.")
		}
		if counted != amount {
			bad := fieldErrors{}
			if len([]rune(note)) < 3 {
				bad["note"] = "Your count differs from what was handed over; say why."
			}
			if responsible == "" && employee == nil {
				bad["responsible"] = "Name who answers for the difference."
			}
			if len(bad) > 0 {
				return bad
			}
			if employee != nil {
				var ok bool
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2)`, *employee, q.company).Scan(&ok); err != nil {
					return err
				} else if !ok {
					return fieldErrors{"employeeId": "Choose an employee of this company."}
				}
			}
		} else {
			responsible, employee = "", nil
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_handovers SET counted = $2::numeric / 100, accepted_at = now(), note = NULLIF($3, ''),
			responsible_name = NULLIF($4, ''), responsible_employee_id = $5 WHERE id = $1`, id, counted, note, responsible, employee); err != nil {
			return err
		}
		q.audit(tx, "cash_accepted", "pump_cash_handover", id.String(), map[string]any{"amount": tax.Money(amount), "counted": tax.Money(counted), "note": note,
			"responsible": responsible, "employee": employee})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// daySummary is the day manager's view: each shift with its sale, tenders, expected and counted cash
// and handovers, and the day's totals.
func (h *Handler) daySummary(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	type shiftLine struct {
		ID           uuid.UUID `json:"id"`
		No           int       `json:"no"`
		Status       string    `json:"status"`
		Litres       string    `json:"litres"`   // meter litres less testing
		Tendered     string    `json:"tendered"` // all modes
		Cash         string    `json:"cash"`     // cash tenders
		CountedCash  *string   `json:"countedCash"`
		HandedToDay  *string   `json:"handedToDay"`
		AcceptedCash *string   `json:"acceptedCash"`
		State        string    `json:"state"`
		// Counts: posted (closed, or a retained correction whose postings stand), open (still being
		// entered) or none (reversed, or needing recovery: shown, but in no total).
		Counts string `json:"counts"`
		// Recovery: why the shift needs recovery, by the one rule every screen uses (FPR-12).
		Recovery *recoveryView `json:"recovery,omitempty"`
		round    int
	}
	type totals struct {
		Litres   string `json:"litres"`
		Tendered string `json:"tendered"`
		Cash     string `json:"cash"`
		Counted  string `json:"counted"`
		Accepted string `json:"accepted"`
	}
	out := struct {
		Day       string        `json:"day"`
		Status    string        `json:"status"`
		Shifts    []shiftLine   `json:"shifts"`
		Handovers []handoverRow `json:"handovers"`
		// Totals are the posted shifts' (the register's and settlement's measures); OpenTotals the open
		// shifts', apart. Reversed shifts and shifts needing recovery are in neither.
		Totals     totals `json:"totals"`
		OpenTotals totals `json:"openTotals"`
	}{Shifts: []shiftLine{}, Handovers: []handoverRow{}}
	q := begin(r)
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, day::text, status FROM pump_days WHERE id = $1`, id).Scan(&branch, &out.Day, &out.Status); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.View, branch) {
			return errNoAccess
		}
		rows, err := tx.Query(q.ctx, `
			SELECT s.id, s.shift_no, s.status, s.correction_round,
			       trim_scale(COALESCE((SELECT sum(r.closing - r.opening + r.jump - r.testing) FROM pump_readings r WHERE r.shift_id = s.id AND r.closing IS NOT NULL), 0))::text,
			       COALESCE((SELECT sum(t.amount) FROM pump_tenders t WHERE t.shift_id = s.id), 0)::text,
			       COALESCE((SELECT sum(t.amount) FROM pump_tenders t WHERE t.shift_id = s.id AND t.mode = 'cash'), 0)::text,
			       s.counted_cash::text,
			       (SELECT h.amount::text FROM pump_cash_handovers h WHERE h.shift_id = s.id AND h.stage = 'day'),
			       (SELECT h.counted::text FROM pump_cash_handovers h WHERE h.shift_id = s.id AND h.stage = 'day')
			  FROM pump_shifts s WHERE s.day_id = $1 ORDER BY s.shift_no`, id)
		if err != nil {
			return err
		}
		if out.Shifts, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (shiftLine, error) {
			var x shiftLine
			return x, r.Scan(&x.ID, &x.No, &x.Status, &x.round, &x.Litres, &x.Tendered, &x.Cash, &x.CountedCash, &x.HandedToDay, &x.AcceptedCash)
		}); err != nil {
			return err
		}
		for i := range out.Shifts {
			x := &out.Shifts[i]
			x.State = shiftStateName(x.Status, x.round)
			switch x.Status {
			case "closed":
				x.Counts = "posted"
			case "open":
				x.Counts = "open"
			case "correction", "recovery":
				if x.Recovery, err = shiftRecovery(q, tx, x.ID); err != nil {
					return err
				}
				x.Counts = "posted"
				if x.Recovery != nil {
					x.Counts = "none"
				}
			default:
				x.Counts = "none"
			}
		}
		if rows, err = tx.Query(q.ctx, handoverSelect+` WHERE s.day_id = $1 ORDER BY s.shift_no, h.stage DESC, h.from_name`, id); err != nil {
			return err
		}
		if out.Handovers, err = scanHandovers(rows); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	// One eligibility for every measure: each shift counts once, in the posted or the open totals.
	sum := func(counts string) totals {
		var litres, tendered, cash, counted, accepted int64
		add := func(t *int64, v string, places int) {
			if n, err := tax.ParseFixed(v, places); err == nil {
				*t += n
			}
		}
		for _, s := range out.Shifts {
			if s.Counts != counts {
				continue
			}
			add(&litres, s.Litres, 3)
			add(&tendered, s.Tendered, 2)
			add(&cash, s.Cash, 2)
			if s.CountedCash != nil {
				add(&counted, *s.CountedCash, 2)
			}
			if s.AcceptedCash != nil {
				add(&accepted, *s.AcceptedCash, 2)
			}
		}
		return totals{Litres: trimLitres(litres), Tendered: tax.Money(tendered), Cash: tax.Money(cash), Counted: tax.Money(counted), Accepted: tax.Money(accepted)}
	}
	out.Totals, out.OpenTotals = sum("posted"), sum("open")
	httpx.JSON(w, http.StatusOK, out)
}

// resolveDifference settles a difference between the cash handed to the day manager and their count,
// once someone other than that day manager approves how: a shortage is recovered from the employee
// responsible (owed under Salary advances, for payroll to recover, as a salesman's shortage is) or
// written off to an expense account; cash over is taken as income. It posts one journal through the
// shared ledger on the pump day, against the branch's cash account. The day closes only once every
// difference is resolved.
func (h *Handler) resolveDifference(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "handoverID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Resolution string `json:"resolution"`
		AccountID  string `json:"accountId"`
		Note       string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	note := strings.TrimSpace(in.Note)
	if n := len([]rune(note)); n < 3 || n > 200 {
		f["note"] = "Say what was decided, in 3 to 200 characters."
	}
	var account *uuid.UUID
	if in.AccountID != "" {
		if a, err := uuid.Parse(in.AccountID); err != nil {
			f["accountId"] = "Choose the account."
		} else {
			account = &a
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		if err := handoverGate(q, tx, id); err != nil {
			return err
		}
		var x struct {
			branch, to   uuid.UUID
			stage        string
			diff         *int64
			resolved     bool
			employee     *uuid.UUID
			day          time.Time
			dayOpen      bool
			shiftNo      int
			cash         *uuid.UUID
			responsible  *string
			employeeName *string
		}
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, h.to_user, h.stage, (h.difference * 100)::bigint, h.resolved_at IS NOT NULL, h.responsible_employee_id,
			d.day, d.status IN ('open', 'correction'), s.shift_no, p.cash_account_id, h.responsible_name, em.code || ' ' || em.name
			FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id JOIN pump_days d ON d.id = s.day_id
			LEFT JOIN pump_branches p ON p.branch_id = s.branch_id LEFT JOIN employees em ON em.id = h.responsible_employee_id
			WHERE h.id = $1 FOR UPDATE OF h`, id).Scan(&x.branch, &x.to, &x.stage, &x.diff, &x.resolved, &x.employee, &x.day, &x.dayOpen, &x.shiftNo, &x.cash, &x.responsible, &x.employeeName); err != nil {
			return err
		}
		switch {
		case !q.branchAllowed(ResDay, authz.Approve, x.branch) || x.stage != "day":
			return errNoAccess
		case x.diff == nil || *x.diff == 0:
			return problem(http.StatusConflict, "no_difference", "This handover has no difference to resolve.")
		case x.resolved:
			return problem(http.StatusConflict, "already_resolved", "This difference is already resolved.")
		case x.to == q.p.UserID:
			return problem(http.StatusForbidden, "own_count", "Another manager approves how a difference you counted is settled.")
		case x.cash == nil:
			return problem(http.StatusConflict, "tender_account_missing", "Choose the cash account in Fuel station setup first.")
		case !x.dayOpen:
			return problem(http.StatusConflict, "day_closed", "The day of this shift is closed; its cash handovers are not changed.")
		}
		amount := *x.diff
		e := ledger.Journal{Company: q.company, Branch: x.branch, Date: x.day, Source: SourcePumpCashDiff, SourceID: id}
		var code string
		if err := tx.QueryRow(q.ctx, `SELECT code FROM branches WHERE id = $1`, x.branch).Scan(&code); err != nil {
			return err
		}
		e.Number = fmt.Sprintf("%s/PCD/%s/S%d", code, x.day.Format("20060102"), x.shiftNo)
		who := deref(x.employeeName)
		if who == "" {
			who = deref(x.responsible)
		}
		switch in.Resolution {
		case "recover", "write_off":
			if amount > 0 {
				return fieldErrors{"resolution": "The count is over what was handed over; take it as income."}
			}
			short := -amount
			if in.Resolution == "recover" {
				if x.employee == nil {
					return fieldErrors{"resolution": "Name the employee responsible when accepting the cash, to recover it from them."}
				}
				e.Lines = append(e.Lines, ledger.JournalLine{Key: ledger.KeySalaryAdvances, Branch: x.branch, Debit: short, Narration: "Cash short at handover, to recover: " + who})
			} else {
				if account == nil {
					return fieldErrors{"accountId": "Choose the expense account it is written off to."}
				}
				if msg, err := accountOfGroup(q, tx, *account, "direct_expenses", "indirect_expenses"); err != nil {
					return err
				} else if msg != "" {
					return fieldErrors{"accountId": "Choose an active expense account."}
				}
				e.Lines = append(e.Lines, ledger.JournalLine{Account: *account, Branch: x.branch, Debit: short, Narration: "Cash short at handover, written off: " + note})
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Account: *x.cash, Branch: x.branch, Credit: short})
			e.Narration = fmt.Sprintf("Fuel station shift %d: cash short at handover to the day manager", x.shiftNo)
		case "excess_income":
			if amount < 0 {
				return fieldErrors{"resolution": "The count is short of what was handed over; recover it or write it off."}
			}
			if account == nil {
				return fieldErrors{"accountId": "Choose the income account the cash over goes to."}
			}
			if msg, err := accountOfGroup(q, tx, *account, "other_income"); err != nil {
				return err
			} else if msg != "" {
				return fieldErrors{"accountId": "Choose an active income account."}
			}
			e.Lines = append(e.Lines, ledger.JournalLine{Account: *x.cash, Branch: x.branch, Debit: amount},
				ledger.JournalLine{Account: *account, Branch: x.branch, Credit: amount, Narration: "Cash over at handover: " + note})
			e.Narration = fmt.Sprintf("Fuel station shift %d: cash over at handover to the day manager", x.shiftNo)
		default:
			return fieldErrors{"resolution": "Choose recover from the employee, write off, or take as income."}
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, x.day); err != nil {
			return err
		}
		if err := ledger.PostJournal(q.ctx, tx, e, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_handovers SET resolution = $2, resolution_account_id = $3, resolution_note = $4, resolved_by = $5, resolved_at = now() WHERE id = $1`,
			id, in.Resolution, account, note, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "cash_difference_resolved", "pump_cash_handover", id.String(), map[string]any{"difference": tax.Money(amount), "resolution": in.Resolution, "note": note, "responsible": who})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// accountOfGroup says why an account cannot be used ("" when it is an active account of the company
// in one of the groups).
func accountOfGroup(q *req, tx pgx.Tx, id uuid.UUID, groups ...string) (string, error) {
	var group string
	var active bool
	err := tx.QueryRow(q.ctx, `SELECT group_code, is_active FROM accounts WHERE id = $1 AND company_id = $2`, id, q.company).Scan(&group, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		return "not found", nil
	}
	if err != nil {
		return "", err
	}
	if !active {
		return "inactive", nil
	}
	for _, g := range groups {
		if g == group {
			return "", nil
		}
	}
	return "group", nil
}

// handoverGate locks a day handover's day and shift, in the order day, shift (as day close and a
// shift reopen take them), and refuses a write while the day is closed or the shift is not a posted
// shift: a shift open, reversed or in recovery, or a correction whose postings do not stand as
// recorded (FPR-04). It is checked at the time of the write, under those locks.
func handoverGate(q *req, tx pgx.Tx, handover uuid.UUID) error {
	var shift uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT shift_id FROM pump_cash_handovers WHERE id = $1`, handover).Scan(&shift); err != nil {
		return err
	}
	return shiftPostedGate(q, tx, shift)
}

// shiftPostedGate is handoverGate for a shift.
func shiftPostedGate(q *req, tx pgx.Tx, shift uuid.UUID) error {
	var day uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT day_id FROM pump_shifts WHERE id = $1`, shift).Scan(&day); err != nil {
		return err
	}
	var dayStatus string
	if err := tx.QueryRow(q.ctx, `SELECT status FROM pump_days WHERE id = $1 FOR SHARE`, day).Scan(&dayStatus); err != nil {
		return err
	}
	var status string
	var no, round int
	if err := tx.QueryRow(q.ctx, `SELECT status, shift_no, correction_round FROM pump_shifts WHERE id = $1 FOR SHARE`, shift).Scan(&status, &no, &round); err != nil {
		return err
	}
	if dayStatus != "open" && dayStatus != "correction" {
		return problem(http.StatusConflict, "day_closed", "The day of this shift is closed; its cash handovers are not changed.")
	}
	switch status {
	case "closed":
		return nil
	case "reversed":
		return problem(http.StatusConflict, "shift_reversed", "This shift was taken back; its cash handover is not changed.")
	case "recovery", "correction":
		if v, err := shiftRecovery(q, tx, shift); err != nil {
			return err
		} else if v != nil {
			return recoveryError(no, v)
		}
		return nil
	default:
		return problem(http.StatusConflict, "shift_open", "A shift's cash goes to the day manager once the shift is closed.")
	}
}

// trimLitres writes litres held in thousandths without trailing zeros, as trim_scale does.
func trimLitres(n int64) string {
	t := tax.FormatFixed(n, 3)
	if strings.Contains(t, ".") {
		t = strings.TrimRight(strings.TrimRight(t, "0"), ".")
	}
	return t
}

// nameResponsible names the employee who answers for a shortage on cash already accepted without
// one (a legacy row, or a name given instead), so it can be recovered through payroll. It is an
// approval: another manager than the one who counted it names the employee, with a reason, on an
// unresolved shortage of a posted shift on an open day. The name once typed is kept in the record;
// an employee is never inferred from it.
func (h *Handler) nameResponsible(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "handoverID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		EmployeeID string `json:"employeeId"`
		Note       string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	employee, err := uuid.Parse(in.EmployeeID)
	if err != nil {
		f["employeeId"] = "Choose the employee."
	}
	note := strings.TrimSpace(in.Note)
	if n := len([]rune(note)); n < 3 || n > 200 {
		f["note"] = "Say why this employee answers for it, in 3 to 200 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		if err := handoverGate(q, tx, id); err != nil {
			return err
		}
		var x struct {
			branch, to uuid.UUID
			stage      string
			diff       *int64
			accepted   bool
			resolved   bool
			current    *uuid.UUID
			name       *string
		}
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, h.to_user, h.stage, (h.difference * 100)::bigint, h.accepted_at IS NOT NULL, h.resolved_at IS NOT NULL,
			h.responsible_employee_id, h.responsible_name FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id WHERE h.id = $1 FOR UPDATE OF h`, id).
			Scan(&x.branch, &x.to, &x.stage, &x.diff, &x.accepted, &x.resolved, &x.current, &x.name); err != nil {
			return err
		}
		switch {
		case !q.branchAllowed(ResDay, authz.Approve, x.branch) || x.stage != "day":
			return errNoAccess
		case !x.accepted || x.diff == nil || *x.diff >= 0:
			return problem(http.StatusConflict, "no_shortage", "Only an accepted shortage is recovered from an employee.")
		case x.resolved:
			return problem(http.StatusConflict, "already_resolved", "This difference is already resolved.")
		case x.current != nil:
			return problem(http.StatusConflict, "employee_named", "The employee who answers for it is already named.")
		case x.to == q.p.UserID:
			return problem(http.StatusForbidden, "own_count", "Another manager names who answers for a difference you counted.")
		}
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2)`, employee, q.company).Scan(&ok); err != nil {
			return err
		} else if !ok {
			return fieldErrors{"employeeId": "Choose an employee of this company."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_handovers SET responsible_employee_id = $2 WHERE id = $1`, id, employee); err != nil {
			return err
		}
		q.audit(tx, "cash_difference_employee_named", "pump_cash_handover", id.String(), map[string]any{"employee": employee, "nameAtAcceptance": deref(x.name), "note": note})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
