package pump

import (
	"fmt"
	"net/http"
	"sort"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Tank calibration chart ----------

type chartRow struct {
	DipMM  string `json:"dipMm"`  // the dip rod reading in millimetres
	Litres string `json:"litres"` // what the tank holds at that reading
}

// getChart answers a tank's calibration chart, lowest dip first.
func (h *Handler) getChart(w http.ResponseWriter, r *http.Request) {
	tank, err := uuid.Parse(chi.URLParam(r, "tankID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	out := []chartRow{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT dip_mm::text, trim_scale(litres)::text FROM pump_tank_charts WHERE tank_id = $1 ORDER BY dip_mm`, tank)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (chartRow, error) {
			var x chartRow
			return x, r.Scan(&x.DipMM, &x.Litres)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

// setChart replaces a tank's calibration chart: at least two readings, the dip rising row by row,
// the litres never falling, and none above the tank's capacity. Dips already taken keep the litres
// they were converted to.
func (h *Handler) setChart(w http.ResponseWriter, r *http.Request) {
	tank, err := uuid.Parse(chi.URLParam(r, "tankID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Rows []struct {
			DipMM  tax.Dec `json:"dipMm"`
			Litres tax.Dec `json:"litres"`
		} `json:"rows"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	type pt struct{ mm, l int64 }
	var pts []pt
	if len(in.Rows) < 2 || len(in.Rows) > 5000 {
		f["rows"] = "Give at least two chart readings, up to 5,000."
	}
	for i, x := range in.Rows {
		mm, err := tax.ParseFixed(string(x.DipMM), 1)
		if err != nil || mm < 0 {
			f[fmt.Sprintf("rows.%d", i)] = "Give the dip in millimetres, up to 1 decimal."
			continue
		}
		pts = append(pts, pt{mm, qty(x.Litres, f, fmt.Sprintf("rows.%d", i))})
	}
	if len(f) == 0 {
		sort.Slice(pts, func(i, j int) bool { return pts[i].mm < pts[j].mm })
		for i := 1; i < len(pts); i++ {
			if pts[i].mm == pts[i-1].mm {
				f["rows"] = "Each dip appears once; " + tax.FormatFixed(pts[i].mm, 1) + " mm is given twice."
				break
			}
			if pts[i].l < pts[i-1].l {
				f["rows"] = "The litres never fall as the dip rises; check " + tax.FormatFixed(pts[i].mm, 1) + " mm."
				break
			}
		}
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var capacity int64
		var code string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, code, (capacity * 1000)::bigint FROM pump_tanks WHERE id = $1`, tank).Scan(&branch, &code, &capacity); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		if top := pts[len(pts)-1].l; top > capacity {
			return fieldErrors{"rows": fmt.Sprintf("Tank %s holds %s L; the chart goes to %s L.", code, tax.FormatFixed(capacity, tax.ScaleQty), tax.FormatFixed(top, tax.ScaleQty))}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM pump_tank_charts WHERE tank_id = $1`, tank); err != nil {
			return err
		}
		for _, p := range pts {
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_tank_charts (company_id, tank_id, dip_mm, litres) VALUES ($1, $2, $3::numeric / 10, $4::numeric / 1000)`,
				q.company, tank, p.mm, p.l); err != nil {
				return err
			}
		}
		q.audit(tx, "chart_set", "pump_tank", tank.String(), map[string]any{"rows": len(pts), "topMm": tax.FormatFixed(pts[len(pts)-1].mm, 1),
			"topLitres": tax.FormatFixed(pts[len(pts)-1].l, tax.ScaleQty)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dipLitres converts a dip rod reading (tenths of a millimetre) to litres (thousandths) by the
// tank's chart, straight-line between the two readings around it. It answers a message when the
// tank has no chart or the reading lies outside it.
func dipLitres(q *req, tx pgx.Tx, tank uuid.UUID, mm int64) (int64, string, error) {
	var lo, hi struct {
		mm, l int64
		ok    bool
	}
	if err := tx.QueryRow(q.ctx, `SELECT (dip_mm * 10)::bigint, (litres * 1000)::bigint FROM pump_tank_charts WHERE tank_id = $1 AND dip_mm * 10 <= $2 ORDER BY dip_mm DESC LIMIT 1`,
		tank, mm).Scan(&lo.mm, &lo.l); err == nil {
		lo.ok = true
	} else if err != pgx.ErrNoRows {
		return 0, "", err
	}
	if err := tx.QueryRow(q.ctx, `SELECT (dip_mm * 10)::bigint, (litres * 1000)::bigint FROM pump_tank_charts WHERE tank_id = $1 AND dip_mm * 10 >= $2 ORDER BY dip_mm LIMIT 1`,
		tank, mm).Scan(&hi.mm, &hi.l); err == nil {
		hi.ok = true
	} else if err != pgx.ErrNoRows {
		return 0, "", err
	}
	if !lo.ok && !hi.ok {
		return 0, "This tank has no calibration chart; give the dip in litres, or set the chart in Pump setup.", nil
	}
	if !lo.ok || !hi.ok {
		return 0, "The dip " + tax.FormatFixed(mm, 1) + " mm lies outside this tank's calibration chart.", nil
	}
	if hi.mm == lo.mm {
		return lo.l, "", nil
	}
	return lo.l + tax.MulDiv(hi.l-lo.l, mm-lo.mm, 1, hi.mm-lo.mm), "", nil
}

// dipInput reads a dip given either in litres or as a rod reading in millimetres (converted by the
// tank's chart); with both, the millimetres decide. It records the millimetres it was given.
func dipInput(q *req, tx pgx.Tx, tank uuid.UUID, litres, mm tax.Dec, f fieldErrors, field string) (int64, *int64, error) {
	if strings.TrimSpace(string(mm)) == "" {
		return qty(litres, f, field), nil, nil
	}
	v, err := tax.ParseFixed(string(mm), 1)
	if err != nil || v < 0 {
		f[field] = "Give the dip in millimetres, up to 1 decimal."
		return 0, nil, nil
	}
	l, msg, err := dipLitres(q, tx, tank, v)
	if err != nil {
		return 0, nil, err
	}
	if msg != "" {
		f[field] = msg
	}
	return l, &v, nil
}
