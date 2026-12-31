package pump

import (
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
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		var branch, day uuid.UUID
		var status string
		var no int
		var dayDate time.Time
		var dayStart, dayEnd *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT s.branch_id, s.day_id, s.status, s.shift_no, d.day, d.start_at, d.end_at FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
			WHERE s.id = $1 FOR UPDATE OF s`, id).Scan(&branch, &day, &status, &no, &dayDate, &dayStart, &dayEnd); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, branch) {
			return pgx.ErrNoRows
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
		at := func(t string) *time.Time {
			if strings.TrimSpace(t) == "" {
				return nil
			}
			x, _ := window(dayDate, t, t, f)
			if dayStart != nil && x.Before(*dayStart) {
				x = x.AddDate(0, 0, 1)
			}
			return &x
		}
		start, end := at(in.StartTime), at(in.EndTime)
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
		if err := tx.QueryRow(q.ctx, `SELECT max(COALESCE(end_at, closed_at)) FROM pump_shifts WHERE day_id = $1 AND shift_no < $2 AND status = 'closed'`, day, no).Scan(&prevEnd); err != nil {
			return err
		}
		if start != nil && prevEnd != nil && start.Before(*prevEnd) {
			f["startTime"] = "The previous shift ended at " + prevEnd.In(istZone).Format("15:04:05") + "; shifts do not overlap."
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET supervisor_id = $2, start_at = $3, end_at = $4, updated_by = $5, updated_at = now() WHERE id = $1`, id, sup, start, end, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "shift_header_saved", "pump_shift", id.String(), map[string]any{"supervisor": sup, "start": start, "end": end})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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
			SELECT s.id, s.day_id, s.status, s.ref_no, d.eod_no, s.shift_no, d.day::text, COALESCE(s.start_at, s.opened_at), COALESCE(s.end_at, s.closed_at), e.name,
			  COALESCE((SELECT json_agg(json_build_object('item', x.item, 'litres', x.litres) ORDER BY x.item) FROM (
			    SELECT i.name AS item, trim_scale(sum(CASE WHEN rd.closing IS NULL THEN 0 ELSE rd.closing - rd.opening + rd.jump - rd.testing END))::text AS litres
			      FROM pump_readings rd JOIN items i ON i.id = rd.item_id WHERE rd.shift_id = s.id GROUP BY i.name) x), '[]'),
			  COALESCE((SELECT sum(CASE WHEN rd.closing IS NULL THEN 0 ELSE (rd.closing - rd.opening + rd.jump - rd.testing) *
			      COALESCE((SELECT x.rate FROM pump_rates x WHERE x.branch_id = s.branch_id AND x.item_id = rd.item_id AND x.effective_from <= s.opened_at ORDER BY x.effective_from DESC LIMIT 1), 0) END)
			    FROM pump_readings rd WHERE rd.shift_id = s.id), 0)::numeric(14,2)::text,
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
			return x, r.Scan(&x.ID, &x.DayID, &x.Status, &x.Ref, &x.EODNo, &x.No, &x.Day, &x.StartAt, &x.EndAt, &x.Supervisor, &x.Products, &x.NozzleSale, &x.FleetSale, &x.Dues, &x.Payments,
				&x.OpenedBy, &x.OpenedAt, &x.UpdatedBy, &x.UpdatedAt)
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
