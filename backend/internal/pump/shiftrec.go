package pump

import (
	"fmt"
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

// Shift Update header and the Shift Sale Records register (Rajan's prompt of 30 Dec 2026).

// saveShiftHeader answers PUT /pump/shifts/{shiftID}/header: the supervisor in charge and the start
// and end time of an open shift, inside the day's hours and not overlapping the previous shift.
func (h *Handler) saveShiftHeader(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		SupervisorID string `json:"supervisorId"`
		StartTime    string `json:"startTime"`
		EndTime      string `json:"endTime"`
		Version      *int   `json:"version"` // the shift's version the form was read at: a stale form is refused
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var saved int
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var branch, day uuid.UUID
		var status string
		var no int
		var dayDate time.Time
		var dayStart, dayEnd *time.Time
		var version int
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, s.day_id, s.status, s.shift_no, d.day, d.start_at, d.end_at, s.version FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			WHERE s.id = $1 FOR UPDATE OF s`, id).Scan(&branch, &day, &status, &no, &dayDate, &dayStart, &dayEnd, &version); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return pgx.ErrNoRows
		}
		if err := versionCheck(in.Version, version); err != nil {
			return err
		}
		if status != "open" && status != "correction" {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed; open a correction instead.")
		}
		f := fieldErrors{}
		sup, err := uuid.Parse(in.SupervisorID)
		if err != nil {
			f["supervisorId"] = "Choose the shift supervisor in charge."
		} else {
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $3))`,
				sup, q.company, dayDate).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f["supervisorId"] = "Choose an employee of this company working on the EOD date."
			}
		}
		// Times come as clocks of the operating day: the start resolves to the first such instant from
		// the day's start, the end to the first after the shift's start (so 06:00 ending an overnight
		// day is the next date's 06:00, the day's own end).
		var oldSup *uuid.UUID
		var oldStart, oldEnd *time.Time
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT supervisor_id, start_at, end_at, correction_round FROM pump_shifts WHERE id = $1`, id).Scan(&oldSup, &oldStart, &oldEnd, &round); err != nil {
			return err
		}
		base := time.Date(dayDate.Year(), dayDate.Month(), dayDate.Day(), 0, 0, 0, 0, istZone)
		if dayStart != nil {
			base = *dayStart
		}
		var start, end *time.Time
		if strings.TrimSpace(in.StartTime) != "" {
			start = clockAfter(dayDate, in.StartTime, base, false, f, "startTime")
		}
		if strings.TrimSpace(in.EndTime) != "" {
			from := base
			if start != nil {
				from = *start
			}
			end = clockAfter(dayDate, in.EndTime, from, start != nil, f, "endTime")
		} else if status == "correction" && oldEnd != nil {
			end = oldEnd // a correction never clears the end the shift closed with
		}
		var planned *int
		if err := tx.QueryRow(q.ctx, `SELECT shifts_planned FROM pump_days WHERE id = $1`, day).Scan(&planned); err != nil {
			return err
		}
		if planned != nil && no == *planned && dayEnd != nil { // the day's last shift ends with the day
			if end != nil && !end.Equal(*dayEnd) {
				f["endTime"] = "The day's last shift ends with the day, at " + dayEnd.In(istZone).Format("15:04:05") + "."
			}
			end = dayEnd
		}
		if start == nil {
			f["startTime"] = "Give the shift's start time."
		}
		inDay := func(t *time.Time, field string) {
			if t != nil && dayStart != nil && dayEnd != nil && (t.Before(*dayStart) || t.After(*dayEnd)) {
				f[field] = "Keep it inside the day's hours (" + dayStart.In(istZone).Format("15:04:05") + " to " + dayEnd.In(istZone).Format("15:04:05") + ")."
			}
		}
		inDay(start, "startTime")
		inDay(end, "endTime")
		if start != nil && end != nil && !end.After(*start) {
			f["endTime"] = "The shift ends after it starts."
		}
		var prevEnd *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT max(COALESCE(end_at, closed_at)) FROM pump_shifts WHERE day_id = $1 AND shift_no < $2 AND status IN ('closed', 'correction', 'recovery')`, day, no).Scan(&prevEnd); err != nil {
			return err
		}
		if start != nil && prevEnd != nil && start.Before(*prevEnd) {
			f["startTime"] = "The previous shift ended at " + prevEnd.In(istZone).Format("15:04:05") + "; shifts do not overlap."
		}
		if start != nil && dayEnd != nil && !start.Before(*dayEnd) {
			f["startTime"] = "The shift starts before the day ends, at " + dayEnd.In(istZone).Format("15:04:05") + "."
		}
		var nextStart *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT min(start_at) FROM pump_shifts WHERE day_id = $1 AND shift_no > $2 AND status <> 'reversed'`, day, no).Scan(&nextStart); err != nil {
			return err
		}
		if end != nil && nextStart != nil && end.After(*nextStart) {
			f["endTime"] = "The next shift starts at " + nextStart.In(istZone).Format("15:04:05") + "; shifts do not overlap."
		}
		if len(f) > 0 {
			return f
		}
		if err := tx.QueryRow(q.ctx, `UPDATE pump_shifts SET supervisor_id = $2, start_at = $3, end_at = $4, updated_by = $5, updated_at = now(), version = version + 1 WHERE id = $1 RETURNING version`, id, sup, start, end, q.p.UserID).Scan(&saved); err != nil {
			return err
		}
		q.audit(tx, "shift_header_saved", "pump_shift", id.String(), map[string]any{"supervisor": sup, "start": start, "end": end, "status": status, "round": round,
			"before": map[string]any{"supervisor": oldSup, "start": oldStart, "end": oldEnd}})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	// The version this save made, so the form adopts only a version the server confirmed (FPR-10).
	httpx.JSON(w, http.StatusOK, map[string]int{"version": saved})
}

// shiftRecords answers GET /pump/shift-records?branch=&from=&to=: the Shift Sale Records register,
// one row a shift with its day, times, supervisor, litres sold by product, nozzle sale, dues
// received and payments made, and who entered and changed it.
func (h *Handler) shiftRecords(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResShift, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	today := tax.Today()
	from, to := today.AddDate(0, 0, -30), today
	if d, msg := tax.ParseReportDate(r.URL.Query().Get("from"), today); msg == "" {
		from = d
	}
	if d, msg := tax.ParseReportDate(r.URL.Query().Get("to"), today); msg == "" {
		to = d
	}
	type product struct {
		Item   string `json:"item"`
		Litres string `json:"litres"`
	}
	type row struct {
		ID         uuid.UUID  `json:"id"`
		DayID      uuid.UUID  `json:"dayId"`
		Status     string     `json:"status"`
		State      string     `json:"state"` // Open, Closed, Correction, Reclosed or Reversed
		Round      int        `json:"correctionRound"`
		Ref        *string    `json:"ref"`
		EODNo      *int       `json:"eodNo"`
		No         int        `json:"no"`
		Day        string     `json:"day"`
		StartAt    *time.Time `json:"startAt"`
		EndAt      *time.Time `json:"endAt"`
		Supervisor *string    `json:"supervisor"`
		Products   []product  `json:"products"`
		NozzleSale string     `json:"nozzleSale"`
		FleetSale  string     `json:"cashLoading"` // Cash Loading: customers topping up their fleet cards
		Dues       string     `json:"duesReceipt"`
		Payments   string     `json:"paymentMade"`
		OpenedBy   *string    `json:"entryUser"`
		OpenedAt   time.Time  `json:"entryAt"`
		UpdatedBy  *string    `json:"modifiedUser"`
		UpdatedAt  *time.Time `json:"modifiedAt"`
	}
	var out []row
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT s.id, s.day_id, s.status, s.correction_round, s.ref_no, d.eod_no, s.shift_no, d.day::text, COALESCE(s.start_at, s.opened_at), COALESCE(s.end_at, s.closed_at), e.name,
			  COALESCE((SELECT json_agg(json_build_object('item', x.item, 'litres', x.litres) ORDER BY x.item) FROM (
			    SELECT i.name AS item, trim_scale(sum(CASE WHEN rd.closing IS NULL THEN 0 ELSE rd.closing - rd.opening + rd.jump - rd.testing END))::text AS litres
			      FROM pump_readings rd JOIN items i ON i.id = rd.item_id WHERE rd.shift_id = s.id GROUP BY i.name) x), '[]'),
			  COALESCE((SELECT sum(`+readingAmountSQL+`) FROM pump_readings r `+openingRateSQL+` WHERE r.shift_id = s.id), 0)::numeric(14,2)::text,
			  COALESCE((SELECT sum(amount) FROM pump_fleet_lines WHERE shift_id = s.id AND kind = 'loading'), 0)::numeric(14,2)::text,
			  COALESCE((SELECT sum(amount) FROM pump_cash_lines WHERE shift_id = s.id AND kind = 'collection'), 0)::numeric(14,2)::text,
			  COALESCE((SELECT sum(amount) FROM pump_cash_lines WHERE shift_id = s.id AND kind IN ('employee_payment', 'transfer_out', 'return', 'party_payment')), 0)::numeric(14,2)::text,
			  ou.full_name, s.opened_at, uu.full_name, s.updated_at
			  FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			  LEFT JOIN employees e ON e.id = s.supervisor_id LEFT JOIN users ou ON ou.id = s.opened_by LEFT JOIN users uu ON uu.id = s.updated_by
			 WHERE s.branch_id = $1 AND d.day BETWEEN $2 AND $3 ORDER BY d.day DESC, s.shift_no DESC LIMIT 2000`, branch, from, to)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			err := r.Scan(&x.ID, &x.DayID, &x.Status, &x.Round, &x.Ref, &x.EODNo, &x.No, &x.Day, &x.StartAt, &x.EndAt, &x.Supervisor, &x.Products, &x.NozzleSale, &x.FleetSale, &x.Dues, &x.Payments,
				&x.OpenedBy, &x.OpenedAt, &x.UpdatedBy, &x.UpdatedAt)
			x.State = shiftStateName(x.Status, x.Round)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []row{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"from": from.Format(tax.DateLayout), "to": to.Format(tax.DateLayout), "shifts": out})
}

