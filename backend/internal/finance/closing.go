package finance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Year-end closing posts, for each branch, an entry dated the last day of the financial year that
// moves every income and expense account's balance for the year to Reserves and surplus, and then
// locks the year: nothing dated in it can be posted or cancelled until it is reopened. Years close
// in order, only once they have ended and have no drafts left. Only the latest closed year can be
// reopened; that reverses its closing entries and lifts the lock.

const resPeriod = "finance.period"

type fiscalYear struct {
	FY        string     `json:"fiscalYear"` // as numbers carry it: 2526
	Label     string     `json:"label"`      // 2025-26
	Start     string     `json:"start"`
	End       string     `json:"end"`
	Status    string     `json:"status"` // open | closed
	ClosingID *uuid.UUID `json:"closingId"`
	Profit    *string    `json:"profit"`
	ClosedBy  *string    `json:"closedBy"`
	ClosedAt  *time.Time `json:"closedAt"`
	Entries   int        `json:"entries"`
	start     time.Time
	end       time.Time
}

type closingEvent struct {
	ID           uuid.UUID  `json:"id"`
	FY           string     `json:"fiscalYear"`
	Label        string     `json:"label"`
	Profit       string     `json:"profit"`
	ClosedBy     string     `json:"closedBy"`
	ClosedAt     time.Time  `json:"closedAt"`
	ReopenedBy   *string    `json:"reopenedBy"`
	ReopenedAt   *time.Time `json:"reopenedAt"`
	ReopenReason *string    `json:"reopenReason"`
}

type closingDraft struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Count  int    `json:"count"`
	Path   string `json:"path"` // where the list of them opens
	Filter string `json:"filter"`
}

type branchResult struct {
	Branch string `json:"branch"`
	Profit string `json:"profit"`
}

// yearBounds gives the first and last day of the financial year starting in startYear.
func yearBounds(startYear, startMonth int) (time.Time, time.Time) {
	s := time.Date(startYear, time.Month(startMonth), 1, 0, 0, 0, 0, time.UTC)
	return s, s.AddDate(1, 0, -1)
}

