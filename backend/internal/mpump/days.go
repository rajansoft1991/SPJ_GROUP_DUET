package mpump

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
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Daily Update of the Moving Pump: Day Start with the Past Days Records register, the morning Tank
// Position of each tanker and storage tank, the Morning Meter Reading of each metered unit and the MIS
// Report. A day runs 06:00:01 on the EOD date to 05:59:59 the next date (Rajan's day boundary, the same
// as the Fixed Pump's), with the shifts the branch allows (one full-day shift unless the owner allows
// more). One day of a branch is open at a time; another branch's day is never touched.

const dayStart, dayEnd = "06:00:01", "05:59:59"

func dayEditable(status string) bool { return status == "open" || status == "correction" }

// dayState names a day's state as the screens show it.
func dayState(status string, round int) string {
	switch {
	case status == "open":
		return "Open"
	case status == "correction":
		return "Correction"
	case round > 0:
		return "Reclosed"
	}
	return "Closed"
}

func window(day time.Time) (time.Time, time.Time) {
	from := time.Date(day.Year(), day.Month(), day.Day(), 6, 0, 1, 0, ist)
	to := time.Date(day.Year(), day.Month(), day.Day(), 5, 59, 59, 0, ist).AddDate(0, 0, 1)
	return from, to
}

type dayRate struct {
	ItemID string `json:"itemId"`
	Item   string `json:"item"`
	Rate   string `json:"rate"`
}

// ratesAt reads each product of the branch with its rate in force at t.
func ratesAt(q *req, tx pgx.Tx, branch uuid.UUID, at time.Time) ([]dayRate, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT i.id::text, i.name, COALESCE((SELECT r.rate::text FROM mpump_rates r WHERE r.branch_id = $1 AND r.item_id = i.id AND r.effective_from <= $2
		                                      ORDER BY r.effective_from DESC LIMIT 1), '')
		  FROM mpump_products p JOIN items i ON i.id = p.item_id WHERE p.branch_id = $1 ORDER BY i.name`, branch, at)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRate, error) {
		var x dayRate
		return x, r.Scan(&x.ItemID, &x.Item, &x.Rate)
	})
	if out == nil {
		out = []dayRate{}
	}
	return out, err
}

type dayRow struct {
	ID            string     `json:"id"`
	Ref           string     `json:"ref"`
	EODNo         int        `json:"eodNo"`
	Day           string     `json:"day"`
	Status        string     `json:"status"`
	Round         int        `json:"correctionRound"`
	State         string     `json:"state"`
	ManagerID     string     `json:"managerId"`
	Manager       string     `json:"manager"`
	StartAt       time.Time  `json:"startAt"`
	EndAt         time.Time  `json:"endAt"`
	ShiftsPlanned int        `json:"shiftsPlanned"`
	Shifts        int        `json:"shifts"`
	Rates         []dayRate  `json:"rates"`
	EnteredBy     *string    `json:"enteredBy"`
	EnteredAt     time.Time  `json:"enteredAt"`
	UpdatedBy     *string    `json:"updatedBy"`
	UpdatedAt     *time.Time `json:"updatedAt"`
	ClosedBy      *string    `json:"closedBy"`
	ClosedAt      *time.Time `json:"closedAt"`
}

// listDays answers GET /mpump/days?branch=: the Past Days Records register, newest first.
func (h *Handler) listDays(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResDay, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where the Moving Pump is on."})
		return
	}
	var out []dayRow
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT d.id::text, d.ref_no, d.eod_no, d.day::text, d.status, d.correction_round, d.manager_id::text, e.name, d.start_at, d.end_at, d.shifts_planned,
			       `+shiftCount+`, COALESCE((SELECT json_agg(json_build_object('itemId', r.item_id, 'item', i.name, 'rate', r.rate::text) ORDER BY i.name)
			                 FROM mpump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = d.id), '[]'),
			       uo.full_name, d.opened_at, uu.full_name, d.updated_at, uc.full_name, d.closed_at
			  FROM mpump_days d JOIN employees e ON e.id = d.manager_id
			  LEFT JOIN users uo ON uo.id = d.opened_by LEFT JOIN users uu ON uu.id = d.updated_by LEFT JOIN users uc ON uc.id = d.closed_by
			 WHERE d.branch_id = $1 ORDER BY d.day DESC LIMIT 400`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRow, error) {
			var x dayRow
			var rates []byte
			err := r.Scan(&x.ID, &x.Ref, &x.EODNo, &x.Day, &x.Status, &x.Round, &x.ManagerID, &x.Manager, &x.StartAt, &x.EndAt, &x.ShiftsPlanned, &x.Shifts, &rates,
				&x.EnteredBy, &x.EnteredAt, &x.UpdatedBy, &x.UpdatedAt, &x.ClosedBy, &x.ClosedAt)
			_ = json.Unmarshal(rates, &x.Rates)
			x.State = dayState(x.Status, x.Round)
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []dayRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"days": out})
}

