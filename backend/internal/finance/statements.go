package finance

import (
	"bytes"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// The statements are read straight from the ledger. A closed year's profit sits in Reserves and
// surplus; the balance sheet carries the profit since the last closed year as one line under capital.

type stmtAccount struct {
	ID     uuid.UUID `json:"id"`
	Code   string    `json:"code"`
	Name   string    `json:"name"`
	Debit  string    `json:"debit,omitempty"`  // trial balance
	Credit string    `json:"credit,omitempty"` // trial balance
	Amount string    `json:"amount,omitempty"` // profit and loss, balance sheet: in the section's own direction
}

type stmtGroup struct {
	Code     string        `json:"code"`
	Name     string        `json:"name"`
	Nature   string        `json:"nature"`
	Debit    string        `json:"debit,omitempty"`
	Credit   string        `json:"credit,omitempty"`
	Total    string        `json:"total,omitempty"`
	Accounts []stmtAccount `json:"accounts"`
	total    int64
}

type stmtQuery struct {
	from   *time.Time // nil: from the beginning
	to     time.Time
	branch *uuid.UUID
}

// readQuery reads the period of a statement: the trial balance and balance sheet are as of a date,
// the profit and loss covers from-to (by default the financial year so far).
func (h *Handler) readQuery(q *req, r *http.Request, period bool) (stmtQuery, map[string]string, error) {
	bad := map[string]string{}
	branch, err := h.branchFilter(q)
	if err = noteBadBranch(bad, err); err != nil {
		return stmtQuery{}, bad, err
	}
	s := stmtQuery{branch: branch}
	if !period {
		s.to = dateParam(r, "asOf", tax.Today(), bad)
		return s, bad, nil
	}
	s.to = dateParam(r, "to", tax.Today(), bad)
	start, err := h.fyStart(q, s.to)
	if err != nil {
		return s, bad, err
	}
	from := dateParam(r, "from", start, bad)
	if from.After(s.to) {
		bad["from"] = "The start comes after the end."
	}
	s.from = &from
	return s, bad, nil
}

// grouped arranges accounts by group, in the chart's order, keeping the groups wanted. amount gives
// each account's figure; accounts at zero are left out.
func grouped(list []account, want func(ledger.Group) bool, amount func(*account) int64) []stmtGroup {
	out := []stmtGroup{}
	for _, g := range ledger.Groups {
		if !want(g) {
			continue
		}
		sg := stmtGroup{Code: g.Code, Name: g.Name, Nature: g.Nature, Accounts: []stmtAccount{}}
		for i := range list {
			a := &list[i]
			if a.Group != g.Code {
				continue
			}
			v := amount(a)
			if v == 0 {
				continue
			}
			sg.total += v
			sg.Accounts = append(sg.Accounts, stmtAccount{ID: a.ID, Code: a.Code, Name: a.Name, Amount: tax.Money(v)})
		}
		if len(sg.Accounts) > 0 {
			sg.Total = tax.Money(sg.total)
			out = append(out, sg)
		}
	}
	return out
}

func credit(a *account) int64 { return a.cr - a.dr }
func debit(a *account) int64  { return a.dr - a.cr }

type trialBalance struct {
	AsOf     string      `json:"asOf"`
	Groups   []stmtGroup `json:"groups"`
	Debit    string      `json:"debit"`
	Credit   string      `json:"credit"`
	Balanced bool        `json:"balanced"`
}

func buildTrialBalance(list []account, asOf time.Time) trialBalance {
	tb := trialBalance{AsOf: asOf.Format(tax.DateLayout), Groups: []stmtGroup{}}
	var drT, crT int64
	for _, g := range ledger.Groups {
		sg := stmtGroup{Code: g.Code, Name: g.Name, Nature: g.Nature, Accounts: []stmtAccount{}}
		var gd, gc int64
		for i := range list {
			a := &list[i]
			if a.Group != g.Code || a.net() == 0 {
				continue
			}
			d, c := split(a.net())
			if n := a.net(); n > 0 {
				gd += n
			} else {
				gc -= n
			}
			sg.Accounts = append(sg.Accounts, stmtAccount{ID: a.ID, Code: a.Code, Name: a.Name, Debit: d, Credit: c})
		}
		if len(sg.Accounts) > 0 {
			sg.Debit, sg.Credit = tax.Money(gd), tax.Money(gc)
			tb.Groups = append(tb.Groups, sg)
			drT += gd
			crT += gc
		}
	}
	tb.Debit, tb.Credit, tb.Balanced = tax.Money(drT), tax.Money(crT), drT == crT
	return tb
}

type profitLoss struct {
	From        string      `json:"from"`
	To          string      `json:"to"`
	Revenue     []stmtGroup `json:"revenue"`     // revenue from operations
	CostOfSales []stmtGroup `json:"costOfSales"` // cost of sales
	GrossProfit string      `json:"grossProfit"` // negative: a gross loss
	OtherIncome []stmtGroup `json:"otherIncome"` // other income
	Expenses    []stmtGroup `json:"expenses"`    // operating expenses
	NetProfit   string      `json:"netProfit"`   // negative: a net loss
	TotalIncome string      `json:"totalIncome"` // revenue and other income
	TotalCosts  string      `json:"totalCosts"`  // cost of sales and operating expenses
}

func sum(gs []stmtGroup) int64 {
	var t int64
	for _, g := range gs {
		t += g.total
	}
	return t
}

func groupIs(codes ...string) func(ledger.Group) bool {
	return func(g ledger.Group) bool {
		for _, c := range codes {
			if g.Code == c {
				return true
			}
		}
		return false
	}
}

func buildProfitLoss(list []account, from, to time.Time) profitLoss {
	p := profitLoss{From: from.Format(tax.DateLayout), To: to.Format(tax.DateLayout)}
	p.Revenue = grouped(list, groupIs("sales"), credit)
	p.CostOfSales = grouped(list, groupIs("direct_expenses"), debit)
	p.OtherIncome = grouped(list, groupIs("other_income"), credit)
	p.Expenses = grouped(list, groupIs("indirect_expenses"), debit)
	gross := sum(p.Revenue) - sum(p.CostOfSales)
	net := gross + sum(p.OtherIncome) - sum(p.Expenses)
	p.GrossProfit, p.NetProfit = tax.Money(gross), tax.Money(net)
	p.TotalIncome = tax.Money(sum(p.Revenue) + sum(p.OtherIncome))
	p.TotalCosts = tax.Money(sum(p.CostOfSales) + sum(p.Expenses))
	return p
}

type balanceSheet struct {
	AsOf             string      `json:"asOf"`
	Assets           []stmtGroup `json:"assets"`
	Equity           []stmtGroup `json:"equity"`
	Liabilities      []stmtGroup `json:"liabilities"`
	ProfitToDate     string      `json:"profitToDate"` // income less expenses of every period to date
	TotalAssets      string      `json:"totalAssets"`
	TotalEquity      string      `json:"totalEquity"` // capital and reserves, and the profit to date
	TotalLiabilities string      `json:"totalLiabilities"`
	TotalEquityLiab  string      `json:"totalEquityAndLiabilities"`
	Balanced         bool        `json:"balanced"`
}

func nature(n string) func(ledger.Group) bool {
	return func(g ledger.Group) bool { return g.Nature == n }
}

func buildBalanceSheet(list []account, asOf time.Time) balanceSheet {
	b := balanceSheet{AsOf: asOf.Format(tax.DateLayout)}
	b.Assets = grouped(list, nature("asset"), debit)
	b.Equity = grouped(list, nature("equity"), credit)
	b.Liabilities = grouped(list, nature("liability"), credit)
	var profit int64
	for i := range list {
		switch list[i].Nature {
		case "income":
			profit += credit(&list[i])
		case "expense":
			profit -= debit(&list[i])
		}
	}
	assets, equity, liab := sum(b.Assets), sum(b.Equity)+profit, sum(b.Liabilities)
	b.ProfitToDate, b.TotalAssets, b.TotalEquity, b.TotalLiabilities = tax.Money(profit), tax.Money(assets), tax.Money(equity), tax.Money(liab)
	b.TotalEquityLiab, b.Balanced = tax.Money(equity+liab), assets == equity+liab
	return b
}

// statement reads what a statement needs inside a transaction limited to the caller's branches.
func (h *Handler) statement(q *req, a authz.Action, s stmtQuery) ([]account, error) {
	var list []account
	err := h.tx(q, resStatements, a, func(tx pgx.Tx) (err error) {
		list, err = loadAccounts(q, tx, s.from, s.to, s.branch)
		return err
	})
	return list, err
}

func (h *Handler) sendStatement(w http.ResponseWriter, r *http.Request, period bool, build func([]account, stmtQuery) any) {
	q := begin(r)
	s, bad, err := h.readQuery(q, r, period)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	list, err := h.statement(q, authz.View, s)
	if err != nil {
		fail(w, r, err)
		return
	}
	branches, err := h.visibleBranches(q, resStatements, authz.View)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"statement": build(list, s), "branches": branches, "branch": s.branch, "today": tax.Today().Format(tax.DateLayout),
		"can": map[string]bool{"download": anywhere(q.scope, resStatements, authz.Download), "print": anywhere(q.scope, resStatements, authz.Print),
			"ledger": anywhere(q.scope, resAccount, authz.Read)},
	})
}

