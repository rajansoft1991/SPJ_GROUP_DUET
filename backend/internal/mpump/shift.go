package mpump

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
	"spjerp/internal/tax"
)

// The Moving Pump shift (stage 2): opening it with its supervisor, the Shift Sale Records register,
// and the Tanker Detail grid of each metered unit. A shift's quantities come from its lines, never from
// a typed total:
//   Total Dispensed Qty = Closing Meter − Opening Meter
//   Net Sales Qty       = Total Dispensed − Pump Test − Total Transfer
//   Difference Qty      = Net Sales − Delivered (Net Sale Qty lines) − Shortage + Excess
// A positive difference is metered fuel not yet accounted for; the shift closes only at zero (stage 4).
// The sign convention of the difference is Duet's proposal for the owner to confirm.

func shiftEditable(status string) bool { return status == "open" || status == "correction" }

// pendingOut is what a unit's open lines will take out of its stock when their shift closes:
// delivered litres, flushed test litres and shortages, less excesses (x1000).
func pendingOut(q *req, tx pgx.Tx, unit uuid.UUID) (int64, error) {
	var n int64
	err := tx.QueryRow(q.ctx, `SELECT COALESCE((sum(CASE WHEN l.kind = 'excess' THEN -l.qty ELSE l.qty END) * 1000)::bigint, 0)
		FROM mpump_lines l JOIN mpump_shifts s ON s.id = l.shift_id
		WHERE l.unit_id = $1 AND l.status = 'active' AND s.status IN ('open', 'correction')
		  AND (l.kind IN ('delivery', 'shortage', 'excess') OR (l.kind = 'test' AND l.disposal = 'flush'))`, unit).Scan(&n)
	return n, err
}

// available is a unit's book stock less what its open lines will take (x1000).
func available(q *req, tx pgx.Tx, unit uuid.UUID) (int64, error) {
	bal, err := unitBalance(q, tx, unit)
	if err != nil {
		return 0, err
	}
	p, err := pendingOut(q, tx, unit)
	return bal - p, err
}

