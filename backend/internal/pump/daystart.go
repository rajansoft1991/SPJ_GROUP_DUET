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
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Day Start (Daily Update A1, Rajan's prompt of 30 Dec 2026). An operating day has a business date
// (the EOD date), an EOD number, a manager in charge, a start and an end time, the shifts it runs
// (1 to 5) and each product's rate as it stood at the start. It may run overnight: 06:00 on the EOD
// date to 05:59 the next date. The reference number is the system's and never changes.

// dayHeader is what Day Start asks for.
type dayHeader struct {
	BranchID  string             `json:"branchId"`
	Day       string             `json:"day"`       // the EOD date
	EODNo     int                `json:"eodNo"`     // the EOD number, one per branch
	ManagerID string             `json:"managerId"` // the day manager in charge (an employee)
	StartTime string             `json:"startTime"` // HH:MM on the EOD date
	EndTime   string             `json:"endTime"`   // HH:MM; earlier than the start: the next date
	Shifts    int                `json:"shifts"`    // shifts operated, 1 to 5
	Rates     map[string]tax.Dec `json:"rates"`     // item id -> rate at the start
	// locked holds the day's saved rates once a shift has opened: the rates and hours then stay as
	// they were (a later change in the rate master neither blocks nor reprices the day).
	locked []dayRate
}

type dayRate struct {
	ItemID string `json:"itemId"`
	Item   string `json:"item"`
	Rate   string `json:"rate"`
}

// window turns the EOD date and two clock times into the day's start and end instants.
func window(day time.Time, start, end string, f fieldErrors) (time.Time, time.Time) {
	clock := func(s, field string) (time.Time, bool) {
		s = strings.TrimSpace(s)
		t, err := time.Parse("15:04:05", s)
		if err != nil {
			t, err = time.Parse("15:04", s)
		}
		if err != nil {
			f[field] = "Give the time as HH:MM or HH:MM:SS (24-hour)."
			return t, false
		}
		return t, true
	}
	a, ok1 := clock(start, "startTime")
	b, ok2 := clock(end, "endTime")
	if !ok1 || !ok2 {
		return time.Time{}, time.Time{}
	}
	from := time.Date(day.Year(), day.Month(), day.Day(), a.Hour(), a.Minute(), a.Second(), 0, istZone)
	to := time.Date(day.Year(), day.Month(), day.Day(), b.Hour(), b.Minute(), b.Second(), 0, istZone)
	if !to.After(from) {
		to = to.AddDate(0, 0, 1) // an overnight day ends on the next date
	}
	return from, to
}

// clockAfter resolves a clock time of an operating day to the first instant at or after from (after
// from when strict): on the EOD date, or on the next date for a time past midnight on an overnight
// day. So an end of 06:00 after a 22:00 start is 06:00 the next date, as the day's own end is.
func clockAfter(day time.Time, clock string, from time.Time, strict bool, f fieldErrors, field string) *time.Time {
	t, ok := parseClock(clock)
	if !ok {
		f[field] = "Give the time as HH:MM or HH:MM:SS (24-hour)."
		return nil
	}
	x := time.Date(day.Year(), day.Month(), day.Day(), t.Hour(), t.Minute(), t.Second(), 0, istZone)
	for i := 0; i < 2 && (x.Before(from) || strict && x.Equal(from)); i++ {
		x = x.AddDate(0, 0, 1)
	}
	return &x
}

func parseClock(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	t, err := time.Parse("15:04:05", s)
	if err != nil {
		t, err = time.Parse("15:04", s)
	}
	return t, err == nil
}

// ratesAt reads each product sold from the branch's active tanks with its rate in force at t.
func ratesAt(q *req, tx pgx.Tx, branch uuid.UUID, at time.Time) ([]dayRate, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT i.id::text, i.name, COALESCE((SELECT r.rate::text FROM pump_rates r WHERE r.branch_id = $1 AND r.item_id = i.id AND r.effective_from <= $2
		                                      ORDER BY r.effective_from DESC LIMIT 1), '')
		  FROM items i WHERE i.id IN (SELECT item_id FROM pump_tanks WHERE branch_id = $1 AND is_active)
		 ORDER BY i.name`, branch, at)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRate, error) {
		var x dayRate
		return x, r.Scan(&x.ItemID, &x.Item, &x.Rate)
	})
}

// newDay answers GET /pump/days/new?branch=: Day Start filled from the branch's last day (EOD number
// plus one, its manager, hours and shifts) and the rates in force at the start, for the person to
// confirm or change.
func (h *Handler) newDay(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResDay, authz.Create, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you manage the pump day."})
		return
	}
	out := map[string]any{}
	err = h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		var lastDay *time.Time
		var eod *int
		var manager, managerName *string
		var start, end *time.Time
		var shifts *int
		err := tx.QueryRow(q.ctx, `SELECT d.day, d.eod_no, d.manager_id::text, e.name, d.start_at, d.end_at, d.shifts_planned
			FROM pump_days d LEFT JOIN employees e ON e.id = d.manager_id WHERE d.branch_id = $1 ORDER BY d.day DESC LIMIT 1`, branch).
			Scan(&lastDay, &eod, &manager, &managerName, &start, &end, &shifts)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		day := tax.Today()
		if lastDay != nil && !lastDay.Before(day) {
			day = *lastDay // the next day cannot be in the future; the person picks it
		} else if lastDay != nil {
			day = lastDay.AddDate(0, 0, 1)
		}
		next := 1
		if eod != nil {
			next = *eod + 1
		} else {
			var n int
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(eod_no), 0) + 1 FROM pump_days WHERE branch_id = $1`, branch).Scan(&n); err != nil {
				return err
			}
			next = n
		}
		// The operating day begins at 06:00 and runs to 06:00 the next date, start included and end
		// excluded, so one day ends exactly where the next begins (Rajan's correction prompt, 31 Dec 2026,
		// replacing the 06:00:01 to 05:59:59 default of 30 Dec; days saved before keep their times).
		st, et, ns := "06:00:00", "06:00:00", 3
		if start != nil && end != nil && shifts != nil {
			st, et, ns = start.In(istZone).Format("15:04:05"), end.In(istZone).Format("15:04:05"), *shifts
		}
		from, _ := window(day, st, et, fieldErrors{})
		rates, err := ratesAt(q, tx, branch, from)
		if err != nil {
			return err
		}
		out = map[string]any{"day": day.Format(tax.DateLayout), "eodNo": next, "managerId": manager, "manager": managerName,
			"startTime": st, "endTime": et, "shifts": ns, "rates": rates, "carriedFrom": lastDay}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// checkHeader validates Day Start against the branch: required fields, an EOD date up to today, a
