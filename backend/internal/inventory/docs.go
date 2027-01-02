package inventory

import (
	"errors"
	"fmt"
	"net/http"
	"spjerp/internal/modguard"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/category"
	"spjerp/internal/codes"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/opscope"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

// Stock adjustments and transfers are store documents with the lifecycle of every other document:
// a draft until approved; approval gives the next number of the branch's series for the financial
// year, writes the stock ledger and locks it; an approved document can only be cancelled, which
// writes the opposite moves.
//
// An adjustment changes the stock of one branch: lines add (+) or remove (-) quantities, for a
// physical count, damage, expiry, loss or opening stock. A transfer moves goods from one branch to
// another of the same company. In the same state that needs only a delivery challan. From 1 July
// 2017 a transfer to another state is a taxable supply between two GST registrations of the
// business: it is numbered in its own invoice series and charges integrated tax on the cost the
// goods leave at, which the sending branch owes and the receiving one takes credit for when the
// goods arrive. Both branches need a GSTIN for it. Before that day an interstate transfer is a
// stock movement with no tax invoice. Approval refuses to take a branch's stock below zero.

type docs struct {
	h *Handler
	k kind
}

type docLineInput struct {
	ItemID   uuid.UUID  `json:"itemId"`
	Quantity tax.Dec    `json:"quantity"`
	Rate     tax.Dec    `json:"rate"`
	Note     string     `json:"note"`
	GodownID *uuid.UUID `json:"godownId"`
	// Duet D2.4: the approved manufacturer and pack (a packing size) picked for the line.
	ManufacturerID *uuid.UUID `json:"manufacturerId"`
	PackID         *uuid.UUID `json:"packId"`
}

type docInput struct {
	BranchID   uuid.UUID      `json:"branchId"`
	ToBranchID *uuid.UUID     `json:"toBranchId"`
	Date       string         `json:"date"`
	Reason     string         `json:"reason"`
	Reference  string         `json:"reference"`
	Notes      string         `json:"notes"`
	Lines      []docLineInput `json:"lines"`
	Version    int            `json:"version"`
}

type docLine struct {
	itemID     uuid.UUID
	qty        int64 // thousandths of the item's unit; negative removes stock (adjustments only)
	rate       int64 // paise per unit; -1 until resolved: the item's purchase price
	note       string
	name, unit string
	value      int64
	godown     *uuid.UUID
	maker      *uuid.UUID
	pack       *uuid.UUID
}

type parsedDoc struct {
	in         docInput
	date       time.Time
	reason     *string
	ref, notes string
	lines      []docLine
	branch, to branchInfo
}

// parseSigned reads a quantity that may start with + or -.
func parseSigned(s string) (int64, error) {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(strings.TrimPrefix(s, "-"), "+")
	v, err := tax.ParseFixed(s, tax.ScaleQty)
	if neg {
		v = -v
	}
	return v, err
}

// parse checks what can be checked without the database.
// cost: the caller may see costs; without it a rate on a line is ignored and the purchase price used.
func (d *docs) parse(in *docInput, cost bool) (*parsedDoc, map[string]string) {
	p := &parsedDoc{in: *in}
	f := map[string]string{}
	transfer := d.k.name == "transfer"
	today := tax.Today()
	if in.BranchID == uuid.Nil {
		f["branchId"] = map[bool]string{false: "Choose the branch whose stock changes.", true: "Choose the branch that sends the goods."}[transfer]
	}
	if transfer {
		switch {
		case in.ToBranchID == nil || *in.ToBranchID == uuid.Nil:
			f["toBranchId"] = "Choose the branch that receives the goods."
		case *in.ToBranchID == in.BranchID:
			f["toBranchId"] = "A transfer goes to another branch."
		}
	} else {
		r := strings.TrimSpace(in.Reason)
		if _, ok := stock.Reasons[r]; !ok {
			f["reason"] = "Choose a reason."
		}
		p.reason = &r
	}
	var err error
	if p.date, err = time.Parse(tax.DateLayout, in.Date); err != nil {
		f["date"] = "Enter the date."
	} else if p.date.Sub(today) > 366*24*time.Hour {
		f["date"] = "Use a date within the next year."
	} else if tax.BeforeBooksStart(p.date) {
		f["date"] = "Use a date on or after 1 January 2008."
	}
	p.ref, p.notes = strings.TrimSpace(in.Reference), strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.ref) > 40 {
		f["reference"] = "Keep it under 40 characters."
	}
	if httpx.CharCount(p.notes) > 1000 {
		f["notes"] = "Keep it under 1,000 characters."
	}
	if len(in.Lines) == 0 {
		f["lines"] = "Add at least one line."
	}
	if len(in.Lines) > 200 {
		f["lines"] = "A document can have up to 200 lines."
	}
	seen := map[uuid.UUID]int{}
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		dl := docLine{itemID: l.ItemID, rate: -1, note: strings.TrimSpace(l.Note), godown: l.GodownID, maker: l.ManufacturerID, pack: l.PackID}
		if l.ItemID == uuid.Nil {
			f[key+"itemId"] = "Choose an item."
		} else if j, dup := seen[l.ItemID]; dup {
			f[key+"itemId"] = fmt.Sprintf("This item is already on line %d.", j+1)
		} else {
			seen[l.ItemID] = i
		}
		if transfer {
			if dl.qty, err = tax.ParseFixed(string(l.Quantity), tax.ScaleQty); err != nil || dl.qty == 0 {
				f[key+"quantity"] = "Enter a quantity above 0, up to 3 decimals."
			}
		} else {
			dl.qty, err = parseSigned(string(l.Quantity))
			switch {
			case err != nil || dl.qty == 0:
				f[key+"quantity"] = "Enter a quantity: positive adds stock, negative removes it. Up to 3 decimals."
			case dl.qty < 0 && p.reason != nil && *p.reason == "opening":
				f[key+"quantity"] = "Opening stock cannot be negative."
			}
			if strings.TrimSpace(string(l.Rate)) != "" && cost {
				if dl.rate, err = tax.ParseFixed(string(l.Rate), tax.ScaleMoney); err != nil {
					f[key+"rate"] = "Enter a rate, up to 2 decimals."
				}
			}
		}
		if httpx.CharCount(dl.note) > 120 {
			f[key+"note"] = "Keep it under 120 characters."
		}
		p.lines = append(p.lines, dl)
	}
	return p, f
}

