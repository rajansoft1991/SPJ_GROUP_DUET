package sales

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/partysnap"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

type challanLineInput struct {
	ItemID   uuid.UUID  `json:"itemId"`
	Quantity tax.Dec    `json:"quantity"`
	GodownID *uuid.UUID `json:"godownId"`
	// Duet D2.4: the approved manufacturer and pack picked for the line (migration 00100).
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

type challanInput struct {
	BranchID    uuid.UUID          `json:"branchId"`
	CustomerID  uuid.UUID          `json:"customerId"`
	ChallanDate string             `json:"challanDate"`
	Lines       []challanLineInput `json:"lines"`
}

func (h *Handler) listChallans(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []map[string]any
	err := h.tx(q, resInvoice, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, status, challan_no, version, branch_id, customer_id, challan_date, COALESCE(customer->>'name', '')
			  FROM delivery_challans ORDER BY challan_date DESC, created_at DESC LIMIT 100`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, branch, customer uuid.UUID
			var status string
			var number *string
			var version int
			var day time.Time
			var customerName string
			if err := rows.Scan(&id, &status, &number, &version, &branch, &customer, &day, &customerName); err != nil {
				return err
			}
			if !q.perms.CanSeeSaved(resInvoice, branch, nil) {
				continue
			}
			list = append(list, map[string]any{"id": id, "status": status, "number": number, "version": version, "branchId": branch, "customerId": customer, "customerName": customerName, "challanDate": day.Format(tax.DateLayout)})
		}
		return rows.Err()
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if list == nil {
		list = []map[string]any{}
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"challans": list})
}

func (h *Handler) createChallan(w http.ResponseWriter, r *http.Request) {
	var in challanInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"idempotencyKey": keyMsg})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	err = h.tx(q, resInvoice, authz.Create, func(tx pgx.Tx) error {
		replay := func() (bool, error) {
			err := tx.QueryRow(q.ctx, `SELECT id FROM delivery_challans WHERE idempotency_key = $1`, *key).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			var branch uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM delivery_challans WHERE id = $1`, id).Scan(&branch); err != nil {
				return false, err
			}
			if !q.perms.CanSeeSaved(resInvoice, branch, nil) {
				return false, forbidden("You cannot read this delivery challan.")
			}
			status = http.StatusOK
			return true, idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r))
		}
		if found, err := replay(); err != nil || found {
			return err
		}
		if _, err := idem.HoldReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
			return err
		}
		if found, err := replay(); err != nil || found {
			return err
		}
		day, err := time.Parse(tax.DateLayout, in.ChallanDate)
		if err != nil {
			return invalid(map[string]string{"challanDate": "Use a date like 2026-03-31."})
		}
		if len(in.Lines) == 0 {
			return invalid(map[string]string{"lines": "Add at least one line."})
		}
		var branchName string
		var branchActive bool
		if err := tx.QueryRow(q.ctx, `SELECT name, is_active FROM branches WHERE id = $1 AND company_id = $2`, in.BranchID, q.company).Scan(&branchName, &branchActive); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid(map[string]string{"branchId": "Choose a branch of this company."})
			}
			return err
		}
		if !branchActive {
			return invalid(map[string]string{"branchId": branchName + " is closed."})
		}
		if !q.perms.CanAt(resInvoice, authz.Create, in.BranchID) {
			return forbidden("You cannot create delivery challans at " + branchName + ".")
		}
		var customerActive bool
		var customerName string
		if err := tx.QueryRow(q.ctx, `SELECT is_active, name FROM customers WHERE id = $1`, in.CustomerID).Scan(&customerActive, &customerName); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid(map[string]string{"customerId": "Choose a customer of this company."})
			}
			return err
		}
		if !customerActive {
			return invalid(map[string]string{"customerId": customerName + " is marked inactive."})
		}
		items := make([]uuid.UUID, 0, len(in.Lines))
		for _, l := range in.Lines {
			var active bool
			var kind string
			if err := tx.QueryRow(q.ctx, `SELECT is_active, kind FROM items WHERE id = $1`, l.ItemID).Scan(&active, &kind); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return invalid(map[string]string{"lines": "Choose an item of this company."})
				}
				return err
			}
			if !active || kind != "goods" {
				return invalid(map[string]string{"lines": "Choose an active goods item."})
			}
			items = append(items, l.ItemID)
		}
		if err := billingHold(q, tx, in.BranchID, items); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO delivery_challans (id, company_id, branch_id, customer_id, challan_date, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`, id, q.company, in.BranchID, in.CustomerID, day, k, q.p.UserID); err != nil {
			return err
		}
		for i, l := range in.Lines {
			qty, err := tax.ParseFixed(string(l.Quantity), tax.ScaleQty)
			if err != nil || qty <= 0 {
				return invalid(map[string]string{"lines": "Enter a quantity greater than zero."})
			}
			if l.GodownID != nil {
				if err := stock.CheckGodown(q.ctx, tx, q.company, in.BranchID, *l.GodownID); err != nil {
					var ge stock.GodownError
					if errors.As(err, &ge) {
						return invalid(map[string]string{"godownId": ge.Error()})
					}
					return err
				}
			}
			item := l.ItemID
			if problem, err := lineMakerProblem(q.ctx, tx, &item, l.ManufacturerID, l.PackID); err != nil {
				return err
			} else if problem != "" {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): problem})
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO delivery_challan_lines (challan_id, line_no, company_id, item_id, quantity, godown_id)
				VALUES ($1, $2, $3, $4, $5::numeric, $6)`, id, i+1, q.company, l.ItemID, tax.FormatFixed(qty, tax.ScaleQty), l.GodownID); err != nil {
				return err
			}
			if l.ManufacturerID != nil || l.PackID != nil {
				if _, err := tx.Exec(q.ctx, `UPDATE delivery_challan_lines SET manufacturer_id = $3, packing_size_id = $4 WHERE challan_id = $1 AND line_no = $2`,
					id, i+1, l.ManufacturerID, l.PackID); err != nil {
					return err
				}
			}
		}
		q.audit(tx, "sales.challan_created", "delivery_challan", id.String(), map[string]any{"customerId": in.CustomerID.String()})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "version": 1})
}

