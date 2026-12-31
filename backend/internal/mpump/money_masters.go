package mpump

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// Stage 3 masters of a branch: transaction modes (Sales By MOP), expense heads with particulars, and
// fleet cards (customers' and the business's own). A row that entries use is never deleted: a row left
// out of a saved list is switched off.

var mopKinds = map[string]string{"cash": "Cash", "upi": "UPI", "card": "Card", "fleet": "Fleet card", "account": "Account", "adjustment": "Adjustment", "allocation": "Allocation"}

var mopSources = map[string]string{"credit": "Credit Sale", "fleet_customer": "Fleet Sale Customer", "fleet_own": "Fleet Sale Own Party", "shortage": "DSM Shortage",
	"expense": "Shift Expenses", "payable": "Payment Made", "cash_loading": "Cash Loading"}

// standardMops: the generic modes of the legacy Sales By MOP list; branch-specific cash ledgers (a home
// or office cash, an oil company's cash loading) are added by each branch for itself.
var standardMops = []struct {
	name, kind, source string
	payment            bool
}{
	{"Cash", "cash", "", true}, {"Cash In Coin Received", "cash", "", false}, {"Bank A/C Received", "account", "", true},
	{"PhonePe Received", "upi", "", true}, {"Google Pay", "upi", "", true}, {"Paytm Received", "upi", "", true},
	{"HDFC Card Received", "card", "", false}, {"ICICI Card Received", "card", "", false}, {"M Swipe Card Received", "card", "", false}, {"M Swipe QR Card Received", "upi", "", false},
	{"Credit Sales Party", "allocation", "credit", false}, {"Fleet Sale Customer", "allocation", "fleet_customer", false}, {"Fleet Sale Own Party", "allocation", "fleet_own", false},
	{"DSM Shortage", "allocation", "shortage", false}, {"Pump Expenses", "allocation", "expense", false}, {"Expenses/Payment Payable", "allocation", "payable", false},
	{"Cash Loading", "allocation", "cash_loading", false},
	{"Fueling In DG", "adjustment", "", false}, {"Invoice Rate Difference", "adjustment", "", false}, {"Meter Variance", "adjustment", "", false},
	{"Reliance System Invoice Difference", "adjustment", "", false}, {"Rounding Off", "adjustment", "", false},
}

type mopRow struct {
	ID        string  `json:"id"`
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	Source    *string `json:"source"`
	AccountID *string `json:"accountId"`
	Account   *string `json:"account"`
	Receipt   bool    `json:"receipt"`
	Payment   bool    `json:"payment"`
	Active    *bool   `json:"active"`
}

type expenseRow struct {
	ID         string  `json:"id"`
	Head       string  `json:"head"`
	Particular string  `json:"particular"`
	AccountID  *string `json:"accountId"`
	Account    *string `json:"account"`
	Active     *bool   `json:"active"`
}

type cardRow struct {
	ID         string  `json:"id"`
	CardNo     string  `json:"cardNo"`
	CardName   string  `json:"cardName"`
	Own        bool    `json:"own"`
	CustomerID *string `json:"customerId"`
	Active     *bool   `json:"active"`
}

