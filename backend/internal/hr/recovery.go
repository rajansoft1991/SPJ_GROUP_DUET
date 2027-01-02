package hr

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// RecoveryCharge is one approved employee shortage or handover difference.
type RecoveryCharge struct {
	Company   uuid.UUID
	Employee  uuid.UUID
	SourceRef string
	Kind      string
	Amount    int64 // paise
	Approved  bool
}

// RecoveryStatement is one employee's shortage account.
type RecoveryStatement struct {
	Opening      int64 `json:"opening"`
	Charged      int64 `json:"charged"`
	Recovered    int64 `json:"recovered"`
	SettledOther int64 `json:"settledOther"`
	Balance      int64 `json:"balance"`
}

// RecordRecoveryCharge stores one charge. The same source reference returns the charge already stored.
// An unapproved charge is kept and is not recovered by payroll.
func RecordRecoveryCharge(ctx context.Context, tx pgx.Tx, in RecoveryCharge) (uuid.UUID, error) {
	in.SourceRef = strings.TrimSpace(in.SourceRef)
	if in.Company == uuid.Nil || in.Employee == uuid.Nil || in.Amount <= 0 || len(in.SourceRef) < 3 {
		return uuid.Nil, errors.New("a recovery charge needs a company, an employee, a source reference and an amount")
	}
	if in.Kind != "shortage" && in.Kind != "handover" {
		return uuid.Nil, errors.New("a recovery charge is a shortage or a handover difference")
	}
	var existing uuid.UUID
	var employee uuid.UUID
	var kind string
	var amount int64
	err := tx.QueryRow(ctx, `SELECT id, employee_id, kind, (amount * 100)::bigint FROM employee_recovery_charges WHERE company_id = $1 AND source_ref = $2`, in.Company, in.SourceRef).
		Scan(&existing, &employee, &kind, &amount)
	if err == nil {
		if employee != in.Employee || kind != in.Kind || amount != in.Amount {
			return uuid.Nil, errors.New("that source reference already belongs to a different recovery charge")
		}
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, err
	}
	var employeeCompany uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT company_id FROM employees WHERE id = $1`, in.Employee).Scan(&employeeCompany); err != nil {
		return uuid.Nil, err
	}
	if employeeCompany != in.Company {
		return uuid.Nil, errors.New("that employee is not in this company")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO employee_recovery_charges (id, company_id, employee_id, source_ref, kind, amount, approved)
		VALUES ($1, $2, $3, $4, $5, $6::numeric, $7)`,
		id, in.Company, in.Employee, in.SourceRef, in.Kind, tax.Money(in.Amount), in.Approved)
	return id, err
}

// ApproveRecoveryCharge marks a stored charge approved so payroll may recover it.
func ApproveRecoveryCharge(ctx context.Context, tx pgx.Tx, company uuid.UUID, sourceRef string) error {
	tag, err := tx.Exec(ctx, `UPDATE employee_recovery_charges SET approved = true WHERE company_id = $1 AND source_ref = $2`, company, strings.TrimSpace(sourceRef))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("that recovery charge was not found")
	}
	return nil
}

