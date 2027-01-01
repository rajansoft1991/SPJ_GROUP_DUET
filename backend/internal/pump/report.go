package pump

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// report is the Fixed Pump register (Duet D3): for each closed shift of the branch in the dates,
// litres by product (sold, on bills, summary sale, variance), litres by tank, tenders by mode and
// cash. Day view adds the shifts up; product and tank totals cover the whole range.
func (h *Handler) report(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	v := r.URL.Query()
	branch, err := uuid.Parse(v.Get("branch"))
	f := fieldErrors{}
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.After(tax.Today()) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates up to today, at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		Day      string  `json:"day"`
		Shift    int     `json:"shift"`
		Product  string  `json:"product"`
		Sold     string  `json:"sold"`
		Billed   string  `json:"billed"`
		Summary  string  `json:"summary"`
		Variance string  `json:"variance"`
		Amount   string  `json:"summaryAmount"`
		Closed   *string `json:"closedBy"`
		ShiftID  string  `json:"shiftId"` // opens the shift and its source vouchers
		DayID    string  `json:"dayId"`
	}
	type tankRow struct {
		Tank    string `json:"tank"`
		Product string `json:"product"`
		Litres  string `json:"litres"`
	}
	type tenderRow struct {
		Mode   string `json:"mode"`
		Amount string `json:"amount"`
	}
	out := struct {
		Rows    []row       `json:"rows"`
		Tanks   []tankRow   `json:"tanks"`
		Tenders []tenderRow `json:"tenders"`
		// Recovery: shifts needing recovery in the dates, left out of the sale rows, tank litres and
		// tenders alike, so the register agrees with the Day Summary's posted totals (FPR-12).
		Recovery     []recoveryRow `json:"recovery"`
		RecoveryNote string        `json:"recoveryNote,omitempty"`
	}{Rows: []row{}, Tanks: []tankRow{}, Tenders: []tenderRow{}}
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		rec, err := recoveryShifts(q, tx, branch, from, to)
		if err != nil {
			return err
		}
		out.Recovery, out.RecoveryNote = rec, recoveryNote(rec)
		skip := recoveryIDs(rec)
		rows, err := tx.Query(q.ctx, `
			WITH sh AS (SELECT s.id, d.id AS day_id, d.day, s.shift_no, u.full_name AS closer FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id LEFT JOIN users u ON u.id = s.closed_by
			             WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[])),
			     sold AS (SELECT r.shift_id, r.item_id, sum(r.closing - r.opening + r.jump - r.testing) AS l FROM pump_readings r JOIN sh ON sh.id = r.shift_id GROUP BY 1, 2),
			     bill AS (SELECT b.shift_id, b.item_id, sum(b.litres) AS l FROM pump_shift_bills b JOIN sh ON sh.id = b.shift_id GROUP BY 1, 2),
			     res  AS (SELECT x.shift_id, x.item_id, sum(x.litres) FILTER (WHERE x.kind = 'summary_sale') AS s, sum(x.litres) FILTER (WHERE x.kind = 'variance') AS v,
			                     sum(x.amount) AS a FROM pump_resolutions x JOIN sh ON sh.id = x.shift_id GROUP BY 1, 2)
			SELECT sh.day::text, sh.shift_no, i.name, trim_scale(sold.l)::text, trim_scale(COALESCE(bill.l, 0))::text, trim_scale(COALESCE(res.s, 0))::text,
			       trim_scale(COALESCE(res.v, 0))::text, COALESCE(res.a, 0)::text, sh.closer, sh.id::text, sh.day_id::text
			  FROM sh JOIN sold ON sold.shift_id = sh.id JOIN items i ON i.id = sold.item_id
			  LEFT JOIN bill ON bill.shift_id = sh.id AND bill.item_id = sold.item_id
			  LEFT JOIN res ON res.shift_id = sh.id AND res.item_id = sold.item_id
			 ORDER BY sh.day, sh.shift_no, i.name`, branch, from, to, skip)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.Day, &x.Shift, &x.Product, &x.Sold, &x.Billed, &x.Summary, &x.Variance, &x.Amount, &x.Closed, &x.ShiftID, &x.DayID)
		})
		if err != nil {
			return err
		}
		out.Rows = append(out.Rows, list...)
		rows, err = tx.Query(q.ctx, `SELECT t.code, i.name, trim_scale(sum(a.litres))::text FROM pump_tank_allocations a
			JOIN pump_shifts s ON s.id = a.shift_id JOIN pump_days d ON d.id = s.day_id JOIN pump_tanks t ON t.id = a.tank_id JOIN items i ON i.id = t.item_id
			WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[]) GROUP BY t.code, i.name ORDER BY t.code`, branch, from, to, skip)
		if err != nil {
			return err
		}
		tanks, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tankRow, error) {
			var x tankRow
			return x, r.Scan(&x.Tank, &x.Product, &x.Litres)
		})
		if err != nil {
			return err
		}
		out.Tanks = append(out.Tanks, tanks...)
		rows, err = tx.Query(q.ctx, `SELECT t.mode, sum(t.amount)::text FROM pump_tenders t JOIN pump_shifts s ON s.id = t.shift_id JOIN pump_days d ON d.id = s.day_id
			WHERE s.branch_id = $1 AND s.status IN ('closed', 'correction') AND d.day BETWEEN $2 AND $3 AND s.id <> ALL ($4::uuid[]) GROUP BY t.mode ORDER BY t.mode`, branch, from, to, skip)
		if err != nil {
			return err
		}
		tenders, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (tenderRow, error) {
			var x tenderRow
			return x, r.Scan(&x.Mode, &x.Amount)
		})
		out.Tenders = append(out.Tenders, tenders...)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
