package reports

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	stockpkg "spjerp/internal/stock"
	"spjerp/internal/tax"
)

// The dashboard's business figures. Each block is worked out only for a user who may see the
// screen it comes from, and only over the branches that right covers (narrowed to the working
// branch when one is chosen), so the dashboard never shows more than the screens behind it.

type dashSales struct {
	Today     string     `json:"today"`
	ThisMonth string     `json:"thisMonth"`
	LastMonth string     `json:"lastMonth"`
	Invoices  int        `json:"invoices"`
	Months    []dashPair `json:"months"`
}

type dashPair struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type dashDue struct {
	Outstanding  string      `json:"outstanding"`
	Overdue      string      `json:"overdue"`
	OverdueCount int         `json:"overdueCount"`
	DueThisWeek  string      `json:"dueThisWeek"`
	Top          []dashParty `json:"top"`
}

type dashParty struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Overdue   string    `json:"overdue"`
	OldestDue string    `json:"oldestDue"`
	Documents int       `json:"documents"`
}

type dashCash struct {
	Total    string        `json:"total"`
	Accounts []dashAccount `json:"accounts"`
}

type dashAccount struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Balance string    `json:"balance"`
}

type dashStock struct {
	Below []dashItem `json:"below"`
	Count int        `json:"count"`
}