func (d *docs) plural() string { return d.k.noun + "s" }

// resolve checks the parsed document against the database and prices its lines.
func (d *docs) resolve(q *req, tx pgx.Tx, p *parsedDoc, action authz.Action) error {
	branches, err := d.h.companyBranches(q)
	if err != nil {
		return err
	}
	find := func(id uuid.UUID) (branchInfo, bool) {
		for _, b := range branches {
			if b.ID == id {
				return b, true
			}
		}
		return branchInfo{}, false
	}
	var ok bool
	if p.branch, ok = find(p.in.BranchID); !ok {
		return invalid(map[string]string{"branchId": "Choose a branch of this company."})
	}
	if !p.branch.Active {
		return invalid(map[string]string{"branchId": p.branch.Name + " is closed."})
	}
	if !q.perms.CanAt(d.k.resource, action, p.branch.ID) {
		return forbidden(fmt.Sprintf("You cannot %s %s at %s.", verb(action), d.plural(), p.branch.Name))
	}
	if err := opscope.CheckReady(q.ctx, tx, q.company, p.branch.ID, p.branch.Name); err != nil {
		return err
	}
	if d.k.name == "transfer" {
		if p.to, ok = find(*p.in.ToBranchID); !ok {
			return invalid(map[string]string{"toBranchId": "Choose a branch of this company."})
		}
		if _, err := transferRoute(p.branch, p.to, p.date); err != nil {
			return err
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, p.to.ID, p.to.Name); err != nil {
			return err
		}
	}

	ids := make([]uuid.UUID, len(p.lines))
	for i, l := range p.lines {
		ids[i] = l.itemID
	}
	type itemInfo struct {
		name, kind, unit string
		active           bool
		price            int64
	}
	info := map[uuid.UUID]itemInfo{}
	rows, err := tx.Query(q.ctx, `SELECT id, name, kind, unit, is_active, (purchase_price * 100)::bigint FROM items WHERE id = ANY($1)`, ids)
	if err != nil {
		return err
	}
	for rows.Next() {
		var id uuid.UUID
		var it itemInfo
		if err := rows.Scan(&id, &it.name, &it.kind, &it.unit, &it.active, &it.price); err != nil {
			rows.Close()
			return err
		}
		info[id] = it
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	bad := map[string]string{}
	for i := range p.lines {
		l := &p.lines[i]
		key := fmt.Sprintf("lines.%d.itemId", i)
		it, found := info[l.itemID]
		switch {
		case !found:
			bad[key] = "This item is not in this company's list."
		case it.kind != "goods":
			bad[key] = it.name + " is a service; services have no stock."
		case !it.active:
			bad[key] = it.name + " is marked inactive."
		}
		l.name, l.unit = it.name, it.unit
		if l.rate < 0 || d.k.name == "transfer" {
			l.rate = it.price // transfers carry stock at the purchase price, as the challan shows
		}
		l.value = tax.MulDiv(l.qty, l.rate, 1, 1000)
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	return nil
}

// transferRoute checks the two ends of a transfer and says whether it crosses a state border.
// From 1 July 2017 that crossing is a GST supply on a tax invoice and needs the GSTIN of both
// branches. Before that day it is a stock transfer: no GSTIN and no tax invoice.
func transferRoute(from, to branchInfo, date time.Time) (inter bool, err error) {
	if !to.Active {
		return false, invalid(map[string]string{"toBranchId": to.Name + " is closed."})
	}
	if from.StateCode == "" || to.StateCode == "" {
		b := from
		if from.StateCode != "" {
			b = to
		}
		return false, invalid(map[string]string{"toBranchId": "Set the state of " + b.Name + " in Administration › Branches first."})
	}
	if from.StateCode == to.StateCode {
		return false, nil
	}
	if !tax.UsesGST(date) {
		return false, nil
	}
	for _, b := range []branchInfo{from, to} {
		if b.GSTIN == "" {
			return true, invalid(map[string]string{"toBranchId": fmt.Sprintf(
				"%s is in %s and %s in %s. Goods sent to another state go on a tax invoice with integrated tax, which needs the GSTIN of both branches. Set the %s GSTIN of %s in Administration › Branches first.",
				to.Name, tax.StateName(to.StateCode), from.Name, tax.StateName(from.StateCode), tax.StateName(b.StateCode), b.Name)})
		}
	}
	return true, nil
}

func verb(a authz.Action) string {
	switch a {
	case authz.Create:
		return "create"
	case authz.Edit:
		return "edit"
	case authz.Approve:
		return "approve"
	case authz.Delete:
		return "delete or cancel"
	case authz.Print:
		return "print"
	}
	return "open"
}

func (d *docs) writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedDoc) error {
	for i, l := range p.lines {
		item := l.itemID
		if problem, err := lineMakerProblem(q.ctx, tx, &item, l.maker, l.pack); err != nil {
			return err
		} else if problem != "" {
			return invalid(map[string]string{fmt.Sprintf("lines.%d.manufacturerId", i): problem})
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO stock_doc_lines (doc_id, line_no, company_id, item_id, qty, rate, value, note)
			VALUES ($1, $2, $3, $4, $5::numeric, $6::numeric, $7::numeric, NULLIF($8, ''))`,
			id, i+1, q.company, l.itemID, tax.FormatFixed(l.qty, tax.ScaleQty), tax.Money(l.rate), tax.Money(l.value), l.note); err != nil {
			return err
		}
		if l.godown != nil {
			if err := stock.CheckGodown(q.ctx, tx, q.company, p.branch.ID, *l.godown); err != nil {
				return invalid(map[string]string{"godownId": err.Error()})
			}
			if _, err := tx.Exec(q.ctx, `UPDATE stock_doc_lines SET godown_id = $3 WHERE doc_id = $1 AND line_no = $2`, id, i+1, l.godown); err != nil {
				return err
			}
		}
		if l.maker != nil || l.pack != nil {
			if _, err := tx.Exec(q.ctx, `UPDATE stock_doc_lines SET manufacturer_id = $3, packing_size_id = $4 WHERE doc_id = $1 AND line_no = $2`,
				id, i+1, l.maker, l.pack); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *parsedDoc) toID() *uuid.UUID {
	if p.to.ID == uuid.Nil {
		return nil
	}
	return &p.to.ID
}

func (p *parsedDoc) details() map[string]any {
	m := map[string]any{"branch": p.branch.Name, "lines": len(p.lines)}
	if p.to.ID != uuid.Nil {
		m["toBranch"] = p.to.Name
	}
	if p.reason != nil {
		m["reason"] = stock.Reasons[*p.reason]
	}
	return m
}

func (d *docs) create(w http.ResponseWriter, r *http.Request) {
	var in docInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := d.parse(&in, begin(r).seesCost())
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	k, keyMsg := idem.CreateKey(r)
	if keyMsg != "" {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
			"idempotencyKey": "This stock document needs a safe request identity. Reload the page and try again.",
		})
		return
	}
	key := &k
	q := begin(r)
	id, err := uuid.NewV7()
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	status := http.StatusCreated
	find := func(tx pgx.Tx) error {
		return tx.QueryRow(q.ctx, `SELECT id FROM stock_docs WHERE idempotency_key = $1`, *key).Scan(&id)
	}
	err = d.h.tx(q, d.k.resource, authz.Create, func(tx pgx.Tx) error {
		if key != nil { // a repeated submit returns the document the first one made
			replay := func() (bool, error) {
				err := find(tx)
				if errors.Is(err, pgx.ErrNoRows) {
					return false, nil
				}
				if err != nil {
					return false, err
				}
				var branch uuid.UUID
				if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM stock_docs WHERE id = $1`, id).Scan(&branch); err != nil {
					return false, err
				}
				if !q.perms.CanSeeSaved(d.k.resource, branch, nil) {
					return false, forbidden("You cannot read this stock document.")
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
		}
		if err := d.resolve(q, tx, p, authz.Create); err != nil {
			return err
		}
		if err := d.holdCategory(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO stock_docs (id, company_id, kind, branch_id, to_branch_id, doc_date, reason, reference, notes, idempotency_key, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8, ''), NULLIF($9, ''), $10, $11)`,
			id, q.company, d.k.name, p.branch.ID, p.toID(), p.date, p.reason, p.ref, p.notes, key, q.p.UserID); err != nil {
			return err
		}
		if err := d.writeLines(q, tx, id, p); err != nil {
			return err
		}
		q.audit(tx, "inventory."+d.k.entity+"_created", d.k.entity, id.String(), p.details())
		return nil
	})
	var pgErr *pgconn.PgError
	if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
		status = http.StatusOK // a simultaneous submit with the same key got there first
		err = d.h.tx(q, d.k.resource, authz.Create, func(tx pgx.Tx) error {
			if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
				return err
			}
			return find(tx)
		})
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]any{"id": id})
}

// docState is what a change needs to know about a document, read under a row lock.
type docState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	to       *uuid.UUID
	number   *string
	date     time.Time
}

func (d *docs) lock(q *req, tx pgx.Tx, id uuid.UUID) (docState, error) {
	var s docState
	err := tx.QueryRow(q.ctx, `
		SELECT x.status, x.version, x.branch_id, b.name, x.to_branch_id, x.doc_no, x.doc_date
		  FROM stock_docs x JOIN branches b ON b.id = x.branch_id
		 WHERE x.id = $1 AND x.kind = $2 AND x.deleted_at IS NULL FOR UPDATE OF x`, id, d.k.name).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.to, &s.number, &s.date)
	return s, err
}

func (d *docs) update(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	var in docInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	p, fields := d.parse(&in, begin(r).seesCost())
	if len(fields) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
		return
	}
	q := begin(r)
	var version int
	err := d.h.tx(q, d.k.resource, authz.Edit, func(tx pgx.Tx) error {
		s, err := d.lock(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(d.k.resource, authz.Edit, s.branch) {
			return forbidden(fmt.Sprintf("You cannot edit %s at %s.", d.plural(), s.branchNm))
		}
		if s.status != "draft" {
			return conflict("not_draft", fmt.Sprintf("Only drafts can be edited. An approved %s can be cancelled and made again.", d.k.noun))
		}
		if in.Version != s.version {
			return conflict("stale", fmt.Sprintf("Someone else saved this %s after you opened it. Reload it to see their changes.", d.k.noun))
		}
		if err := d.resolve(q, tx, p, authz.Edit); err != nil {
			return err
		}
		if err := d.holdCategory(q, tx, p.branch.ID); err != nil {
			return err
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			UPDATE stock_docs SET branch_id = $2, to_branch_id = $3, doc_date = $4, reason = $5, reference = NULLIF($6, ''),
			       notes = NULLIF($7, ''), version = version + 1, updated_by = $8, updated_at = now()
			 WHERE id = $1`, id, p.branch.ID, p.toID(), p.date, p.reason, p.ref, p.notes, q.p.UserID); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `DELETE FROM stock_doc_lines WHERE doc_id = $1`, id); err != nil {
			return err
		}
		if err := d.writeLines(q, tx, id, p); err != nil {
			return err
		}
		version = s.version + 1
		q.audit(tx, "inventory."+d.k.entity+"_updated", d.k.entity, id.String(), p.details())
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
}