// closingYears lists the financial years this company has started, latest first.
// A year that was never started is not closed. startMonth is kept for the caller.
func closingYears(q *req, tx pgx.Tx, startMonth int) ([]fiscalYear, error) {
	_ = startMonth
	rows, err := tx.Query(q.ctx, `SELECT fiscal_year, start_date, end_date FROM company_financial_years ORDER BY start_date DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []fiscalYear
	for rows.Next() {
		var y fiscalYear
		if err := rows.Scan(&y.FY, &y.start, &y.end); err != nil {
			return nil, err
		}
		y.Label = ledger.FYLabel(y.start)
		y.Start = y.start.Format(tax.DateLayout)
		y.End = y.end.Format(tax.DateLayout)
		y.Status = "open"
		out = append(out, y)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	rows, err = tx.Query(q.ctx, `
		SELECT f.id, f.fiscal_year, f.profit::text, u.full_name, f.closed_at FROM fiscal_closings f JOIN users u ON u.id = f.closed_by
		 WHERE f.reopened_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	closed := map[string]fiscalYear{}
	for rows.Next() {
		var c fiscalYear
		var id uuid.UUID
		var profit, by string
		var at time.Time
		if err := rows.Scan(&id, &c.FY, &profit, &by, &at); err != nil {
			return nil, err
		}
		c.ClosingID, c.Profit, c.ClosedBy, c.ClosedAt = &id, &profit, &by, &at
		closed[c.FY] = c
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	for i := range out {
		if c, ok := closed[out[i].FY]; ok {
			out[i].Status, out[i].ClosingID, out[i].Profit, out[i].ClosedBy, out[i].ClosedAt = "closed", c.ClosingID, c.Profit, c.ClosedBy, c.ClosedAt
		}
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM journal_entries WHERE status <> 'draft' AND deleted_at IS NULL
			AND source <> $3 AND entry_date BETWEEN $1 AND $2`, out[i].start, out[i].end, ledger.SourceClosing).Scan(&out[i].Entries); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// nextToClose is the year that may be closed next: the one after the latest closed year or, when
// none is closed, the earliest year with entries. Nil when that year has not ended.
func nextToClose(years []fiscalYear, today time.Time) *fiscalYear {
	var next *fiscalYear
	for i := len(years) - 1; i >= 0; i-- { // earliest first
		y := &years[i]
		if y.Status == "closed" {
			next = nil
			continue
		}
		if next == nil {
			next = y
		}
	}
	if next == nil || !next.end.Before(today) {
		return nil
	}
	return next
}

// closingDrafts counts the drafts dated in a year, which must be approved or deleted first.
func closingDrafts(q *req, tx pgx.Tx, start, end time.Time) ([]closingDraft, error) {
	checks := []struct {
		kind, label, path, sql string
	}{
		{"sales.invoice", "Sales invoices", "sales/invoices", `SELECT count(*) FROM sales_invoices WHERE status = 'draft' AND deleted_at IS NULL AND invoice_date BETWEEN $1 AND $2`},
		{"purchase.bill", "Purchase bills", "purchase/bills", `SELECT count(*) FROM purchase_bills WHERE status = 'draft' AND deleted_at IS NULL AND bill_date BETWEEN $1 AND $2`},
		{"inventory.stock_adjustment", "Stock adjustments", "inventory/adjustments", `SELECT count(*) FROM stock_docs WHERE kind = 'adjustment' AND status = 'draft' AND deleted_at IS NULL AND doc_date BETWEEN $1 AND $2`},
		{"inventory.stock_transfer", "Stock transfers", "inventory/transfers", `SELECT count(*) FROM stock_docs WHERE kind = 'transfer' AND status = 'draft' AND deleted_at IS NULL AND doc_date BETWEEN $1 AND $2`},
		{"finance.journal", "Journal vouchers", "finance/journals", `SELECT count(*) FROM journal_entries WHERE source = 'manual' AND status = 'draft' AND deleted_at IS NULL AND entry_date BETWEEN $1 AND $2`},
		{"sales.credit_note", "Credit notes", "sales/credit-notes", `SELECT count(*) FROM notes WHERE kind = 'credit_note' AND status = 'draft' AND deleted_at IS NULL AND note_date BETWEEN $1 AND $2`},
		{"purchase.debit_note", "Debit notes", "purchase/debit-notes", `SELECT count(*) FROM notes WHERE kind = 'debit_note' AND status = 'draft' AND deleted_at IS NULL AND note_date BETWEEN $1 AND $2`},
		{"purchase.goods_receipt", "Goods receipts", "purchase/receipts", `SELECT count(*) FROM goods_receipts WHERE status = 'draft' AND deleted_at IS NULL AND receipt_date BETWEEN $1 AND $2`},
		{"payroll.run", "Payroll runs", "payroll/runs", `SELECT count(*) FROM payroll_runs WHERE status = 'draft' AND deleted_at IS NULL AND pay_date BETWEEN $1 AND $2`},
		{"manufacturing.production_order", "Production orders", "manufacturing/production", `SELECT count(*) FROM production_orders WHERE status = 'draft' AND deleted_at IS NULL AND order_date BETWEEN $1 AND $2`},
		{"pos.session", "Open cash sessions", "pos/sessions", `SELECT count(*) FROM pos_sessions WHERE status = 'open' AND session_date BETWEEN $1 AND $2`},
		{"finance.payment", "Payments and receipts", "finance/payments", `SELECT count(*) FROM payments WHERE status = 'draft' AND deleted_at IS NULL AND payment_date BETWEEN $1 AND $2`},
		{"sales.quotation", "Quotations", "sales/quotations", `SELECT count(*) FROM orders WHERE kind = 'quotation' AND status = 'draft' AND deleted_at IS NULL AND order_date BETWEEN $1 AND $2`},
		{"sales.order", "Sales orders", "sales/orders", `SELECT count(*) FROM orders WHERE kind = 'sales_order' AND status = 'draft' AND deleted_at IS NULL AND order_date BETWEEN $1 AND $2`},
		{"purchase.order", "Purchase orders", "purchase/orders", `SELECT count(*) FROM orders WHERE kind = 'purchase_order' AND status = 'draft' AND deleted_at IS NULL AND order_date BETWEEN $1 AND $2`},
	}
	out := []closingDraft{}
	for _, c := range checks {
		var n int
		if err := tx.QueryRow(q.ctx, c.sql, start, end).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			out = append(out, closingDraft{Kind: c.kind, Label: c.label, Count: n, Path: c.path,
				Filter: fmt.Sprintf("status=draft&from=%s&to=%s", start.Format(tax.DateLayout), end.Format(tax.DateLayout))})
		}
	}
	return out, nil
}

func (h *Handler) companyStartMonth(q *req) (int, error) {
	var m int
	err := h.pool.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&m)
	return m, err
}

// closingStatus reads the years, which may be closed next, what stands in the way and the profit
// the closing would move.
func (h *Handler) closingStatus(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	if all, _ := q.perms.Branches(resPeriod, authz.View); !all {
		fail(w, r, forbidden("Year-end closing covers every branch, so it needs the right for the whole company."))
		return
	}
	startMonth, err := h.companyStartMonth(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var years []fiscalYear
	var next *fiscalYear
	drafts := []closingDraft{}
	results := []branchResult{}
	history := []closingEvent{}
	var lock *time.Time
	var total int64
	today := tax.Today()
	err = h.companyTx(q, func(tx pgx.Tx) error {
		if years, err = closingYears(q, tx, startMonth); err != nil {
			return err
		}
		if next = nextToClose(years, today); next != nil {
			if drafts, err = closingDrafts(q, tx, next.start, next.end); err != nil {
				return err
			}
			bal, _, err := ledger.YearResult(q.ctx, tx, q.company, next.start, next.end)
			if err != nil {
				return err
			}
			branches, err := h.companyBranchesOn(q, tx)
			if err != nil {
				return err
			}
			for _, b := range branches { // head office first, as companyBranches orders them
				accounts, ok := bal[b.ID]
				if !ok {
					continue
				}
				var net int64
				for _, v := range accounts {
					net += v
				}
				total -= net
				results = append(results, branchResult{Branch: b.Name, Profit: tax.Money(-net)})
			}
		}
		if lock, err = ledger.LockDate(q.ctx, tx, q.company); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT f.id, f.fiscal_year, f.start_date, f.profit::text, cu.full_name, f.closed_at, ru.full_name, f.reopened_at, f.reopen_reason
			  FROM fiscal_closings f JOIN users cu ON cu.id = f.closed_by LEFT JOIN users ru ON ru.id = f.reopened_by
			 ORDER BY f.closed_at DESC LIMIT 50`)
		if err != nil {
			return err
		}
		history, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (closingEvent, error) {
			var e closingEvent
			var start time.Time
			err := row.Scan(&e.ID, &e.FY, &start, &e.Profit, &e.ClosedBy, &e.ClosedAt, &e.ReopenedBy, &e.ReopenedAt, &e.ReopenReason)
			e.Label = ledger.FYLabel(start)
			return e, err
		})
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	var lockStr *string
	if lock != nil {
		s := lock.Format(tax.DateLayout)
		lockStr = &s
	}
	var latest *fiscalYear
	for i := range years {
		if years[i].Status == "closed" {
			latest = &years[i]
			break
		}
	}
	approve, _ := q.perms.Branches(resPeriod, authz.Approve)
	reopen, _ := q.perms.Branches(resPeriod, authz.Delete)
	resp := map[string]any{
		"years": years, "lockedThrough": lockStr, "drafts": drafts, "branches": results, "history": history,
		"today": today.Format(tax.DateLayout),
		"can":   map[string]bool{"close": approve, "reopen": reopen, "statements": anywhere(q.scope, resStatements, authz.View)},
	}
	if next != nil {
		resp["next"] = map[string]any{"fiscalYear": next.FY, "label": next.Label, "start": next.Start, "end": next.End, "profit": tax.Money(total)}
	} else {
		resp["next"] = nil
	}
	if latest != nil {
		resp["latestClosed"] = latest.FY
	} else {
		resp["latestClosed"] = nil
	}
	httpx.JSON(w, http.StatusOK, resp)
}

func (h *Handler) closeYear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FiscalYear string `json:"fiscalYear"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	q.ctx = db.ClearWorkingYear(q.ctx)
	if all, _ := q.perms.Branches(resPeriod, authz.Approve); !all {
		fail(w, r, forbidden("Closing a year covers every branch, so it needs the right for the whole company."))
		return
	}
	startMonth, err := h.companyStartMonth(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var out map[string]any
	err = h.companyTx(q, func(tx pgx.Tx) error {
		// One closing at a time per company.
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM companies WHERE id = $1 FOR UPDATE`, q.company); err != nil {
			return err
		}
		years, err := closingYears(q, tx, startMonth)
		if err != nil {
			return err
		}
		next := nextToClose(years, tax.Today())
		var asked *fiscalYear
		for i := range years {
			if years[i].FY == in.FiscalYear {
				asked = &years[i]
			}
		}
		switch {
		case asked == nil:
			return invalid(map[string]string{"fiscalYear": "Choose a financial year of this company."})
		case asked.Status == "closed":
			return conflict("already_closed", "FY "+asked.Label+" is already closed.")
		case !asked.end.Before(tax.Today()):
			return conflict("not_ended", "FY "+asked.Label+" has not ended yet. It can be closed from "+asked.end.AddDate(0, 0, 1).Format("2 Jan 2006")+".")
		case next == nil:
			return conflict("out_of_order", "Years close in order, and the year before FY "+asked.Label+" is still open.")
		case next.FY != asked.FY:
			return conflict("out_of_order", "Years close in order. Close FY "+next.Label+" first.")
		}
		drafts, err := closingDrafts(q, tx, asked.start, asked.end)
		if err != nil {
			return err
		}
		if len(drafts) > 0 {
			parts := make([]string, len(drafts))
			for i, d := range drafts {
				parts[i] = fmt.Sprintf("%s: %d", strings.ToLower(d.Label), d.Count)
			}
			return conflict("has_drafts", "Drafts dated in FY "+asked.Label+" must be approved or deleted first ("+strings.Join(parts, ", ")+").")
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		branches, err := ledger.CloseYear(q.ctx, tx, q.company, id, asked.FY, asked.start, asked.end, q.p.UserID)
		if err != nil {
			var num *codes.NumberError
			if errors.As(err, &num) {
				return conflict("number_refused", num.Error())
			}
			return err
		}
		var profit int64
		perBranch := map[string]string{}
		for _, b := range branches {
			profit += b.Profit
			perBranch[b.Code] = tax.Money(b.Profit)
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO fiscal_closings (id, company_id, fiscal_year, start_date, end_date, profit, closed_by)
			VALUES ($1, $2, $3, $4, $5, $6::numeric, $7)`, id, q.company, asked.FY, asked.start, asked.end, tax.Money(profit), q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.year_closed", "fiscal_year", id.String(), map[string]any{"fiscalYear": asked.Label,
			"profit": tax.Money(profit), "branches": perBranch})
		out = map[string]any{"id": id, "fiscalYear": asked.FY, "label": asked.Label, "profit": tax.Money(profit), "entries": len(branches)}
		return nil
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		err = conflict("already_closed", "That year has just been closed by someone else.")
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) reopenYear(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "closingID")
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	if httpx.CharCount(in.Reason) < 3 || httpx.CharCount(in.Reason) > 200 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.",
			map[string]string{"reason": "Give a reason of 3 to 200 characters."})
		return
	}
	q := begin(r)
	q.ctx = db.ClearWorkingYear(q.ctx)
	if all, _ := q.perms.Branches(resPeriod, authz.Delete); !all {
		fail(w, r, forbidden("Reopening a year covers every branch, so it needs the right for the whole company."))
		return
	}
	var label string
	err := h.companyTx(q, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM companies WHERE id = $1 FOR UPDATE`, q.company); err != nil {
			return err
		}
		var start, end time.Time
		var reopened *time.Time
		if err := tx.QueryRow(q.ctx, `SELECT start_date, end_date, reopened_at FROM fiscal_closings WHERE id = $1`, id).Scan(&start, &end, &reopened); err != nil {
			return err
		}
		label = ledger.FYLabel(start)
		if reopened != nil {
			return conflict("not_closed", "FY "+label+" has already been reopened.")
		}
		var later bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (SELECT 1 FROM fiscal_closings WHERE reopened_at IS NULL AND end_date > $1)`, end).Scan(&later); err != nil {
			return err
		}
		if later {
			return conflict("not_latest", "Only the latest closed year can be reopened. Reopen the later years first.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE fiscal_closings SET reopened_by = $2, reopened_at = now(), reopen_reason = $3 WHERE id = $1`,
			id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := ledger.ReopenYear(q.ctx, tx, id, q.p.UserID, "Year reopened: "+in.Reason); err != nil {
			return err
		}
		q.audit(tx, "finance.year_reopened", "fiscal_year", id.String(), map[string]any{"fiscalYear": label, "reason": in.Reason})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"label": label})
}