// shiftCount is the SQL for a day's shifts.
const shiftCount = `(SELECT count(*) FROM mpump_shifts s WHERE s.day_id = d.id)::int`

// newDay answers GET /mpump/days/new?branch=: Day Start filled for the next day (the EOD number plus
// one, the last manager, the branch's shifts and the rates in force at the start).
func (h *Handler) newDay(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResDay, authz.Create, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you manage the Moving Pump day."})
		return
	}
	out := map[string]any{}
	err = h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		var maxShifts int
		if err := tx.QueryRow(q.ctx, `SELECT max_shifts FROM mpump_branches WHERE branch_id = $1`, branch).Scan(&maxShifts); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return problem(http.StatusConflict, "branch_not_set", "Set up this branch's Moving Pump (products, units, rates) first.")
			}
			return err
		}
		var last *time.Time
		var eod *int
		var manager, managerName, openDay *string
		_ = tx.QueryRow(q.ctx, `SELECT d.day, d.eod_no, d.manager_id::text, e.name FROM mpump_days d JOIN employees e ON e.id = d.manager_id WHERE d.branch_id = $1 ORDER BY d.day DESC LIMIT 1`, branch).
			Scan(&last, &eod, &manager, &managerName)
		_ = tx.QueryRow(q.ctx, `SELECT day::text FROM mpump_days WHERE branch_id = $1 AND status IN ('open', 'correction')`, branch).Scan(&openDay)
		day := tax.Today()
		if last != nil && last.Before(day) {
			day = last.AddDate(0, 0, 1)
		}
		next := 1
		if eod != nil {
			next = *eod + 1
		}
		from, to := window(day)
		rates, err := ratesAt(q, tx, branch, from)
		if err != nil {
			return err
		}
		out = map[string]any{"day": day.Format(tax.DateLayout), "eodNo": next, "managerId": manager, "manager": managerName, "startAt": from, "endAt": to,
			"shifts": maxShifts, "maxShifts": maxShifts, "rates": rates, "openDay": openDay}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type dayHeader struct {
	BranchID  string             `json:"branchId"`
	Day       string             `json:"day"`
	EODNo     int                `json:"eodNo"`
	ManagerID string             `json:"managerId"`
	Shifts    int                `json:"shifts"`
	Rates     map[string]tax.Dec `json:"rates"`
}

// checkHeader validates Day Start: an EOD number unique at the branch, a day manager of the branch
// working on the date, the shifts the branch allows, and each product's rate equal to the rate master's
// at the start (a new rate is set on the rate master, never here, as on the Fixed Pump).
func checkHeader(q *req, tx pgx.Tx, in dayHeader, branch uuid.UUID, day time.Time, self *uuid.UUID) (uuid.UUID, []dayRate, error) {
	f := fieldErrors{}
	if in.EODNo <= 0 {
		f["eodNo"] = "Give the EOD number."
	}
	var maxShifts int
	if err := tx.QueryRow(q.ctx, `SELECT max_shifts FROM mpump_branches WHERE branch_id = $1`, branch).Scan(&maxShifts); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, nil, problem(http.StatusConflict, "branch_not_set", "Set up this branch's Moving Pump (products, units, rates) first.")
		}
		return uuid.Nil, nil, err
	}
	if in.Shifts == 0 {
		in.Shifts = maxShifts
	}
	if in.Shifts < 1 || in.Shifts > maxShifts {
		if maxShifts == 1 {
			f["shifts"] = "This Moving Pump runs one full-day shift; more need the owner's setting on the branch."
		} else {
			f["shifts"] = fmt.Sprintf("Choose 1 to %d shifts.", maxShifts)
		}
	}
	manager, err := uuid.Parse(in.ManagerID)
	if err != nil {
		f["managerId"] = "Choose the day manager in charge."
	} else {
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_staff_roles s JOIN employees e ON e.id = s.employee_id WHERE s.branch_id = $1 AND s.employee_id = $2
			AND s.role = 'day_manager' AND e.joining_date <= $3 AND (e.leaving_date IS NULL OR e.leaving_date >= $3))`, branch, manager, day).Scan(&ok); err != nil {
			return manager, nil, err
		}
		if !ok {
			f["managerId"] = "Choose a day manager of this branch working on the EOD date (Moving Pump masters > staff roles)."
		}
	}
	from, _ := window(day)
	rates, err := ratesAt(q, tx, branch, from)
	if err != nil {
		return manager, nil, err
	}
	if len(rates) == 0 {
		f["rates"] = "This branch has no product yet."
	}
	for i, x := range rates {
		key := "rates." + x.ItemID
		typed, ok := in.Rates[x.ItemID]
		if !ok || strings.TrimSpace(string(typed)) == "" {
			f[key] = "Give the " + x.Item + " rate."
			continue
		}
		v, err := tax.ParseFixed(strings.TrimSpace(string(typed)), tax.ScaleMoney)
		if err != nil || v <= 0 {
			f[key] = "Give a rate above zero with up to 2 decimals."
			continue
		}
		if x.Rate == "" {
			f[key] = "No " + x.Item + " rate is in force at " + from.Format("02/01/2006 15:04") + "; set it in Moving Pump masters > Rates first."
			continue
		}
		master, _ := tax.ParseFixed(x.Rate, tax.ScaleMoney)
		if v != master {
			f[key] = fmt.Sprintf("The %s rate in force at %s is %s. Set a new rate in Moving Pump masters > Rates from that time, then start the day.", x.Item, from.Format("02/01/2006 15:04"), x.Rate)
			continue
		}
		rates[i].Rate = tax.FormatFixed(v, tax.ScaleMoney)
	}
	for id := range in.Rates {
		found := false
		for _, x := range rates {
			found = found || x.ItemID == id
		}
		if !found {
			f["rates."+id] = "This product is not sold at this Moving Pump."
		}
	}
	if in.EODNo > 0 {
		var dup bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_days WHERE branch_id = $1 AND eod_no = $2 AND ($3::uuid IS NULL OR id <> $3))`, branch, in.EODNo, self).Scan(&dup); err != nil {
			return manager, nil, err
		}
		if dup {
			f["eodNo"] = fmt.Sprintf("EOD number %d is already used at this Moving Pump.", in.EODNo)
		}
	}
	if len(f) > 0 {
		return manager, nil, f
	}
	return manager, rates, nil
}

