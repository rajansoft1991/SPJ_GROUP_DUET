package mpump

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// Moving Pump posting, by the six rules Rajan approved on 31 Dec 2026:
//  1. A Net Sale is invoiced at its billed quantity and billed rate; the unit's stock leaves by the actual
//     litres (the litres apart from the invoice as a stock adjustment at cost), and the actual less billed
//     amount moves between Sales and the Invoice Rate Difference account, so Sales stands at the actual.
//  2. A tanker shortage or excess is a stock adjustment at cost: shortage to the shortage (expense)
//     account, excess to the excess (income) account; no person is charged by it.
//  3. A test returned to the unit moves no stock; a flush leaves at cost to the flush (Pump Expenses) account.
//  4. Net Loading as at the Fixed Pump: the oil company credits it the next day less 0.10% TDS, through
//     the fleet card clearing account.
//  5. One shift a day (the branch default).
//  6. The Net Sale is the sale; Sales By MOP and the fleet vouchers only show how its money came in and
//     never make a second sale.
// The vouchers post at shift close (stage 4) through the shared invoice, stock and journal engines; the
// preview here lists them so a shift can be checked before it closes.

var postingAccounts = []struct{ col, field, label string }{
	{"fleet_account_id", "fleetAccountId", "Fleet card clearing"}, {"own_card_account_id", "ownCardAccountId", "Own fleet cards"},
	{"rate_diff_account_id", "rateDiffAccountId", "Invoice Rate Difference"}, {"shortage_account_id", "shortageAccountId", "Tanker shortage (expense)"},
	{"excess_account_id", "excessAccountId", "Tanker excess (income)"}, {"flush_account_id", "flushAccountId", "Pump Expenses (flush)"},
	{"tds_account_id", "tdsAccountId", "TDS receivable (Net Loading)"},
}

// saveAccounts answers PUT /mpump/branches/{branchID}/accounts: the branch's posting accounts, its
// summary party and its cash and bank accounts; a field left out keeps its value.
func (h *Handler) saveAccounts(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(chi.URLParam(r, "branchID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	in := map[string]*string{}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_branches WHERE branch_id = $1)`, branch).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return problem(http.StatusConflict, "branch_not_set", "Save the branch's Moving Pump settings first.")
		}
		f := fieldErrors{}
		set := map[string]*uuid.UUID{}
		for _, a := range postingAccounts {
			v, given := in[a.field]
			if !given {
				continue
			}
			id, ok, err := companyAccount(q, tx, v)
			if err != nil {
				return err
			}
			if !ok {
				f[a.field] = "Choose an account of this company for " + a.label + "."
				continue
			}
			set[a.col] = id
		}
		if len(f) > 0 {
			return f
		}
		for _, a := range []struct{ col, field, label string }{{"cash_account_id", "cashAccountId", "cash"}, {"bank_account_id", "bankAccountId", "bank"}} {
			if v, given := in[a.field]; given {
				id, ok, err := companyAccount(q, tx, v)
				if err != nil {
					return err
				}
				if !ok {
					f[a.field] = "Choose an account of this company for " + a.label + "."
				}
				set[a.col] = id
			}
		}
		if v, given := in["customerId"]; given && v != nil && *v != "" {
			id, err := uuid.Parse(*v)
			ok := false
			if err == nil {
				if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2 AND is_active)`, id, q.company).Scan(&ok); err != nil {
					return err
				}
			}
			if !ok {
				f["customerId"] = "Choose the summary party, a customer of this company."
			}
			set["customer_id"] = &id
		}
		if len(f) > 0 {
			return f
		}
		for col, id := range set {
			if _, err := tx.Exec(q.ctx, `UPDATE mpump_branches SET `+col+` = $2, updated_by = $3, updated_at = now() WHERE branch_id = $1`, branch, id, q.p.UserID); err != nil {
				return err
			}
		}
		q.audit(tx, "accounts_set", "branch", branch.String(), map[string]any{"accounts": set})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type postLine struct {
	Account   string `json:"account"`
	Debit     string `json:"debit,omitempty"`
	Credit    string `json:"credit,omitempty"`
	Narration string `json:"narration"`
}

type voucher struct {
	Kind    string     `json:"kind"`
	What    string     `json:"what"`
	Qty     string     `json:"qty,omitempty"`
	Amount  string     `json:"amount"`
	Lines   []postLine `json:"lines"`
	Missing []string   `json:"missing"`
}

// postingPreview answers GET /mpump/shifts/{shiftID}/posting-preview: the vouchers the shift posts at
// its close, with any account the branch must still set. Nothing is posted here.
func (h *Handler) postingPreview(w http.ResponseWriter, r *http.Request) {
	shift, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	q := begin(r)
	var p *plan
	err = h.tx(q, ResShift, authz.View, func(tx pgx.Tx) error {
		branch, _, _, _, err := shiftOf(q, tx, shift, authz.View, false)
		if err != nil {
			return err
		}
		p, err = buildPlan(q, tx, shift, branch)
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	if p.missing == nil {
		p.missing = []string{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"vouchers": p.view(), "missing": p.missing, "unaccounted": tax.FormatFixed(p.summary, tax.ScaleMoney),
		"rules": "Approved by Rajan on 31 Dec 2026"})
}
