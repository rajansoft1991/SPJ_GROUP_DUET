package finance

import (
	"errors"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// G6b: ownership, the right to operate the account, the paying branch and the
// expense attribution stay separate. An empty operator list keeps the earlier
// payment right. Once operators are set, only those users operate the account.

type bankUser struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

type bankAccess struct {
	AccountID     uuid.UUID    `json:"accountId"`
	OwnerBranchID *uuid.UUID   `json:"ownerBranchId"`
	Operators     []uuid.UUID  `json:"operators"`
	Users         []bankUser   `json:"users"`
	Branches      []branchInfo `json:"branches"`
}

func (h *Handler) checkBankUse(q *req, tx pgx.Tx, account, branch uuid.UUID) error {
	var name, group string
	var owner *uuid.UUID
	err := tx.QueryRow(q.ctx, `SELECT code || ' ' || name, group_code, owner_branch_id FROM accounts WHERE id = $1`, account).
		Scan(&name, &group, &owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"accountId": "Choose an account from this company's chart."})
	}
	if err != nil {
		return err
	}
	if group != "cash_bank" {
		return invalid(map[string]string{"accountId": name + " is not a cash or bank account."})
	}
	if owner != nil && branch != uuid.Nil && *owner != branch {
		return invalid(map[string]string{"accountId": name + " belongs to another branch and cannot pay for this one."})
	}
	var n int
	if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM bank_account_operators WHERE account_id = $1`, account).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	var ok bool
	if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM bank_account_operators WHERE account_id = $1 AND user_id = $2)`,
		account, q.p.UserID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return forbidden("You are not allowed to operate " + name + ".")
	}
	return nil
}

func (h *Handler) bankUsers(q *req, tx pgx.Tx) ([]bankUser, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT DISTINCT u.id, u.full_name
		  FROM users u
		 WHERE u.status = 'active' AND (
		       u.is_super_admin
		    OR EXISTS (SELECT 1 FROM role_assignments ra
		                WHERE ra.user_id = u.id AND (ra.valid_to IS NULL OR ra.valid_to >= current_date)
		                  AND (ra.company_id = $1
		                    OR ra.branch_id IN (SELECT id FROM branches WHERE company_id = $1)
		                    OR ra.group_id = (SELECT group_id FROM companies WHERE id = $1))))
		 ORDER BY u.full_name`, q.company)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[bankUser])
}

func (h *Handler) getBankAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "accountID")
	if !ok {
		return
	}
	q := begin(r)
	var out bankAccess
	out.AccountID = id
	out.Operators = []uuid.UUID{}
	err := h.companyTx(q, func(tx pgx.Tx) error {
		var group string
		if err := tx.QueryRow(q.ctx, `SELECT group_code, owner_branch_id FROM accounts WHERE id = $1`, id).Scan(&group, &out.OwnerBranchID); err != nil {
			return err
		}
		if group != "cash_bank" {
			return invalid(map[string]string{"accountId": "Only a cash or bank account has an owner and operators."})
		}
		rows, err := tx.Query(q.ctx, `SELECT user_id FROM bank_account_operators WHERE account_id = $1 ORDER BY user_id`, id)
		if err != nil {
			return err
		}
		ops, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if ops != nil {
			out.Operators = ops
		}
		users, err := h.bankUsers(q, tx)
		if err != nil {
			return err
		}
		out.Users = users
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.companyBranches(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	out.Branches = branches
	if out.Users == nil {
		out.Users = []bankUser{}
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) saveBankAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "accountID")
	if !ok {
		return
	}
	var in struct {
		OwnerBranchID *uuid.UUID  `json:"ownerBranchId"`
		Operators     []uuid.UUID `json:"operators"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	err := h.companyTx(q, func(tx pgx.Tx) error {
		var group, name string
		if err := tx.QueryRow(q.ctx, `SELECT group_code, code || ' ' || name FROM accounts WHERE id = $1 FOR UPDATE`, id).Scan(&group, &name); err != nil {
			return err
		}
		if group != "cash_bank" {
			return invalid(map[string]string{"accountId": "Only a cash or bank account has an owner and operators."})
		}
		if in.OwnerBranchID != nil {
			var company uuid.UUID
			var active bool
			err := tx.QueryRow(q.ctx, `SELECT company_id, is_active FROM branches WHERE id = $1`, *in.OwnerBranchID).Scan(&company, &active)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && company != q.company) {
				return invalid(map[string]string{"ownerBranchId": "Choose a branch of this company, or leave the account company common."})
			}
			if err != nil {
				return err
			}
			if !active {
				return invalid(map[string]string{"ownerBranchId": "That branch is closed."})
			}
		}
		seen := map[uuid.UUID]bool{}
		for _, uid := range in.Operators {
			if uid == uuid.Nil || seen[uid] {
				continue
			}
			seen[uid] = true
			var status string
			err := tx.QueryRow(q.ctx, `SELECT status FROM users WHERE id = $1`, uid).Scan(&status)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && status != "active") {
				return invalid(map[string]string{"operators": "Choose active users of this company."})
			}
			if err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE accounts SET owner_branch_id = $2, updated_by = $3, updated_at = now() WHERE id = $1`,
			id, in.OwnerBranchID, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM bank_account_operators WHERE account_id = $1`, id); err != nil {
			return err
		}
		for uid := range seen {
			if _, err := tx.Exec(q.ctx, `INSERT INTO bank_account_operators (account_id, company_id, user_id) VALUES ($1, $2, $3)`,
				id, q.company, uid); err != nil {
				return err
			}
		}
		q.audit(tx, "finance.bank_access_updated", "account", id.String(), map[string]any{
			"account": name, "ownerBranchId": in.OwnerBranchID, "operators": len(seen)})
		return nil
	})
	if errors.Is(err, pgx.ErrNoRows) {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) operableAccount(q *req, tx pgx.Tx, account uuid.UUID, branch uuid.UUID) (bool, error) {
	if err := h.checkBankUse(q, tx, account, branch); err != nil {
		var ce *clientError
		if errors.As(err, &ce) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}
