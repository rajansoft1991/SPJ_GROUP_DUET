package inventory

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

type godownTransferInput struct {
	BranchID     string `json:"branchId"`
	Date         string `json:"date"`
	FromGodownID string `json:"fromGodownId"`
	ToGodownID   string `json:"toGodownId"`
	Lines        []struct {
		ItemID   string `json:"itemId"`
		Quantity string `json:"quantity"`
		// Duet D2.4: the approved manufacturer and pack picked for the line (migration 00100).
		ManufacturerID *uuid.UUID `json:"manufacturerId"`
		PackID         *uuid.UUID `json:"packId"`
	} `json:"lines"`
}

func godownField(err error, field string) error {
	var ge stock.GodownError
	if errors.As(err, &ge) {
		return invalid(map[string]string{field: ge.Error()})
	}
	return err
}

func (h *Handler) listGodownTransfers(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var list []map[string]any
	err := h.tx(q, "inventory.stock_transfer", authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT id, status, transfer_no, version, branch_id, from_godown_id, to_godown_id, transfer_date
			  FROM godown_transfers ORDER BY transfer_date DESC, created_at DESC LIMIT 100`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id, branch, from, to uuid.UUID
			var status string
			var number *string
			var version int
			var day time.Time
			if err := rows.Scan(&id, &status, &number, &version, &branch, &from, &to, &day); err != nil {
				return err
			}
			if !q.perms.CanSeeSaved("inventory.stock_transfer", branch, nil) {
				continue
			}
			list = append(list, map[string]any{"id": id, "status": status, "number": number, "version": version, "branchId": branch, "fromGodownId": from, "toGodownId": to, "date": day.Format(tax.DateLayout)})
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
	httpx.JSON(w, http.StatusOK, map[string]any{"transfers": list})
}

func (h *Handler) createGodownTransfer(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	var in godownTransferInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{"idempotencyKey": keyMsg})
		return
	}
	key := &k
	branch, err1 := uuid.Parse(in.BranchID)
	from, err2 := uuid.Parse(in.FromGodownID)
	to, err3 := uuid.Parse(in.ToGodownID)
	day, err4 := time.Parse(tax.DateLayout, in.Date)
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil || from == to || len(in.Lines) == 0 {
		httpx.Fail(w, http.StatusUnprocessableEntity, "validation", "Choose a branch, two godowns, a date and at least one line.")
		return
	}
	id, err := uuid.NewV7()
	if err != nil {
		fail(w, r, err)
		return
	}
	status := http.StatusCreated
	err = h.tx(q, "inventory.stock_transfer", authz.Create, func(tx pgx.Tx) error {
		replay := func() (bool, error) {
			err := tx.QueryRow(q.ctx, `SELECT id FROM godown_transfers WHERE idempotency_key = $1`, *key).Scan(&id)
			if errors.Is(err, pgx.ErrNoRows) {
				return false, nil
			}
			if err != nil {
				return false, err
			}
			var saved uuid.UUID
			if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM godown_transfers WHERE id = $1`, id).Scan(&saved); err != nil {
				return false, err
			}
			if !q.perms.CanSeeSaved("inventory.stock_transfer", saved, nil) {
				return false, forbidden("You cannot read this godown transfer.")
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
		var branchName string
		var active bool
		if err := tx.QueryRow(q.ctx, `SELECT name, is_active FROM branches WHERE id = $1 AND company_id = $2`, branch, q.company).Scan(&branchName, &active); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return invalid(map[string]string{"branchId": "Choose a branch of this company."})
			}
			return err
		}
		if !active {
			return invalid(map[string]string{"branchId": branchName + " is closed."})
		}
		if !q.perms.CanAt("inventory.stock_transfer", authz.Create, branch) {
			return forbidden("You cannot create godown transfers at " + branchName + ".")
		}
		if err := stock.CheckGodown(q.ctx, tx, q.company, branch, from); err != nil {
			return godownField(err, "fromGodownId")
		}
		if err := stock.CheckGodown(q.ctx, tx, q.company, branch, to); err != nil {
			return godownField(err, "toGodownId")
		}
		msg, err := category.Hold(q.ctx, tx, q.company, &branch, category.Inventory)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("category_held", msg)
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO godown_transfers (id, company_id, branch_id, transfer_date, from_godown_id, to_godown_id, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, id, q.company, branch, day, from, to, k, q.p.UserID); err != nil {
			return err
		}
		for i, l := range in.Lines {
			item, err := uuid.Parse(l.ItemID)
			qty, qerr := tax.ParseFixed(l.Quantity, tax.ScaleQty)
			if err != nil || qerr != nil || qty <= 0 {
				return invalid(map[string]string{"lines": "Choose an item and a quantity greater than zero."})
			}
			if problem, err := lineMakerProblem(q.ctx, tx, &item, l.ManufacturerID, l.PackID); err != nil {
				return err
			} else if problem != "" {
				return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): problem})
			}
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO godown_transfer_lines (transfer_id, line_no, company_id, item_id, quantity)
				VALUES ($1, $2, $3, $4, $5::numeric)`, id, i+1, q.company, item, tax.FormatFixed(qty, tax.ScaleQty)); err != nil {
				return err
			}
			if l.ManufacturerID != nil || l.PackID != nil {
				if _, err := tx.Exec(q.ctx, `UPDATE godown_transfer_lines SET manufacturer_id = $3, packing_size_id = $4 WHERE transfer_id = $1 AND line_no = $2`,
					id, i+1, l.ManufacturerID, l.PackID); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id, "version": 1})
}

func (h *Handler) getGodownTransfer(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "transferID")
	if !ok {
		return
	}
	q := begin(r)
	var out map[string]any
	err := h.tx(q, "inventory.stock_transfer", authz.View, func(tx pgx.Tx) error {
		var status string
		var number *string
		var version int
		var branch, from, to uuid.UUID
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT status, transfer_no, version, branch_id, from_godown_id, to_godown_id, transfer_date FROM godown_transfers WHERE id = $1`, id).
			Scan(&status, &number, &version, &branch, &from, &to, &day); err != nil {
			return err
		}
		if !q.perms.CanSeeSaved("inventory.stock_transfer", branch, nil) {
			return forbidden("You cannot read this godown transfer.")
		}
		rows, err := tx.Query(q.ctx, `SELECT line_no, item_id, quantity::text, manufacturer_id, packing_size_id FROM godown_transfer_lines WHERE transfer_id = $1 ORDER BY line_no`, id)
		if err != nil {
			return err
		}
		defer rows.Close()
		var lines []map[string]any
		for rows.Next() {
			var line int
			var item uuid.UUID
			var qty string
			var maker, pack *uuid.UUID
			if err := rows.Scan(&line, &item, &qty, &maker, &pack); err != nil {
				return err
			}
			lines = append(lines, map[string]any{"lineNo": line, "itemId": item, "quantity": qty, "manufacturerId": maker, "packId": pack})
		}
		if err := rows.Err(); err != nil {
			return err
		}
		out = map[string]any{"id": id, "status": status, "number": number, "version": version, "branchId": branch, "fromGodownId": from, "toGodownId": to, "date": day.Format(tax.DateLayout), "lines": lines}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) approveGodownTransfer(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "transferID")
	if !ok {
		return
	}
	var in struct {
		Version int `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var number string
	err := h.tx(q, "inventory.stock_transfer", authz.Approve, func(tx pgx.Tx) error {
		var status string
		var version int
		var branch, from uuid.UUID
		var day time.Time
		if err := tx.QueryRow(q.ctx, `SELECT status, version, branch_id, from_godown_id, transfer_date FROM godown_transfers WHERE id = $1 FOR UPDATE`, id).
			Scan(&status, &version, &branch, &from, &day); err != nil {
			return err
		}
		if !q.perms.CanAt("inventory.stock_transfer", authz.Approve, branch) {
			return forbidden("You cannot approve this godown transfer.")
		}
		if status != "draft" || version != in.Version {
			return conflict("not_draft", "This godown transfer cannot be approved.")
		}
		if line, problem, err := firstLineMakerProblem(q.ctx, tx, "godown_transfer_lines", "transfer_id", id); err != nil {
			return err
		} else if problem != "" {
			return conflict("line_manufacturer", fmt.Sprintf("Line %d: %s", line, problem))
		}
		msg, err := category.Hold(q.ctx, tx, q.company, &branch, category.Inventory)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("category_held", msg)
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, day); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, `
			SELECT item_id, sum((quantity * 1000)::bigint)
			  FROM godown_transfer_lines WHERE transfer_id = $1
			 GROUP BY item_id ORDER BY item_id`, id)
		if err != nil {
			return err
		}
		type need struct {
			item uuid.UUID
			qty  int64
		}
		var needs []need
		for rows.Next() {
			var n need
			if err := rows.Scan(&n.item, &n.qty); err != nil {
				rows.Close()
				return err
			}
			needs = append(needs, n)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		ids := make([]uuid.UUID, len(needs))
		for i, n := range needs {
			ids[i] = n.item
		}
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM items WHERE id = ANY($1) ORDER BY id FOR UPDATE`, ids); err != nil {
			return err
		}
		for _, n := range needs {
			short, err := stock.GodownShort(q.ctx, tx, branch, n.item, &from, n.qty, day, false)
			if err != nil {
				return err
			}
			if short != "" {
				return conflict("godown_short", short)
			}
		}
		makerRows, err := tx.Query(q.ctx, `
			SELECT item_id, (quantity * 1000)::bigint, manufacturer_id, packing_size_id
			  FROM godown_transfer_lines WHERE transfer_id = $1 ORDER BY line_no`, id)
		if err != nil {
			return err
		}
		type makerNeed struct {
			item  uuid.UUID
			qty   int64
			maker *uuid.UUID
			pack  *uuid.UUID
		}
		var makerNeeds []makerNeed
		for makerRows.Next() {
			var n makerNeed
			if err := makerRows.Scan(&n.item, &n.qty, &n.maker, &n.pack); err != nil {
				makerRows.Close()
				return err
			}
			makerNeeds = append(makerNeeds, n)
		}
		makerRows.Close()
		if err := makerRows.Err(); err != nil {
			return err
		}
		grouped := map[string]makerNeed{}
		for _, n := range makerNeeds {
			k := n.item.String() + "|" + uuidText(n.maker) + "|" + uuidText(n.pack)
			g := grouped[k]
			g.item, g.maker, g.pack = n.item, n.maker, n.pack
			g.qty += n.qty
			grouped[k] = g
		}
		for _, n := range grouped {
			short, err := stock.MakerShort(q.ctx, tx, branch, n.item, &from, n.maker, n.pack, n.qty, day)
			if err != nil {
				return err
			}
			if short != "" {
				return conflict("maker_short", short)
			}
		}
		var startMonth int
		var branchCode string
		if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
			WHERE c.id = $1 AND b.id = $2`, q.company, branch).Scan(&startMonth, &branchCode); err != nil {
			return err
		}
		fy := tax.FiscalYear(day, startMonth)
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, 'inventory.godown_transfer', $3)
			ON CONFLICT DO NOTHING`, q.company, branch, fy); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = 'inventory.godown_transfer' AND fiscal_year = $3 RETURNING next_no - 1`,
			q.company, branch, fy).Scan(&n); err != nil {
			return err
		}
		number, err = codes.IssueNumber(branchCode, "GT", fy, n, day, branchCode+"/GT/"+fy+"/"+itoaGT(n))
		if err != nil {
			return conflict("number_refused", err.Error())
		}
		if _, err := tx.Exec(q.ctx, `UPDATE godown_transfers SET status = 'posted', transfer_no = $2, posted_by = $3, posted_at = now(), version = version + 1 WHERE id = $1`,
			id, number, q.p.UserID); err != nil {
			return err
		}
		if err := stock.GodownTransfer(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		return stock.PlaceGodownTransfer(q.ctx, tx, id)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "number": number})
}

func itoaGT(n int) string {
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