// manager of this company still employed on that date, 1 to 5 shifts and every product's rate equal
// to the rate master's at the start (a new rate is set on the rate master, never here).
func checkHeader(q *req, tx pgx.Tx, in dayHeader, branch uuid.UUID, day time.Time, self *uuid.UUID) (time.Time, time.Time, uuid.UUID, []dayRate, error) {
	f := fieldErrors{}
	if in.EODNo <= 0 {
		f["eodNo"] = "Give the EOD number."
	}
	if in.Shifts < 1 || in.Shifts > 5 {
		f["shifts"] = "Choose 1 to 5 shifts."
	}
	from, to := window(day, in.StartTime, in.EndTime, f)
	manager, err := uuid.Parse(in.ManagerID)
	if err != nil {
		f["managerId"] = "Choose the day manager in charge."
	} else {
		var ok bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM employees WHERE id = $1 AND company_id = $2 AND joining_date <= $3 AND (leaving_date IS NULL OR leaving_date >= $3))`,
			manager, q.company, day).Scan(&ok); err != nil {
			return from, to, manager, nil, err
		}
		if !ok {
			f["managerId"] = "Choose an employee of this company working on the EOD date."
		}
	}
	var rates []dayRate
	if in.locked != nil {
		rates = in.locked
	} else if len(f) == 0 {
		var err error
		if rates, err = ratesAt(q, tx, branch, from); err != nil {
			return from, to, manager, nil, err
		}
		for i, x := range rates {
			key := "rates." + x.ItemID
			typed, ok := in.Rates[x.ItemID]
			if !ok || strings.TrimSpace(string(typed)) == "" {
				f[key] = "Give the " + x.Item + " rate."
				continue
			}
			v, err := tax.ParseFixed(string(typed), tax.ScaleMoney)
			if err != nil || v <= 0 {
				f[key] = "Give a rate above zero with up to 2 decimals."
				continue
			}
			if x.Rate == "" {
				f[key] = "No " + x.Item + " rate is in force at " + from.Format("02/01/2006 15:04") + "; set it in Petroleum masters > Rates first."
				continue
			}
			master, _ := tax.ParseFixed(x.Rate, tax.ScaleMoney)
			if v != master {
				f[key] = fmt.Sprintf("The %s rate in force at %s is %s. Set a new rate in Petroleum masters > Rates from that time, then start the day.", x.Item, from.Format("02/01/2006 15:04"), x.Rate)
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
				f["rates."+id] = "This product is not sold from this pump's tanks."
			}
		}
	}
	var dup bool
	if in.EODNo > 0 {
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM pump_days WHERE branch_id = $1 AND eod_no = $2 AND ($3::uuid IS NULL OR id <> $3))`, branch, in.EODNo, self).Scan(&dup); err != nil {
			return from, to, manager, nil, err
		}
		if dup {
			f["eodNo"] = fmt.Sprintf("EOD number %d is already used at this pump.", in.EODNo)
		}
	}
	if len(f) > 0 {
		return from, to, manager, nil, f
	}
	return from, to, manager, rates, nil
}