// SettleRecoveryOther records a settlement that is not a payroll deduction.
// settlementRef is the identity of this settlement. The same identity returns the first result.
func SettleRecoveryOther(ctx context.Context, tx pgx.Tx, company uuid.UUID, sourceRef, settlementRef string, amount int64) error {
	if amount <= 0 {
		return errors.New("the settlement must be more than zero")
	}
	sourceRef = strings.TrimSpace(sourceRef)
	settlementRef = strings.TrimSpace(settlementRef)
	if len(settlementRef) < 3 {
		return errors.New("the settlement needs its own identity")
	}
	var charge uuid.UUID
	var approved bool
	err := tx.QueryRow(ctx, `SELECT id, approved FROM employee_recovery_charges WHERE company_id = $1 AND source_ref = $2 FOR UPDATE`, company, sourceRef).
		Scan(&charge, &approved)
	if errors.Is(err, pgx.ErrNoRows) {
		return errors.New("that settlement is more than the open approved balance")
	}
	if err != nil {
		return err
	}
	var priorCharge uuid.UUID
	var priorAmount int64
	err = tx.QueryRow(ctx, `SELECT charge_id, (amount * 100)::bigint FROM employee_recovery_settlements WHERE company_id = $1 AND settlement_ref = $2`, company, settlementRef).
		Scan(&priorCharge, &priorAmount)
	if err == nil {
		if priorCharge != charge || priorAmount != amount {
			return errors.New("that settlement identity already belongs to a different recovery settlement")
		}
		return nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if !approved {
		return errors.New("that settlement is more than the open approved balance")
	}
	tag, err := tx.Exec(ctx, `
		UPDATE employee_recovery_charges
		   SET settled_other = settled_other + $3::numeric
		 WHERE id = $1 AND company_id = $2 AND approved
		   AND recovered + settled_other + $3::numeric <= amount`, charge, company, tax.Money(amount))
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("that settlement is more than the open approved balance")
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO employee_recovery_settlements (id, company_id, charge_id, settlement_ref, amount)
		VALUES ($1, $2, $3, $4, $5::numeric)`, id, company, charge, settlementRef, tax.Money(amount))
	return err
}

// RecoveryBalance is the approved amount still open for one employee.
func RecoveryBalance(ctx context.Context, tx pgx.Tx, company, employee uuid.UUID) (int64, error) {
	var balance int64
	err := tx.QueryRow(ctx, `
		SELECT (COALESCE(sum(amount - recovered - settled_other), 0) * 100)::bigint
		  FROM employee_recovery_charges
		 WHERE company_id = $1 AND employee_id = $2 AND approved`, company, employee).Scan(&balance)
	return balance, err
}

// StatementRecovery totals one employee's charges, recoveries and other settlements.
func StatementRecovery(ctx context.Context, tx pgx.Tx, company, employee uuid.UUID) (RecoveryStatement, error) {
	var s RecoveryStatement
	err := tx.QueryRow(ctx, `
		SELECT (COALESCE(sum(amount), 0) * 100)::bigint,
		       (COALESCE(sum(recovered), 0) * 100)::bigint,
		       (COALESCE(sum(settled_other), 0) * 100)::bigint
		  FROM employee_recovery_charges
		 WHERE company_id = $1 AND employee_id = $2 AND approved`, company, employee).
		Scan(&s.Charged, &s.Recovered, &s.SettledOther)
	s.Balance = s.Charged - s.Recovered - s.SettledOther
	return s, err
}

func (h *Handler) recoveryStatement(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	id, ok := urlID(w, r, "employeeID")
	if !ok {
		return
	}
	var out RecoveryStatement
	err := h.tx(q, resRun, authz.View, func(tx pgx.Tx) error {
		var company uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT company_id FROM employees WHERE id = $1`, id).Scan(&company); err != nil {
			return err
		}
		if company != q.company {
			return errNoAccess
		}
		var err error
		out, err = StatementRecovery(q.ctx, tx, q.company, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func openRecovery(ctx context.Context, tx pgx.Tx, company, employee uuid.UUID) (int64, error) {
	return RecoveryBalance(ctx, tx, company, employee)
}

// ApplyRecoveries takes the payslip recovery from the employee's oldest approved charges.
func ApplyRecoveries(ctx context.Context, tx pgx.Tx, company, run uuid.UUID) error {
	rows, err := tx.Query(ctx, `
		SELECT employee_id, (recovery_deduction * 100)::bigint
		  FROM payslips WHERE run_id = $1 AND recovery_deduction > 0`, run)
	if err != nil {
		return err
	}
	type rec struct {
		employee uuid.UUID
		amount   int64
	}
	var list []rec
	for rows.Next() {
		var r rec
		if err := rows.Scan(&r.employee, &r.amount); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, r := range list {
		left := r.amount
		charges, err := tx.Query(ctx, `
			SELECT id, ((amount - recovered - settled_other) * 100)::bigint
			  FROM employee_recovery_charges
			 WHERE company_id = $1 AND employee_id = $2 AND approved AND amount > recovered + settled_other
			 ORDER BY created_at, id
			 FOR UPDATE`, company, r.employee)
		if err != nil {
			return err
		}
		type open struct {
			id  uuid.UUID
			amt int64
		}
		var opens []open
		for charges.Next() {
			var o open
			if err := charges.Scan(&o.id, &o.amt); err != nil {
				charges.Close()
				return err
			}
			opens = append(opens, o)
		}
		charges.Close()
		if err := charges.Err(); err != nil {
			return err
		}
		for _, o := range opens {
			if left == 0 {
				break
			}
			take := o.amt
			if take > left {
				take = left
			}
			if _, err := tx.Exec(ctx, `UPDATE employee_recovery_charges SET recovered = recovered + $2::numeric WHERE id = $1`, o.id, tax.Money(take)); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO payroll_recovery_lines (run_id, charge_id, company_id, employee_id, amount)
				VALUES ($1, $2, $3, $4, $5::numeric)`, run, o.id, company, r.employee, tax.Money(take)); err != nil {
				return err
			}
			left -= take
		}
		if left != 0 {
			return errors.New("the payroll recovery is more than the employee still owes")
		}
	}
	return nil
}

// ReverseRecoveries puts back the recovery an approved payroll run took.
func ReverseRecoveries(ctx context.Context, tx pgx.Tx, run uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT charge_id, (amount * 100)::bigint FROM payroll_recovery_lines WHERE run_id = $1 FOR UPDATE`, run)
	if err != nil {
		return err
	}
	type line struct {
		charge uuid.UUID
		amount int64
	}
	var lines []line
	for rows.Next() {
		var l line
		if err := rows.Scan(&l.charge, &l.amount); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `UPDATE employee_recovery_charges SET recovered = recovered - $2::numeric WHERE id = $1`, l.charge, tax.Money(l.amount)); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `DELETE FROM payroll_recovery_lines WHERE run_id = $1`, run)
	return err
}