// openShift answers POST /mpump/days/{dayID}/shifts: the next shift of an open day, with its supervisor.
// The first shift opens each metered unit at the day's morning meter reading; a later one at the last
// shift's closing. One full-day shift runs the day's whole window.
func (h *Handler) openShift(w http.ResponseWriter, r *http.Request) {
	var in struct {
		SupervisorID string `json:"supervisorId"`
		EndTime      string `json:"endTime"` // HH:MM[:SS] for a shift that is not the day's last
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var id uuid.UUID
	err := h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		day, branch, status, date, start, err := dayOf(q, tx, r, ResShift, authz.Create)
		if err != nil {
			return err
		}
		if status == "correction" {
			return problem(http.StatusConflict, "day_in_correction", "This day is open for correction: correct its shifts; it opens no new shift.")
		}
		if status != "open" {
			return problem(http.StatusConflict, "day_closed", "This day is closed.")
		}
		var planned int
		var end time.Time
		if err := tx.QueryRow(q.ctx, `SELECT shifts_planned, end_at FROM mpump_days WHERE id = $1 FOR UPDATE`, day).Scan(&planned, &end); err != nil {
			return err
		}
		var n int
		var open bool
		var lastEnd *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT count(*), bool_or(status <> 'closed') IS TRUE, max(end_at) FROM mpump_shifts WHERE day_id = $1`, day).Scan(&n, &open, &lastEnd); err != nil {
			return err
		}
		if open {
			return problem(http.StatusConflict, "shift_open", "The day's shift is still open; close it before opening the next.")
		}
		if n >= planned {
			return problem(http.StatusConflict, "shifts_done", fmt.Sprintf("This day runs %d shift(s), all opened.", planned))
		}
		f := fieldErrors{}
		sup, err := uuid.Parse(in.SupervisorID)
		if err != nil {
			f["supervisorId"] = "Choose the shift supervisor in charge."
		} else {
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_staff_roles s JOIN employees e ON e.id = s.employee_id WHERE s.branch_id = $1 AND s.employee_id = $2
				AND s.role = 'supervisor' AND (e.leaving_date IS NULL OR e.leaving_date >= $3))`, branch, sup, date).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f["supervisorId"] = "Choose a supervisor of this branch (Moving Pump masters > staff roles)."
			}
		}
		from := start
		if lastEnd != nil {
			from = lastEnd.Add(time.Second)
		}
		to := end
		if n+1 < planned {
			t, err := time.Parse("15:04:05", strings.TrimSpace(in.EndTime))
			if err != nil {
				t, err = time.Parse("15:04", strings.TrimSpace(in.EndTime))
			}
			if err != nil {
				f["endTime"] = "Give the shift's end time; only the day's last shift ends with the day."
			} else {
				to = time.Date(date.Year(), date.Month(), date.Day(), t.Hour(), t.Minute(), t.Second(), 0, ist)
				if !to.After(from) {
					to = to.AddDate(0, 0, 1)
				}
				if !to.Before(end) {
					f["endTime"] = "The shift ends before the day's end."
				}
			}
		}
		if len(f) > 0 {
			return f
		}
		var dayRef string
		if err := tx.QueryRow(q.ctx, `SELECT ref_no FROM mpump_days WHERE id = $1`, day).Scan(&dayRef); err != nil {
			return err
		}
		ref := fmt.Sprintf("%s/S%d", dayRef, n+1)
		if err := tx.QueryRow(q.ctx, `INSERT INTO mpump_shifts (company_id, branch_id, day_id, shift_no, ref_no, supervisor_id, start_at, end_at, opened_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9) RETURNING id`, q.company, branch, day, n+1, ref, sup, from, to, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		// Each active metered unit opens at the morning reading (first shift) or the last closing.
		rows, err := tx.Query(q.ctx, `SELECT u.id, u.item_id, u.code,
			COALESCE((SELECT m.closing::text FROM mpump_shift_meters m JOIN mpump_shifts s ON s.id = m.shift_id WHERE m.unit_id = u.id AND s.day_id = $2 AND m.closing IS NOT NULL
			          ORDER BY s.shift_no DESC LIMIT 1),
			         (SELECT dm.opening::text FROM mpump_day_meters dm WHERE dm.day_id = $2 AND dm.unit_id = u.id))
			FROM mpump_units u WHERE u.branch_id = $1 AND u.is_active AND u.meter_code IS NOT NULL ORDER BY u.code`, branch, day)
		if err != nil {
			return err
		}
		type mt struct {
			unit, item uuid.UUID
			code       string
			opening    *string
		}
		meters, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (mt, error) {
			var x mt
			return x, r.Scan(&x.unit, &x.item, &x.code, &x.opening)
		})
		if err != nil {
			return err
		}
		var missing []string
		for _, m := range meters {
			if m.opening == nil {
				missing = append(missing, m.code)
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_shift_meters (company_id, shift_id, unit_id, item_id, opening) VALUES ($1, $2, $3, $4, $5::numeric)`,
				q.company, id, m.unit, m.item, *m.opening); err != nil {
				return err
			}
		}
		if len(missing) > 0 {
			return problem(http.StatusConflict, "meter_missing", "Enter the morning meter reading of "+strings.Join(missing, ", ")+" first.")
		}
		q.audit(tx, "shift_opened", "mpump_shift", id.String(), map[string]any{"day": day, "no": n + 1, "supervisor": sup, "start": from, "end": to})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id.String()})
}

// shiftOf loads a shift, refused when the user may not act at its branch.
func shiftOf(q *req, tx pgx.Tx, id uuid.UUID, a authz.Action, lock bool) (uuid.UUID, uuid.UUID, string, int, error) {
	var branch, day uuid.UUID
	var status string
	var version int
	sql := `SELECT branch_id, day_id, status, version FROM mpump_shifts WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	if err := tx.QueryRow(q.ctx, sql, id).Scan(&branch, &day, &status, &version); err != nil {
		return branch, day, status, version, err
	}
	if !q.branchAllowed(ResShift, a, branch) {
		return branch, day, status, version, pgx.ErrNoRows
	}
	if lock && status == "correction" {
		if q.corrected == nil {
			q.corrected = map[uuid.UUID]bool{}
		}
		q.corrected[id] = true
	}
	return branch, day, status, version, nil
}

type tankerRow struct {
	UnitID     string  `json:"unitId"`
	Code       string  `json:"code"`
	Name       string  `json:"name"`
	Kind       string  `json:"kind"`
	Vehicle    *string `json:"vehicle"`
	ItemID     string  `json:"itemId"`
	Item       string  `json:"item"`
	Opening    string  `json:"opening"`
	Closing    *string `json:"closing"`
	Dispensed  string  `json:"dispensed"`
	PumpTest   string  `json:"pumpTest"`
	Transfer   string  `json:"transfer"`
	NetSales   string  `json:"netSales"`
	Delivered  string  `json:"delivered"`
	Shortage   string  `json:"shortage"`
	Excess     string  `json:"excess"`
	Difference string  `json:"difference"`
	Amount     string  `json:"amount"`
	BilledQty  string  `json:"billedQty"`
	Billed     string  `json:"billedAmount"`
	DiffAmount string  `json:"differenceAmount"`
	DriverID   *string `json:"driverId"`
	Driver     *string `json:"driver"`
	Lines      int     `json:"lines"`
	TransferIn string  `json:"transferIn"`
	Book       string  `json:"book"`
}

// tankerGrid computes the Tanker Detail rows of a shift from its meters and active lines.
func tankerGrid(q *req, tx pgx.Tx, shift uuid.UUID) ([]tankerRow, error) {
	rows, err := tx.Query(q.ctx, `
		WITH l AS (SELECT unit_id, kind, disposal, qty, amount, billed_qty, billed_amount, difference FROM mpump_lines WHERE shift_id = $1 AND status = 'active')
		SELECT u.id::text, u.code, u.name, u.kind, u.vehicle, m.item_id::text, i.name, m.opening::text, m.closing::text,
		       COALESCE(m.closing - m.opening, 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'test'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'transfer'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'delivery'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'shortage'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'excess'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(amount) FROM l WHERE l.unit_id = u.id AND l.kind = 'delivery'), 0)::numeric(14,2)::text,
		       COALESCE((SELECT sum(billed_qty) FROM l WHERE l.unit_id = u.id AND l.kind = 'delivery'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(billed_amount) FROM l WHERE l.unit_id = u.id AND l.kind = 'delivery'), 0)::numeric(14,2)::text,
		       COALESCE((SELECT sum(difference) FROM l WHERE l.unit_id = u.id AND l.kind = 'delivery'), 0)::numeric(14,2)::text,
		       m.driver_id::text, e.code || ' ' || e.name,
		       (SELECT count(*) FROM mpump_lines x WHERE x.shift_id = $1 AND x.unit_id = u.id)::int,
		       COALESCE((SELECT sum(x.qty) FROM mpump_lines x WHERE x.shift_id = $1 AND x.to_unit_id = u.id AND x.status = 'active'), 0)::numeric(14,3)::text,
		       COALESCE((SELECT sum(mv.qty) FROM mpump_unit_moves mv WHERE mv.unit_id = u.id), 0)::numeric(14,3)::text
		  FROM mpump_shift_meters m JOIN mpump_units u ON u.id = m.unit_id JOIN items i ON i.id = m.item_id LEFT JOIN employees e ON e.id = m.driver_id
		 WHERE m.shift_id = $1 ORDER BY u.kind <> 'tanker', u.code`, shift)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tankerRow, error) {
		var x tankerRow
		err := r.Scan(&x.UnitID, &x.Code, &x.Name, &x.Kind, &x.Vehicle, &x.ItemID, &x.Item, &x.Opening, &x.Closing, &x.Dispensed, &x.PumpTest, &x.Transfer,
			&x.Delivered, &x.Shortage, &x.Excess, &x.Amount, &x.BilledQty, &x.Billed, &x.DiffAmount, &x.DriverID, &x.Driver, &x.Lines, &x.TransferIn, &x.Book)
		p := func(s string) int64 { n, _ := tax.ParseFixed(s, tax.ScaleQty); return n }
		net := p(x.Dispensed) - p(x.PumpTest) - p(x.Transfer)
		x.NetSales = litres(net)
		x.Difference = litres(net - p(x.Delivered) - p(x.Shortage) + p(x.Excess))
		return x, err
	})
	if out == nil {
		out = []tankerRow{}
	}
	return out, err
}

