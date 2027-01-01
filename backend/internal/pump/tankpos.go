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

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Daily Update A2 to A4 (Rajan's prompt of 30 Dec 2026): the morning Tank Position, the morning
// Meter Reading and the Daily MIS of an operating day. The manual stock of each tank is recorded as
// its dip, so the book comparison and the second-person check stay the dip's.

func dayOf(q *req, tx pgx.Tx, r *http.Request, a authz.Action) (uuid.UUID, uuid.UUID, string, *time.Time, error) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		return id, uuid.Nil, "", nil, pgx.ErrNoRows
	}
	var branch uuid.UUID
	var status string
	var start *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, start_at FROM pump_days WHERE id = $1`, id).Scan(&branch, &status, &start); err != nil {
		return id, branch, status, start, err
	}
	if !q.branchAllowed(ResDay, a, branch) {
		return id, branch, status, start, pgx.ErrNoRows
	}
	return id, branch, status, start, nil
}

type tankPos struct {
	TankID      string  `json:"tankId"`
	Code        string  `json:"code"`
	Name        string  `json:"name"`
	Item        string  `json:"item"`
	Capacity    string  `json:"capacity"`
	HasChart    bool    `json:"hasChart"`
	ATGTemp     *string `json:"atgTemp"`
	ATGHeight   *string `json:"atgHeight"`
	ATGStock    *string `json:"atgStock"`
	ATGWater    *string `json:"atgWater"`
	DipCM       *string `json:"dipCm"`
	ManualStock *string `json:"manualStock"`
	Density     *string `json:"density"`
	Book        *string `json:"book"`
	DipStatus   *string `json:"dipStatus"`
	EnteredBy   *string `json:"enteredBy"`
}

func (h *Handler) dayTanks(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []tankPos
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, _, _, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT t.id::text, t.code, t.name, i.name, t.capacity::text, EXISTS (SELECT 1 FROM pump_tank_charts c WHERE c.tank_id = t.id),
			       p.atg_temp::text, p.atg_height::text, p.atg_stock::text, p.atg_water::text, p.dip_cm::text, p.manual_stock::text, p.density::text,
			       d.book::text, d.status, u.full_name
			  FROM pump_tanks t JOIN items i ON i.id = t.item_id
			  LEFT JOIN pump_day_tanks p ON p.tank_id = t.id AND p.day_id = $2
			  LEFT JOIN pump_dips d ON d.id = p.dip_id
			  LEFT JOIN users u ON u.id = p.entered_by
			 WHERE t.branch_id = $1 AND (t.is_active OR p.tank_id IS NOT NULL) ORDER BY t.code`, branch, day)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (tankPos, error) {
			var x tankPos
			return x, r.Scan(&x.TankID, &x.Code, &x.Name, &x.Item, &x.Capacity, &x.HasChart, &x.ATGTemp, &x.ATGHeight, &x.ATGStock, &x.ATGWater, &x.DipCM, &x.ManualStock,
				&x.Density, &x.Book, &x.DipStatus, &x.EnteredBy)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if out == nil {
		out = []tankPos{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"tanks": out})
}

// optDec reads an optional decimal with scale digits, at least zero; empty is nil.
func optDec(v tax.Dec, scale int, f fieldErrors, field, msg string) *string {
	s := strings.TrimSpace(string(v))
	if s == "" {
		return nil
	}
	n, err := tax.ParseFixed(s, scale)
	if err != nil || n < 0 {
		f[field] = msg
		return nil
	}
	x := tax.FormatFixed(n, scale)
	return &x
}

