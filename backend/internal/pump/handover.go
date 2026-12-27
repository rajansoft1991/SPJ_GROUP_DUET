package pump

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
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
	Note       *string    `json:"note"`
}

const handoverSelect = `SELECT h.id, h.shift_id, s.shift_no, h.stage, h.from_name, u.full_name, h.to_user, h.amount::text, h.handed_at, h.counted::text, h.accepted_at, h.difference::text, h.note
	FROM pump_cash_handovers h JOIN pump_shifts s ON s.id = h.shift_id JOIN users u ON u.id = h.to_user`

func scanHandovers(rows pgx.Rows) ([]handoverRow, error) {
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (handoverRow, error) {
		var x handoverRow
		return x, r.Scan(&x.ID, &x.ShiftID, &x.ShiftNo, &x.Stage, &x.From, &x.To, &x.ToUserID, &x.Amount, &x.HandedAt, &x.Counted, &x.AcceptedAt, &x.Difference, &x.Note)
	})
}

// salesmanHandover records a salesman's cash taken by the shift manager (the person saving it), with
// the manager's count. Saving it again for the same salesman replaces it while the shift is open.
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
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_shifts WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return errNoAccess
		}
		if status != "open" {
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
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_cash_handovers WHERE shift_id = $1 AND stage = 'salesman' AND lower(from_name) = lower($2)`, id, name); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_cash_handovers (company_id, shift_id, stage, from_name, to_user, amount, counted, accepted_at, note)
			VALUES ($1, $2, 'salesman', $3, $4, $5::numeric / 100, $6::numeric / 100, now(), NULLIF($7, ''))`, q.company, id, name, q.p.UserID, amount, counted, note); err != nil {
			return err
		}
		q.audit(tx, "cash_handed_over", "pump_shift", id.String(), map[string]any{"salesman": name, "amount": tax.Money(amount), "counted": tax.Money(counted), "note": note})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_shifts WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return errNoAccess
		}
		if status != "closed" {
			return problem(http.StatusConflict, "shift_open", "A shift's cash goes to the day manager once the shift is closed.")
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
		Counted tax.Dec `json:"counted"`
		Note    string  `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	counted := money(in.Counted, f, "counted")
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
		if counted != amount && len([]rune(note)) < 3 {
			return fieldErrors{"note": "Your count differs from what was handed over; say why."}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_handovers SET counted = $2::numeric / 100, accepted_at = now(), note = NULLIF($3, '') WHERE id = $1`, id, counted, note); err != nil {
			return err
		}
		q.audit(tx, "cash_accepted", "pump_cash_handover", id.String(), map[string]any{"amount": tax.Money(amount), "counted": tax.Money(counted), "note": note})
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
	}
	out := struct {
		Day       string        `json:"day"`
		Status    string        `json:"status"`
		Shifts    []shiftLine   `json:"shifts"`
		Handovers []handoverRow `json:"handovers"`
		Totals    struct {
			Litres   string `json:"litres"`
			Tendered string `json:"tendered"`
			Cash     string `json:"cash"`
			Counted  string `json:"counted"`
			Accepted string `json:"accepted"`
		} `json:"totals"`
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
			SELECT s.id, s.shift_no, s.status,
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
			return x, r.Scan(&x.ID, &x.No, &x.Status, &x.Litres, &x.Tendered, &x.Cash, &x.CountedCash, &x.HandedToDay, &x.AcceptedCash)
		}); err != nil {
			return err
		}
		if rows, err = tx.Query(q.ctx, handoverSelect+` WHERE s.day_id = $1 ORDER BY s.shift_no, h.stage DESC, h.from_name`, id); err != nil {
			return err
		}
		if out.Handovers, err = scanHandovers(rows); err != nil {
			return err
		}
		return tx.QueryRow(q.ctx, `
			SELECT trim_scale(COALESCE(sum(r.closing - r.opening + r.jump - r.testing), 0))::text FROM pump_readings r JOIN pump_shifts s ON s.id = r.shift_id
			 WHERE s.day_id = $1 AND r.closing IS NOT NULL`, id).Scan(&out.Totals.Litres)
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	var tendered, cash, counted, accepted int64
	for _, s := range out.Shifts {
		add := func(t *int64, v string) {
			if n, err := tax.ParseFixed(v, 2); err == nil {
				*t += n
			}
		}
		add(&tendered, s.Tendered)
		add(&cash, s.Cash)
		if s.CountedCash != nil {
			add(&counted, *s.CountedCash)
		}
		if s.AcceptedCash != nil {
			add(&accepted, *s.AcceptedCash)
		}
	}
	out.Totals.Tendered, out.Totals.Cash, out.Totals.Counted, out.Totals.Accepted = tax.Money(tendered), tax.Money(cash), tax.Money(counted), tax.Money(accepted)
	httpx.JSON(w, http.StatusOK, out)
}