func (d *docs) approve(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	var in struct {
		Version               int  `json:"version"`
		OverrideNegativeStock bool `json:"overrideNegativeStock"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var number string
	err := d.h.tx(q, d.k.resource, authz.Approve, func(tx pgx.Tx) error {
		s, err := d.lock(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(d.k.resource, authz.Approve, s.branch) {
			return forbidden(fmt.Sprintf("You cannot approve %s at %s.", d.plural(), s.branchNm))
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.status != "draft" {
			return conflict("not_draft", fmt.Sprintf("This %s is already approved.", d.k.noun))
		}
		if err := d.holdCategory(q, tx, s.branch); err != nil {
			return err
		}
		var inactive []string
		rows, err := tx.Query(q.ctx, `
			SELECT DISTINCT i.name FROM stock_doc_lines l JOIN items i ON i.id = l.item_id
			 WHERE l.doc_id = $1 AND NOT i.is_active ORDER BY 1`, id)
		if err != nil {
			return err
		}
		if inactive, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			return err
		}
		if len(inactive) > 0 {
			return conflict("item_inactive", strings.Join(inactive, ", ")+" is marked inactive. Make the item active again before approving.")
		}
		if line, problem, err := firstLineMakerProblem(q.ctx, tx, "stock_doc_lines", "doc_id", id); err != nil {
			return err
		} else if problem != "" {
			return conflict("line_manufacturer", fmt.Sprintf("Line %d: %s", line, problem))
		}
		if s.date.After(tax.Today()) {
			return conflict("future_date", fmt.Sprintf("A %s dated in the future cannot be approved yet. Change its date or approve it on that day.", d.k.noun))
		}
		branches, err := d.h.companyBranches(q)
		if err != nil {
			return err
		}
		var from, to branchInfo
		for _, b := range branches {
			if b.ID == s.branch {
				from = b
			}
			if s.to != nil && b.ID == *s.to {
				to = b
			}
		}
		if !from.Active {
			return conflict("branch_closed", from.Name+" is closed.")
		}
		inter := false
		if s.to != nil { // the branches may have changed since the draft was saved
			if inter, err = transferRoute(from, to, s.date); err != nil {
				var ce *clientError
				if errors.As(err, &ce) {
					return conflict("branch_changed", ce.fields["toBranchId"])
				}
				return err
			}
			if err := opscope.CheckReady(q.ctx, tx, q.company, to.ID, to.Name); err != nil {
				return err
			}
		}
		overrode, err := d.checkStock(q, tx, id, from, s.date, in.OverrideNegativeStock)
		if err != nil {
			return err
		}

		var startMonth int
		if err := tx.QueryRow(q.ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, q.company).Scan(&startMonth); err != nil {
			return err
		}
		fy := tax.FiscalYear(s.date, startMonth)
		series, prefix := d.k.resource, d.k.prefix
		if inter { // a tax invoice, in a series of its own
			series, prefix = seriesTransferInvoice, "TI"
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
			ON CONFLICT DO NOTHING`, q.company, s.branch, series, fy); err != nil {
			return err
		}
		var n int
		// The row lock makes concurrent approvals wait, so numbers have no gaps or repeats.
		if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
			WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
			q.company, s.branch, series, fy).Scan(&n); err != nil {
			return err
		}
		number, err = codes.IssueNumber(from.Code, prefix, fy, n, s.date, fmt.Sprintf("%s/%s/%s/%04d", from.Code, prefix, fy, n))
		if err != nil {
			return conflict("number_refused", err.Error())
		}
		// A transfer leaves the sending branch now and reaches the receiving one when it confirms receipt.
		if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'posted', doc_no = $2, posted_by = $3, posted_at = now(),
			needs_receipt = (kind = 'transfer'), version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
			return err
		}
		if err := d.k.post(q.ctx, tx, id, q.p.UserID, false); err != nil {
			return err
		}
		if err := stock.PlaceDocMoves(q.ctx, tx, d.k.resource, id); err != nil {
			return err
		}
		if inter {
			if err := chargeIGST(q, tx, id, from, to); err != nil {
				return err
			}
		}
		if s.to != nil {
			if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET
				from_gstin = COALESCE(NULLIF(from_gstin, ''), document_gstin(company_id, branch_id)),
				to_gstin = COALESCE(NULLIF(to_gstin, ''), document_gstin(company_id, to_branch_id))
				WHERE id = $1`, id); err != nil {
				return err
			}
		}
		if err := ledger.Post(q.ctx, tx, d.k.resource, id, q.p.UserID); err != nil {
			return err
		}
		details := map[string]any{"number": number, "branch": from.Name}
		if s.to != nil {
			details["toBranch"] = to.Name
		}
		if inter {
			details["supply"] = "inter-state, tax invoice"
		}
		if overrode {
			details["negativeStockOverride"] = true
		}
		q.audit(tx, "inventory."+d.k.entity+"_approved", d.k.entity, id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

// checkStock refuses to take the sending branch below zero unless the branch is exempt or the
// caller overrides with the right. The items are locked first, so two approvals that draw on the
// same stock run one after the other.
func (d *docs) checkStock(q *req, tx pgx.Tx, id uuid.UUID, at branchInfo, on time.Time, override bool) (bool, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT l.item_id, (l.qty * 1000)::bigint FROM stock_doc_lines l
		 WHERE l.doc_id = $1 ORDER BY l.line_no`, id)
	if err != nil {
		return false, err
	}
	need := map[uuid.UUID]int64{}
	for rows.Next() {
		var item uuid.UUID
		var qty int64
		if err := rows.Scan(&item, &qty); err != nil {
			rows.Close()
			return false, err
		}
		if d.k.name == "transfer" || qty < 0 {
			if qty < 0 {
				qty = -qty
			}
			need[item] += qty
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
		Company: q.company, Branch: at.ID, BranchName: at.Name, On: on,
		Hard: true, Override: override, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, at.ID),
	}, need)
	if err != nil {
		return false, issueErr(err)
	}
	if err := d.checkMakers(q, tx, id, at.ID, on); err != nil {
		return false, err
	}
	return overrode, nil
}

