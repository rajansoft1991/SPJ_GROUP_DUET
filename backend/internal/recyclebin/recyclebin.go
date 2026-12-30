// Package recyclebin serves the Recycle Bin of a company: deleted draft vouchers, deleted bills of
// materials and roles, and closed masters (customers, suppliers, items, ledger accounts, bills of
// materials). Nothing in the software is deleted for good; a delete only marks the row with
// deleted_at and deleted_by, and closing a master sets is_active to false. Both stay in the audit
// log. Here they can be seen and put back, after which they show again on their own screens,
// exactly as they were.
//
// Each row is shown only to users who can see its screen at its branch, and only their own rows
// where their roles limit that screen to their own records. Putting a voucher back needs the right
// to delete it at its branch; reopening a master needs the right to edit it.
package recyclebin

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
)

const resource = "admin.recycle_bin"

// kind is one sort of row the bin can hold.
type kind struct {
	Key, Label, Group string // Group: "voucher" or "master"
	Resource          string
	Table, Filter     string // Filter narrows the table to this kind, e.g. kind = 'quotation'
	Number, Date      string // SQL on alias t
	Name, Amount      string
	Closed            bool   // a master closed with is_active = false, not deleted
	Branch            bool   // the table has branch_id
	Owner             bool   // the table has created_by
	Updated           bool   // the table has updated_by and updated_at
	Path              string // where it shows again, {id} is replaced by its id
	check             func(ctx context.Context, tx pgx.Tx, id uuid.UUID) error
}

func (k *kind) where() string {
	cond := "t.deleted_at IS NOT NULL"
	if k.Closed {
		cond = "NOT t.is_active"
	}
	if k.Filter != "" {
		cond += " AND t." + k.Filter
	}
	return cond
}

// restoreAction is the right needed to put a row back.
func (k *kind) restoreAction() authz.Action {
	if k.Closed {
		return authz.Edit
	}
	return authz.Delete
}