type dashItem struct {
	ID      uuid.UUID `json:"id"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	Unit    string    `json:"unit"`
	Branch  string    `json:"branch"`
	OnHand  string    `json:"onHand"`
	Reorder string    `json:"reorder"`
}

type dashWaiting struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Path  string `json:"path"`
	Count int    `json:"count"`
}

// dashTx runs fn over the branches where the action on the resource is allowed, narrowed to the
// working branch; ok is false when nothing is left.
func (h *Handler) dashTx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) (bool, error) {
	all, ids := q.perms.Branches(resource, a)
	if s := q.scope.Branch; s != nil {
		if !q.perms.CanAt(resource, a, *s) {
			return false, nil
		}
		all, ids = false, []uuid.UUID{*s}
	}
	if !all && len(ids) == 0 {
		return false, nil
	}
	if all {
		ids = nil
	}
	return true, db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, func(tx pgx.Tx) error {
		if err := authz.LimitTx(q.ctx, tx, q.perms, resource, a); err != nil {
			return err
		}
		return fn(tx)
	})
}

func (h *Handler) dashboard(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	today := tax.Today()
	monthStart := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	out := map[string]any{"asOf": today.Format(tax.DateLayout)}

	// Sales, before GST, net of approved credit notes.
	var sales dashSales
	ok, err := h.dashTx(q, "sales.invoice", authz.View, func(tx pgx.Tx) error {
		from := monthStart.AddDate(0, -5, 0)
		rows, err := tx.Query(q.ctx, `
			WITH v AS (
			  SELECT invoice_date AS d, subtotal AS amt, 1 AS n FROM sales_invoices
			   WHERE status = 'posted' AND deleted_at IS NULL AND invoice_date BETWEEN $1 AND $2
			  UNION ALL
			  SELECT note_date, -subtotal, 0 FROM notes
			   WHERE kind = 'credit_note' AND status = 'posted' AND deleted_at IS NULL AND note_date BETWEEN $1 AND $2)
			SELECT to_char(date_trunc('month', d), 'YYYY-MM'), sum(amt)::numeric(18,2)::text,
			       COALESCE(sum(amt) FILTER (WHERE d = $2), 0)::numeric(18,2)::text, sum(n)
			  FROM v GROUP BY 1 ORDER BY 1`, from, today)
		if err != nil {
			return err
		}
		byMonth := map[string]string{}
		for rows.Next() {
			var m, v, t string
			var n int
			if err := rows.Scan(&m, &v, &t, &n); err != nil {
				rows.Close()
				return err
			}
			byMonth[m] = v
			if m == monthStart.Format("2006-01") {
				sales.Today, sales.Invoices = t, n
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for i := 5; i >= 0; i-- {
			m := monthStart.AddDate(0, -i, 0)
			v := byMonth[m.Format("2006-01")]
			if v == "" {
				v = "0.00"
			}
			sales.Months = append(sales.Months, dashPair{Label: m.Format("Jan 2006"), Value: v})
		}
		sales.ThisMonth = sales.Months[5].Value
		sales.LastMonth = sales.Months[4].Value
		if sales.Today == "" {
			sales.Today = "0.00"
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if ok {
		out["sales"] = sales
	}

	// What customers owe, and what is owed to suppliers.
	due := func(resource, table, partyCol, partyJSON string) (*dashDue, error) {
		var d dashDue
		ok, err := h.dashTx(q, resource, authz.View, func(tx pgx.Tx) error {
			withheld := "0"
			if table == "purchase_bills" {
				withheld = "tds_amount"
			}
			open := `FROM ` + table + ` WHERE status = 'posted' AND deleted_at IS NULL AND total > amount_paid + amount_credited + ` + withheld
			bal := `(total - amount_paid - amount_credited - ` + withheld + `)`
			if err := tx.QueryRow(q.ctx, `
				SELECT COALESCE(sum(`+bal+`), 0)::numeric(18,2)::text,
				       COALESCE(sum(`+bal+`) FILTER (WHERE due_date < $1), 0)::numeric(18,2)::text,
				       count(*) FILTER (WHERE due_date < $1),
				       COALESCE(sum(`+bal+`) FILTER (WHERE due_date BETWEEN $1 AND $1 + 7), 0)::numeric(18,2)::text `+open,
				today).Scan(&d.Outstanding, &d.Overdue, &d.OverdueCount, &d.DueThisWeek); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `
				SELECT `+partyCol+`, max(`+partyJSON+`->>'name'), sum(`+bal+`)::numeric(18,2)::text, to_char(min(due_date), 'YYYY-MM-DD'), count(*)
				  `+open+` AND due_date < $1
				 GROUP BY 1 ORDER BY sum(`+bal+`) DESC LIMIT 5`, today)
			if err != nil {
				return err
			}
			d.Top, err = pgx.CollectRows(rows, pgx.RowToStructByPos[dashParty])
			return err
		})
		if !ok || err != nil {
			return nil, err
		}
		return &d, nil
	}
	if d, err := due("sales.invoice", "sales_invoices", "customer_id", "customer"); err != nil {
		fail(w, r, err)
		return
	} else if d != nil {
		out["receivables"] = d
	}
	if d, err := due("purchase.bill", "purchase_bills", "supplier_id", "supplier"); err != nil {
		fail(w, r, err)
		return
	} else if d != nil {
		out["payables"] = d
	}

	// Cash and bank balances from the books.
	var cash dashCash
	ok, err = h.dashTx(q, "finance.account", authz.Read, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT a.id, a.code, a.name, COALESCE(sum(l.debit - l.credit), 0)::numeric(18,2)::text
			  FROM accounts a
			  LEFT JOIN (journal_lines l JOIN journal_entries e ON e.id = l.entry_id AND e.status <> 'draft' AND e.deleted_at IS NULL
			             AND e.entry_date <= $1) ON l.account_id = a.id
			 WHERE a.group_code = 'cash_bank' AND a.is_active
			 GROUP BY a.id, a.code, a.name ORDER BY a.code`, today)
		if err != nil {
			return err
		}
		cash.Accounts, err = pgx.CollectRows(rows, pgx.RowToStructByPos[dashAccount])
		if err != nil {
			return err
		}
		var total int64
		for _, a := range cash.Accounts {
			v, err := tax.ParseFixed(a.Balance, tax.ScaleMoney)
			if err != nil {
				return err
			}
			total += v
		}
		cash.Total = tax.Money(total)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if ok {
		out["cash"] = cash
	}

	// Goods at or below their reorder level at a branch in view.
	var stock dashStock
	ok, err = h.dashTx(q, "inventory.item", authz.View, func(tx pgx.Tx) error {
		// One row for each item and branch where the item is at or below the level that applies.
		lvl := stockpkg.Applies("l.reorder_level", "i.reorder_level", "s.q")
		low := `
			SELECT i.id, i.code, i.name, i.unit, b.name AS branch, COALESCE(s.q, 0) AS on_hand, ` + lvl + ` AS lvl
			  FROM items i
			 CROSS JOIN unnest(` + stockpkg.ViewBranches + `) AS vb(id)
			  JOIN branches b ON b.id = vb.id
			  LEFT JOIN item_branch_levels l ON l.item_id = i.id AND l.branch_id = vb.id
			  LEFT JOIN LATERAL (SELECT sum(m.qty) AS q FROM stock_moves m WHERE m.item_id = i.id AND m.branch_id = vb.id) s ON true
			 WHERE i.kind = 'goods' AND i.is_active
			   AND ` + lvl + ` > 0
			   AND COALESCE(s.q, 0) <= ` + lvl
		if err := tx.QueryRow(q.ctx, `SELECT count(DISTINCT id) FROM (`+low+`) x`).Scan(&stock.Count); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT id, code, name, unit, branch, on_hand::numeric(18,3)::text, lvl::text FROM (`+low+`) x
			 ORDER BY on_hand / lvl, name, branch LIMIT 8`)
		if err != nil {
			return err
		}
		stock.Below, err = pgx.CollectRows(rows, pgx.RowToStructByPos[dashItem])
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if ok {
		out["stock"] = stock
	}

	// Drafts this user could approve.
	waiting := []dashWaiting{}
	for _, d := range []struct{ resource, label, path, table string }{
		{"sales.quotation", "Quotations", "sales/quotations", "orders WHERE kind = 'quotation' AND"},
		{"sales.order", "Sales orders", "sales/orders", "orders WHERE kind = 'sales_order' AND"},
		{"sales.invoice", "Sales invoices", "sales/invoices", "sales_invoices WHERE"},
		{"sales.credit_note", "Credit notes", "sales/credit-notes", "notes WHERE kind = 'credit_note' AND"},
		{"purchase.order", "Purchase orders", "purchase/orders", "orders WHERE kind = 'purchase_order' AND"},
		{"purchase.goods_receipt", "Goods receipts", "purchase/receipts", "goods_receipts WHERE"},
		{"purchase.bill", "Purchase bills", "purchase/bills", "purchase_bills WHERE"},
		{"purchase.debit_note", "Debit notes", "purchase/debit-notes", "notes WHERE kind = 'debit_note' AND"},
		{"finance.payment", "Payments and receipts", "finance/payments", "payments WHERE"},
		{"finance.journal", "Journal entries", "finance/journals", "journal_entries WHERE"},
	} {
		var n int
		ok, err := h.dashTx(q, d.resource, authz.Approve, func(tx pgx.Tx) error {
			return tx.QueryRow(q.ctx, `SELECT count(*) FROM `+d.table+` status = 'draft' AND deleted_at IS NULL`).Scan(&n)
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		if ok && n > 0 {
			waiting = append(waiting, dashWaiting{Key: d.resource, Label: d.label, Path: d.path, Count: n})
		}
	}
	out["waiting"] = waiting

	httpx.JSON(w, http.StatusOK, out)
}
