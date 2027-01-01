package pump

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// FPR-12: one rule decides whether a shift needs recovery, and Shift Update, the Final
// Reconciliation, the Day Summary, settlements, outstanding, the registers and the reports all ask
// it. A shift needs recovery when
//   - it reads recovery (an earlier version's reopen cancelled its postings, or its round's record
//     shows nothing kept: causes legacy_reversed and unproven), or
//   - it is in correction and its round's record does not show its postings kept (unproven), or
//   - it is in correction and its postings no longer stand as recorded when it was reopened
//     (inconsistent, FPR-04 and the product-wise check of FPR-11).
// Such a shift counts in no posted money total, is not reclosed, settled against or handed over,
// and shows its actual reason. Its meters and tank litres are physical and stay in the meter and
// tank continuity. Rajan (1 Jan 2027, "Nahi, khulne dein"): it does not stop the branch opening a new
// shift or a new day; it waits for recovery under the approved Common contract (C-AMEND-1).

// shiftRecovery answers why a shift needs recovery, or nil when it does not.
func shiftRecovery(q *req, tx pgx.Tx, id uuid.UUID) (*recoveryView, error) {
	var status string
	var round int
	var cause *string
	var since *time.Time
	if err := tx.QueryRow(q.ctx, `SELECT status, correction_round, recovery_cause, recovery_since FROM pump_shifts WHERE id = $1`, id).Scan(&status, &round, &cause, &since); err != nil {
		return nil, err
	}
	return recoveryOf(q, tx, id, status, round, cause, since)
}

// recoveryOf is shiftRecovery for a shift already read.
func recoveryOf(q *req, tx pgx.Tx, id uuid.UUID, status string, round int, cause *string, since *time.Time) (*recoveryView, error) {
	switch status {
	case "recovery":
		c := "unproven"
		if cause != nil && *cause != "" {
			c = *cause
		}
		return &recoveryView{Cause: c, Since: since, Message: recoveryMessage(c)}, nil
	case "correction":
		kept, err := postingsKept(q, tx, id, round)
		if err != nil {
			return nil, err
		}
		if !kept {
			return &recoveryView{Cause: "unproven", Message: recoveryMessage("unproven")}, nil
		}
		reasons, err := postingEvidence(q, tx, id, round)
		if err != nil {
			return nil, err
		}
		if len(reasons) > 0 {
			return inconsistentView(reasons), nil
		}
	}
	return nil, nil
}

// inconsistentView is the reason shown for a retained-posting round whose postings do not stand.
func inconsistentView(reasons []string) *recoveryView {
	return &recoveryView{Cause: "inconsistent", Reasons: reasons, Message: "Its postings do not stand as recorded when it was reopened: " + strings.Join(reasons, " ") +
		" It counts in no posted total, does not reclose and is not settled against or handed over until they are put right under the approved Common contract (C-AMEND-1); nothing of it was changed."}
}

// recoveryError refuses a step on a shift that needs recovery, with its actual reason.
func recoveryError(no int, v *recoveryView) error {
	if v.Cause == "inconsistent" {
		return inconsistentRecovery(no, v.Reasons)
	}
	return recoveryRequired(no)
}

// recoveryRow is one shift needing recovery, for a register, a report or the Day Summary.
type recoveryRow struct {
	ShiftID uuid.UUID    `json:"shiftId"`
	No      int          `json:"no"`
	Day     string       `json:"day"`
	Branch  uuid.UUID    `json:"branchId"`
	View    recoveryView `json:"recovery"`
}

// recoveryShifts lists the shifts needing recovery at a branch (uuid.Nil: the whole company), by
// pump day from and to (zero: no limit), in day and shift order.
func recoveryShifts(q *req, tx pgx.Tx, branch uuid.UUID, from, to time.Time) ([]recoveryRow, error) {
	var b *uuid.UUID
	if branch != uuid.Nil {
		b = &branch
	}
	var f, t *time.Time
	if !from.IsZero() {
		f = &from
	}
	if !to.IsZero() {
		t = &to
	}
	rows, err := tx.Query(q.ctx, `SELECT s.id, s.shift_no, d.day::text, s.branch_id, s.status, s.correction_round, s.recovery_cause, s.recovery_since
		FROM pump_shifts s JOIN pump_days d ON d.id = s.day_id
		WHERE s.company_id = $1 AND ($2::uuid IS NULL OR s.branch_id = $2) AND s.status IN ('recovery', 'correction')
		  AND ($3::date IS NULL OR d.day >= $3::date) AND ($4::date IS NULL OR d.day <= $4::date)
		ORDER BY d.day, s.shift_no`, q.company, b, f, t)
	if err != nil {
		return nil, err
	}
	type cand struct {
		id, branch  uuid.UUID
		no, round   int
		day, status string
		cause       *string
		since       *time.Time
	}
	cs, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cand, error) {
		var c cand
		err := r.Scan(&c.id, &c.no, &c.day, &c.branch, &c.status, &c.round, &c.cause, &c.since)
		return c, err
	})
	if err != nil {
		return nil, err
	}
	out := []recoveryRow{}
	for _, c := range cs {
		v, err := recoveryOf(q, tx, c.id, c.status, c.round, c.cause, c.since)
		if err != nil {
			return nil, err
		}
		if v != nil {
			out = append(out, recoveryRow{ShiftID: c.id, No: c.no, Day: c.day, Branch: c.branch, View: *v})
		}
	}
	return out, nil
}

// recoveryIDs are the rows' shift ids, never nil (a query's "<> ALL" needs an array).
func recoveryIDs(rows []recoveryRow) []uuid.UUID {
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ShiftID)
	}
	return ids
}

// recoveryNote says, under a report, which shifts its totals leave out.
func recoveryNote(rows []recoveryRow) string {
	if len(rows) == 0 {
		return ""
	}
	parts := make([]string, 0, len(rows))
	for _, r := range rows {
		parts = append(parts, fmt.Sprintf("shift %d of %s", r.No, r.Day))
	}
	return "Left out of these totals until recovered: " + strings.Join(parts, ", ") + "."
}