var kinds = []*kind{
	{Key: "quotation", Label: "Quotation", Group: "voucher", Resource: "sales.quotation", Table: "orders", Filter: "kind = 'quotation'",
		Number: "t.order_no", Date: "t.order_date", Name: "t.party->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "sales/quotations/{id}"},
	{Key: "sales_order", Label: "Sales order", Group: "voucher", Resource: "sales.order", Table: "orders", Filter: "kind = 'sales_order'",
		Number: "t.order_no", Date: "t.order_date", Name: "t.party->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "sales/orders/{id}",
		check: fromQuotation},
	{Key: "sales_invoice", Label: "Sales invoice", Group: "voucher", Resource: "sales.invoice", Table: "sales_invoices",
		Number: "t.invoice_no", Date: "t.invoice_date", Name: "t.customer->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "sales/invoices/{id}",
		check: invoiceFromOrder},
	{Key: "credit_note", Label: "Credit note", Group: "voucher", Resource: "sales.credit_note", Table: "notes", Filter: "kind = 'credit_note'",
		Number: "t.note_no", Date: "t.note_date", Name: "t.party->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "sales/credit-notes/{id}",
		check: noteAgainst},
	{Key: "purchase_order", Label: "Purchase order", Group: "voucher", Resource: "purchase.order", Table: "orders", Filter: "kind = 'purchase_order'",
		Number: "t.order_no", Date: "t.order_date", Name: "t.party->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "purchase/orders/{id}"},
	{Key: "goods_receipt", Label: "Goods receipt", Group: "voucher", Resource: "purchase.goods_receipt", Table: "goods_receipts",
		Number: "t.receipt_no", Date: "t.receipt_date", Name: "t.supplier->>'name'", Amount: "t.total_value", Branch: true, Owner: true, Updated: true, Path: "purchase/receipts/{id}",
		check: receiptFromOrder},
	{Key: "purchase_bill", Label: "Purchase bill", Group: "voucher", Resource: "purchase.bill", Table: "purchase_bills",
		Number: "t.bill_no", Date: "t.bill_date", Name: "t.supplier->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "purchase/bills/{id}",
		check: billFromSource},
	{Key: "debit_note", Label: "Debit note", Group: "voucher", Resource: "purchase.debit_note", Table: "notes", Filter: "kind = 'debit_note'",
		Number: "t.note_no", Date: "t.note_date", Name: "t.party->>'name'", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "purchase/debit-notes/{id}",
		check: noteAgainst},
	{Key: "payment", Label: "Payment or receipt", Group: "voucher", Resource: "finance.payment", Table: "payments",
		Number: "t.payment_no", Date: "t.payment_date", Name: "t.party_name", Amount: "t.amount", Branch: true, Owner: true, Updated: true, Path: "finance/payments/{id}"},
	{Key: "journal", Label: "Journal entry", Group: "voucher", Resource: "finance.journal", Table: "journal_entries",
		Number: "t.entry_no", Date: "t.entry_date", Name: "t.narration", Amount: "t.total", Branch: true, Owner: true, Updated: true, Path: "finance/journals/{id}"},
	{Key: "stock_transfer", Label: "Stock transfer", Group: "voucher", Resource: "inventory.stock_transfer", Table: "stock_docs", Filter: "kind = 'transfer'",
		Number: "t.doc_no", Date: "t.doc_date", Name: "'To ' || COALESCE((SELECT name FROM branches WHERE id = t.to_branch_id), '')", Amount: "NULL",
		Branch: true, Owner: true, Updated: true, Path: "inventory/transfers/{id}"},
	{Key: "stock_adjustment", Label: "Stock adjustment", Group: "voucher", Resource: "inventory.stock_adjustment", Table: "stock_docs", Filter: "kind = 'adjustment'",
		Number: "t.doc_no", Date: "t.doc_date", Name: "COALESCE(t.reason, '')", Amount: "NULL", Branch: true, Owner: true, Updated: true, Path: "inventory/adjustments/{id}"},
	{Key: "payroll_run", Label: "Payroll run", Group: "voucher", Resource: "payroll.run", Table: "payroll_runs",
		Number: "t.run_no", Date: "t.pay_date", Name: "'Salary for ' || to_char(t.period, 'Mon YYYY')", Amount: "t.net", Branch: true, Owner: true, Updated: true, Path: "payroll/runs/{id}"},
	{Key: "production_order", Label: "Production order", Group: "voucher", Resource: "manufacturing.production_order", Table: "production_orders",
		Number: "t.order_no", Date: "t.order_date", Name: "(SELECT name FROM items WHERE id = t.item_id)", Amount: "t.total_cost",
		Branch: true, Owner: true, Updated: true, Path: "manufacturing/production/{id}", check: bomStillThere},

	{Key: "customer", Label: "Customer", Group: "master", Resource: "sales.customer", Table: "customers", Closed: true,
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "sales/customers"},
	{Key: "supplier", Label: "Supplier", Group: "master", Resource: "purchase.supplier", Table: "suppliers", Closed: true,
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "purchase/suppliers"},
	{Key: "item", Label: "Item", Group: "master", Resource: "inventory.item", Table: "items", Closed: true,
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "inventory/items"},
	{Key: "account", Label: "Ledger account", Group: "master", Resource: "finance.account", Table: "accounts", Closed: true,
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "finance/accounts/{id}"},
	{Key: "bom_closed", Label: "Bill of materials (closed)", Group: "master", Resource: "manufacturing.bom", Table: "boms", Closed: true, Filter: "deleted_at IS NULL",
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "manufacturing/boms"},
	{Key: "bom", Label: "Bill of materials", Group: "master", Resource: "manufacturing.bom", Table: "boms",
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Owner: true, Updated: true, Path: "manufacturing/boms"},
	{Key: "role", Label: "Role", Group: "master", Resource: "admin.role", Table: "roles",
		Number: "t.code", Date: "NULL", Name: "t.name", Amount: "NULL", Path: "admin/roles/{id}"},
}

func kindByKey(key string) *kind {
	for _, k := range kinds {
		if k.Key == key {
			return k
		}
	}
	return nil
}

type Handler struct {
	pool *pgxpool.Pool
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool} }

// Routes mounts /recycle-bin inside /c/{companyID}. Seeing the bin needs its own View right, which
// administration keeps company-wide like the audit log.
func (h *Handler) Routes(r chi.Router) {
	r.With(need(authz.View)).Get("/recycle-bin", h.list)
	r.With(need(authz.View)).Post("/recycle-bin/{kind}/{id}/restore", h.restore)
}

func need(a authz.Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			if s == nil || !s.Perms.Can(resource, a) {
				httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	perms   *authz.PermissionSet
	company uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), perms: s.Perms, company: s.Perms.Company.ID}
}