func saveDayRates(q *req, tx pgx.Tx, day uuid.UUID, rates []dayRate) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM mpump_day_rates WHERE day_id = $1`, day); err != nil {
		return err
	}
	for _, x := range rates {
		if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_day_rates (company_id, day_id, item_id, rate) VALUES ($1, $2, $3, $4::numeric)`, q.company, day, x.ItemID, x.Rate); err != nil {
			return err
		}
	}
	return nil
}

// createDay answers POST /mpump/days: Day Start. The previous day of the branch must be closed; days
// go in order and never into the future.
func (h *Handler) createDay(w http.ResponseWriter, r *http.Request) {
	var in dayHeader
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	branch, err := uuid.Parse(in.BranchID)
	if err != nil || !q.branchAllowed(ResDay, authz.Create, branch) {
		reply(w, r, fieldErrors{"branchId": "Choose a branch where you manage the Moving Pump day."})
		return
	}
	day, err := time.Parse(tax.DateLayout, in.Day)
	if err != nil {
		reply(w, r, fieldErrors{"day": "Give the EOD date."})
		return
	}
	if day.After(tax.Today()) {
		reply(w, r, fieldErrors{"day": "The EOD date cannot be after today."})
		return
	}
	var id uuid.UUID
	err = h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `SELECT pg_advisory_xact_lock(hashtextextended('mpump_days:' || $1::text, 0))`, branch); err != nil {
			return err
		}
		var open *string
		_ = tx.QueryRow(q.ctx, `SELECT day::text FROM mpump_days WHERE branch_id = $1 AND status IN ('open', 'correction')`, branch).Scan(&open)
		if open != nil {
			return problem(http.StatusConflict, "previous_day_open", "The day of "+*open+" is still open at this Moving Pump. Close it before starting another day.")
		}
		var last *time.Time
		_ = tx.QueryRow(q.ctx, `SELECT max(day) FROM mpump_days WHERE branch_id = $1`, branch).Scan(&last)
		if last != nil && !day.After(*last) {
			return fieldErrors{"day": "The last day of this Moving Pump is " + last.Format("02/01/2006") + "; the next day comes after it."}
		}
		manager, rates, err := checkHeader(q, tx, in, branch, day, nil)
		if err != nil {
			return err
		}
		shifts := in.Shifts
		if shifts == 0 {
			_ = tx.QueryRow(q.ctx, `SELECT max_shifts FROM mpump_branches WHERE branch_id = $1`, branch).Scan(&shifts)
		}
		ref, err := dayRef(q, tx, branch, day)
		if err != nil {
			return err
		}
		from, to := window(day)
		if err := tx.QueryRow(q.ctx, `INSERT INTO mpump_days (company_id, branch_id, ref_no, eod_no, day, manager_id, start_at, end_at, shifts_planned, opened_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id`, q.company, branch, ref, in.EODNo, day, manager, from, to, shifts, q.p.UserID).Scan(&id); err != nil {
			return err
		}
		if err := saveDayRates(q, tx, id, rates); err != nil {
			return err
		}
		q.audit(tx, "day_started", "mpump_day", id.String(), map[string]any{"ref": ref, "day": in.Day, "eodNo": in.EODNo, "managerId": manager, "shifts": shifts, "rates": rates})
		return nil
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			err = fieldErrors{"eodNo": "This EOD number or date is already used at this Moving Pump."}
		}
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, map[string]string{"id": id.String()})
}