func dayRef(q *req, tx pgx.Tx, branch uuid.UUID, day time.Time) (string, error) {
	var code string
	if err := tx.QueryRow(q.ctx, `SELECT code FROM branches WHERE id = $1`, branch).Scan(&code); err != nil {
		return "", err
	}
	fy := tax.FiscalYear(day, 4)
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT count(*) + 1 FROM pump_days WHERE branch_id = $1 AND ref_no LIKE $2`, branch, code+"/DU/"+fy+"/%").Scan(&n); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s/DU/%s/%04d", code, fy, n), nil
}

func saveDayRates(q *req, tx pgx.Tx, day uuid.UUID, rates []dayRate) error {
	if _, err := tx.Exec(q.ctx, `DELETE FROM pump_day_rates WHERE day_id = $1`, day); err != nil {
		return err
	}
	for _, x := range rates {
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_day_rates (company_id, day_id, item_id, rate) VALUES ($1, $2, $3, $4)`, q.company, day, x.ItemID, x.Rate); err != nil {
			return err
		}
	}
	return nil
}

// updateDay answers PUT /pump/days/{dayID}: Day Start corrected while the day is open and before
// its first shift (the EOD date and the reference number never change; the shift count may grow
// later but never below the shifts already opened).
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
		var ref *string
		var before map[string]any
		var raw []byte
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, day, status, ref_no, json_build_object('eodNo', eod_no, 'managerId', manager_id, 'shiftsPlanned', shifts_planned, 'startAt', start_at, 'endAt', end_at)
			FROM pump_days WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &day, &status, &ref, &raw); err != nil {
			return err
		}
		_ = json.Unmarshal(raw, &before)
		if !q.branchAllowed(ResDay, authz.Edit, branch) {
			return pgx.ErrNoRows
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var shifts, started int
		if err := tx.QueryRow(q.ctx, `SELECT count(*), COALESCE(max(shift_no), 0) FROM pump_shifts WHERE day_id = $1`, id).Scan(&shifts, &started); err != nil {
			return err
		}
		if shifts > 0 {
			// Once a shift has opened, its hours and rates are fixed: a change is refused, not ignored.
			if err := lockedHeader(q, tx, id, day, &in); err != nil {
				return err
			}
		}
		from, to, manager, rates, err := checkHeader(q, tx, in, branch, day, &id)
		if err != nil {
			return err
		}
		if shifts > 0 && in.Shifts < started {
			return fieldErrors{"shifts": fmt.Sprintf("%d shift(s) are already open or closed.", started)}
		}
		if status == "correction" && in.Shifts != shifts {
			return fieldErrors{"shifts": fmt.Sprintf("A day in correction keeps its %d shift(s); it opens no new shift.", shifts)}
		}
		if ref == nil {
			r, err := dayRef(q, tx, branch, day)
			if err != nil {
				return err
			}
			ref = &r
		}
		if shifts > 0 {
			// Rates and hours belong to the shifts already counted: only the manager, EOD number and
			// shift count change now.
			if _, err := tx.Exec(q.ctx, `UPDATE pump_days SET eod_no = $2, manager_id = $3, shifts_planned = $4, ref_no = COALESCE(ref_no, $5),
				start_at = COALESCE(start_at, $6), end_at = COALESCE(end_at, $7), updated_by = $8, updated_at = now() WHERE id = $1`,
				id, in.EODNo, manager, in.Shifts, *ref, from, to, q.p.UserID); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(q.ctx, `UPDATE pump_days SET eod_no = $2, manager_id = $3, shifts_planned = $4, ref_no = $5, start_at = $6, end_at = $7,
				updated_by = $8, updated_at = now() WHERE id = $1`, id, in.EODNo, manager, in.Shifts, *ref, from, to, q.p.UserID); err != nil {
				return err
			}
			if err := saveDayRates(q, tx, id, rates); err != nil {
				return err
			}
		}
		q.audit(tx, "day_updated", "pump_day", id.String(), map[string]any{"eodNo": in.EODNo, "managerId": manager, "shifts": in.Shifts, "start": from, "end": to,
			"previous": before, "status": status})
		return nil
	})
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			err = fieldErrors{"eodNo": "This EOD number is already used at this pump."}
		}
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// staff answers GET /pump/staff?branch=&day=: the company's employees working on the day (default
// today), for the day manager, shift supervisor and salesman pickers. Code and name only.
func (h *Handler) staff(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil || !q.branchAllowed(ResDay, authz.View, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	day := tax.Today()
	if d, err := time.Parse(tax.DateLayout, r.URL.Query().Get("day")); err == nil {
		day = d
	}
	type row struct {
		ID     string `json:"id"`
		Code   string `json:"code"`
		Name   string `json:"name"`
		Branch bool   `json:"atBranch"`
	}
	var out []row
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT id::text, code, name, branch_id = $2 FROM employees WHERE company_id = $1 AND joining_date <= $3
			AND (leaving_date IS NULL OR leaving_date >= $3) ORDER BY branch_id <> $2, name`, q.company, branch, day)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.ID, &x.Code, &x.Name, &x.Branch)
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
	httpx.JSON(w, http.StatusOK, map[string]any{"staff": out})
}

// lockedHeader refuses a change to a day's hours or rates once one of its shifts has opened, and keeps
// the day's saved rate snapshot for the rest of the check.
func lockedHeader(q *req, tx pgx.Tx, id uuid.UUID, day time.Time, in *dayHeader) error {
	var start, end *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT start_at, end_at FROM pump_days WHERE id = $1`, id).Scan(&start, &end); err != nil {
		return err
	}
	f := fieldErrors{}
	if start != nil && end != nil {
		from, to := window(day, in.StartTime, in.EndTime, f)
		if len(f) == 0 && !from.Equal(*start) {
			f["startTime"] = "A shift of this day has opened; the day starts at " + start.In(istZone).Format("15:04:05") + " and stays so."
		}
		if len(f) == 0 && !to.Equal(*end) {
			f["endTime"] = "A shift of this day has opened; the day ends at " + end.In(istZone).Format("15:04:05") + " and stays so."
		}
	}
	rows, err := tx.Query(q.ctx, `SELECT r.item_id::text, i.name, r.rate::text FROM pump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = $1 ORDER BY i.name`, id)
	if err != nil {
		return err
	}
	saved, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (dayRate, error) {
		var x dayRate
		return x, r.Scan(&x.ItemID, &x.Item, &x.Rate)
	})
	if err != nil {
		return err
	}
	for _, x := range saved {
		if typed, ok := in.Rates[x.ItemID]; ok && strings.TrimSpace(string(typed)) != "" {
			v, err := tax.ParseFixed(strings.TrimSpace(string(typed)), tax.ScaleMoney)
			old, _ := tax.ParseFixed(x.Rate, tax.ScaleMoney)
			if err != nil || v != old {
				f["rates."+x.ItemID] = "A shift of this day has opened; its " + x.Item + " rate stays ₹" + x.Rate + ". A rate change inside the day goes in Petroleum masters > Rates."
			}
		}
	}
	if len(f) > 0 {
		return f
	}
	if saved == nil {
		saved = []dayRate{}
	}
	in.locked = saved
	return nil
}