// dayCoverage checks that a Day Start day's closed shifts cover its whole operating interval: the first
// starts with the day, each later one where the one before ended, the last ends with the day, none
// overlapping. Days saved under the 06:00:01 to 05:59:59 convention kept a gap of up to two seconds
// between shifts; that legacy gap is accepted, any longer one is not.
func dayCoverage(q *req, tx pgx.Tx, day uuid.UUID) (string, error) {
	var start, end *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT start_at, end_at FROM pump_days WHERE id = $1`, day).Scan(&start, &end); err != nil {
		return "", err
	}
	if start == nil || end == nil {
		return "", nil // a day without Day Start keeps no hours
	}
	rows, err := tx.Query(q.ctx, `SELECT shift_no, start_at, end_at FROM pump_shifts WHERE day_id = $1 AND status IN ('closed', 'correction', 'recovery') ORDER BY start_at, shift_no`, day)
	if err != nil {
		return "", err
	}
	type sh struct {
		no         int
		start, end *time.Time
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (sh, error) {
		var x sh
		return x, r.Scan(&x.no, &x.start, &x.end)
	})
	if err != nil || len(list) == 0 {
		return "", err
	}
	const legacyGap = 2 * time.Second
	clock := func(t time.Time) string { return t.In(istZone).Format("02/01 15:04:05") }
	at := *start
	for _, x := range list {
		if x.start == nil || x.end == nil {
			return fmt.Sprintf("Shift %d has no start or end time; give them in Shift Details.", x.no), nil
		}
		if x.start.Before(at) {
			return fmt.Sprintf("Shift %d starts at %s, before %s; shifts do not overlap.", x.no, clock(*x.start), clock(at)), nil
		}
		if x.start.Sub(at) > legacyGap {
			return fmt.Sprintf("No shift covers %s to %s; correct the shift times so the day has no gap.", clock(at), clock(*x.start)), nil
		}
		at = *x.end
	}
	if end.Sub(at) > legacyGap || at.After(*end) {
		return fmt.Sprintf("The last shift ends at %s, but the day ends at %s; correct the shift times.", clock(at), clock(*end)), nil
	}
	return "", nil
}
