package pump

import (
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

// Declared totals (Shift Details in Correction Mode). The old ERP let a corrector type the shift's
// Nozzle Sale, Cash Loading, Dues Receipt and Payment Made. Duet keeps the calculated figures as the
// truth and lets a person who may approve shifts record a declared figure with a reason (the figure
// the shift's paper or the oil company's statement shows); every change is audited with the value it
// replaced, and the shift closes only once each declared figure meets the calculated one, so a typed
// total never posts. Collection and Grand Total are always calculated.

var declaredFields = map[string]string{"nozzle_sale": "Nozzle Sale", "cash_loading": "Cash Loading", "dues_receipt": "Dues Receipt", "payment_made": "Payment Made"}

type declaredTotal struct {
	Field      string    `json:"field"`
	Label      string    `json:"label"`
	Amount     string    `json:"amount"`
	Calculated string    `json:"calculated"`
	Difference string    `json:"difference"` // declared less calculated
	Reason     string    `json:"reason"`
	SetBy      string    `json:"setBy"`
	SetAt      time.Time `json:"setAt"`
}

func loadDeclared(q *req, tx pgx.Tx, id uuid.UUID) ([]declaredTotal, error) {
	rows, err := tx.Query(q.ctx, `SELECT d.field, d.amount::text, d.reason, u.full_name, d.set_at FROM pump_shift_declared d JOIN users u ON u.id = d.set_by
		WHERE d.shift_id = $1 ORDER BY array_position(ARRAY['nozzle_sale', 'cash_loading', 'dues_receipt', 'payment_made'], d.field)`, id)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (declaredTotal, error) {
		var x declaredTotal
		err := r.Scan(&x.Field, &x.Amount, &x.Reason, &x.SetBy, &x.SetAt)
		x.Label = declaredFields[x.Field]
		return x, err
	})
	if out == nil {
		out = []declaredTotal{}
	}
	return out, err
}

// fillDeclared adds the calculated figures to the declared ones and answers a problem for each that
// differs.
func fillDeclared(v *shiftView) []string {
	t := shiftTotals(*v)
	calc := map[string]int64{"nozzle_sale": t.nozzle, "cash_loading": t.loading, "dues_receipt": t.dues, "payment_made": t.paid}
	var problems []string
	for i, d := range v.Declared {
		a, _ := tax.ParseFixed(d.Amount, tax.ScaleMoney)
		c := calc[d.Field]
		v.Declared[i].Calculated, v.Declared[i].Difference = tax.Money(c), signedMoney(a-c)
		if a != c {
			problems = append(problems, fmt.Sprintf("%s is declared ₹%s but the shift's entries give ₹%s; correct the entries or the declared figure.", d.Label, tax.Money(a), tax.Money(c)))
		}
	}
	return problems
}

func signedMoney(n int64) string {
	if n < 0 {
		return "-" + tax.Money(-n)
	}
	return tax.Money(n)
}

// saveDeclared answers PUT /pump/shifts/{shiftID}/declared: the declared totals. A field given with
// an empty amount drops its declared figure.
func (h *Handler) saveDeclared(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Version *int `json:"version"` // the shift's version the form was read at: a stale form is refused
		Totals  []struct {
			Field  string  `json:"field"`
			Amount tax.Dec `json:"amount"`
			Reason string  `json:"reason"`
		} `json:"totals"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var out shiftView
	err = h.tx(q, ResShift, authz.Approve, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, true)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Approve, v.BranchID) {
			return errNoAccess
		}
		if err := versionCheck(in.Version, v.Version); err != nil {
			return err
		}
		if !v.editable() {
			return problem(http.StatusConflict, "shift_closed", "This shift is closed; reopen it for correction first.")
		}
		f := fieldErrors{}
		for i, x := range in.Totals {
			key := fmt.Sprintf("totals.%d", i)
			if _, ok := declaredFields[x.Field]; !ok {
				f[key] = "Choose Nozzle Sale, Cash Loading, Dues Receipt or Payment Made."
				continue
			}
			var prev *string
			if err := tx.QueryRow(q.ctx, `SELECT amount::text FROM pump_shift_declared WHERE shift_id = $1 AND field = $2`, id, x.Field).Scan(&prev); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if strings.TrimSpace(string(x.Amount)) == "" {
				if _, err := tx.Exec(q.ctx, `DELETE FROM pump_shift_declared WHERE shift_id = $1 AND field = $2`, id, x.Field); err != nil {
					return err
				}
				if prev != nil {
					q.audit(tx, "declared_total_dropped", "pump_shift", id.String(), map[string]any{"field": x.Field, "previous": *prev})
				}
				continue
			}
			a, err := tax.ParseFixed(strings.TrimSpace(string(x.Amount)), tax.ScaleMoney)
			reason := strings.TrimSpace(x.Reason)
			if err != nil || a < 0 {
				f[key] = "Give the declared amount in rupees and paise."
				continue
			}
			if n := len([]rune(reason)); n < 3 || n > 250 {
				f[key] = "Say why the figure is declared, in 3 to 250 characters."
				continue
			}
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_shift_declared (company_id, shift_id, field, amount, reason, set_by) VALUES ($1, $2, $3, $4::numeric / 100, $5, $6)
				ON CONFLICT (shift_id, field) DO UPDATE SET amount = EXCLUDED.amount, reason = EXCLUDED.reason, set_by = EXCLUDED.set_by, set_at = now()`,
				q.company, id, x.Field, a, reason, q.p.UserID); err != nil {
				return err
			}
			t := shiftTotals(v)
			calc := map[string]int64{"nozzle_sale": t.nozzle, "cash_loading": t.loading, "dues_receipt": t.dues, "payment_made": t.paid}[x.Field]
			q.audit(tx, "declared_total_set", "pump_shift", id.String(), map[string]any{"field": x.Field, "amount": tax.Money(a), "previous": prev,
				"calculated": tax.Money(calc), "reason": reason, "round": v.Round})
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		out, _, err = loadShift(q, tx, id, false)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