// can reports whether the user has the action on the kind's screen, at the branch when the row has
// one. Administration (roles) is company-wide only. Masters belong to the whole company, so a grant
// at any branch is enough, as on their own screens.
func (q *req) can(k *kind, a authz.Action, branch *uuid.UUID) bool {
	if q.perms.Can(k.Resource, a) {
		return true
	}
	if k.Resource == "admin.role" {
		return false
	}
	if branch != nil {
		return q.perms.CanAt(k.Resource, a, *branch)
	}
	_, ids := q.perms.Branches(k.Resource, a)
	return len(ids) > 0
}

// tx runs fn for the whole company; rows are then filtered by the user's rights in Go.
func (h *Handler) tx(q *req, fn func(pgx.Tx) error) error {
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, nil, fn)
}

type itemOut struct {
	Kind       string     `json:"kind"`
	KindLabel  string     `json:"kindLabel"`
	Group      string     `json:"group"`
	ID         uuid.UUID  `json:"id"`
	Number     *string    `json:"number"`
	Date       *string    `json:"date"`
	Name       *string    `json:"name"`
	Amount     *string    `json:"amount"`
	Branch     *string    `json:"branch"`
	When       *time.Time `json:"when"`
	By         *string    `json:"by"`
	Closed     bool       `json:"closed"`
	CanRestore bool       `json:"canRestore"`
	Path       string     `json:"path"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	out := []itemOut{}
	err := h.tx(q, func(tx pgx.Tx) error {
		for _, k := range kinds {
			if !q.can(k, authz.View, nil) {
				continue
			}
			rows, err := h.rows(q, tx, k)
			if err != nil {
				return err
			}
			out = append(out, rows...)
		}
		return nil
	})
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	slices.SortStableFunc(out, func(a, b itemOut) int {
		switch {
		case a.When == nil && b.When == nil:
			return 0
		case a.When == nil:
			return 1
		case b.When == nil:
			return -1
		}
		return b.When.Compare(*a.When)
	})
	httpx.JSON(w, http.StatusOK, map[string]any{"items": out})
}

func (h *Handler) rows(q *req, tx pgx.Tx, k *kind) ([]itemOut, error) {
	branchCol, branchName, owner := "NULL::uuid", "NULL::text", "NULL::uuid"
	if k.Branch {
		branchCol, branchName = "t.branch_id", "(SELECT name FROM branches WHERE id = t.branch_id)"
	}
	if k.Owner {
		owner = "t.created_by"
	}
	when, who := "t.deleted_at", "t.deleted_by"
	if k.Closed {
		when, who = "t.updated_at", "t.updated_by"
	}
	rows, err := tx.Query(q.ctx, `SELECT t.id, (`+k.Number+`)::text, (`+k.Date+`)::text, (`+k.Name+`)::text, (`+k.Amount+`)::text,
		`+branchCol+`, `+branchName+`, `+when+`, (SELECT full_name FROM users WHERE id = `+who+`), `+owner+`
		  FROM `+k.Table+` t
		 WHERE t.company_id = $1 AND `+k.where()+`
		 ORDER BY `+when+` DESC NULLS LAST LIMIT 500`, q.company)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	own := k.Owner && q.perms.OwnOnly(k.Resource)
	var out []itemOut
	for rows.Next() {
		it := itemOut{Kind: k.Key, KindLabel: k.Label, Group: k.Group, Closed: k.Closed}
		var branch, owner *uuid.UUID
		if err := rows.Scan(&it.ID, &it.Number, &it.Date, &it.Name, &it.Amount, &branch, &it.Branch, &it.When, &it.By, &owner); err != nil {
			return nil, err
		}
		if !q.can(k, authz.View, branch) {
			continue
		}
		if own && (owner == nil || *owner != q.p.UserID) {
			continue
		}
		it.CanRestore = q.can(k, k.restoreAction(), branch)
		it.Path = k.Path
		out = append(out, it)
	}
	return out, rows.Err()
}

type problem struct {
	status        int
	code, message string
}

func (p *problem) Error() string { return p.message }

func conflict(msg string) error { return &problem{http.StatusConflict, "cannot_restore", msg} }

func (h *Handler) restore(w http.ResponseWriter, r *http.Request) {
	k := kindByKey(chi.URLParam(r, "kind"))
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if k == nil || err != nil {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
		return
	}
	q := begin(r)
	err = h.tx(q, func(tx pgx.Tx) error {
		branchCol, owner := "NULL::uuid", "NULL::uuid"
		if k.Branch {
			branchCol = "t.branch_id"
		}
		if k.Owner {
			owner = "t.created_by"
		}
		var branch, createdBy *uuid.UUID
		var number, name *string
		if err := tx.QueryRow(q.ctx, `SELECT `+branchCol+`, `+owner+`, (`+k.Number+`)::text, (`+k.Name+`)::text
			  FROM `+k.Table+` t
			 WHERE t.id = $1 AND t.company_id = $2 AND `+k.where()+` FOR UPDATE OF t`, id, q.company).
			Scan(&branch, &createdBy, &number, &name); err != nil {
			return err
		}
		if !q.can(k, authz.View, branch) {
			return pgx.ErrNoRows
		}
		if k.Owner && q.perms.OwnOnly(k.Resource) && (createdBy == nil || *createdBy != q.p.UserID) {
			return pgx.ErrNoRows
		}
		if !q.can(k, k.restoreAction(), branch) {
			if k.Closed {
				return &problem{http.StatusForbidden, "forbidden", "You need the right to edit " + k.Label + " records to reopen this."}
			}
			return &problem{http.StatusForbidden, "forbidden", "You need the right to delete " + k.Label + " records to put this back."}
		}
		if k.Group == "voucher" {
			var day time.Time
			if err := tx.QueryRow(q.ctx, `SELECT (`+k.Date+`)::date FROM `+k.Table+` t WHERE t.id = $1`, id).Scan(&day); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
				return err
			}
		}
		if k.check != nil {
			if err := k.check(q.ctx, tx, id); err != nil {
				return err
			}
		}
		set := "deleted_at = NULL, deleted_by = NULL"
		if k.Closed {
			set = "is_active = true"
		}
		if k.Updated {
			set += ", updated_by = $2, updated_at = now()"
		}
		sql := `UPDATE ` + k.Table + ` SET ` + set + ` WHERE id = $1`
		args := []any{id}
		if k.Updated {
			args = append(args, q.p.UserID)
		}
		if _, err := tx.Exec(q.ctx, sql, args...); err != nil {
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				return conflict(clashMessage(k))
			}
			return err
		}
		details := map[string]any{"kind": k.Label}
		if number != nil {
			details["number"] = *number
		}
		if name != nil {
			details["name"] = *name
		}
		action := k.Resource + "_restored"
		if k.Closed {
			action = k.Resource + "_reopened"
		}
		audit.Write(q.ctx, tx, audit.Entry{
			UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: k.Key, EntityID: id.String(),
			IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
		})
		return nil
	})
	if err != nil {
		var p *problem
		switch {
		case errors.As(err, &p):
			httpx.Fail(w, p.status, p.code, p.message)
		case errors.Is(err, pgx.ErrNoRows):
			httpx.Fail(w, http.StatusNotFound, "not_found", "It is no longer in the Recycle Bin.")
		default:
			var locked *ledger.LockedError
			var yearErr *ledger.YearError
			var closed *ledger.ClosedError
			switch {
			case errors.As(err, &closed):
				httpx.Fail(w, http.StatusConflict, "ledger_closed", closed.Error())
			case errors.As(err, &locked):
				httpx.Fail(w, http.StatusConflict, "period_closed", locked.Error())
			case errors.As(err, &yearErr):
				httpx.Fail(w, http.StatusConflict, yearErr.Code, yearErr.Error())
			default:
				httpx.Internal(w, r, err)
			}
		}
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func clashMessage(k *kind) string {
	switch k.Key {
	case "payroll_run":
		return "This branch already has a payroll run for that month. Delete or cancel that run first."
	case "purchase_bill":
		return "Another bill with the same supplier invoice number is already entered. Delete or cancel it first."
	case "bom", "role":
		return "Another " + k.Label + " now uses the same code. Change that code first."
	}
	return "Another record now uses the same number or code. Change that one first."
}

// The checks below stop a draft from coming back when what it was made from has moved on, so that
// nothing is billed or converted twice.

func fromQuotation(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var src *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT source_id FROM orders WHERE id = $1`, id).Scan(&src); err != nil || src == nil {
		return err
	}
	return liveSource(ctx, tx, `SELECT order_no FROM orders WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`, *src,
		`SELECT count(*) FROM orders WHERE source_id = $1 AND kind = 'sales_order' AND deleted_at IS NULL AND status <> 'cancelled'`,
		"The quotation it was made from was deleted or cancelled.",
		"The quotation it was made from already has another sales order.")
}

func invoiceFromOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var src *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT order_id FROM sales_invoices WHERE id = $1`, id).Scan(&src); err != nil || src == nil {
		return err
	}
	return liveSource(ctx, tx, `SELECT order_no FROM orders WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`, *src,
		`SELECT count(*) FROM sales_invoices WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`,
		"The sales order it was made from was deleted or cancelled.",
		"The sales order it was made from already has another invoice.")
}

func receiptFromOrder(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var src *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT order_id FROM goods_receipts WHERE id = $1`, id).Scan(&src); err != nil || src == nil {
		return err
	}
	return liveSource(ctx, tx, `SELECT order_no FROM orders WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`, *src,
		`SELECT count(*) FROM purchase_bills WHERE order_id = $1 AND receipt_id IS NULL AND deleted_at IS NULL AND status <> 'cancelled'`,
		"The purchase order it was made from was deleted or cancelled.",
		"The purchase order was billed directly since, so goods cannot be received against it.")
}

func billFromSource(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var order, receipt *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT order_id, receipt_id FROM purchase_bills WHERE id = $1`, id).Scan(&order, &receipt); err != nil {
		return err
	}
	if receipt != nil {
		return liveSource(ctx, tx, `SELECT receipt_no FROM goods_receipts WHERE id = $1 AND deleted_at IS NULL AND status = 'posted'`, *receipt,
			`SELECT count(*) FROM purchase_bills WHERE receipt_id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`,
			"The goods receipt it was made from is no longer approved.",
			"The goods receipt it was made from already has another bill.")
	}
	if order != nil {
		return liveSource(ctx, tx, `SELECT order_no FROM orders WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled'`, *order,
			`SELECT (SELECT count(*) FROM purchase_bills WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled')
			      + (SELECT count(*) FROM goods_receipts WHERE order_id = $1 AND deleted_at IS NULL AND status <> 'cancelled')`,
			"The purchase order it was made from was deleted or cancelled.",
			"The purchase order it was made from already has another bill or a goods receipt.")
	}
	return nil
}