// checkMakers refuses an outward line whose manufacturer and pack do not hold the quantity.
func (d *docs) checkMakers(q *req, tx pgx.Tx, id, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, (qty * 1000)::bigint, godown_id, manufacturer_id, packing_size_id
		  FROM stock_doc_lines WHERE doc_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	type line struct {
		item   uuid.UUID
		qty    int64
		godown *uuid.UUID
		maker  *uuid.UUID
		pack   *uuid.UUID
	}
	var lines []line
	for rows.Next() {
		var n line
		if err := rows.Scan(&n.item, &n.qty, &n.godown, &n.maker, &n.pack); err != nil {
			return err
		}
		lines = append(lines, n)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	need := map[string]int64{}
	type key struct {
		item   uuid.UUID
		godown *uuid.UUID
		maker  *uuid.UUID
		pack   *uuid.UUID
	}
	grouped := map[string]struct {
		key
		qty int64
	}{}
	for _, n := range lines {
		qty := n.qty
		if d.k.name == "transfer" || qty < 0 {
			if qty < 0 {
				qty = -qty
			}
		} else {
			continue
		}
		k := n.item.String() + "|" + uuidText(n.godown) + "|" + uuidText(n.maker) + "|" + uuidText(n.pack)
		g := grouped[k]
		g.key = key{n.item, n.godown, n.maker, n.pack}
		g.qty += qty
		grouped[k] = g
		need[k] = g.qty
	}
	godownNeed := map[string]struct {
		item   uuid.UUID
		godown *uuid.UUID
		qty    int64
	}{}
	for _, g := range grouped {
		k := g.item.String() + "|" + uuidText(g.godown)
		n := godownNeed[k]
		n.item, n.godown = g.item, g.godown
		n.qty += g.qty
		godownNeed[k] = n
		msg, err := stock.MakerShort(q.ctx, tx, branch, g.item, g.godown, g.maker, g.pack, g.qty, on)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("maker_short", msg)
		}
	}
	for _, n := range godownNeed {
		msg, err := stock.GodownShort(q.ctx, tx, branch, n.item, n.godown, n.qty, on, false)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("godown_short", msg)
		}
	}
	return nil
}