type shiftView struct {
	ID           string            `json:"id"`
	Ref          string            `json:"ref"`
	DayID        string            `json:"dayId"`
	BranchID     string            `json:"branchId"`
	No           int               `json:"no"`
	Status       string            `json:"status"`
	Round        int               `json:"correctionRound"`
	State        string            `json:"state"`
	Version      int               `json:"version"`
	EODNo        int               `json:"eodNo"`
	Day          string            `json:"day"`
	Manager      string            `json:"manager"`
	DayStart     time.Time         `json:"dayStart"`
	DayEnd       time.Time         `json:"dayEnd"`
	SupervisorID string            `json:"supervisorId"`
	Supervisor   string            `json:"supervisor"`
	StartAt      time.Time         `json:"startAt"`
	EndAt        time.Time         `json:"endAt"`
	Rates        []dayRate         `json:"rates"`
	Tankers      []tankerRow       `json:"tankers"`
	Totals       map[string]string `json:"totals"`
	// MP-15: in a kept correction round, what a correction can change on this build, and why not.
	CorrectionSave *correctionSave `json:"correctionSave,omitempty"`
}

func loadShift(q *req, tx pgx.Tx, id uuid.UUID) (shiftView, error) {
	var v shiftView
	var dayID uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT s.id::text, s.ref_no, s.day_id, s.branch_id::text, s.shift_no, s.status, s.correction_round, s.version, d.eod_no, d.day::text, dm.name,
		d.start_at, d.end_at, s.supervisor_id::text, e.code || ' ' || e.name, s.start_at, s.end_at
		FROM mpump_shifts s JOIN mpump_days d ON d.id = s.day_id JOIN employees dm ON dm.id = d.manager_id JOIN employees e ON e.id = s.supervisor_id WHERE s.id = $1`, id).
		Scan(&v.ID, &v.Ref, &dayID, &v.BranchID, &v.No, &v.Status, &v.Round, &v.Version, &v.EODNo, &v.Day, &v.Manager, &v.DayStart, &v.DayEnd, &v.SupervisorID, &v.Supervisor, &v.StartAt, &v.EndAt); err != nil {
		return v, err
	}
	v.DayID, v.State = dayID.String(), dayState(v.Status, v.Round)
	if v.Status == "correction" {
		if rec, err := keptOf(q, tx, id, v.Round); err != nil {
			return v, err
		} else if rec.Kept {
			cs := correctionSaveOf()
			v.CorrectionSave = &cs
		}
	}
	rows, err := tx.Query(q.ctx, `SELECT r.item_id::text, i.name, r.rate::text FROM mpump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = $1 ORDER BY i.name`, dayID)
	if err != nil {
		return v, err
	}
	if v.Rates, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRate, error) {
		var x dayRate
		return x, r.Scan(&x.ItemID, &x.Item, &x.Rate)
	}); err != nil {
		return v, err
	}
	if v.Tankers, err = tankerGrid(q, tx, id); err != nil {
		return v, err
	}
	var test, transfer, sale, amount, billed int64
	for _, t := range v.Tankers {
		p := func(s string, sc int) int64 { n, _ := tax.ParseFixed(s, sc); return n }
		test += p(t.PumpTest, tax.ScaleQty)
		transfer += p(t.Transfer, tax.ScaleQty)
		sale += p(t.Delivered, tax.ScaleQty)
		amount += p(t.Amount, tax.ScaleMoney)
		billed += p(t.Billed, tax.ScaleMoney)
	}
	v.Totals = map[string]string{"pumpTest": litres(test), "transfer": litres(transfer), "sale": litres(sale),
		"nozzleSaleAmount": tax.FormatFixed(amount, tax.ScaleMoney), "billedAmount": tax.FormatFixed(billed, tax.ScaleMoney)}
	return v, nil
}

// getShift answers GET /mpump/shifts/{shiftID}: Shift Details and the Tanker Detail grid.
func (h *Handler) getShift(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var v shiftView
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		if _, _, _, _, err := shiftOf(q, tx, id, authz.View, false); err != nil {
			return err
		}
		v, err = loadShift(q, tx, id)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// saveTankers answers PUT /mpump/shifts/{shiftID}/tankers: each metered unit's closing meter and
// driver. A closing never falls below the opening, nor below a line already measured on that unit.
func (h *Handler) saveTankers(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Version int `json:"version"`
		Lines   []struct {
			UnitID   string  `json:"unitId"`
			Closing  tax.Dec `json:"closing"`
			DriverID string  `json:"driverId"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var saved int
	err = h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		branch, day, status, version, err := shiftOf(q, tx, id, authz.Create, true)
		if err != nil {
			return err
		}
		if !shiftEditable(status) {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if in.Version != version {
			return problem(http.StatusConflict, "stale", "Someone saved this shift meanwhile; reload it.")
		}
		var date time.Time
		if err := tx.QueryRow(q.ctx, `SELECT day FROM mpump_days WHERE id = $1`, day).Scan(&date); err != nil {
			return err
		}
		f := fieldErrors{}
		for i, l := range in.Lines {
			k := func(s string) string { return fmt.Sprintf("lines.%d.%s", i, s) }
			var opening int64
			var code string
			if err := tx.QueryRow(q.ctx, `SELECT (m.opening * 1000)::bigint, u.code FROM mpump_shift_meters m JOIN mpump_units u ON u.id = m.unit_id WHERE m.shift_id = $1 AND m.unit_id::text = $2`,
				id, l.UnitID).Scan(&opening, &code); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					f[k("unitId")] = "This unit is not metered on the shift."
					continue
				}
				return err
			}
			var closing *int64
			if s := strings.TrimSpace(string(l.Closing)); s != "" {
				c := fixed(l.Closing, tax.ScaleQty, false, f, k("closing"), "Give the closing meter, up to 3 decimals.")
				if c < opening {
					f[k("closing")] = "The closing meter of " + code + " cannot be below its opening " + litres(opening) + "."
				}
				var maxMeasured *int64
				if err := tx.QueryRow(q.ctx, `SELECT (max(closing) * 1000)::bigint FROM mpump_lines WHERE shift_id = $1 AND unit_id::text = $2 AND status = 'active' AND closing IS NOT NULL`, id, l.UnitID).
					Scan(&maxMeasured); err != nil {
					return err
				}
				if maxMeasured != nil && c < *maxMeasured {
					f[k("closing")] = "A line on " + code + " was measured up to " + litres(*maxMeasured) + "; the closing cannot be below it."
				}
				closing = &c
			}
			var driver *uuid.UUID
			if strings.TrimSpace(l.DriverID) != "" {
				d, err := uuid.Parse(l.DriverID)
				ok := false
				if err == nil {
					if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_staff_roles s JOIN employees e ON e.id = s.employee_id WHERE s.branch_id = $1 AND s.employee_id = $2
						AND s.role = 'driver' AND (e.leaving_date IS NULL OR e.leaving_date >= $3))`, branch, d, date).Scan(&ok); err != nil {
						return err
					}
				}
				if !ok {
					f[k("driverId")] = "Choose a driver of this branch."
				}
				driver = &d
			}
			if len(f) == 0 {
				var cs *string
				if closing != nil {
					s := litres(*closing)
					cs = &s
				}
				if _, err := tx.Exec(q.ctx, `UPDATE mpump_shift_meters SET closing = $3::numeric, driver_id = $4 WHERE shift_id = $1 AND unit_id::text = $2`, id, l.UnitID, cs, driver); err != nil {
					return err
				}
			}
		}
		if len(f) > 0 {
			return f
		}
		if err := tx.QueryRow(q.ctx, `UPDATE mpump_shifts SET version = version + 1, updated_by = $2, updated_at = now() WHERE id = $1 RETURNING version`, id, q.p.UserID).Scan(&saved); err != nil {
			return err
		}
		q.audit(tx, "tankers_saved", "mpump_shift", id.String(), map[string]any{"lines": len(in.Lines), "status": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	// The version this save made, so Tanker Detail adopts only a version the server confirmed (MP-01).
	httpx.JSON(w, http.StatusOK, map[string]int{"version": saved})
}

// listShifts answers GET /mpump/shifts?branch=: the Shift Sale Records register, litres per product from
// the deliveries (never a rate), newest first.
func (h *Handler) listShifts(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResShift, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where the Moving Pump is on."})
		return
	}
	type row struct {
		ID         string            `json:"id"`
		DayID      string            `json:"dayId"`
		State      string            `json:"state"`
		Status     string            `json:"status"`
		EODNo      int               `json:"eodNo"`
		No         int               `json:"no"`
		Day        string            `json:"day"`
		StartAt    time.Time         `json:"startAt"`
		EndAt      time.Time         `json:"endAt"`
		Supervisor string            `json:"supervisor"`
		Litres     map[string]string `json:"litres"`
		Amount     string            `json:"nozzleSaleAmount"`
		EnteredBy  *string           `json:"enteredBy"`
		EnteredAt  time.Time         `json:"enteredAt"`
		UpdatedBy  *string           `json:"updatedBy"`
		UpdatedAt  *time.Time        `json:"updatedAt"`
	}
	var out []row
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT s.id::text, s.day_id::text, s.status, s.correction_round, d.eod_no, s.shift_no, d.day::text, s.start_at, s.end_at, e.name,
			       COALESCE((SELECT json_object_agg(i.name, x.q) FROM (SELECT l.item_id, sum(l.qty)::numeric(14,3)::text AS q FROM mpump_lines l WHERE l.shift_id = s.id AND l.kind = 'delivery' AND l.status = 'active' GROUP BY l.item_id) x
			                 JOIN items i ON i.id = x.item_id), '{}'),
			       COALESCE((SELECT sum(l.amount) FROM mpump_lines l WHERE l.shift_id = s.id AND l.kind = 'delivery' AND l.status = 'active'), 0)::numeric(14,2)::text,
			       uo.full_name, s.opened_at, uu.full_name, s.updated_at
			  FROM mpump_shifts s JOIN mpump_days d ON d.id = s.day_id JOIN employees e ON e.id = s.supervisor_id
			  LEFT JOIN users uo ON uo.id = s.opened_by LEFT JOIN users uu ON uu.id = s.updated_by
			 WHERE s.branch_id = $1 ORDER BY d.day DESC, s.shift_no DESC LIMIT 400`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			var round int
			var lit []byte
			err := r.Scan(&x.ID, &x.DayID, &x.Status, &round, &x.EODNo, &x.No, &x.Day, &x.StartAt, &x.EndAt, &x.Supervisor, &lit, &x.Amount, &x.EnteredBy, &x.EnteredAt, &x.UpdatedBy, &x.UpdatedAt)
			x.State = dayState(x.Status, round)
			x.Litres = map[string]string{}
			_ = jsonUnmarshal(lit, &x.Litres)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"shifts": out})
}
