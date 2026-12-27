package pump

import (
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// ---------- Nozzle 5-litre measure check ----------

// measureTolerance is the most a 5-litre measure may read off 5,000 ml before the nozzle fails its
// check: 25 ml, the usual permissible error for a 5-litre measure.
const measureTolerance = 25

// recordMeasure records a nozzle's 5-litre measure check: the millilitres the measure read when the
// nozzle delivered 5 litres. One off by more than 25 ml fails, and the nozzle pumps nothing more in
// a shift that closes until a later check passes.
func (h *Handler) recordMeasure(w http.ResponseWriter, r *http.Request) {
	var in struct {
		NozzleID   string `json:"nozzleId"`
		MeasuredML int    `json:"measuredMl"`
		Note       string `json:"note"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	nozzle, err := uuid.Parse(in.NozzleID)
	if err != nil {
		f["nozzleId"] = "Choose a nozzle."
	}
	if in.MeasuredML < 4000 || in.MeasuredML > 6000 {
		f["measuredMl"] = "Give what the 5-litre measure read, in millilitres, for example 4990."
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
	var out struct {
		ID     uuid.UUID `json:"id"`
		Passed bool      `json:"passed"`
		Off    int       `json:"offMl"`
	}
	err = h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM pump_nozzles WHERE id = $1 AND is_active`, nozzle).Scan(&branch); err != nil {
			return fieldErrors{"nozzleId": "Choose an active nozzle."}
		}
		out.Off = in.MeasuredML - 5000
		gap := out.Off
		if gap < 0 {
			gap = -gap
		}
		out.Passed = gap <= measureTolerance
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_measure_checks (id, company_id, branch_id, nozzle_id, measured_ml, passed, note, checked_by)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8)`, out.ID, q.company, branch, nozzle, in.MeasuredML, out.Passed, note, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "measure_checked", "pump_nozzle", nozzle.String(), map[string]any{"ml": in.MeasuredML, "passed": out.Passed})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// listMeasures lists a branch's 5-litre measure checks for dates, newest first.
func (h *Handler) listMeasures(w http.ResponseWriter, r *http.Request) {
	v := r.URL.Query()
	f := fieldErrors{}
	branch, err := uuid.Parse(v.Get("branch"))
	if err != nil {
		f["branch"] = "Choose a branch."
	}
	from, err1 := time.Parse("2006-01-02", v.Get("from"))
	to, err2 := time.Parse("2006-01-02", v.Get("to"))
	if err1 != nil || err2 != nil || to.Before(from) || to.Sub(from) > 366*24*time.Hour {
		f["to"] = "Choose dates at most a year apart."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	type row struct {
		CheckedAt  time.Time `json:"checkedAt"`
		Nozzle     string    `json:"nozzle"`
		MeasuredML int       `json:"measuredMl"`
		Passed     bool      `json:"passed"`
		Note       *string   `json:"note"`
		By         *string   `json:"by"`
	}
	q := begin(r)
	out := []row{}
	err = h.tx(q, ResDip, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT m.checked_at, n.code, m.measured_ml, m.passed, m.note, u.full_name
			  FROM pump_measure_checks m JOIN pump_nozzles n ON n.id = m.nozzle_id LEFT JOIN users u ON u.id = m.checked_by
			 WHERE m.branch_id = $1 AND (m.checked_at AT TIME ZONE 'Asia/Kolkata')::date BETWEEN $2 AND $3 ORDER BY m.checked_at DESC`, branch, from, to)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
			var x row
			return x, r.Scan(&x.CheckedAt, &x.Nozzle, &x.MeasuredML, &x.Passed, &x.Note, &x.By)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