func (h *Handler) trialBalance(w http.ResponseWriter, r *http.Request) {
	h.sendStatement(w, r, false, func(l []account, s stmtQuery) any { return buildTrialBalance(l, s.to) })
}

func (h *Handler) profitLoss(w http.ResponseWriter, r *http.Request) {
	h.sendStatement(w, r, true, func(l []account, s stmtQuery) any { return buildProfitLoss(l, *s.from, s.to) })
}

func (h *Handler) balanceSheet(w http.ResponseWriter, r *http.Request) {
	h.sendStatement(w, r, false, func(l []account, s stmtQuery) any { return buildBalanceSheet(l, s.to) })
}

var statementNames = map[string]string{"trial-balance": "Trial balance", "profit-loss": "Profit and loss", "balance-sheet": "Balance sheet"}

func (h *Handler) exportStatement(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "statement")
	title, ok := statementNames[kind]
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	q := begin(r)
	s, bad, err := h.readQuery(q, r, kind == "profit-loss")
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
		return
	}
	var buf bytes.Buffer
	buf.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := tax.NewCSVWriter(&buf)
	period := "As of " + s.to.Format(tax.DateLayout)
	if s.from != nil {
		period = "From " + s.from.Format(tax.DateLayout) + " to " + s.to.Format(tax.DateLayout)
	}
	branchName := "All branches"
	err = h.tx(q, resStatements, authz.Download, func(tx pgx.Tx) error {
		list, err := loadAccounts(q, tx, s.from, s.to, s.branch)
		if err != nil {
			return err
		}
		if s.branch != nil {
			_ = tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, *s.branch).Scan(&branchName)
		}
		_ = cw.Write([]string{title, period, branchName})
		writeGroups := func(section string, gs []stmtGroup) {
			for _, g := range gs {
				for _, a := range g.Accounts {
					_ = cw.Write([]string{section, g.Name, tax.SafeCell(a.Code), tax.SafeCell(a.Name), a.Amount})
				}
				_ = cw.Write([]string{section, g.Name, "", "Total " + g.Name, g.Total})
			}
		}
		switch kind {
		case "trial-balance":
			tb := buildTrialBalance(list, s.to)
			_ = cw.Write([]string{"Group", "Code", "Account", "Debit", "Credit"})
			for _, g := range tb.Groups {
				for _, a := range g.Accounts {
					_ = cw.Write([]string{g.Name, tax.SafeCell(a.Code), tax.SafeCell(a.Name), a.Debit, a.Credit})
				}
			}
			_ = cw.Write([]string{"", "", "Total", tb.Debit, tb.Credit})
		case "profit-loss":
			p := buildProfitLoss(list, *s.from, s.to)
			_ = cw.Write([]string{"Section", "Group", "Code", "Account", "Amount"})
			writeGroups("Income", p.Revenue)
			writeGroups("Cost of sales", p.CostOfSales)
			_ = cw.Write([]string{"", "", "", "Gross profit", p.GrossProfit})
			writeGroups("Income", p.OtherIncome)
			writeGroups("Expenses", p.Expenses)
			_ = cw.Write([]string{"", "", "", "Net profit", p.NetProfit})
		case "balance-sheet":
			b := buildBalanceSheet(list, s.to)
			_ = cw.Write([]string{"Section", "Group", "Code", "Account", "Amount"})
			writeGroups("Assets", b.Assets)
			_ = cw.Write([]string{"", "", "", "Total assets", b.TotalAssets})
			writeGroups("Equity", b.Equity)
			_ = cw.Write([]string{"Equity", "Capital and reserves", "", "Profit and loss to date", b.ProfitToDate})
			writeGroups("Liabilities", b.Liabilities)
			_ = cw.Write([]string{"", "", "", "Total equity and liabilities", b.TotalEquityLiab})
		}
		q.audit(tx, "finance.statement_exported", "statement", "", map[string]any{"statement": title, "period": period, "branch": branchName})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	cw.Flush()
	sendCSV(w, fmt.Sprintf("%s-%s.csv", kind, s.to.Format("20060102")), buf.Bytes())
}