func dayRef(q *req, tx pgx.Tx, branch uuid.UUID, day time.Time) (string, error) {
	var code string
	if err := tx.QueryRow(q.ctx, `SELECT code FROM branches WHERE id = $1`, branch).Scan(&code); err != nil {
		return "", err
	}
	fy := tax.FiscalYear(day, 4)
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM mpump_days WHERE branch_id = $1 AND ref_no LIKE $2`, branch, code+"/MDU/"+fy+"/%").Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/MDU/%s/%04d", code, fy, n), nil
}

// updateDay answers PUT /mpump/days/{dayID}: Day Start corrected while the day is open (or in
// correction). The EOD date and the reference never change; the previous values go to the audit.
func (h *Handler) updateDay(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in dayHeader
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var day time.Time
		var status string
		var raw []byte
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, day, status, json_build_object('eodNo', eod_no, 'managerId', manager_id, 'shiftsPlanned', shifts_planned,
			'rates', (SELECT json_object_agg(item_id, rate) FROM mpump_day_rates WHERE day_id = d.id)) FROM mpump_days d WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &day, &status, &raw); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Edit, branch) {
			return pgx.ErrNoRows
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var before map[string]any
		_ = json.Unmarshal(raw, &before)
		started, err := shiftsStarted(q, tx, id)
		if err != nil {
			return err
		}
		manager, rates, err := checkHeader(q, tx, in, branch, day, &id)
		if err != nil {
			return err
		}
		if in.Shifts == 0 {
			in.Shifts = int(before["shiftsPlanned"].(float64))
		}
		if started > 0 && in.Shifts < started {
			return fieldErrors{"shifts": fmt.Sprintf("%d shift(s) are already open or closed.", started)}
		}
		if status == "correction" && in.Shifts != started {
			return fieldErrors{"shifts": fmt.Sprintf("A day in correction keeps its %d shift(s); it opens no new shift.", started)}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_days SET eod_no = $2, manager_id = $3, shifts_planned = $4, updated_by = $5, updated_at = now(), version = version + 1 WHERE id = $1`,
			id, in.EODNo, manager, in.Shifts, q.p.UserID); err != nil {
			return err
		}
		if started == 0 {
			if err := saveDayRates(q, tx, id, rates); err != nil {
				return err
			}
		}
		q.audit(tx, "day_updated", "mpump_day", id.String(), map[string]any{"eodNo": in.EODNo, "managerId": manager, "shifts": in.Shifts, "previous": before, "status": status})
		return nil
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			err = fieldErrors{"eodNo": "This EOD number is already used at this Moving Pump."}
		}
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shiftsStarted counts the day's shifts.
func shiftsStarted(q *req, tx pgx.Tx, day uuid.UUID) (int, error) {
	var n int
	err := tx.QueryRow(q.ctx, `SELECT count(*) FROM mpump_shifts WHERE day_id = $1`, day).Scan(&n)
	return n, err
}

// dayOf loads a day for a child screen, refused when the user may not act at its branch.
func dayOf(q *req, tx pgx.Tx, r *http.Request, res string, a authz.Action) (uuid.UUID, uuid.UUID, string, time.Time, time.Time, error) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		return id, uuid.Nil, "", time.Time{}, time.Time{}, pgx.ErrNoRows
	}
	var branch uuid.UUID
	var status string
	var day, start time.Time
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, day, start_at FROM mpump_days WHERE id = $1`, id).Scan(&branch, &status, &day, &start); err != nil {
		return id, branch, status, day, start, err
	}
	if !q.branchAllowed(res, a, branch) {
		return id, branch, status, day, start, pgx.ErrNoRows
	}
	return id, branch, status, day, start, nil
}

type unitPos struct {
	UnitID      string  `json:"unitId"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	Vehicle     *string `json:"vehicle"`
	Item        string  `json:"item"`
	Capacity    string  `json:"capacity"`
	HasChart    bool    `json:"hasChart"`
	ATGTemp     *string `json:"atgTemp"`
	ATGHeight   *string `json:"atgHeight"`
	ATGStock    *string `json:"atgStock"`
	DipCM       *string `json:"dipCm"`
	ManualStock *string `json:"manualStock"`
	ATGWater    *string `json:"atgWater"`
	Density     *string `json:"density"`
	Book        string  `json:"book"`
	EnteredBy   *string `json:"enteredBy"`
}