// saveDayTanks answers PUT /pump/days/{dayID}/tanks: the morning position of each tank. The manual
// stock (from the dip in cm by the tank's chart, or typed where there is no chart) is recorded as the
// tank's dip at the day's start; a tank whose position was already recorded keeps its dip once that
// dip has been checked.
func (h *Handler) saveDayTanks(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			TankID      string  `json:"tankId"`
			ATGTemp     tax.Dec `json:"atgTemp"`
			ATGHeight   tax.Dec `json:"atgHeight"`
			ATGStock    tax.Dec `json:"atgStock"`
			ATGWater    tax.Dec `json:"atgWater"`
			DipCM       tax.Dec `json:"dipCm"`
			ManualStock tax.Dec `json:"manualStock"`
			Density     tax.Dec `json:"density"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.tx(q, ResDip, authz.Create, func(tx pgx.Tx) error {
		day, branch, status, start, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var previous []byte
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(json_agg(json_build_object('tankId', tank_id, 'manualStock', manual_stock::text, 'atgStock', atg_stock::text, 'density', density::text)), '[]')
			FROM pump_day_tanks WHERE day_id = $1`, day).Scan(&previous); err != nil {
			return err
		}
		if len(in.Lines) == 0 {
			return fieldErrors{"lines": "Give the position of at least one tank."}
		}
		at := time.Now()
		if start != nil && start.Before(at) {
			at = *start
		}
		f := fieldErrors{}
		for i, l := range in.Lines {
			key := func(s string) string { return fmt.Sprintf("lines.%d.%s", i, s) }
			tank, err := uuid.Parse(l.TankID)
			var capacity string
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT capacity::text FROM pump_tanks WHERE id = $1 AND branch_id = $2 AND is_active`, tank, branch).Scan(&capacity)
			}
			if err != nil {
				f[key("tankId")] = "Choose an active tank of this pump."
				continue
			}
			ff := fieldErrors{}
			temp := strings.TrimSpace(string(l.ATGTemp))
			var tempV *string
			if temp != "" {
				n, err := tax.ParseFixed(temp, 2)
				if err != nil || n < -2000 || n > 7000 {
					ff[key("atgTemp")] = "Give the ATG temperature in °C (−20 to 70)."
				} else {
					x := tax.FormatFixed(n, 2)
					tempV = &x
				}
			}
			height := optDec(l.ATGHeight, 1, ff, key("atgHeight"), "Give the ATG height in mm, not below zero.")
			atgStock := optDec(l.ATGStock, tax.ScaleQty, ff, key("atgStock"), "Give the ATG stock in litres, not below zero.")
			water := optDec(l.ATGWater, 1, ff, key("atgWater"), "Give the water level in mm, not below zero.")
			dipCM := optDec(l.DipCM, 2, ff, key("dipCm"), "Give the manual dip in cm, not below zero.")
			density := optDec(l.Density, 1, ff, key("density"), "Give the density in kg/m³.")
			if density != nil {
				if d, _ := tax.ParseFixed(*density, 1); d < 6000 || d > 10000 {
					ff[key("density")] = "Give the density in kg/m³ (600 to 1000)."
				}
			}
			c, _ := tax.ParseFixed(capacity, tax.ScaleQty)
			if atgStock != nil {
				if v, _ := tax.ParseFixed(*atgStock, tax.ScaleQty); v > c {
					ff[key("atgStock")] = "The tank holds " + tax.FormatFixed(c, tax.ScaleQty) + " L; the ATG stock is above that."
				}
			}
			if dipCM == nil && strings.TrimSpace(string(l.ManualStock)) == "" {
				ff[key("dipCm")] = "Give the manual dip (cm) or the manual stock."
			}
			if len(ff) > 0 {
				for k, v := range ff {
					f[k] = v
				}
				continue
			}
			var mm tax.Dec
			if dipCM != nil {
				v, _ := tax.ParseFixed(*dipCM, 2) // cm to mm: the same digits with one place less
				mm = tax.Dec(tax.FormatFixed(v, 1))
			}
			var old *uuid.UUID
			var oldStatus *string
			var oldStock, oldDipCM *string
			if err := tx.QueryRow(q.ctx, `SELECT p.dip_id, d.status, p.manual_stock::text, p.dip_cm::text FROM pump_day_tanks p LEFT JOIN pump_dips d ON d.id = p.dip_id
				WHERE p.day_id = $1 AND p.tank_id = $2`, day, tank).Scan(&old, &oldStatus, &oldStock, &oldDipCM); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			waterMM := tax.Dec("")
			if water != nil {
				waterMM = tax.Dec(*water)
			}
			var dip *dipResult
			litres := ""
			if old == nil || (oldStatus != nil && (*oldStatus == "pending" || *oldStatus == "matched") && !checkedDip(q, tx, *old)) {
				if old != nil {
					if _, err := tx.Exec(q.ctx, `UPDATE pump_day_tanks SET dip_id = NULL WHERE day_id = $1 AND tank_id = $2`, day, tank); err != nil {
						return err
					}
					if _, err := tx.Exec(q.ctx, `DELETE FROM pump_dips WHERE id = $1 AND checked_by IS NULL AND adjustment_id IS NULL`, *old); err != nil {
						return err
					}
				}
				res, err := newDip(q, tx, tank, at, l.ManualStock, mm, waterMM, "Morning tank position")
				if err != nil {
					var fe fieldErrors
					if errors.As(err, &fe) {
						for k, v := range fe {
							f[key(map[string]string{"measured": "manualStock", "dipMm": "dipCm", "measuredAt": "dipCm", "waterMm": "atgWater"}[k])] = v
						}
						continue
					}
					return err
				}
				dip, litres = &res, res.Measured
			} else if oldStock != nil {
				// A checked, matched-and-approved or adjusted dip stays as it is: only the ATG readings and
				// the density change here. A new dip or stock for the tank is refused, not kept beside the
				// old stock; the dip is corrected on Tank dips, where a new dip is checked again.
				if changedDec(dipCM, oldDipCM, 2) || (strings.TrimSpace(string(l.ManualStock)) != "" && changedDec(optStr(strings.TrimSpace(string(l.ManualStock))), oldStock, tax.ScaleQty)) {
					f[key("dipCm")] = "This tank's dip of the morning is checked; its dip (" + deref(oldDipCM) + " cm) and stock (" + *oldStock + " L) stay. Correct it with a new dip on Tank dips."
					continue
				}
				litres, dipCM = *oldStock, oldDipCM
			}
			var dipID *uuid.UUID
			if dip != nil {
				dipID = &dip.ID
			} else {
				dipID = old
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_day_tanks (company_id, day_id, tank_id, atg_temp, atg_height, atg_stock, atg_water, dip_cm, manual_stock, density, dip_id, entered_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
				ON CONFLICT (day_id, tank_id) DO UPDATE SET atg_temp = EXCLUDED.atg_temp, atg_height = EXCLUDED.atg_height, atg_stock = EXCLUDED.atg_stock,
				  atg_water = EXCLUDED.atg_water, dip_cm = EXCLUDED.dip_cm, manual_stock = EXCLUDED.manual_stock, density = EXCLUDED.density, dip_id = EXCLUDED.dip_id,
				  entered_by = EXCLUDED.entered_by, entered_at = now()`,
				q.company, day, tank, tempV, height, atgStock, water, dipCM, litres, density, dipID, q.p.UserID); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return f
		}
		q.audit(tx, "tank_position_saved", "pump_day", day.String(), map[string]any{"tanks": len(in.Lines), "previous": json.RawMessage(previous), "status": status})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func checkedDip(q *req, tx pgx.Tx, id uuid.UUID) bool {
	var checked bool
	_ = tx.QueryRow(q.ctx, `SELECT checked_by IS NOT NULL OR adjustment_id IS NOT NULL FROM pump_dips WHERE id = $1`, id).Scan(&checked)
	return checked
}