// moneyMasters answers GET /mpump/money-masters?branch=.
func (h *Handler) moneyMasters(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	out := map[string]any{}
	err = h.txAny(q, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT m.id::text, m.name, m.kind, m.source, m.account_id::text, a.name, m.receipt, m.payment, m.active FROM mpump_mops m
			LEFT JOIN accounts a ON a.id = m.account_id WHERE m.branch_id = $1 ORDER BY m.sort, m.name`, branch)
		if err != nil {
			return err
		}
		mops, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (mopRow, error) {
			var x mopRow
			return x, r.Scan(&x.ID, &x.Name, &x.Kind, &x.Source, &x.AccountID, &x.Account, &x.Receipt, &x.Payment, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT e.id::text, e.head, e.particular, e.account_id::text, a.name, e.active FROM mpump_expense_items e
			LEFT JOIN accounts a ON a.id = e.account_id WHERE e.branch_id = $1 ORDER BY e.head, e.particular`, branch)
		if err != nil {
			return err
		}
		items, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (expenseRow, error) {
			var x expenseRow
			return x, r.Scan(&x.ID, &x.Head, &x.Particular, &x.AccountID, &x.Account, &x.Active)
		})
		if err != nil {
			return err
		}
		rows, err = tx.Query(q.ctx, `SELECT id::text, card_no, card_name, own, customer_id::text, active FROM mpump_fleet_cards WHERE branch_id = $1 ORDER BY own, card_no`, branch)
		if err != nil {
			return err
		}
		cards, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (cardRow, error) {
			var x cardRow
			return x, r.Scan(&x.ID, &x.CardNo, &x.CardName, &x.Own, &x.CustomerID, &x.Active)
		})
		if mops == nil {
			mops = []mopRow{}
		}
		if items == nil {
			items = []expenseRow{}
		}
		if cards == nil {
			cards = []cardRow{}
		}
		if err != nil {
			return err
		}
		out["mops"], out["expenseItems"], out["fleetCards"] = mops, items, cards
		// The accounts a branch may post to: cash and bank for modes, and every other account for the
		// posting accounts and expense heads.
		type account struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			CashBank bool   `json:"cashBank"`
		}
		rows, err = tx.Query(q.ctx, `SELECT id::text, code || ' ' || name, group_code = 'cash_bank' FROM accounts WHERE company_id = $1 AND is_active
			AND (owner_branch_id IS NULL OR owner_branch_id = $2) ORDER BY code`, q.company, branch)
		if err != nil {
			return err
		}
		accounts, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (account, error) {
			var x account
			return x, r.Scan(&x.ID, &x.Name, &x.CashBank)
		})
		if accounts == nil {
			accounts = []account{}
		}
		out["accounts"] = accounts
		posting := map[string]*string{}
		vals := make([]*string, len(postingAccounts))
		dest, cols := []any{}, []string{}
		for i, a := range postingAccounts {
			dest, cols = append(dest, &vals[i]), append(cols, a.col+"::text")
		}
		var customer, cash, bank *string
		dest = append(dest, &customer, &cash, &bank)
		if e := tx.QueryRow(q.ctx, `SELECT `+strings.Join(cols, ", ")+`, customer_id::text, cash_account_id::text, bank_account_id::text FROM mpump_branches WHERE branch_id = $1`, branch).Scan(dest...); e == nil {
			posting["customerId"], posting["cashAccountId"], posting["bankAccountId"] = customer, cash, bank
			for i, a := range postingAccounts {
				posting[a.field] = vals[i]
			}
		}
		labels := []map[string]string{}
		for _, a := range postingAccounts {
			labels = append(labels, map[string]string{"field": a.field, "label": a.label})
		}
		out["postingAccounts"], out["postingLabels"] = posting, labels
		return err
	}, branch)
	if err != nil {
		reply(w, r, err)
		return
	}
	out["mopKinds"], out["mopSources"] = mopKinds, mopSources
	httpx.JSON(w, http.StatusOK, out)
}