// dayUnits answers GET /mpump/days/{dayID}/units: Tank Position, each stock-holding unit's morning
// reading with its book stock (the unit's ledger) beside it.
func (h *Handler) dayUnits(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []unitPos
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, _, _, _, err := dayOf(q, tx, r, ResDay, authz.View)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT u.id::text, u.code, u.name, u.kind, u.vehicle, i.name, u.capacity::text, EXISTS (SELECT 1 FROM mpump_unit_charts c WHERE c.unit_id = u.id),
			       p.atg_temp::text, p.atg_height::text, p.atg_stock::text, p.dip_cm::text, p.manual_stock::text, p.atg_water::text, p.density::text,
			       COALESCE(p.book, (SELECT COALESCE(sum(m.qty), 0) FROM mpump_unit_moves m WHERE m.unit_id = u.id))::numeric(14,3)::text, us.full_name
			  FROM mpump_units u JOIN items i ON i.id = u.item_id
			  LEFT JOIN mpump_day_units p ON p.unit_id = u.id AND p.day_id = $2
			  LEFT JOIN users us ON us.id = p.entered_by
			 WHERE u.branch_id = $1 AND u.kind IN ('tanker', 'storage') AND (u.is_active OR p.unit_id IS NOT NULL) ORDER BY u.kind <> 'tanker', u.code`, branch, day)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (unitPos, error) {
			var x unitPos
			return x, r.Scan(&x.UnitID, &x.Code, &x.Name, &x.Kind, &x.Vehicle, &x.Item, &x.Capacity, &x.HasChart, &x.ATGTemp, &x.ATGHeight, &x.ATGStock, &x.DipCM, &x.ManualStock,
				&x.ATGWater, &x.Density, &x.Book, &x.EnteredBy)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []unitPos{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"units": out})
}

// saveDayUnits answers PUT /mpump/days/{dayID}/units: the morning position. A unit with its own chart
// has its ATG stock read from the ATG height (mm) and its manual stock from the dip (cm); a unit with
// no chart yet takes the stocks as typed. The morning density is required. Each stock is checked
// against the unit's capacity, and the book stock at that moment is kept beside it.
func (h *Handler) saveDayUnits(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			UnitID      string  `json:"unitId"`
			ATGTemp     tax.Dec `json:"atgTemp"`
			ATGHeight   tax.Dec `json:"atgHeight"`
			ATGStock    tax.Dec `json:"atgStock"`
			DipCM       tax.Dec `json:"dipCm"`
			ManualStock tax.Dec `json:"manualStock"`
			ATGWater    tax.Dec `json:"atgWater"`
			Density     tax.Dec `json:"density"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		day, branch, status, _, _, err := dayOf(q, tx, r, ResDay, authz.Create)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var before []byte
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(json_agg(p), '[]') FROM mpump_day_units p WHERE day_id = $1`, day).Scan(&before); err != nil {
			return err
		}
		f := fieldErrors{}
		if len(in.Lines) == 0 {
			f["lines"] = "Give the position of at least one unit."
		}
		type row struct {
			unit                                                uuid.UUID
			temp, height, atgStock, dip, manual, water, density *string
			book                                                int64
		}
		var rows []row
		seen := map[string]bool{}
		for i, l := range in.Lines {
			k := func(s string) string { return fmt.Sprintf("lines.%d.%s", i, s) }
			unit, err := uuid.Parse(l.UnitID)
			if err != nil || seen[l.UnitID] {
				f[k("unitId")] = "Choose each unit once."
				continue
			}
			seen[l.UnitID] = true
			var kind, code string
			var capacity *string
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT kind, code, capacity::text, branch_id = $2 AND is_active FROM mpump_units WHERE id = $1`, unit, branch).Scan(&kind, &code, &capacity, &ok); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					f[k("unitId")] = "Choose a unit of this Moving Pump."
					continue
				}
				return err
			}
			if !ok || (kind != "tanker" && kind != "storage") {
				f[k("unitId")] = "Only an active tanker or storage tank of this branch has a tank position."
				continue
			}
			x := row{unit: unit}
			if s := strings.TrimSpace(string(l.ATGTemp)); s != "" {
				t, err := tax.ParseFixed(s, 2)
				if err != nil || t < -2000 || t > 8000 {
					f[k("atgTemp")] = "Give the temperature in °C, -20 to 80, up to 2 decimals."
				} else {
					v := tax.FormatFixed(t, 2)
					x.temp = &v
				}
			}
			x.height = optDec(l.ATGHeight, 1, f, k("atgHeight"), "Give the ATG height in mm, up to 1 decimal.")
			x.dip = optDec(l.DipCM, 2, f, k("dipCm"), "Give the dip in cm, up to 2 decimals.")
			x.water = optDec(l.ATGWater, 1, f, k("atgWater"), "Give the water level in mm, up to 1 decimal.")
			den := optDec(l.Density, 1, f, k("density"), "Give the density in kg/m³, up to 1 decimal.")
			if den == nil && f[k("density")] == "" {
				f[k("density")] = "Give the morning density."
			} else if den != nil {
				d, _ := tax.ParseFixed(*den, 1)
				if d < 6000 || d > 11000 {
					f[k("density")] = "Give the density in kg/m³ (600 to 1100)."
				}
			}
			x.density = den
			// Stocks from the unit's own chart, or as typed where it has none yet.
			calc := func(reading *string, typed tax.Dec, scaleToMM int64, field, what string) *string {
				if reading == nil {
					return optDec(typed, tax.ScaleQty, f, k(field), "Give the "+what+" in litres, up to 3 decimals.")
				}
				// mm with 1 decimal and cm with 2 decimals both read as tenths of a millimetre
				n, _ := tax.ParseFixed(*reading, map[int64]int{1: 1, 10: 2}[scaleToMM])
				l, has, err := litresAt(q, tx, unit, n)
				if errors.Is(err, errOffChart) {
					f[k(field)] = "Beyond " + code + "'s calibration chart."
					return nil
				}
				if !has {
					return optDec(typed, tax.ScaleQty, f, k(field), "This unit has no chart yet; give the "+what+" in litres.")
				}
				s := litres(l)
				return &s
			}
			x.atgStock = calc(x.height, l.ATGStock, 1, "atgStock", "ATG stock")
			x.manual = calc(x.dip, l.ManualStock, 10, "manualStock", "manual stock")
			capN, _ := tax.ParseFixed(*capacity, tax.ScaleQty)
			for field, v := range map[string]*string{"atgStock": x.atgStock, "manualStock": x.manual} {
				if v != nil {
					if n, _ := tax.ParseFixed(*v, tax.ScaleQty); n > capN {
						f[k(field)] = "Above " + code + "'s capacity of " + *capacity + " L."
					}
				}
			}
			if x.manual == nil && x.atgStock == nil && f[k("manualStock")] == "" {
				f[k("manualStock")] = "Give the manual dip or the ATG reading."
			}
			if x.book, err = unitBalance(q, tx, unit); err != nil {
				return err
			}
			rows = append(rows, x)
		}
		if len(f) > 0 {
			return f
		}
		for _, x := range rows {
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_day_units (company_id, day_id, unit_id, atg_temp, atg_height, atg_stock, dip_cm, manual_stock, atg_water, density, book, entered_by)
				VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6::numeric, $7::numeric, $8::numeric, $9::numeric, $10::numeric, $11::numeric / 1000, $12)
				ON CONFLICT (day_id, unit_id) DO UPDATE SET atg_temp = $4::numeric, atg_height = $5::numeric, atg_stock = $6::numeric, dip_cm = $7::numeric, manual_stock = $8::numeric,
				  atg_water = $9::numeric, density = $10::numeric, book = $11::numeric / 1000, entered_by = $12, entered_at = now()`,
				q.company, day, x.unit, x.temp, x.height, x.atgStock, x.dip, x.manual, x.water, x.density, x.book, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "tank_position_saved", "mpump_day", day.String(), map[string]any{"units": len(rows), "previous": json.RawMessage(before), "status": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type meterRow struct {
	UnitID  string  `json:"unitId"`
	Code    string  `json:"code"`
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	Vehicle *string `json:"vehicle"`
	Item    string  `json:"item"`
	Meter   *string `json:"meterCode"`
	Opening *string `json:"opening"`
	Carried *string `json:"carried"`
	Event   *string `json:"event"`
	Reason  *string `json:"reason"`
}

// lastClosing is the unit's last recorded closing meter on a shift before the day.
func lastClosing(q *req, tx pgx.Tx, unit uuid.UUID, before time.Time) (*string, error) {
	var v *string
	err := tx.QueryRow(q.ctx, `SELECT m.closing::text FROM mpump_shift_meters m JOIN mpump_shifts s ON s.id = m.shift_id JOIN mpump_days d ON d.id = s.day_id
		WHERE m.unit_id = $1 AND d.day < $2 AND m.closing IS NOT NULL ORDER BY d.day DESC, s.shift_no DESC LIMIT 1`, unit, before).Scan(&v)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return v, err
}

// dayMeters answers GET /mpump/days/{dayID}/meters: each metered unit's opening, with the reading it
// carries from before.
func (h *Handler) dayMeters(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []meterRow
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, _, date, _, err := dayOf(q, tx, r, ResDay, authz.View)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT u.id::text, u.code, u.name, u.kind, u.vehicle, i.name, u.meter_code, m.opening::text, m.carried::text, m.event, m.reason
			  FROM mpump_units u JOIN items i ON i.id = u.item_id LEFT JOIN mpump_day_meters m ON m.unit_id = u.id AND m.day_id = $2
			 WHERE u.branch_id = $1 AND u.meter_code IS NOT NULL AND (u.is_active OR m.unit_id IS NOT NULL) ORDER BY u.kind <> 'tanker', u.code`, branch, day)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (meterRow, error) {
			var x meterRow
			return x, r.Scan(&x.UnitID, &x.Code, &x.Name, &x.Kind, &x.Vehicle, &x.Item, &x.Meter, &x.Opening, &x.Carried, &x.Event, &x.Reason)
		})
		if err != nil {
			return err
		}
		for i := range out {
			if out[i].Opening == nil {
				id, _ := uuid.Parse(out[i].UnitID)
				if out[i].Carried, err = lastClosing(q, tx, id, date); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []meterRow{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"meters": out})
}

