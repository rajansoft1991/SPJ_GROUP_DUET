package pump

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// approveVariances approves what an open shift writes off or hides from the sale: its variances
// (litres written off with a reason), testing above the branch's limit and meter changes. Someone
// other than who entered each approves it; a variance beyond the product's allowed loss (a share of
// the litres sold) needs the right to approve the day, not only the shift.
func (h *Handler) approveVariances(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	// FP-19: the approval names the version of the shift the approver reviewed. Under the shift's
	// lock it must still be the current version, so figures changed after the review (another
	// variance, a shortage, a reading) are never approved unseen; every save moves the version on.
	var in struct {
		Version *int `json:"version"`
	}
	if r.ContentLength != 0 && !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var out shiftView
	err = h.tx(q, ResShift, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		var version int
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status, version FROM pump_shifts WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status, &version); err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Approve, branch) {
			return errNoAccess
		}
		if status != "open" && status != "correction" {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed.")
		}
		if err := versionCheck(in.Version, version); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT r.id, r.proposed_by IS NOT DISTINCT FROM $2, i.name,
			       r.litres > 0 AND l.pct IS NOT NULL AND r.litres > l.pct / 100 * COALESCE((SELECT sum(rd.closing - rd.opening + rd.jump - rd.testing)
			         FROM pump_readings rd WHERE rd.shift_id = r.shift_id AND rd.item_id = r.item_id), 0)
			  FROM pump_resolutions r JOIN items i ON i.id = r.item_id
			  LEFT JOIN pump_loss_limits l ON l.branch_id = $3 AND l.item_id = r.item_id
			 WHERE r.shift_id = $1 AND r.kind = 'variance' AND r.approved_by IS NULL`, id, q.p.UserID, branch)
		if err != nil {
			return err
		}
		type pending struct {
			id          uuid.UUID
			own, beyond bool
			item        string
		}
		list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (pending, error) {
			var x pending
			return x, r.Scan(&x.id, &x.own, &x.item, &x.beyond)
		})
		if err != nil {
			return err
		}
		// Testing above the limit and meter changes waiting for approval.
		var readingsOwn, readingsOpen int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE r.updated_by IS NOT DISTINCT FROM $2), count(*)
			  FROM pump_readings r LEFT JOIN pump_branches p ON p.branch_id = $3
			 WHERE r.shift_id = $1 AND ((r.testing > COALESCE(p.testing_limit, 5) AND r.testing_ok_by IS NULL) OR (r.change_new IS NOT NULL AND r.change_ok_by IS NULL))`,
			id, q.p.UserID, branch).Scan(&readingsOwn, &readingsOpen); err != nil {
			return err
		}
		var counterOwn, counterOpen int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE proposed_by IS NOT DISTINCT FROM $2), count(*) FROM pump_counter_sales
			WHERE shift_id = $1 AND list_rate IS NOT NULL AND approved_by IS NULL`, id, q.p.UserID).Scan(&counterOwn, &counterOpen); err != nil {
			return err
		}
		if counterOwn > 0 {
			return problem(http.StatusForbidden, "own_counter_sale", "You entered the counter sale below its price; someone else approves it.")
		}
		var shortOwn, shortOpen int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FILTER (WHERE proposed_by IS NOT DISTINCT FROM $2), count(*) FROM pump_cash_lines
			WHERE shift_id = $1 AND kind = 'shortage' AND approved_by IS NULL`, id, q.p.UserID).Scan(&shortOwn, &shortOpen); err != nil {
			return err
		}
		if shortOwn > 0 {
			return problem(http.StatusForbidden, "own_shortage", "You entered the salesman's shortage; someone else approves it.")
		}
		readingsOpen += counterOpen + shortOpen
		if len(list) == 0 && readingsOpen == 0 {
			return problem(http.StatusConflict, "nothing_to_approve", "Nothing in this shift waits for approval.")
		}
		if readingsOwn > 0 {
			return problem(http.StatusForbidden, "own_reading", "You entered the testing or meter change that waits; someone else approves it.")
		}
		for _, x := range list {
			if x.own {
				return problem(http.StatusForbidden, "own_variance", "You entered the variance of "+x.item+"; someone else approves it.")
			}
			if x.beyond && !q.branchAllowed(ResDay, authz.Approve, branch) {
				return problem(http.StatusForbidden, "beyond_allowed_loss", "The variance of "+x.item+" is beyond its allowed loss; the day's approver approves it.")
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_resolutions SET approved_by = $2 WHERE shift_id = $1 AND kind = 'variance' AND approved_by IS NULL`, id, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_counter_sales SET approved_by = $2 WHERE shift_id = $1 AND list_rate IS NOT NULL AND approved_by IS NULL`, id, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_cash_lines SET approved_by = $2 WHERE shift_id = $1 AND kind = 'shortage' AND approved_by IS NULL`, id, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_readings r SET
			  testing_ok_by = CASE WHEN r.testing > COALESCE((SELECT p.testing_limit FROM pump_branches p WHERE p.branch_id = $3), 5) AND r.testing_ok_by IS NULL THEN $2 ELSE r.testing_ok_by END,
			  change_ok_by = CASE WHEN r.change_new IS NOT NULL AND r.change_ok_by IS NULL THEN $2 ELSE r.change_ok_by END
			WHERE r.shift_id = $1`, id, q.p.UserID, branch); err != nil {
			return err
		}
		// The approval changes what the shift shows, so earlier reads of it are stale too.
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		q.audit(tx, "shift_writeoffs_approved", "pump_shift", id.String(), map[string]any{"variances": len(list), "readings": readingsOpen, "version": version})
		out, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