func companyAccount(q *req, tx pgx.Tx, id *string) (*uuid.UUID, bool, error) {
	if id == nil || strings.TrimSpace(*id) == "" {
		return nil, true, nil
	}
	a, err := uuid.Parse(*id)
	if err != nil {
		return nil, false, nil
	}
	var ok bool
	err = tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM accounts WHERE id = $1 AND company_id = $2)`, a, q.company).Scan(&ok)
	return &a, ok, err
}

// saveMops answers PUT /mpump/mops?branch=: the branch's transaction modes; a mode left out is switched off.
func (h *Handler) saveMops(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	var in struct {
		Mops []mopRow `json:"mops"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if err != nil || !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you may set up the Moving Pump."})
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		f := fieldErrors{}
		var keep []string
		names := map[string]bool{}
		for i, m := range in.Mops {
			k := func(s string) string { return fmt.Sprintf("mops.%d.%s", i, s) }
			name := strings.TrimSpace(m.Name)
			if n := len(name); n < 1 || n > 60 {
				f[k("name")] = "Give a name of up to 60 characters."
			}
			if names[strings.ToLower(name)] {
				f[k("name")] = "Listed twice."
			}
			names[strings.ToLower(name)] = true
			if _, ok := mopKinds[m.Kind]; !ok {
				f[k("kind")] = "Choose the kind."
			}
			if m.Kind == "allocation" {
				if m.Source == nil || mopSources[*m.Source] == "" {
					f[k("source")] = "Choose the screen an allocation mode is filled from."
				}
			} else {
				m.Source = nil
			}
			if m.Kind == "allocation" || m.Kind == "adjustment" {
				m.Receipt, m.Payment = false, false
			}
			acc, ok, err := companyAccount(q, tx, m.AccountID)
			if err != nil {
				return err
			}
			if !ok {
				f[k("accountId")] = "Choose an account of this company."
			}
			if len(f) > 0 {
				continue
			}
			id := uuid.New()
			if m.ID != "" {
				if id, err = uuid.Parse(m.ID); err != nil {
					f[k("name")] = "Unknown mode."
					continue
				}
			}
			var exists bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_mops WHERE id = $1 AND branch_id = $2)`, id, branch).Scan(&exists); err != nil {
				return err
			}
			var dup bool
			if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM mpump_mops WHERE branch_id = $1 AND lower(name) = lower($2) AND id <> $3)`, branch, name, id).Scan(&dup); err != nil {
				return err
			}
			if dup {
				f[k("name")] = "Another mode of this branch has this name."
				continue
			}
			if exists {
				if _, err := tx.Exec(q.ctx, `UPDATE mpump_mops SET name = $2, kind = $3, source = $4, account_id = $5, receipt = $6, payment = $7, active = $8, sort = $9, updated_by = $10, updated_at = now()
					WHERE id = $1`, id, name, m.Kind, m.Source, acc, m.Receipt, m.Payment, on(m.Active), i, q.p.UserID); err != nil {
					return err
				}
			} else if _, err := tx.Exec(q.ctx, `INSERT INTO mpump_mops (id, company_id, branch_id, name, kind, source, account_id, receipt, payment, active, sort, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`, id, q.company, branch, name, m.Kind, m.Source, acc, m.Receipt, m.Payment, on(m.Active), i, q.p.UserID); err != nil {
				return err
			}
			keep = append(keep, id.String())
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_mops SET active = false WHERE branch_id = $1 AND NOT (id::text = ANY ($2))`, branch, keep); err != nil {
			return err
		}
		q.audit(tx, "mops_saved", "mpump_branch", branch.String(), map[string]any{"mops": len(in.Mops)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// addStandardMops answers POST /mpump/mops/standard?branch=: adds the standard modes the branch lacks.
// Bank A/C Received takes the branch's bank account when it has one.
func (h *Handler) addStandardMops(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	q := begin(r)
	if err != nil || !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you may set up the Moving Pump."})
		return
	}
	added := 0
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		var bank, cash *uuid.UUID
		_ = tx.QueryRow(q.ctx, `SELECT bank_account_id, cash_account_id FROM mpump_branches WHERE branch_id = $1`, branch).Scan(&bank, &cash)
		var sort int
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(max(sort), 0) + 1 FROM mpump_mops WHERE branch_id = $1`, branch).Scan(&sort); err != nil {
			return err
		}
		for _, m := range standardMops {
			var acc *uuid.UUID
			switch m.kind {
			case "account":
				acc = bank
			case "cash":
				acc = cash
			}
			var src *string
			if m.source != "" {
				s := m.source
				src = &s
			}
			receipt := m.kind != "allocation" && m.kind != "adjustment"
			tag, err := tx.Exec(q.ctx, `INSERT INTO mpump_mops (company_id, branch_id, name, kind, source, account_id, receipt, payment, sort, updated_by)
				SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10 WHERE NOT EXISTS (SELECT 1 FROM mpump_mops WHERE branch_id = $2 AND lower(name) = lower($3))`,
				q.company, branch, m.name, m.kind, src, acc, receipt, m.payment, sort, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() > 0 {
				added++
				sort++
			}
		}
		q.audit(tx, "mops_standard_added", "mpump_branch", branch.String(), map[string]any{"added": added})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]int{"added": added})
}