var meterEvents = map[string]bool{"correction": true, "reset": true, "replacement": true, "rollover": true}

// saveDayMeters answers PUT /mpump/days/{dayID}/meters: the morning openings, before the day's first
// shift. An opening that differs from the reading carried from before needs its event (a correction,
// reset, replacement or rollover) and a reason, kept in the meter's history.
func (h *Handler) saveDayMeters(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			UnitID  string  `json:"unitId"`
			Opening tax.Dec `json:"opening"`
			Event   string  `json:"event"`
			Reason  string  `json:"reason"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		day, branch, status, date, _, err := dayOf(q, tx, r, ResDay, authz.Create)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		started, err := shiftsStarted(q, tx, day)
		if err != nil {
			return err
		}
		if started > 0 {
			return problem(http.StatusConflict, "shift_started", "The day's first shift has opened; its readings are on the shift.")
		}
		var before []byte
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(json_agg(m), '[]') FROM mpump_day_meters m WHERE day_id = $1`, day).Scan(&before); err != nil {
			return err
		}
		f := fieldErrors{}
		type row struct {
			unit          uuid.UUID
			opening       string
			carried       *string
			event, reason *string
		}
		var rows []row
		seen := map[string]bool{}
		for i, l := range in.Lines {
			k := func(s string) string { return fmt.Sprintf("lines.%d.%s", i, s) }
			unit, err := uuid.Parse(l.UnitID)
			if err != nil || seen[l.UnitID] {
				f[k("unitId")] = "Choose each metered unit once."
				continue
			}
			seen[l.UnitID] = true
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_units WHERE id = $1 AND branch_id = $2 AND is_active AND meter_code IS NOT NULL)`, unit, branch).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				f[k("unitId")] = "Choose an active metered unit of this Moving Pump."
				continue
			}
			op := fixed(l.Opening, tax.ScaleQty, false, f, k("opening"), "Give the opening meter, up to 3 decimals.")
			x := row{unit: unit, opening: tax.FormatFixed(op, tax.ScaleQty)}
			if x.carried, err = lastClosing(q, tx, unit, date); err != nil {
				return err
			}
			if x.carried != nil {
				c, _ := tax.ParseFixed(*x.carried, tax.ScaleQty)
				if c != op {
					if !meterEvents[l.Event] {
						f[k("event")] = "The last reading was " + *x.carried + "; say whether this is a correction, reset, replacement or rollover."
					}
					if n := len(strings.TrimSpace(l.Reason)); n < 3 || n > 250 {
						f[k("reason")] = "Give the reason, 3 to 250 characters."
					}
					if op < c && l.Event == "correction" {
						f[k("event")] = "A meter does not run back; a lower reading is a reset, replacement or rollover."
					}
					x.event, x.reason = nilIfBlank(l.Event), nilIfBlank(l.Reason)
				}
			}
			rows = append(rows, x)
		}
		if len(f) > 0 {
			return f
		}
		for _, x := range rows {
			if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_day_meters (company_id, day_id, unit_id, opening, carried, event, reason, entered_by)
				VALUES ($1, $2, $3, $4::numeric, $5::numeric, $6, $7, $8)
				ON CONFLICT (day_id, unit_id) DO UPDATE SET opening = $4::numeric, carried = $5::numeric, event = $6, reason = $7, entered_by = $8, entered_at = now()`,
				q.company, day, x.unit, x.opening, x.carried, x.event, x.reason, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "meters_saved", "mpump_day", day.String(), map[string]any{"units": len(rows), "previous": json.RawMessage(before), "status": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dayMIS answers GET /mpump/days/{dayID}/mis: the RO, the previous day's sale of each product (customer
// deliveries only: no transfer, test or stock adjustment), today's opening stock from the tank
// position (else the book), today's rates, and the narration and remark.
func (h *Handler) dayMIS(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out := map[string]any{}
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, status, date, _, err := dayOf(q, tx, r, ResDay, authz.View)
		if err != nil {
			return err
		}
		var roCode, roName, narration, remark *string
		var eod int
		if err := tx.QueryRow(q.ctx, `SELECT b.ro_code, b.ro_name, d.eod_no, d.mis_narration, d.mis_remark FROM mpump_days d LEFT JOIN mpump_branches b ON b.branch_id = d.branch_id WHERE d.id = $1`, day).
			Scan(&roCode, &roName, &eod, &narration, &remark); err != nil {
			return err
		}
		type product struct {
			Item         string  `json:"item"`
			PreviousSale string  `json:"previousDaySale"`
			OpeningStock string  `json:"openingStock"`
			Source       string  `json:"openingFrom"`
			Rate         *string `json:"rate"`
		}
		rows, err := tx.Query(q.ctx, `
			SELECT i.name,
			       COALESCE((SELECT sum(l.qty) FROM mpump_lines l JOIN mpump_shifts s ON s.id = l.shift_id JOIN mpump_days pd ON pd.id = s.day_id
			                  WHERE l.branch_id = $1 AND l.item_id = i.id AND l.kind = 'delivery' AND l.status = 'active' AND pd.day = $3::date - 1), 0)::numeric(14,3)::text,
			       COALESCE((SELECT sum(COALESCE(p.manual_stock, p.atg_stock, (SELECT sum(m.qty) FROM mpump_unit_moves m WHERE m.unit_id = u.id), 0))
			                   FROM mpump_units u LEFT JOIN mpump_day_units p ON p.unit_id = u.id AND p.day_id = $2
			                  WHERE u.branch_id = $1 AND u.item_id = i.id AND u.kind IN ('tanker', 'storage')), 0)::numeric(14,3)::text,
			       (SELECT CASE WHEN bool_and(p.unit_id IS NOT NULL) THEN 'tank position' WHEN bool_or(p.unit_id IS NOT NULL) THEN 'tank position and book' ELSE 'book' END
			          FROM mpump_units u LEFT JOIN mpump_day_units p ON p.unit_id = u.id AND p.day_id = $2
			         WHERE u.branch_id = $1 AND u.item_id = i.id AND u.kind IN ('tanker', 'storage') AND u.is_active),
			       (SELECT r.rate::text FROM mpump_day_rates r WHERE r.day_id = $2 AND r.item_id = i.id)
			  FROM mpump_products p JOIN items i ON i.id = p.item_id WHERE p.branch_id = $1 ORDER BY i.name`, branch, day, date)
		if err != nil {
			return err
		}
		products, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (product, error) {
			var x product
			return x, r.Scan(&x.Item, &x.PreviousSale, &x.OpeningStock, &x.Source, &x.Rate)
		})
		if err != nil {
			return err
		}
		if products == nil {
			products = []product{}
		}
		out = map[string]any{"roCode": roCode, "roName": roName, "day": date.Format(tax.DateLayout), "eodNo": eod, "status": status, "products": products,
			"narration": narration, "remark": remark}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// saveDayMIS answers PUT /mpump/days/{dayID}/mis: the narration and remark (up to 250 characters each)
// while the day is open or in correction, audited with the previous text.
func (h *Handler) saveDayMIS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Narration string `json:"narration"`
		Remark    string `json:"remark"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	if len([]rune(in.Narration)) > 250 {
		f["narration"] = "Up to 250 characters."
	}
	if len([]rune(in.Remark)) > 250 {
		f["remark"] = "Up to 250 characters."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err := h.tx(q, ResDay, authz.Edit, func(tx pgx.Tx) error {
		day, _, status, _, _, err := dayOf(q, tx, r, ResDay, authz.Edit)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var pn, pr *string
		if err := tx.QueryRow(q.ctx, `SELECT mis_narration, mis_remark FROM mpump_days WHERE id = $1 FOR UPDATE`, day).Scan(&pn, &pr); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_days SET mis_narration = $2, mis_remark = $3, updated_by = $4, updated_at = now() WHERE id = $1`,
			day, nilIfBlank(in.Narration), nilIfBlank(in.Remark), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "mis_saved", "mpump_day", day.String(), map[string]any{"narration": in.Narration, "remark": in.Remark, "previousNarration": pn, "previousRemark": pr, "status": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
