package finance

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// G6a allocation moves expense attribution only. Residual paise stay common.
// The original journal, payable, payment and bank movement stay one record.

type expenseAllocationLineIn struct {
	BranchID uuid.UUID `json:"branchId"`
	Amount   tax.Dec   `json:"amount"`
	Percent  tax.Dec   `json:"percent"`
}

type expenseAllocationInput struct {
	Method string                    `json:"method"`
	Date   string                    `json:"date"`
	Lines  []expenseAllocationLineIn `json:"lines"`
}

type expenseAllocationView struct {
	ID        uuid.UUID `json:"id"`
	Method    string    `json:"method"`
	Date      string    `json:"date"`
	Status    string    `json:"status"`
	Allocated string    `json:"allocated"`
	Residual  string    `json:"residual"`
	Lines     []struct {
		Branch  ref    `json:"branch"`
		Amount  string `json:"amount"`
		Percent string `json:"percent,omitempty"`
	} `json:"lines"`
}

func (h *Handler) listAllocations(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	q := begin(r)
	var original int64
	var common bool
	var status string
	var posted int64
	list := []expenseAllocationView{}
	err := h.tx(q, resJournal, authz.Read, func(tx pgx.Tx) error {
		if err := tx.QueryRow(q.ctx, `SELECT (total * 100)::bigint, company_common, status FROM journal_entries WHERE id = $1 AND deleted_at IS NULL`, id).
			Scan(&original, &common, &status); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT a.id, a.method, to_char(a.allocation_date, 'YYYY-MM-DD'), a.status,
			       COALESCE((SELECT (sum(l.amount) * 100)::bigint FROM expense_allocation_lines l WHERE l.allocation_id = a.id), 0)
			  FROM expense_allocations a WHERE a.source_entry_id = $1 ORDER BY a.created_at`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var v expenseAllocationView
			var allocated int64
			if err := rows.Scan(&v.ID, &v.Method, &v.Date, &v.Status, &allocated); err != nil {
				return err
			}
			v.Allocated = tax.Money(allocated)
			if v.Status == "posted" {
				v.Residual = tax.Money(original - allocated)
			} else {
				v.Residual = tax.Money(original)
			}
			list = append(list, v)
			if v.Status == "posted" {
				posted += allocated
			}
		}
		if err := rows.Err(); err != nil {
			return err
		}
		for i := range list {
			lrows, err := tx.Query(q.ctx, `
				SELECT b.id, b.code, b.name, l.amount::text, COALESCE(l.percent::text, '')
				  FROM expense_allocation_lines l JOIN branches b ON b.id = l.branch_id
				 WHERE l.allocation_id = $1 ORDER BY b.name`, list[i].ID)
			if err != nil {
				return err
			}
			for lrows.Next() {
				var line struct {
					Branch  ref    `json:"branch"`
					Amount  string `json:"amount"`
					Percent string `json:"percent,omitempty"`
				}
				if err := lrows.Scan(&line.Branch.ID, &line.Branch.Code, &line.Branch.Name, &line.Amount, &line.Percent); err != nil {
					lrows.Close()
					return err
				}
				list[i].Lines = append(list[i].Lines, line)
			}
			lrows.Close()
			if list[i].Lines == nil {
				list[i].Lines = []struct {
					Branch  ref    `json:"branch"`
					Amount  string `json:"amount"`
					Percent string `json:"percent,omitempty"`
				}{}
			}
		}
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
	httpx.JSON(w, http.StatusOK, map[string]any{
		"common": common, "status": status, "original": tax.Money(original),
		"allocated": tax.Money(posted), "residual": tax.Money(original - posted), "allocations": list,
	})
}

func (h *Handler) createAllocation(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "entryID")
	if !ok {
		return
	}
	var in expenseAllocationInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	allocID, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	err = h.tx(q, resJournal, authz.Approve, func(tx pgx.Tx) error {
		if all, _ := q.perms.Branches(resJournal, authz.Approve); !all {
			return forbidden("Allocating a company common expense needs the journal right for the whole company.")
		}
		var common bool
		var status, source string
		var total int64
		var branch *uuid.UUID
		var date time.Time
		if err := tx.QueryRow(q.ctx, `
			SELECT company_common, status, source, (total * 100)::bigint, branch_id, entry_date
			  FROM journal_entries WHERE id = $1 AND deleted_at IS NULL FOR UPDATE`, id).
			Scan(&common, &status, &source, &total, &branch, &date); err != nil {
			return err
		}
		if !common || source != ledger.SourceManual || status != "posted" {
			return conflict("not_common", "Only an approved company common journal can be allocated.")
		}
		var already int
		if err := tx.QueryRow(q.ctx, `SELECT count(*) FROM expense_allocations WHERE source_entry_id = $1 AND status = 'posted'`, id).Scan(&already); err != nil {
			return err
		}
		if already > 0 {
			return conflict("already_allocated", "This expense already has an allocation. Reverse it before allocating again.")
		}
		day, err := time.Parse(tax.DateLayout, in.Date)
		if err != nil {
			return invalid(map[string]string{"date": "Enter the date."})
		}
		if tax.BeforeBooksStart(day) {
			return invalid(map[string]string{"date": "Use a date on or after 1 January 2008."})
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		method := strings.TrimSpace(in.Method)
		if method != "amount" && method != "percent" && method != "equal" {
			return invalid(map[string]string{"method": "Choose amount, percent or equal."})
		}
		if len(in.Lines) == 0 {
			return invalid(map[string]string{"lines": "Choose at least one branch."})
		}
		type line struct {
			branch  uuid.UUID
			amount  int64
			percent string
		}
		var lines []line
		seen := map[uuid.UUID]bool{}
		var allocated int64
		var pctSum int64 // hundredths of a percent
		for i, raw := range in.Lines {
			if raw.BranchID == uuid.Nil || seen[raw.BranchID] {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.branchId", i): "Choose each branch once."})
			}
			seen[raw.BranchID] = true
			var company uuid.UUID
			var active bool
			var kind string
			err := tx.QueryRow(q.ctx, `SELECT company_id, is_active, kind FROM branches WHERE id = $1`, raw.BranchID).Scan(&company, &active, &kind)
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && company != q.company) {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.branchId", i): "Choose a branch of this company."})
			}
			if err != nil {
				return err
			}
			if !active {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.branchId", i): "That branch is closed."})
			}
			if branch != nil && raw.BranchID == *branch {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.branchId", i): "The common balance already sits at this branch. Allocate to the other branches."})
			}
			ln := line{branch: raw.BranchID}
			switch method {
			case "amount":
				amt, err := tax.ParseFixed(strings.TrimSpace(string(raw.Amount)), tax.ScaleMoney)
				if err != nil || amt <= 0 {
					return invalid(map[string]string{fmt.Sprintf("lines.%d.amount", i): "Enter an amount, up to 2 decimals."})
				}
				ln.amount = amt
			case "percent":
				pct, err := tax.ParseFixed(strings.TrimSpace(string(raw.Percent)), 4)
				if err != nil || pct <= 0 {
					return invalid(map[string]string{fmt.Sprintf("lines.%d.percent", i): "Enter a percentage."})
				}
				pctSum += pct
				ln.percent = strings.TrimSpace(string(raw.Percent))
				ln.amount = total * pct / 1_000_000
			case "equal":
				ln.amount = 0
			}
			lines = append(lines, ln)
			allocated += ln.amount
		}
		if method == "equal" {
			share := total / int64(len(lines))
			allocated = 0
			for i := range lines {
				lines[i].amount = share
				allocated += share
			}
		}
		if method == "percent" {
			if pctSum > 1_000_000 {
				return invalid(map[string]string{"lines": "The percentages cannot add to more than 100."})
			}
			allocated = 0
			for i := range lines {
				pct, _ := tax.ParseFixed(lines[i].percent, 4)
				// percent stored as n.nnnn; ParseFixed scale 4 gives value * 10000.
				// 100% = 1_000_000 in that scale. amount = total * pct / 1_000_000, floored.
				lines[i].amount = total * pct / 1_000_000
				allocated += lines[i].amount
			}
		}
		if allocated > total {
			return invalid(map[string]string{"lines": "The allocation cannot exceed the original expense."})
		}
		if allocated == 0 {
			return invalid(map[string]string{"lines": "The allocation must move at least one paisa."})
		}
		// Expense accounts on the source: debit balances.
		type exp struct {
			account uuid.UUID
			amount  int64
		}
		rows, err := tx.Query(q.ctx, `
			SELECT l.account_id, ((l.debit - l.credit) * 100)::bigint
			  FROM journal_lines l JOIN accounts a ON a.id = l.account_id
			 WHERE l.entry_id = $1 AND a.nature = 'expense' AND l.debit > l.credit`, id)
		if err != nil {
			return err
		}
		expenses, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (exp, error) {
			var e exp
			err := r.Scan(&e.account, &e.amount)
			return e, err
		})
		if err != nil {
			return err
		}
		if len(expenses) == 0 {
			return conflict("no_expense", "This journal has no expense to allocate.")
		}
		var expenseTotal int64
		for _, e := range expenses {
			expenseTotal += e.amount
		}
		if expenseTotal != total {
			return conflict("not_expense", "Allocate a journal whose total is the common expense.")
		}
		var interbranch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT id FROM accounts WHERE system_key = $1`, ledger.KeyBranchTransfers).Scan(&interbranch); err != nil {
			return err
		}
		journalID, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO journal_entries (id, company_id, branch_id, source, source_id, entry_date, narration, total, status, created_by, posted_by, posted_at, company_common)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, 'posted', $9, $9, now(), true)`,
			journalID, q.company, branch, ledger.SourceAllocation, allocID, day, "Allocation of company common expense", tax.Money(allocated*2), q.p.UserID); err != nil {
			return err
		}
		lineNo := 1
		add := func(br any, account uuid.UUID, debit, credit int64) error {
			_, err := tx.Exec(q.ctx, `
				INSERT INTO journal_lines (entry_id, line_no, company_id, branch_id, account_id, debit, credit)
				VALUES ($1, $2, $3, $4, $5, $6::numeric, $7::numeric)`,
				journalID, lineNo, q.company, br, account, tax.Money(debit), tax.Money(credit))
			lineNo++
			return err
		}
		// Move each expense from the common books to the receiving branch through the inter-branch account.
		remainAlloc := allocated
		for _, e := range expenses {
			share := e.amount * allocated / expenseTotal
			if e.account == expenses[len(expenses)-1].account {
				share = remainAlloc
			} else {
				remainAlloc -= share
			}
			if share == 0 {
				continue
			}
			if err := add(branch, e.account, 0, share); err != nil {
				return err
			}
			if err := add(branch, interbranch, share, 0); err != nil {
				return err
			}
			left := share
			for i, ln := range lines {
				part := ln.amount * share / allocated
				if i == len(lines)-1 {
					part = left
				} else {
					left -= part
				}
				if part == 0 {
					continue
				}
				if err := add(ln.branch, e.account, part, 0); err != nil {
					return err
				}
				if err := add(ln.branch, interbranch, 0, part); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO expense_allocations (id, company_id, source_entry_id, journal_id, method, allocation_date, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, allocID, q.company, id, journalID, method, day, q.p.UserID); err != nil {
			return err
		}
		for _, ln := range lines {
			var pct any
			if ln.percent != "" {
				pct = ln.percent
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO expense_allocation_lines (allocation_id, company_id, branch_id, amount, percent)
				VALUES ($1, $2, $3, $4::numeric, $5)`, allocID, q.company, ln.branch, tax.Money(ln.amount), pct); err != nil {
				return err
			}
		}
		q.audit(tx, "finance.expense_allocated", "journal_entry", id.String(), map[string]any{
			"allocation": allocID, "method": method, "allocated": tax.Money(allocated), "residual": tax.Money(total - allocated)})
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
	httpx.JSON(w, http.StatusCreated, map[string]any{"id": allocID})
}

func (h *Handler) reverseAllocation(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "allocationID")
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
	err := h.tx(q, resJournal, authz.Delete, func(tx pgx.Tx) error {
		if all, _ := q.perms.Branches(resJournal, authz.Delete); !all {
			return forbidden("Reversing an allocation needs the journal right for the whole company.")
		}
		var status string
		var journalID uuid.UUID
		var source uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT status, journal_id, source_entry_id FROM expense_allocations WHERE id = $1 FOR UPDATE`, id).
			Scan(&status, &journalID, &source); err != nil {
			return err
		}
		if status != "posted" {
			return conflict("not_posted", "This allocation is already reversed.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE journal_entries SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, journalID, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := ledger.ReverseEntry(q.ctx, tx, journalID, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE expense_allocations SET status = 'reversed', reversed_by = $2, reversed_at = now(), reverse_reason = $3 WHERE id = $1`,
			id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		q.audit(tx, "finance.expense_allocation_reversed", "journal_entry", source.String(), map[string]any{"allocation": id, "reason": in.Reason})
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
