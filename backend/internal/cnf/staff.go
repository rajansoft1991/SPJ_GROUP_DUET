package cnf

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// Godown staff. A warehouse manager (the right to edit the warehouse masters at a branch) works every
// godown there; anyone else, such as a gate clerk or a stock clerk, works only the godowns assigned to
// them: they see those godowns' vouchers, stock and reconciliation, and choose only those godowns.
// Orders belong to the branch (a gate pass picks the godown), so they stay visible to the branch's staff.

// visible is the set of godowns the user may work, inside the branches the module is on at.
func visible(q *req, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	all, ids := q.perms.Branches(ResSetup, authz.Edit)
	rows, err := tx.Query(q.ctx, `SELECT g.id, g.branch_id, EXISTS (SELECT 1 FROM cnf_godown_staff s WHERE s.godown_id = g.id AND s.user_id = $2)
		FROM cnf_godowns g WHERE g.company_id = $1`, q.company, q.p.UserID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uuid.UUID]bool{}
	for rows.Next() {
		var id, branch uuid.UUID
		var assigned bool
		if err := rows.Scan(&id, &branch, &assigned); err != nil {
			return nil, err
		}
		if q.active[branch] && (all || contains(ids, branch) || assigned) {
			out[id] = true
		}
	}
	return out, rows.Err()
}

func visibleList(q *req, tx pgx.Tx) ([]uuid.UUID, error) {
	v, err := visible(q, tx)
	ids := make([]uuid.UUID, 0, len(v))
	for id := range v {
		ids = append(ids, id)
	}
	return ids, err
}

// mayWork refuses a godown the user is not assigned to.
func mayWork(q *req, tx pgx.Tx, godown uuid.UUID) error {
	v, err := visible(q, tx)
	if err != nil {
		return err
	}
	if !v[godown] {
		return errNoAccess
	}
	return nil
}

// setStaff replaces the list of users assigned to a godown.
func (h *Handler) setStaff(w http.ResponseWriter, r *http.Request) {
	godown, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct{ UserIDs []string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	var users []uuid.UUID
	for _, s := range in.UserIDs {
		id, err := uuid.Parse(s)
		if err != nil {
			reply(w, r, fieldErrors{"userIds": "Choose from the list."})
			return
		}
		users = append(users, id)
	}
	q := begin(r)
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM cnf_godowns WHERE id = $1`, godown).Scan(&branch); err != nil {
			return err
		}
		if !q.branchAllowed(ResSetup, authz.Edit, branch) {
			return errNoAccess
		}
		for _, u := range users {
			var ok bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM role_assignments ra WHERE ra.user_id = $1 AND (ra.company_id = $2 OR ra.branch_id = $3)
				AND ra.valid_from <= current_date AND (ra.valid_to IS NULL OR ra.valid_to >= current_date))`, u, q.company, branch).Scan(&ok); err != nil {
				return err
			}
			if !ok {
				return fieldErrors{"userIds": "Choose staff who hold a role in this company or at this branch."}
			}
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM cnf_godown_staff WHERE godown_id = $1`, godown); err != nil {
			return err
		}
		for _, u := range users {
			if _, err := tx.Exec(q.ctx, `INSERT INTO cnf_godown_staff (godown_id, user_id, company_id, branch_id, created_by) VALUES ($1, $2, $3, $4, $5)`,
				godown, u, q.company, branch, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "godown_staff_set", "cnf_godown", godown.String(), map[string]any{"users": in.UserIDs})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