type meterRow struct {
	NozzleID  string  `json:"nozzleId"`
	Nozzle    string  `json:"nozzle"`
	Dispenser *string `json:"dispenser"`
	Item      string  `json:"item"`
	Last      *string `json:"lastClosing"`
	Opening   *string `json:"opening"`
}

func (h *Handler) dayMeters(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var out []meterRow
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, _, _, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT n.id::text, n.code, dp.code, i.name,
			       (SELECT rd.closing::text FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id JOIN pump_days d ON d.id = s.day_id
			         WHERE rd.nozzle_id = n.id AND s.status IN ('closed', 'correction', 'recovery') AND d.id <> $2 ORDER BY s.closed_at DESC LIMIT 1),
			       m.opening::text
			  FROM pump_nozzles n
			  LEFT JOIN pump_dispensers dp ON dp.id = n.dispenser_id
			  LEFT JOIN pump_nozzle_tanks nt ON nt.nozzle_id = n.id AND nt.valid_to IS NULL
			  LEFT JOIN pump_tanks t ON t.id = nt.tank_id
			  LEFT JOIN items i ON i.id = t.item_id
			  LEFT JOIN pump_day_meters m ON m.nozzle_id = n.id AND m.day_id = $2
			 WHERE n.branch_id = $1 AND n.is_active ORDER BY dp.code NULLS LAST, n.code`, branch, day)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (meterRow, error) {
			var x meterRow
			var item *string
			err := r.Scan(&x.NozzleID, &x.Nozzle, &x.Dispenser, &item, &x.Last, &x.Opening)
			if item != nil {
				x.Item = *item
			}
			return x, err
		})
		return err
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

// saveDayMeters answers PUT /pump/days/{dayID}/meters: the morning opening of each nozzle, before the
// day's first shift. It equals the nozzle's last closing; a different reading is a meter change,
// recorded with its reason and approval on the shift.
func (h *Handler) saveDayMeters(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Lines []struct {
			NozzleID string  `json:"nozzleId"`
			Opening  tax.Dec `json:"opening"`
		} `json:"lines"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.tx(q, ResShift, authz.Create, func(tx pgx.Tx) error {
		day, branch, status, _, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var shifts int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM pump_shifts WHERE day_id = $1`, day).Scan(&shifts); err != nil {
			return err
		}
		if shifts > 0 {
			return problem(http.StatusConflict, "shift_started", "The day's first shift has opened; its readings are on the shift.")
		}
		f := fieldErrors{}
		for i, l := range in.Lines {
			key := fmt.Sprintf("lines.%d.opening", i)
			nozzle, err := uuid.Parse(l.NozzleID)
			var code string
			if err == nil {
				err = tx.QueryRow(q.ctx, `SELECT code FROM pump_nozzles WHERE id = $1 AND branch_id = $2 AND is_active`, nozzle, branch).Scan(&code)
			}
			if err != nil {
				f[fmt.Sprintf("lines.%d.nozzleId", i)] = "Choose an active nozzle of this pump."
				continue
			}
			v, err := tax.ParseFixed(strings.TrimSpace(string(l.Opening)), tax.ScaleQty)
			if err != nil || v < 0 {
				f[key] = "Give the opening reading, not below zero, up to 3 decimals."
				continue
			}
			var last *string
			if err := tx.QueryRow(q.ctx, `SELECT rd.closing::text FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
				WHERE rd.nozzle_id = $1 AND s.status IN ('closed', 'correction', 'recovery') ORDER BY s.closed_at DESC LIMIT 1`, nozzle).Scan(&last); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if last != nil {
				lv, _ := tax.ParseFixed(*last, tax.ScaleQty)
				if lv != v {
					f[key] = fmt.Sprintf("Nozzle %s last closed at %s. A different reading is a meter change: record it with its reason on the shift.", code, tax.FormatFixed(lv, tax.ScaleQty))
					continue
				}
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_day_meters (company_id, day_id, nozzle_id, opening, entered_by) VALUES ($1, $2, $3, $4::numeric / 1000, $5)
				ON CONFLICT (day_id, nozzle_id) DO UPDATE SET opening = EXCLUDED.opening, entered_by = EXCLUDED.entered_by, entered_at = now()`, q.company, day, nozzle, v, q.p.UserID); err != nil {
				return err
			}
		}
		if len(f) > 0 {
			return f
		}
		q.audit(tx, "meter_reading_saved", "pump_day", day.String(), map[string]any{"nozzles": len(in.Lines)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// dayMIS answers GET /pump/days/{dayID}/mis: RO code and name, the previous day's sale by product
// (litres sold by meter less testing in its closed shifts), today's opening stock by product (the
// morning tank position), today's rates, and the narration and remark.
func (h *Handler) dayMIS(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	type prod struct {
		Item         string  `json:"item"`
		PrevSale     string  `json:"previousDaySale"`
		OpeningStock *string `json:"openingStock"`
		Rate         *string `json:"rate"`
	}
	out := map[string]any{}
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, branch, _, _, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		var code, name, date string
		var eod *int
		var narr, remark *string
		if err := tx.QueryRow(q.ctx, `SELECT b.code, b.name, d.day::text, d.eod_no, d.mis_narration, d.mis_remark FROM pump_days d JOIN branches b ON b.id = d.branch_id WHERE d.id = $1`, day).
			Scan(&code, &name, &date, &eod, &narr, &remark); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			WITH prev AS (SELECT id FROM pump_days WHERE branch_id = $1 AND day < $3::date ORDER BY day DESC LIMIT 1),
			sold AS (SELECT DISTINCT t.item_id FROM pump_tanks t WHERE t.branch_id = $1 AND t.is_active)
			SELECT i.name,
			  COALESCE((SELECT sum(rd.closing - rd.opening + rd.jump - rd.testing)::text FROM pump_readings rd JOIN pump_shifts s ON s.id = rd.shift_id
			             WHERE s.day_id = (SELECT id FROM prev) AND s.status IN ('closed', 'correction', 'recovery') AND rd.item_id = it.item_id), '0'),
			  (SELECT sum(p.manual_stock)::text FROM pump_day_tanks p JOIN pump_tanks t ON t.id = p.tank_id WHERE p.day_id = $2 AND t.item_id = it.item_id),
			  (SELECT r.rate::text FROM pump_day_rates r WHERE r.day_id = $2 AND r.item_id = it.item_id)
			  FROM sold it JOIN items i ON i.id = it.item_id ORDER BY i.name`, branch, day, date)
		if err != nil {
			return err
		}
		ps, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (prod, error) {
			var x prod
			return x, r.Scan(&x.Item, &x.PrevSale, &x.OpeningStock, &x.Rate)
		})
		if err != nil {
			return err
		}
		out = map[string]any{"roCode": code, "roName": name, "day": date, "eodNo": eod, "products": ps, "narration": narr, "remark": remark}
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) saveDayMIS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Narration string `json:"narration"`
		Remark    string `json:"remark"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.Narration) > 500 || len(in.Remark) > 500 {
		reply(w, r, fieldErrors{"narration": "Keep the narration and the remark to 500 characters each."})
		return
	}
	q := begin(r)
	err := h.tx(q, ResDay, authz.Edit, func(tx pgx.Tx) error {
		day, _, status, _, err := dayOf(q, tx, r, authz.Edit)
		if err != nil {
			return err
		}
		if !dayEditable(status) {
			return problem(http.StatusConflict, "day_closed", "This day is closed; reopen it for correction first.")
		}
		var prevN, prevR *string
		if err := tx.QueryRow(q.ctx, `SELECT mis_narration, mis_remark FROM pump_days WHERE id = $1`, day).Scan(&prevN, &prevR); err != nil {
			return err
		}
		q.audit(tx, "mis_saved", "pump_day", day.String(), map[string]any{"narration": in.Narration, "remark": in.Remark, "previousNarration": prevN, "previousRemark": prevR, "status": status})
		_, err = tx.Exec(q.ctx, `UPDATE pump_days SET mis_narration = NULLIF(btrim($2), ''), mis_remark = NULLIF(btrim($3), ''), updated_by = $4, updated_at = now() WHERE id = $1`,
			day, in.Narration, in.Remark, q.p.UserID)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// changedDec reports whether a given decimal differs from a stored one (an empty given value keeps it).
func changedDec(given, stored *string, scale int) bool {
	if given == nil {
		return false
	}
	g, err := tax.ParseFixed(strings.TrimSpace(*given), scale)
	if err != nil {
		return true
	}
	if stored == nil {
		return true
	}
	st, err := tax.ParseFixed(strings.TrimSpace(*stored), scale)
	return err != nil || g != st
}

func optStr(s string) *string { return &s }
