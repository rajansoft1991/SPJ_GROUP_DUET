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
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// ---------- Day-level Correction Mode (Rajan's yes of 31 Dec 2026) ----------

// A closed day can be reopened for correction, with a reason, by someone who may approve the day,
// when it is the branch's latest day and today's period is open. It reads Correction: its Day Start
// header (manager, EOD number; rates and hours stay with the shifts already run), its tank position,
// its MIS narration and remark, and its latest shift (reopened in turn) can be corrected; no new
// shift opens on it. It closes again with the day-close checks. Each round keeps its reason, who and
// when, and the day before and after (pump_day_corrections). The day's own screens post nothing:
// the shifts' reopen and reclose carry the postings, and an approved tank-position dip keeps its own
// stock adjustment.

func dayState(status string, round int) string {
	switch {
	case status == "correction":
		return "Correction"
	case status == "closed" && round > 0:
		return "Reclosed"
	case status == "closed":
		return "Closed"
	}
	return "Open"
}

// dayEditable is true while a day's screens may be changed: open, or reopened for correction.
func dayEditable(status string) bool { return status == "open" || status == "correction" }

// daySnapshot is a day's Day Start header, rates, tank position, meter openings, MIS and shifts, as
// kept on each correction round.
func daySnapshot(q *req, tx pgx.Tx, id uuid.UUID) (map[string]any, error) {
	var out map[string]any
	var raw []byte
	err := tx.QueryRow(q.ctx, `SELECT json_build_object(
		'status', d.status, 'eodNo', d.eod_no, 'manager', e.name, 'startAt', d.start_at, 'endAt', d.end_at, 'shiftsPlanned', d.shifts_planned,
		'narration', d.mis_narration, 'remark', d.mis_remark,
		'rates', COALESCE((SELECT json_agg(json_build_object('item', i.name, 'rate', r.rate::text) ORDER BY i.name) FROM pump_day_rates r JOIN items i ON i.id = r.item_id WHERE r.day_id = d.id), '[]'),
		'tanks', COALESCE((SELECT json_agg(json_build_object('tank', t.code, 'manualStock', p.manual_stock::text, 'atgStock', p.atg_stock::text, 'density', p.density::text) ORDER BY t.code)
		          FROM pump_day_tanks p JOIN pump_tanks t ON t.id = p.tank_id WHERE p.day_id = d.id), '[]'),
		'meters', COALESCE((SELECT json_agg(json_build_object('nozzle', n.code, 'opening', m.opening::text) ORDER BY n.code)
		          FROM pump_day_meters m JOIN pump_nozzles n ON n.id = m.nozzle_id WHERE m.day_id = d.id), '[]'),
		'shifts', COALESCE((SELECT json_agg(json_build_object('no', s.shift_no, 'status', s.status, 'round', s.correction_round) ORDER BY s.shift_no) FROM pump_shifts s WHERE s.day_id = d.id), '[]'))
		FROM pump_days d LEFT JOIN employees e ON e.id = d.manager_id WHERE d.id = $1`, id).Scan(&raw)
	if err != nil {
		return nil, err
	}
	return out, json.Unmarshal(raw, &out)
}