func (h *Handler) getChallan(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "challanID")
	if !ok {
		return
	}
	q := begin(r)
	var out map[string]any
	err := h.tx(q, resInvoice, authz.View, func(tx pgx.Tx) error {
		var status string
		var number *string
		var version int
		var branch, customer uuid.UUID
		var day time.Time
		var snap json.RawMessage
		if err := tx.QueryRow(q.ctx, `SELECT status, challan_no, version, branch_id, customer_id, challan_date, customer
			FROM delivery_challans WHERE id = $1`, id).Scan(&status, &number, &version, &branch, &customer, &day, &snap); err != nil {
			return err
		}
		if !q.perms.CanSeeSaved(resInvoice, branch, nil) {
			return forbidden("You cannot read this delivery challan.")
		}
		rows, err := tx.Query(q.ctx, `SELECT line_no, item_id, quantity::text, godown_id, manufacturer_id, packing_size_id FROM delivery_challan_lines WHERE challan_id = $1 ORDER BY line_no`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		var lines []map[string]any
		for rows.Next() {
			var line int
			var item uuid.UUID
			var qty string
			var godown, maker, pack *uuid.UUID
			if err := rows.Scan(&line, &item, &qty, &godown, &maker, &pack); err != nil {
				return err
			}
			lines = append(lines, map[string]any{"lineNo": line, "itemId": item, "quantity": qty, "godownId": godown, "manufacturerId": maker, "packId": pack})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out = map[string]any{"id": id, "status": status, "number": number, "version": version, "branchId": branch, "customerId": customer, "challanDate": day.Format(tax.DateLayout), "lines": lines,
			"customer": partysnap.Whole(snap, q.perms.Can(partysnap.Resource, authz.View))}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) approveChallan(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "challanID")
	if !ok {
		return
	}
	var in struct {
		Version               int    `json:"version"`
		OverrideNegativeStock bool   `json:"overrideNegativeStock"`
		NegativeStockReason   string `json:"negativeStockReason"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, resInvoice, authz.Approve, func(tx pgx.Tx) error {
		var status string
		var version int
		var branch uuid.UUID
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT status, version, branch_id, challan_date FROM delivery_challans WHERE id = $1 FOR UPDATE`, id).
			Scan(&status, &version, &branch, &day); err != nil {
			return err
		}
		var branchName string
		if err := tx.QueryRow(q.ctx, `SELECT name FROM branches WHERE id = $1`, branch).Scan(&branchName); err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Approve, branch) {
			return forbidden("You cannot approve delivery challans at " + branchName + ".")
		}
		if status != "draft" || version != in.Version {
			return conflict("not_draft", "This delivery challan cannot be approved.")
		}
		if line, problem, err := firstLineMakerProblem(q.ctx, tx, "delivery_challan_lines", "challan_id", id); err != nil {
			return err
		} else if problem != "" {
			return conflict("line_manufacturer", fmt.Sprintf("Line %d: %s", line, problem))
		}
		if day.After(tax.Today()) {
			return conflict("future_date", "A delivery challan dated in the future cannot be approved yet.")
		}
		var items []uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT COALESCE(array_agg(item_id), '{}') FROM delivery_challan_lines WHERE challan_id = $1`, id).Scan(&items); err != nil {
			return err
		}
		if err := billingHold(q, tx, branch, items); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		need, err := stock.ChallanNeed(q.ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: branch, BranchName: branchName, On: day,
			Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, branch),
			Reason: in.NegativeStockReason,
		}, need); err != nil {
			return issueErr(err)
		}
		rows, err := tx.Query(q.ctx, `SELECT item_id, (quantity * 1000)::bigint, godown_id, manufacturer_id, packing_size_id FROM delivery_challan_lines WHERE challan_id = $1`, id)
		if err != nil {
			return err
		}
		type needLine struct {
			item   uuid.UUID
			qty    int64
			godown *uuid.UUID
			maker  *uuid.UUID
			pack   *uuid.UUID
		}
		var lines []needLine
		for rows.Next() {
			var n needLine
			if err := rows.Scan(&n.item, &n.qty, &n.godown, &n.maker, &n.pack); err != nil {
				rows.Close()
				return err
			}
			lines = append(lines, n)
		}
		rows.Close()
		open, err := stock.BelowZeroOpen(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: branch, BranchName: branchName, On: day,
			Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, branch),
			Reason: in.NegativeStockReason,
		}, items)
		if err != nil {
			return err
		}
		grouped := map[string]needLine{}
		godownNeed := map[string]needLine{}
		for _, n := range lines {
			gk := n.item.String() + "|" + textID(n.godown)
			g := godownNeed[gk]
			g.item, g.godown = n.item, n.godown
			g.qty += n.qty
			godownNeed[gk] = g
			k := n.item.String() + "|" + textID(n.godown) + "|" + textID(n.maker) + "|" + textID(n.pack)
			m := grouped[k]
			m.item, m.godown, m.maker, m.pack = n.item, n.godown, n.maker, n.pack
			m.qty += n.qty
			grouped[k] = m
		}
		for _, n := range godownNeed {
			msg, err := stock.GodownShort(q.ctx, tx, branch, n.item, n.godown, n.qty, day, open)
			if err != nil {
				return err
			}
			if msg != "" {
				return conflict("godown_short", msg)
			}
		}
		if !open {
			for _, n := range grouped {
				msg, err := stock.MakerShort(q.ctx, tx, branch, n.item, n.godown, n.maker, n.pack, n.qty, day)
				if err != nil {
					return err
				}
				if msg != "" {
					return conflict("maker_short", msg)
				}
			}
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(day, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'sales.delivery_challan', $3)
			ON CONFLICT DO NOTHING`, q.company, branch, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'sales.delivery_challan' AND fiscal_year = $3 RETURNING next_no - 1`,
			q.company, branch, fy).Scan(&n); err != nil {
			return err
		}
		number, err = codes.IssueNumber(branchCode, "DC", fy, n, day, branchCode+"/DC/"+fy+"/"+itoa(n))
		if err != nil {
			return conflict("number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE delivery_challans SET status = 'posted', challan_no = $2, posted_by = $3, posted_at = now(), version = version + 1 WHERE id = $1`,
			id, number, q.p.UserID); err != nil {
			return err
		}
		if err := stock.DeliveryChallan(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := stock.PlaceChallanMoves(q.ctx, tx, id); err != nil {
			return err
		}
		if err := ledger.DeliveryChallan(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.challan_approved", "delivery_challan", id.String(), map[string]any{"number": number})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "number": number})
}

func (h *Handler) cancelChallan(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "challanID")
	if !ok {
		return
	}
	q := begin(r)
	err := h.tx(q, resInvoice, authz.Delete, func(tx pgx.Tx) error {
		var branch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM delivery_challans WHERE id = $1 FOR UPDATE`, id).Scan(&branch); err != nil {
			return err
		}
		if !q.perms.CanAt(resInvoice, authz.Delete, branch) {
			return forbidden("You cannot cancel this delivery challan.")
		}
		var billed bool
		if err := tx.QueryRow(q.ctx, `SELECT EXISTS (
			SELECT 1 FROM sales_invoices WHERE challan_id = $1 AND status = 'posted' AND deleted_at IS NULL)`, id).Scan(&billed); err != nil {
			return err
		}
		if billed {
			return conflict("challan_billed", "Cancel the sales invoice before cancelling this delivery challan.")
		}
		tag, err := tx.Exec(q.ctx, `UPDATE delivery_challans SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(), version = version + 1
			WHERE id = $1 AND status = 'posted'`, id, q.p.UserID)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return conflict("not_posted", "Only an approved delivery challan can be cancelled.")
		}
		if err := stock.DeliveryChallan(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, ledger.SourceChallan, id, q.p.UserID, "Delivery challan cancelled"); err != nil {
			return err
		}
		q.audit(tx, "sales.challan_cancelled", "delivery_challan", id.String(), nil)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id})
}

func checkChallanBill(q *req, tx pgx.Tx, invoice, branch uuid.UUID, override bool, canOverride bool, reason string) error {
	var challan *uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT challan_id FROM sales_invoices WHERE id = $1`, invoice).Scan(&challan); err != nil {
		return err
	}
	rows, err := tx.Query(q.ctx, `SELECT item_id, (quantity * 1000)::bigint, godown_id, challan_line_no FROM sales_invoice_lines WHERE invoice_id = $1`, invoice)
	if err != nil {
		return err
	}
	type billLine struct {
		item   *uuid.UUID
		qty    int64
		godown *uuid.UUID
		line   *int
	}
	var lines []billLine
	for rows.Next() {
		var n billLine
		if err := rows.Scan(&n.item, &n.qty, &n.godown, &n.line); err != nil {
			rows.Close()
			return err
		}
		lines = append(lines, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if challan != nil {
		var status string
		var challanBranch uuid.UUID
		if err := tx.QueryRow(q.ctx, `SELECT status, branch_id FROM delivery_challans WHERE id = $1 FOR UPDATE`, *challan).Scan(&status, &challanBranch); err != nil {
			if err == pgx.ErrNoRows {
				return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
			}
			return err
		}
		if status != "posted" || challanBranch != branch {
			return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
		}
		type billed struct {
			item *uuid.UUID
			qty  int64
		}
		now := map[int]billed{}
		for _, n := range lines {
			if n.line == nil {
				return conflict("challan_line", "Each invoice line from a delivery challan must name that challan line.")
			}
			if n.qty <= 0 {
				return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
			}
			prev, seen := now[*n.line]
			if seen && !sameItem(prev.item, n.item) {
				return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
			}
			prev.item = n.item
			prev.qty += n.qty
			now[*n.line] = prev
		}
		for lineNo, bill := range now {
			var item *uuid.UUID
			var source int64
			err := tx.QueryRow(q.ctx, `SELECT item_id, (quantity * 1000)::bigint FROM delivery_challan_lines WHERE challan_id = $1 AND line_no = $2`,
				*challan, lineNo).Scan(&item, &source)
			if err == pgx.ErrNoRows {
				return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
			}
			if err != nil {
				return err
			}
			if !sameItem(item, bill.item) {
				return conflict("challan_mismatch", "This invoice line does not match the posted delivery challan.")
			}
			var already int64
			if err := tx.QueryRow(q.ctx, `
				SELECT COALESCE(sum((l.quantity * 1000)::bigint), 0)
				  FROM sales_invoice_lines l
				  JOIN sales_invoices i ON i.id = l.invoice_id
				 WHERE i.challan_id = $1 AND i.id <> $2 AND i.status = 'posted' AND i.deleted_at IS NULL
				   AND l.challan_line_no = $3`, *challan, invoice, lineNo).Scan(&already); err != nil {
				return err
			}
			if already+bill.qty > source {
				return conflict("challan_overbilled", "This delivery challan line is already billed for that quantity.")
			}
		}
		return nil
	}
	var date time.Time
	var typeID uuid.UUID
	var branchName string
	if err := tx.QueryRow(q.ctx, `
		SELECT i.invoice_date, i.business_type_id, b.name
		  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id
		 WHERE i.id = $1`, invoice).Scan(&date, &typeID, &branchName); err != nil {
		return err
	}
	var items []uuid.UUID
	godownNeed := map[string]billLine{}
	for _, n := range lines {
		if n.item == nil || n.line != nil {
			continue
		}
		items = append(items, *n.item)
		k := n.item.String() + "|" + textID(n.godown)
		g := godownNeed[k]
		g.item, g.godown = n.item, n.godown
		g.qty += n.qty
		godownNeed[k] = g
	}
	open, err := stock.BelowZeroOpen(q.ctx, tx, stock.Issue{
		Company: q.company, Branch: branch, BranchName: branchName, TypeID: &typeID, On: date,
		Override: override, CanOverride: canOverride, Reason: reason,
	}, items)
	if err != nil {
		return err
	}
	for _, n := range godownNeed {
		msg, err := stock.GodownShort(q.ctx, tx, branch, *n.item, n.godown, n.qty, date, open)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("godown_short", msg)
		}
	}
	return nil
}

func checkInvoiceMakers(q *req, tx pgx.Tx, invoice, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(q.ctx, `
		SELECT l.item_id, (l.quantity * 1000)::bigint, l.godown_id, l.manufacturer_id, l.packing_size_id
		  FROM sales_invoice_lines l
		  JOIN items i ON i.id = l.item_id AND i.kind = 'goods'
		 WHERE l.invoice_id = $1 AND l.challan_line_no IS NULL`, invoice)
	if err != nil {
		return err
	}
	defer rows.Close()
	type need struct {
		item   uuid.UUID
		qty    int64
		godown *uuid.UUID
		maker  *uuid.UUID
		pack   *uuid.UUID
	}
	grouped := map[string]need{}
	for rows.Next() {
		var n need
		if err := rows.Scan(&n.item, &n.qty, &n.godown, &n.maker, &n.pack); err != nil {
			return err
		}
		k := n.item.String() + "|" + textID(n.godown) + "|" + textID(n.maker) + "|" + textID(n.pack)
		g := grouped[k]
		g.item, g.godown, g.maker, g.pack = n.item, n.godown, n.maker, n.pack
		g.qty += n.qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, n := range grouped {
		msg, err := stock.MakerShort(q.ctx, tx, branch, n.item, n.godown, n.maker, n.pack, n.qty, on)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("maker_short", msg)
		}
	}
	return nil
}

func textID(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

// allocateChallanCost stores each linked invoice line's share of the challan cost.
// A later bill of the same line takes what is still unbilled, so the last quantity
// clears the original challan cost. Cancellation reverses the stored share.
func allocateChallanCost(q *req, tx pgx.Tx, invoice uuid.UUID) error {
	var challan *uuid.UUID
	if err := tx.QueryRow(q.ctx, `SELECT challan_id FROM sales_invoices WHERE id = $1`, invoice).Scan(&challan); err != nil {
		return err
	}
	if challan == nil {
		return nil
	}
	if _, err := tx.Exec(q.ctx, `UPDATE sales_invoice_lines SET challan_cost = NULL WHERE invoice_id = $1`, invoice); err != nil {
		return err
	}
	rows, err := tx.Query(q.ctx, `
		SELECT challan_line_no, sum((quantity * 1000)::bigint)
		  FROM sales_invoice_lines
		 WHERE invoice_id = $1 AND challan_line_no IS NOT NULL
		 GROUP BY challan_line_no
		 ORDER BY challan_line_no`, invoice)
	if err != nil {
		return err
	}
	type bill struct {
		line int
		qty  int64
	}
	var bills []bill
	for rows.Next() {
		var b bill
		if err := rows.Scan(&b.line, &b.qty); err != nil {
			rows.Close()
			return err
		}
		bills = append(bills, b)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	for _, b := range bills {
		var source int64
		if err := tx.QueryRow(q.ctx, `
			SELECT (quantity * 1000)::bigint FROM delivery_challan_lines
			 WHERE challan_id = $1 AND line_no = $2`, *challan, b.line).Scan(&source); err != nil {
			return err
		}
		cost, err := stock.ChallanLineCost(q.ctx, tx, *challan, b.line)
		if err != nil {
			return err
		}
		var alreadyQty, alreadyCost int64
		if err := tx.QueryRow(q.ctx, `
			SELECT COALESCE(sum((l.quantity * 1000)::bigint), 0),
			       COALESCE(sum((l.challan_cost * 100)::bigint), 0)
			  FROM sales_invoice_lines l
			  JOIN sales_invoices i ON i.id = l.invoice_id
			 WHERE i.challan_id = $1 AND i.id <> $2 AND i.status = 'posted' AND i.deleted_at IS NULL
			   AND l.challan_line_no = $3`, *challan, invoice, b.line).Scan(&alreadyQty, &alreadyCost); err != nil {
			return err
		}
		remainQty := source - alreadyQty
		remainCost := cost - alreadyCost
		share := remainCost
		if b.qty < remainQty && remainQty > 0 {
			share = (remainCost*b.qty + remainQty/2) / remainQty
		}
		if share < 0 {
			share = 0
		}
		if share > remainCost {
			share = remainCost
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE sales_invoice_lines SET challan_cost = CASE WHEN line_no = (
			         SELECT min(line_no) FROM sales_invoice_lines
			          WHERE invoice_id = $1 AND challan_line_no = $2)
			       THEN ($3::bigint)::numeric / 100 ELSE 0 END
			 WHERE invoice_id = $1 AND challan_line_no = $2`, invoice, b.line, share); err != nil {
			return err
		}
	}
	return nil
}

func sameItem(a, b *uuid.UUID) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