func uuidText(id *uuid.UUID) string {
	if id == nil {
		return ""
	}
	return id.String()
}

func (d *docs) checkCancelMakers(q *req, tx pgx.Tx, id, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, (qty * 1000)::bigint, godown_id, manufacturer_id, packing_size_id
		  FROM stock_doc_lines WHERE doc_id = $1 AND qty > 0`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	grouped := map[string]struct {
		item          uuid.UUID
		qty           int64
		godown, maker *uuid.UUID
		pack          *uuid.UUID
	}{}
	for rows.Next() {
		var item uuid.UUID
		var qty int64
		var godown, maker, pack *uuid.UUID
		if err := rows.Scan(&item, &qty, &godown, &maker, &pack); err != nil {
			return err
		}
		k := item.String() + "|" + uuidText(godown) + "|" + uuidText(maker) + "|" + uuidText(pack)
		g := grouped[k]
		g.item, g.godown, g.maker, g.pack = item, godown, maker, pack
		g.qty += qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, g := range grouped {
		msg, err := stock.MakerShort(q.ctx, tx, branch, g.item, g.godown, g.maker, g.pack, g.qty, on)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("maker_short", msg)
		}
	}
	return nil
}

// checkCancelStock refuses a cancel that would take a branch below zero: a positive adjustment
// coming back out, or a received transfer leaving the receiving branch.
func (d *docs) checkCancelStock(q *req, tx pgx.Tx, id uuid.UUID, s docState, override bool) (bool, error) {
	if d.k.name == "adjustment" {
		rows, err := tx.Query(q.ctx, `SELECT item_id, (qty * 1000)::bigint FROM stock_doc_lines WHERE doc_id = $1`, id)
		if err != nil {
			return false, err
		}
		need := map[uuid.UUID]int64{}
		for rows.Next() {
			var item uuid.UUID
			var qty int64
			if err := rows.Scan(&item, &qty); err != nil {
				rows.Close()
				return false, err
			}
			if qty > 0 {
				need[item] += qty
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return false, err
		}
		overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
			Company: q.company, Branch: s.branch, BranchName: s.branchNm, On: s.date,
			Hard: true, Override: override, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch),
		}, need)
		if err != nil {
			return false, issueErr(err)
		}
		if err := d.checkCancelMakers(q, tx, id, s.branch, s.date); err != nil {
			return false, err
		}
		if err := d.checkCancelGodowns(q, tx, id, s.branch, s.date); err != nil {
			return false, err
		}
		return overrode, nil
	}
	if s.to == nil {
		return false, nil
	}
	var received bool
	var toName string
	var on time.Time
	if err := tx.QueryRow(q.ctx, `
		SELECT (NOT needs_receipt OR received_at IS NOT NULL), COALESCE(d.received_date, d.doc_date), b.name
		  FROM stock_docs d JOIN branches b ON b.id = d.to_branch_id WHERE d.id = $1`, id).Scan(&received, &on, &toName); err != nil {
		return false, err
	}
	if !received {
		return false, nil
	}
	rows, err := tx.Query(q.ctx, `SELECT item_id, (qty * 1000)::bigint FROM stock_doc_lines WHERE doc_id = $1`, id)
	if err != nil {
		return false, err
	}
	need := map[uuid.UUID]int64{}
	for rows.Next() {
		var item uuid.UUID
		var qty int64
		if err := rows.Scan(&item, &qty); err != nil {
			rows.Close()
			return false, err
		}
		need[item] += qty
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	overrode, err := stock.CheckIssue(q.ctx, tx, stock.Issue{
		Company: q.company, Branch: *s.to, BranchName: toName, On: on,
		Hard: true, Override: override, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, *s.to),
	}, need)
	if err != nil {
		return false, issueErr(err)
	}
	if err := d.checkCancelGodowns(q, tx, id, *s.to, on); err != nil {
		return false, err
	}
	return overrode, nil
}

// checkCancelGodowns refuses a cancel that would take a named godown below the quantity
// the original inward move put there. Stock in another godown does not cover it.
func (d *docs) checkCancelGodowns(q *req, tx pgx.Tx, id, branch uuid.UUID, on time.Time) error {
	rows, err := tx.Query(q.ctx, `
		SELECT item_id, (qty * 1000)::bigint, godown_id
		  FROM stock_moves
		 WHERE doc_id = $1 AND branch_id = $2 AND NOT reversal AND qty > 0`, id, branch)
	if err != nil {
		return err
	}
	defer rows.Close()
	grouped := map[string]struct {
		item   uuid.UUID
		godown *uuid.UUID
		qty    int64
	}{}
	for rows.Next() {
		var item uuid.UUID
		var qty int64
		var godown *uuid.UUID
		if err := rows.Scan(&item, &qty, &godown); err != nil {
			return err
		}
		if godown == nil {
			continue
		}
		k := item.String() + godown.String()
		g := grouped[k]
		g.item, g.godown = item, godown
		g.qty += qty
		grouped[k] = g
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, g := range grouped {
		msg, err := stock.GodownShort(q.ctx, tx, branch, g.item, g.godown, g.qty, on, false)
		if err != nil {
			return err
		}
		if msg != "" {
			return conflict("godown_short", msg)
		}
	}
	return nil
}

// qtyText writes thousandths without trailing zeros: 12500 → "12.5".
func qtyText(v int64) string {
	s := tax.FormatFixed(v, tax.ScaleQty)
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

func (d *docs) cancel(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	var in struct {
		Reason                string `json:"reason"`
		OverrideNegativeStock bool   `json:"overrideNegativeStock"`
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
	err := d.h.tx(q, d.k.resource, authz.Delete, func(tx pgx.Tx) error {
		s, err := d.lock(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(d.k.resource, authz.Delete, s.branch) {
			return forbidden(fmt.Sprintf("You cannot cancel %s at %s.", d.plural(), s.branchNm))
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, s.branch, s.branchNm); err != nil {
			return err
		}
		if s.to != nil {
			if err := opscope.CheckReady(q.ctx, tx, q.company, *s.to, "the receiving branch"); err != nil {
				return err
			}
		}
		if s.status != "posted" {
			return conflict("not_posted", fmt.Sprintf("Only approved %s can be cancelled. A draft can be deleted.", d.plural()))
		}
		if msg, err := modguard.CheckCancel(q.ctx, tx, modguard.StockDoc, id); err != nil {
			return err
		} else if msg != "" {
			return conflict("module_voucher", msg)
		}
		overrode, err := d.checkCancelStock(q, tx, id, s, in.OverrideNegativeStock)
		if err != nil {
			return err
		}
		if d.k.resource == einvoice.DocTransfer {
			if ewb, err := einvoice.ActiveEWB(q.ctx, tx, einvoice.DocTransfer, id); err != nil {
				return err
			} else if ewb != "" {
				return conflict("ewaybill_active", "This transfer has e-way bill "+ewb+" on the portal. Cancel the e-way bill first, within 24 hours of making it.")
			}
		}
		if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
			cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if err := d.k.post(q.ctx, tx, id, q.p.UserID, true); err != nil {
			return err
		}
		if err := ledger.Reverse(q.ctx, tx, d.k.resource, id, q.p.UserID, in.Reason); err != nil {
			return err
		}
		if d.k.name == "transfer" { // the receiving branch's entry, if it confirmed receipt
			if err := ledger.Reverse(q.ctx, tx, ledger.SourceTransferReceipt, id, q.p.UserID, in.Reason); err != nil {
				return err
			}
		}
		details := map[string]any{"number": *s.number, "branch": s.branchNm, "reason": in.Reason}
		if overrode {
			details["negativeStockOverride"] = true
		}
		q.audit(tx, "inventory."+d.k.entity+"_cancelled", d.k.entity, id.String(), details)
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// receive records that the goods of an approved transfer reached the receiving branch: they come
// into its stock, at what they cost the sending branch, on the date of receipt. Whoever may make or
// approve transfers at the receiving branch can confirm it, its store staff included; a transfer is
// received once.
func (d *docs) receive(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	var in struct {
		Date    string `json:"date"`
		Note    string `json:"note"`
		Version int    `json:"version"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Note = strings.TrimSpace(in.Note)
	date, err := time.Parse(tax.DateLayout, in.Date)
	bad := map[string]string{}
	switch {
	case err != nil:
		bad["date"] = "Enter the date the goods arrived."
	case date.After(tax.Today()):
		bad["date"] = "The goods cannot arrive in the future."
	case tax.BeforeBooksStart(date):
		bad["date"] = "Use a date on or after 1 January 2008."
	}
	if httpx.CharCount(in.Note) > 500 {
		bad["note"] = "Keep it under 500 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	var number string
	err = d.h.tx(q, d.k.resource, authz.Read, func(tx pgx.Tx) error {
		var status, toName string
		var version int
		var to uuid.UUID
		var docNo *string
		var docDate time.Time
		var needs, received bool
		err := tx.QueryRow(q.ctx, `
			SELECT x.status, x.version, x.to_branch_id, tb.name, x.doc_no, x.doc_date, x.needs_receipt, x.received_at IS NOT NULL
			  FROM stock_docs x JOIN branches tb ON tb.id = x.to_branch_id
			 WHERE x.id = $1 AND x.kind = 'transfer' AND x.deleted_at IS NULL FOR UPDATE OF x`, id).
			Scan(&status, &version, &to, &toName, &docNo, &docDate, &needs, &received)
		if err != nil {
			return err
		}
		if !canReceive(q, d.k.resource, to) {
			return forbidden("You cannot receive transfers at " + toName + ".")
		}
		if err := opscope.CheckReady(q.ctx, tx, q.company, to, toName); err != nil {
			return err
		}
		if in.Version != 0 && in.Version != version {
			return conflict("stale", "This transfer changed since you opened it. Reload it and try again.")
		}
		switch {
		case status != "posted":
			return conflict("not_posted", "Only an approved transfer can be received.")
		case !needs || received:
			return conflict("already_received", "This transfer has already been received.")
		case date.Before(docDate):
			return invalid(map[string]string{"date": "The goods cannot arrive before the transfer date, " + docDate.Format("2 Jan 2006") + "."})
		}
		if err := ledger.CheckOpen(q.ctx, tx, q.company, date); err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET received_date = $2, received_by = $3, received_at = now(),
			receipt_note = NULLIF($4, ''), version = version + 1 WHERE id = $1`, id, date, q.p.UserID, in.Note); err != nil {
			return err
		}
		if err := stock.TransferReceived(q.ctx, tx, id, q.p.UserID); err != nil {
			return err
		}
		if err := stock.PlaceDocMoves(q.ctx, tx, d.k.resource, id); err != nil {
			return err
		}
		if err := ledger.Post(q.ctx, tx, ledger.SourceTransferReceipt, id, q.p.UserID); err != nil {
			return err
		}
		if docNo != nil {
			number = *docNo
		}
		q.audit(tx, "inventory."+d.k.entity+"_received", d.k.entity, id.String(), map[string]any{
			"number": number, "toBranch": toName, "date": in.Date})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
}

func (d *docs) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := urlID(w, r, "docID")
	if !ok {
		return
	}
	q := begin(r)
	err := d.h.tx(q, d.k.resource, authz.Delete, func(tx pgx.Tx) error {
		s, err := d.lock(q, tx, id)
		if err != nil {
			return err
		}
		if !q.perms.CanAt(d.k.resource, authz.Delete, s.branch) {
			return forbidden(fmt.Sprintf("You cannot delete %s at %s.", d.plural(), s.branchNm))
		}
		if s.status != "draft" {
			return conflict("not_draft", fmt.Sprintf("A numbered %s cannot be deleted. Cancel it instead.", d.k.noun))
		}
		if _, err := tx.Exec(q.ctx, `UPDATE stock_docs SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
			id, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "inventory."+d.k.entity+"_deleted", d.k.entity, id.String(), map[string]any{"branch": s.branchNm})
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// canReceive is whether the user may confirm that a transfer reached the branch.
func canReceive(q *req, resource string, to uuid.UUID) bool {
	return q.perms.CanAt(resource, authz.Create, to) || q.perms.CanAt(resource, authz.Approve, to)
}

// seriesTransferInvoice numbers transfers to another state, which are tax invoices.
const seriesTransferInvoice = "inventory.stock_transfer_invoice"

// chargeIGST works out the integrated tax of an approved transfer to another state, at each item's
// GST rate on the cost its line left at, and records both registrations on it.
func chargeIGST(q *req, tx pgx.Tx, id uuid.UUID, from, to branchInfo) error {
	if _, err := tx.Exec(q.ctx, `
		UPDATE stock_doc_lines l SET hsn_code = i.hsn_code, gst_rate = i.gst_rate, igst = round(l.value * i.gst_rate / 100, 2)
		  FROM items i WHERE i.id = l.item_id AND l.doc_id = $1`, id); err != nil {
		return err
	}
	_, err := tx.Exec(q.ctx, `
		UPDATE stock_docs SET supply_type = 'inter', from_gstin = $2, to_gstin = $3,
		       igst = (SELECT COALESCE(sum(igst), 0) FROM stock_doc_lines WHERE doc_id = $1)
		 WHERE id = $1`, id, from.GSTIN, to.GSTIN)
	return err
}

func (d *docs) holdCategory(q *req, tx pgx.Tx, branch uuid.UUID) error {
	cat := category.Adjustment
	if d.k.name == "transfer" {
		cat = category.Inventory
	}
	msg, err := category.Hold(q.ctx, tx, q.company, &branch, cat)
	if err != nil {
		return err
	}
	if msg != "" {
		return conflict("category_held", msg)
	}
	return nil
}