func noteAgainst(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var inv, bill *uuid.UUID
	if err := tx.QueryRow(ctx, `SELECT invoice_id, bill_id FROM notes WHERE id = $1`, id).Scan(&inv, &bill); err != nil {
		return err
	}
	var ok bool
	switch {
	case inv != nil:
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM sales_invoices WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled')`, *inv).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return conflict("The invoice this note is against was deleted or cancelled.")
		}
	case bill != nil:
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM purchase_bills WHERE id = $1 AND deleted_at IS NULL AND status <> 'cancelled')`, *bill).Scan(&ok); err != nil {
			return err
		}
		if !ok {
			return conflict("The bill this note is against was deleted or cancelled.")
		}
	}
	return nil
}

func bomStillThere(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var ok bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM production_orders o JOIN boms b ON b.id = o.bom_id
		 WHERE o.id = $1 AND b.deleted_at IS NULL AND b.is_active)`, id).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return conflict("Its bill of materials was deleted or closed. Put that back first.")
	}
	return nil
}

func liveSource(ctx context.Context, tx pgx.Tx, sourceSQL string, src uuid.UUID, othersSQL, goneMsg, takenMsg string) error {
	var no *string
	if err := tx.QueryRow(ctx, sourceSQL, src).Scan(&no); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return conflict(goneMsg)
		}
		return err
	}
	var n int
	if err := tx.QueryRow(ctx, othersSQL, src).Scan(&n); err != nil {
		return err
	}
	if n > 0 {
		return conflict(takenMsg)
	}
	return nil
}