// saveExpenseItems answers PUT /mpump/expense-items?branch=: expense heads and their particulars.
func (h *Handler) saveExpenseItems(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	var in struct {
		Items []expenseRow `json:"items"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if err != nil || !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you may set up the Moving Pump."})
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		f := fieldErrors{}
		var keep []string
		seen := map[string]bool{}
		for i, x := range in.Items {
			k := func(s string) string { return fmt.Sprintf("items.%d.%s", i, s) }
			head, part := strings.TrimSpace(x.Head), strings.TrimSpace(x.Particular)
			if n := len(head); n < 1 || n > 60 {
				f[k("head")] = "Give the expense head, up to 60 characters."
			}
			if n := len(part); n < 1 || n > 80 {
				f[k("particular")] = "Give the particular, up to 80 characters."
			}
			key := strings.ToLower(head + "/" + part)
			if seen[key] {
				f[k("particular")] = "Listed twice under this head."
			}
			seen[key] = true
			acc, ok, err := companyAccount(q, tx, x.AccountID)
			if err != nil {
				return err
			}
			if !ok {
				f[k("accountId")] = "Choose an account of this company."
			}
			if len(f) > 0 {
				continue
			}
			var id uuid.UUID
			if err := tx.QueryRow(q.ctx, `INSERT INTO mpump_expense_items (company_id, branch_id, head, particular, account_id, active) VALUES ($1, $2, $3, $4, $5, $6)
				ON CONFLICT (branch_id, lower(head), lower(particular)) DO UPDATE SET account_id = $5, active = $6 RETURNING id`, q.company, branch, head, part, acc, on(x.Active)).Scan(&id); err != nil {
				return err
			}
			keep = append(keep, id.String())
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_expense_items SET active = false WHERE branch_id = $1 AND NOT (id::text = ANY ($2))`, branch, keep); err != nil {
			return err
		}
		q.audit(tx, "expense_items_saved", "mpump_branch", branch.String(), map[string]any{"items": len(in.Items)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// saveFleetCards answers PUT /mpump/fleet-cards?branch=: customers' cards and the business's own cards.
func (h *Handler) saveFleetCards(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	var in struct {
		Cards []cardRow `json:"cards"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if err != nil || !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, fieldErrors{"branch": "Choose a branch where you may set up the Moving Pump."})
		return
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		f := fieldErrors{}
		var keep []string
		seen := map[string]bool{}
		for i, c := range in.Cards {
			k := func(s string) string { return fmt.Sprintf("cards.%d.%s", i, s) }
			no, name := strings.ToUpper(strings.TrimSpace(c.CardNo)), strings.TrimSpace(c.CardName)
			if n := len(no); n < 1 || n > 20 {
				f[k("cardNo")] = "Give the card number, up to 20 characters."
			}
			if n := len(name); n < 1 || n > 50 {
				f[k("cardName")] = "Give the name on the card, up to 50 characters."
			}
			if seen[no] {
				f[k("cardNo")] = "Listed twice."
			}
			seen[no] = true
			var cust *uuid.UUID
			if c.CustomerID != nil && *c.CustomerID != "" {
				id, err := uuid.Parse(*c.CustomerID)
				ok := false
				if err == nil {
					if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM customers WHERE id = $1 AND company_id = $2)`, id, q.company).Scan(&ok); err != nil {
						return err
					}
				}
				if !ok {
					f[k("customerId")] = "Choose a customer of this company."
				}
				cust = &id
			}
			if len(f) > 0 {
				continue
			}
			var id uuid.UUID
			if err := tx.QueryRow(q.ctx, `INSERT INTO mpump_fleet_cards (company_id, branch_id, card_no, card_name, own, customer_id, active) VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (branch_id, upper(card_no)) DO UPDATE SET card_name = $4, own = $5, customer_id = $6, active = $7 RETURNING id`, q.company, branch, no, name, c.Own, cust, on(c.Active)).Scan(&id); err != nil {
				return err
			}
			keep = append(keep, id.String())
		}
		if len(f) > 0 {
			return f
		}
		if _, err := tx.Exec(q.ctx, `UPDATE mpump_fleet_cards SET active = false WHERE branch_id = $1 AND NOT (id::text = ANY ($2))`, branch, keep); err != nil {
			return err
		}
		q.audit(tx, "fleet_cards_saved", "mpump_branch", branch.String(), map[string]any{"cards": len(in.Cards)})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// on reads a saved row's switch: a row given is on unless it says otherwise.
func on(b *bool) bool { return b == nil || *b }