// reopenDay answers POST /pump/days/{dayID}/reopen with a reason.
func (h *Handler) reopenDay(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "dayID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if n := len([]rune(reason)); n < 3 || n > 250 {
		reply(w, r, fieldErrors{"reason": "Say what is to be corrected, in 3 to 250 characters."})
		return
	}
	q := begin(r)
	var round int
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		var later *string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, correction_round FROM pump_days WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status, &round); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) {
			return errNoAccess
		}
		switch status {
		case "correction":
			return problem(http.StatusConflict, "in_correction", "This day is already open for correction.")
		case "open":
			return problem(http.StatusConflict, "day_open", "This day is still open; correct it and close it.")
		}
		if err := tx.QueryRow(q.ctx, `SELECT l.day::text FROM pump_days l JOIN pump_days d ON d.id = $1 WHERE l.branch_id = d.branch_id AND l.day > d.day ORDER BY l.day DESC LIMIT 1`, id).Scan(&later); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if later != nil {
			return problem(http.StatusConflict, "later_day", fmt.Sprintf("The day of %s started after this one; its openings follow this day, so this day is not reopened.", *later))
		}
		// A day in closed books is not reopened: its shifts' postings are corrected on the pump day
		// (Rajan, 31 Dec 2026, "Asli pump din par"), so nothing of it could be corrected, and the day is
		// refused before anything changes.
		var pumpDay time.Time
		if err := tx.QueryRow(q.ctx, `SELECT day FROM pump_days WHERE id = $1`, id).Scan(&pumpDay); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, pumpDay); err != nil {
			var locked *ledger.LockedError
			if errors.As(err, &locked) {
				return problem(http.StatusConflict, "pump_day_closed", fmt.Sprintf("The day of %s is in books closed up to %s; reopen that year first, then correct the day.",
					pumpDay.Format("02 Jan 2006"), locked.Through.Format("02 Jan 2006")))
			}
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, tax.Today()); err != nil {
			return err
		}
		before, err := daySnapshot(q, tx, id)
		if err != nil {
			return err
		}
		round++
		b, _ := json.Marshal(before)
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_day_corrections (company_id, day_id, round, reason, before, opened_by) VALUES ($1, $2, $3, $4, $5, $6)`,
			q.company, id, round, reason, b, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_days SET status = 'correction', correction_round = $2, updated_by = $3, updated_at = now() WHERE id = $1`, id, round, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "day_reopened", "pump_day", id.String(), map[string]any{"round": round, "reason": reason})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "correction", "state": "Correction", "correctionRound": round})
}

// closeDayCorrection records the end of a day's correction round as it closes again.
func closeDayCorrection(q *req, tx pgx.Tx, id uuid.UUID, round int) error {
	after, err := daySnapshot(q, tx, id)
	if err != nil {
		return err
	}
	after["status"] = "closed"
	b, _ := json.Marshal(after)
	tag, err := tx.Exec(q.ctx, `UPDATE pump_day_corrections SET after = $3, closed_by = $4, closed_at = now() WHERE day_id = $1 AND round = $2 AND closed_at IS NULL`, id, round, b, q.p.UserID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("fuel station: day %s has no open correction round %d", id, round)
	}
	q.audit(tx, "day_reclosed", "pump_day", id.String(), map[string]any{"round": round})
	return nil
}

// dayCorrections answers GET /pump/days/{dayID}/corrections: the day's state and its rounds.
func (h *Handler) dayCorrections(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out := map[string]any{}
	err := h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		day, _, status, _, err := dayOf(q, tx, r, authz.View)
		if err != nil {
			return err
		}
		var round int
		if err := tx.QueryRow(q.ctx, `SELECT correction_round FROM pump_days WHERE id = $1`, day).Scan(&round); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `SELECT c.round, c.reason, ou.full_name, to_char(c.opened_at AT TIME ZONE 'Asia/Kolkata', 'DD Mon YYYY HH24:MI'), cu.full_name,
			to_char(c.closed_at AT TIME ZONE 'Asia/Kolkata', 'DD Mon YYYY HH24:MI'), c.before, c.after
			FROM pump_day_corrections c JOIN users ou ON ou.id = c.opened_by LEFT JOIN users cu ON cu.id = c.closed_by WHERE c.day_id = $1 ORDER BY c.round`, day)
		if err != nil {
			return err
		}
		rounds, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (correctionRound, error) {
			var x correctionRound
			return x, r.Scan(&x.Round, &x.Reason, &x.OpenedBy, &x.OpenedAt, &x.ClosedBy, &x.ClosedAt, &x.Before, &x.After)
		})
		if err != nil {
			return err
		}
		if rounds == nil {
			rounds = []correctionRound{}
		}
		out["status"], out["state"], out["correctionRound"], out["corrections"] = status, dayState(status, round), round, rounds
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
