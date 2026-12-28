package notes

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"spjerp/internal/opscope"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"spjerp/internal/authz"
	"spjerp/internal/codes"
	"spjerp/internal/einvoice"
	"spjerp/internal/httpx"
	"spjerp/internal/idem"
	"spjerp/internal/ledger"
	"spjerp/internal/stock"
	"spjerp/internal/tax"
)

type lineInput struct {
	DocLineNo int     `json:"docLineNo"`
	Quantity  tax.Dec `json:"quantity"`
	Rate      tax.Dec `json:"rate"`
}

type noteInput struct {
	DocID    uuid.UUID   `json:"docId"`
	NoteDate string      `json:"noteDate"`
	Reason   string      `json:"reason"`
	Notes    string      `json:"notes"`
	Lines    []lineInput `json:"lines"`
	Version  int         `json:"version"`
}

type parsedLine struct {
	docLine   int
	qty, rate int64
}

type parsedNote struct {
	in      noteInput
	date    time.Time
	notes   string
	lines   []parsedLine
	doc     *docState
	amounts []tax.Line
	totals  tax.Totals
}

func (in *noteInput) parse() (*parsedNote, map[string]string) {
	p := &parsedNote{in: *in}
	f := map[string]string{}
	var err error
	if in.DocID == uuid.Nil {
		f["docId"] = "Choose the document."
	}
	if _, ok := reasons[in.Reason]; !ok {
		f["reason"] = "Choose a reason."
	}
	if p.date, err = time.Parse(tax.DateLayout, in.NoteDate); err != nil {
		f["noteDate"] = "Enter the date."
	} else if p.date.After(tax.Today()) {
		f["noteDate"] = "It cannot be in the future."
	} else if tax.BeforeBooksStart(p.date) {
		f["noteDate"] = "Use a date on or after 1 January 2008."
	}
	p.notes = strings.TrimSpace(in.Notes)
	if httpx.CharCount(p.notes) > 1000 {
		f["notes"] = "Keep it under 1,000 characters."
	}
	if len(in.Lines) == 0 {
		f["lines"] = "Add at least one line."
	}
	seen := map[int]bool{}
	for i, l := range in.Lines {
		key := fmt.Sprintf("lines.%d.", i)
		pl := parsedLine{docLine: l.DocLineNo}
		if seen[l.DocLineNo] {
			f[key+"docLineNo"] = "This line is already on the note."
		}
		seen[l.DocLineNo] = true
		if pl.qty, err = tax.ParseFixed(string(l.Quantity), tax.ScaleQty); err != nil || pl.qty <= 0 {
			f[key+"quantity"] = "Enter a quantity above 0, up to 3 decimals."
		}
		if pl.rate, err = tax.ParseFixed(string(l.Rate), tax.ScaleMoney); err != nil || pl.rate <= 0 {
			f[key+"rate"] = "Enter a rate above 0, up to 2 decimals."
		}
		p.lines = append(p.lines, pl)
	}
	return p, f
}

// docState is the invoice or bill a note reduces, read under a row lock so two notes against the
// same document are checked one after the other.
type docState struct {
	id        uuid.UUID
	number    *string
	status    string
	date      time.Time
	branch    uuid.UUID
	branchNm  string
	typeID    uuid.UUID
	partyID   uuid.UUID
	party     json.RawMessage
	partyName string
	pos       string
	intra     bool
	reverse   bool
	lines     map[int]docLine
	order     []int
}

type docLine struct {
	no                   int
	itemID               *uuid.UUID
	desc, hsn, unit      string
	qty, rate, disc, gst int64
	taxable              int64
	usedQty, usedTaxable int64 // by other approved notes
}

func lockDoc(q *req, tx pgx.Tx, k *kind, id uuid.UUID, exclude uuid.UUID) (*docState, error) {
	d := &docState{id: id, lines: map[int]docLine{}}
	rc := "false"
	if k.purchase {
		rc = "d.reverse_charge"
	}
	var supply string
	err := tx.QueryRow(q.ctx, `
		SELECT d.`+k.docNo+`, d.status, d.`+k.docDate+`, d.branch_id, b.name, d.business_type_id, d.`+k.partyCol+`, d.`+k.partyJSON+`,
		       COALESCE(d.`+k.partyJSON+`->>'name', ''), d.place_of_supply, d.supply_type, `+rc+`
		  FROM `+k.docTable+` d JOIN branches b ON b.id = d.branch_id
		 WHERE d.id = $1 AND d.deleted_at IS NULL FOR UPDATE OF d`, id).
		Scan(&d.number, &d.status, &d.date, &d.branch, &d.branchNm, &d.typeID, &d.partyID, &d.party, &d.partyName, &d.pos, &supply, &d.reverse)
	if err != nil {
		return nil, err
	}
	d.intra = supply == "intra"
	rows, err := tx.Query(q.ctx, `
		SELECT l.line_no, l.item_id, l.description, l.hsn_code, l.unit, (l.quantity * 1000)::bigint, (l.rate * 100)::bigint,
		       (l.discount_pct * 100)::bigint, (l.gst_rate * 100)::bigint, (l.taxable * 100)::bigint,
		       (COALESCE(sum(nl.quantity) FILTER (WHERE n.reason = 'return'), 0) * 1000)::bigint,
		       (COALESCE(sum(nl.taxable), 0) * 100)::bigint
		  FROM `+k.lineTable+` l
		  LEFT JOIN notes n ON n.`+k.noteFK+` = l.`+k.lineFK+` AND n.status = 'posted' AND n.deleted_at IS NULL AND n.id <> $2
		  LEFT JOIN note_lines nl ON nl.note_id = n.id AND nl.doc_line_no = l.line_no
		 WHERE l.`+k.lineFK+` = $1
		 GROUP BY l.line_no, l.item_id, l.description, l.hsn_code, l.unit, l.quantity, l.rate, l.discount_pct, l.gst_rate, l.taxable
		 ORDER BY l.line_no`, id, exclude)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (docLine, error) {
		var l docLine
		err := r.Scan(&l.no, &l.itemID, &l.desc, &l.hsn, &l.unit, &l.qty, &l.rate, &l.disc, &l.gst, &l.taxable, &l.usedQty, &l.usedTaxable)
		return l, err
	})
	if err != nil {
		return nil, err
	}
	for _, l := range list {
		d.lines[l.no] = l
		d.order = append(d.order, l.no)
	}
	return d, nil
}

// check holds the parsed note against its document and works out the tax. exclude is the note
// itself, so its own approved lines (none while a draft) are not counted twice.
func (h *Handler) check(q *req, tx pgx.Tx, k *kind, p *parsedNote, action authz.Action, exclude uuid.UUID) error {
	d, err := lockDoc(q, tx, k, p.in.DocID, exclude)
	if errors.Is(err, pgx.ErrNoRows) {
		return invalid(map[string]string{"docId": "Choose an approved " + k.docLabel + " of this company."})
	}
	if err != nil {
		return err
	}
	if d.status != "posted" {
		return invalid(map[string]string{"docId": "A " + k.label + " can only be made against an approved " + k.docLabel + "."})
	}
	partyTable, who := "customers", "customer"
	if k.purchase {
		partyTable, who = "suppliers", "supplier"
	}
	var partyActive bool
	if err := tx.QueryRow(q.ctx, `SELECT is_active FROM `+partyTable+` WHERE id = $1`, d.partyID).Scan(&partyActive); err != nil {
		return err
	}
	if !partyActive {
		return conflict("party_inactive", d.partyName+" is marked inactive. Make the "+who+" active again before saving this "+k.label+".")
	}
	if !q.perms.CanAt(k.resource, action, d.branch) {
		return forbidden(fmt.Sprintf("You cannot %s %ss at %s.", verb(action), k.label, d.branchNm))
	}
	// A note keeps its document's branch and line of business. When enforced, the document's
	// combination must still be mapped and the right there must come from a grant whose place is
	// stated, at this note's own create, edit and approval.
	if err := opscope.Check(q.ctx, tx, q.perms, k.resource, action, d.branch, d.branchNm, d.typeID); err != nil {
		return err
	}
	if p.date.Before(d.date) {
		return invalid(map[string]string{"noteDate": fmt.Sprintf("It cannot be before the %s date, %s.", k.docLabel, d.date.Format("2 Jan 2006"))})
	}
	p.doc = d
	bad := map[string]string{}
	p.amounts = make([]tax.Line, len(p.lines))
	for i, l := range p.lines {
		key := fmt.Sprintf("lines.%d.", i)
		dl, ok := d.lines[l.docLine]
		if !ok {
			bad[key+"docLineNo"] = "This line is not on the " + k.docLabel + "."
			continue
		}
		if p.in.Reason == "return" {
			if left := dl.qty - dl.usedQty; l.qty > left {
				bad[key+"quantity"] = fmt.Sprintf("At most %s %s is left to return on this line.", tax.FormatFixed(left, tax.ScaleQty), dl.unit)
			}
		} else if l.qty > dl.qty {
			bad[key+"quantity"] = fmt.Sprintf("The %s has %s %s on this line.", k.docLabel, tax.FormatFixed(dl.qty, tax.ScaleQty), dl.unit)
		}
		a := tax.ComputeLineOn(d.date, l.qty, l.rate, dl.disc, dl.gst, d.intra)
		if left := dl.taxable - dl.usedTaxable; a.Taxable > left {
			bad[key+"rate"] = fmt.Sprintf("This would take off %s, but only %s of the line's value is left to credit.", tax.Money(a.Taxable), tax.Money(left))
		}
		p.amounts[i] = a
	}
	if len(bad) > 0 {
		return invalid(bad)
	}
	p.totals = tax.ComputeTotalsRC(p.amounts, d.reverse)
	return nil
}

func writeLines(q *req, tx pgx.Tx, id uuid.UUID, p *parsedNote) error {
	for i, l := range p.lines {
		dl, a := p.doc.lines[l.docLine], p.amounts[i]
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO note_lines (note_id, line_no, company_id, doc_line_no, item_id, description, hsn_code, quantity, unit, rate,
			                        discount_pct, taxable, gst_rate, cgst, sgst, igst, total)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8::numeric, $9, $10::numeric, $11::numeric, $12::numeric, $13::numeric,
			        $14::numeric, $15::numeric, $16::numeric, $17::numeric)`,
			id, i+1, q.company, l.docLine, dl.itemID, dl.desc, dl.hsn, tax.FormatFixed(l.qty, tax.ScaleQty), dl.unit, tax.Money(l.rate),
			tax.FormatFixed(dl.disc, tax.ScalePct), tax.Money(a.Taxable), tax.FormatFixed(dl.gst, tax.ScalePct),
			tax.Money(a.CGST), tax.Money(a.SGST), tax.Money(a.IGST), tax.Money(a.Total)); err != nil {
			return err
		}
	}
	return nil
}

func supply(intra bool) string {
	if intra {
		return "intra"
	}
	return "inter"
}

func (h *Handler) create(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in noteInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		p, fields := in.parse()
		if len(fields) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
			return
		}
		v, keyMsg := idem.CreateKey(r)
		if keyMsg != "" {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", map[string]string{
				"idempotencyKey": "This note needs a safe request identity. Reload the page and try again.",
			})
			return
		}
		key := &v
		q := begin(r)
		id, err := uuid.NewV7()
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		status := http.StatusCreated
		findKey := func(tx pgx.Tx) error {
			return tx.QueryRow(q.ctx, `SELECT id FROM notes WHERE idempotency_key = $1 AND kind = $2`, *key, k.key).Scan(&id)
		}
		err = h.tx(q, k.resource, authz.Create, func(tx pgx.Tx) error {
			if key != nil {
				replay := func() (bool, error) {
					var kind string
					err := tx.QueryRow(q.ctx, `SELECT id, kind FROM notes WHERE idempotency_key = $1`, *key).Scan(&id, &kind)
					if errors.Is(err, pgx.ErrNoRows) {
						return false, nil
					}
					if err != nil {
						return false, err
					}
					if kind != k.key {
						return false, idem.ErrOtherTarget
					}
					var branch uuid.UUID
					if err := tx.QueryRow(q.ctx, `SELECT branch_id FROM notes WHERE id = $1`, id).Scan(&branch); err != nil {
						return false, err
					}
					if !q.perms.CanSeeSaved(k.resource, branch, nil) {
						return false, forbidden("You cannot read this note.")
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
			if err := h.check(q, tx, k, p, authz.Create, id); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
				return err
			}
			d, t := p.doc, p.totals
			if _, err := tx.Exec(q.ctx, `
				INSERT INTO notes (id, company_id, branch_id, business_type_id, kind, note_date, `+k.noteFK+`, `+k.partyCol+`, party,
				       place_of_supply, supply_type, reverse_charge, reason, notes, subtotal, cgst, sgst, igst, round_off, total,
				       idempotency_key, created_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, NULLIF($14, ''), $15::numeric, $16::numeric,
				        $17::numeric, $18::numeric, $19::numeric, $20::numeric, $21, $22)`,
				id, q.company, d.branch, d.typeID, k.key, p.date, d.id, d.partyID, d.party, d.pos, supply(d.intra), d.reverse,
				p.in.Reason, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
				tax.Money(t.RoundOff), tax.Money(t.Total), key, q.p.UserID); err != nil {
				return err
			}
			if err := writeLines(q, tx, id, p); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_created", id.String(), map[string]any{k.docLabel: d.number, "party": d.partyName, "total": tax.Money(t.Total)})
			return nil
		})
		var pgErr *pgconn.PgError
		if key != nil && errors.As(err, &pgErr) && pgErr.Code == "23505" && strings.Contains(pgErr.ConstraintName, "idempotency") {
			status = http.StatusOK
			err = h.tx(q, k.resource, authz.Create, func(tx pgx.Tx) error {
				if err := idem.SameReq(q.ctx, tx, q.company, key, r, httpx.Raw(r)); err != nil {
					return err
				}
				return findKey(tx)
			})
		}
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, status, map[string]any{"id": id})
	}
}

type noteState struct {
	status   string
	version  int
	branch   uuid.UUID
	branchNm string
	number   *string
	docID    uuid.UUID
	party    string
	total    string
	date     time.Time
	reason   string
	typeID   uuid.UUID
}

func lockNote(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (noteState, error) {
	var s noteState
	err := tx.QueryRow(q.ctx, `
		SELECT n.status, n.version, n.branch_id, b.name, n.note_no, n.`+k.noteFK+`, n.party->>'name', n.total::text, n.note_date, n.reason, n.business_type_id
		  FROM notes n JOIN branches b ON b.id = n.branch_id
		 WHERE n.id = $1 AND n.kind = $2 AND n.deleted_at IS NULL FOR UPDATE OF n`, id, k.key).
		Scan(&s.status, &s.version, &s.branch, &s.branchNm, &s.number, &s.docID, &s.party, &s.total, &s.date, &s.reason, &s.typeID)
	return s, err
}

func (h *Handler) update(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
		if !ok {
			return
		}
		var in noteInput
		if !httpx.Decode(w, r, &in) {
			return
		}
		p, fields := in.parse()
		if len(fields) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", fields)
			return
		}
		q := begin(r)
		var version int
		err := h.tx(q, k.resource, authz.Edit, func(tx pgx.Tx) error {
			s, err := lockNote(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Edit, s.branch) {
				return forbidden(fmt.Sprintf("You cannot edit %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "Only drafts can be edited. An approved "+k.label+" can be cancelled and made again.")
			}
			if in.Version != s.version {
				return conflict("stale", "Someone else saved this "+k.label+" after you opened it. Reload it to see their changes.")
			}
			if in.DocID != s.docID {
				return invalid(map[string]string{"docId": "The " + k.docLabel + " of a note cannot be changed. Delete this draft and make a new one."})
			}
			if err := h.check(q, tx, k, p, authz.Edit, id); err != nil {
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, p.date); err != nil {
				return err
			}
			t := p.totals
			if _, err := tx.Exec(q.ctx, `
				UPDATE notes SET note_date = $2, reason = $3, notes = NULLIF($4, ''), subtotal = $5::numeric, cgst = $6::numeric,
				       sgst = $7::numeric, igst = $8::numeric, round_off = $9::numeric, total = $10::numeric,
				       version = version + 1, updated_by = $11, updated_at = now()
				 WHERE id = $1`,
				id, p.date, p.in.Reason, p.notes, tax.Money(t.Subtotal), tax.Money(t.CGST), tax.Money(t.SGST), tax.Money(t.IGST),
				tax.Money(t.RoundOff), tax.Money(t.Total), q.p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `DELETE FROM note_lines WHERE note_id = $1`, id); err != nil {
				return err
			}
			if err := writeLines(q, tx, id, p); err != nil {
				return err
			}
			version = s.version + 1
			q.audit(tx, k.resource+"_updated", id.String(), map[string]any{"party": s.party, "total": tax.Money(t.Total)})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"id": id, "version": version})
	}
}

// storedInput reads a draft note back as input, to check it again at approval.
func storedInput(q *req, tx pgx.Tx, id uuid.UUID, s noteState) (*parsedNote, error) {
	p := &parsedNote{in: noteInput{DocID: s.docID, Reason: s.reason}, date: s.date}
	rows, err := tx.Query(q.ctx, `SELECT doc_line_no, (quantity * 1000)::bigint, (rate * 100)::bigint FROM note_lines
		WHERE note_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	p.lines, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (parsedLine, error) {
		var l parsedLine
		err := r.Scan(&l.docLine, &l.qty, &l.rate)
		return l, err
	})
	return p, err
}

func (h *Handler) approve(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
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
		err := h.tx(q, k.resource, authz.Approve, func(tx pgx.Tx) error {
			s, err := lockNote(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Approve, s.branch) {
				return forbidden(fmt.Sprintf("You cannot approve %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "This "+k.label+" is already approved.")
			}
			partyTable, who := "customers", "customer"
			if k.purchase {
				partyTable, who = "suppliers", "supplier"
			}
			var partyActive bool
			var partyName string
			if err := tx.QueryRow(q.ctx, `SELECT p.is_active, p.name FROM notes n JOIN `+partyTable+` p ON p.id = n.`+k.partyCol+` WHERE n.id = $1`, id).Scan(&partyActive, &partyName); err != nil {
				return err
			}
			if !partyActive {
				return conflict("party_inactive", partyName+" is marked inactive. Make the "+who+" active again before approving.")
			}
			if s.date.After(tax.Today()) {
				return conflict("future", "This "+k.label+" is dated in the future. Edit its date first.")
			}
			if err := opscope.Check(q.ctx, tx, q.perms, k.resource, authz.Approve, s.branch, s.branchNm, s.typeID); err != nil {
				return err
			}
			if err := opscope.CheckLimit(q.perms, k.resource, s.branch, s.typeID, s.total); err != nil {
				return err
			}
			// Other notes may have been approved since this draft was saved: check the limits again.
			p, err := storedInput(q, tx, id, s)
			if err != nil {
				return err
			}
			if err := h.check(q, tx, k, p, authz.Approve, id); err != nil {
				var ce *clientError
				if errors.As(err, &ce) && ce.code == "validation" {
					return conflict("over_limit", "Other notes approved since this draft was saved leave less to credit on the "+
						k.docLabel+". Edit the draft and try again.")
				}
				return err
			}
			if err := ledger.CheckOpen(q.ctx, tx, q.company, s.date); err != nil {
				return err
			}
			var startMonth int
			var branchCode string
			if err := tx.QueryRow(q.ctx, `SELECT c.fiscal_year_start, b.code FROM companies c JOIN branches b ON b.company_id = c.id
				WHERE c.id = $1 AND b.id = $2`, q.company, s.branch).Scan(&startMonth, &branchCode); err != nil {
				return err
			}
			fy := tax.FiscalYear(s.date, startMonth)
			if _, err := tx.Exec(q.ctx, `INSERT INTO number_series (company_id, branch_id, doc_type, fiscal_year) VALUES ($1, $2, $3, $4)
				ON CONFLICT DO NOTHING`, q.company, s.branch, k.resource, fy); err != nil {
				return err
			}
			var n int
			if err := tx.QueryRow(q.ctx, `UPDATE number_series SET next_no = next_no + 1
				WHERE company_id = $1 AND branch_id = $2 AND doc_type = $3 AND fiscal_year = $4 RETURNING next_no - 1`,
				q.company, s.branch, k.resource, fy).Scan(&n); err != nil {
				return err
			}
			number, err = codes.IssueNumber(branchCode, k.prefix, fy, n, s.date, fmt.Sprintf("%s/%s/%s/%04d", branchCode, k.prefix, fy, n))
			if err != nil {
				return conflict("number_refused", err.Error())
			}
			if _, err := tx.Exec(q.ctx, `UPDATE notes SET status = 'posted', note_no = $2, posted_by = $3, posted_at = now(),
				version = version + 1 WHERE id = $1`, id, number, q.p.UserID); err != nil {
				return err
			}
			overrode := false
			if k.resource == "purchase.debit_note" && s.reason == "return" {
				need, err := stock.DebitReturnNeed(q.ctx, tx, id)
				if err != nil {
					return err
				}
				overrode, err = stock.CheckIssue(q.ctx, tx, stock.Issue{
					Company: q.company, Branch: s.branch, BranchName: s.branchNm, TypeID: &s.typeID, On: s.date,
					Hard: true, Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch),
				}, need)
				if err != nil {
					return issueErr(err)
				}
				if err := stock.NoteMakersShort(q.ctx, tx, id, s.branch, s.date); err != nil {
					return issueErr(err)
				}
				if err := stock.NoteGodownShort(q.ctx, tx, id, s.branch, s.date); err != nil {
					return issueErr(err)
				}
			}
			if err := stock.Note(q.ctx, tx, id, q.p.UserID, false); err != nil {
				return err
			}
			if err := stock.PlaceNoteMoves(q.ctx, tx, id); err != nil {
				return err
			}
			if err := stock.PlaceNoteGodowns(q.ctx, tx, id); err != nil {
				return err
			}
			if err := ledger.Post(q.ctx, tx, k.resource, id, q.p.UserID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE `+k.docTable+` SET amount_credited = amount_credited + $2::numeric WHERE id = $1`,
				s.docID, s.total); err != nil {
				return err
			}
			details := map[string]any{"number": number, k.docLabel: p.doc.number, "party": s.party, "total": s.total}
			if overrode {
				details["negativeStockOverride"] = true
			}
			q.audit(tx, k.resource+"_approved", id.String(), details)
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"number": number})
	}
}

func (h *Handler) cancel(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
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
		err := h.tx(q, k.resource, authz.Delete, func(tx pgx.Tx) error {
			s, err := lockNote(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Delete, s.branch) {
				return forbidden(fmt.Sprintf("You cannot cancel %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "posted" {
				return conflict("not_posted", "Only approved "+k.label+"s can be cancelled. A draft can be deleted.")
			}
			if k.resource == einvoice.DocCreditNote {
				if irn, err := einvoice.Active(q.ctx, tx, einvoice.DocCreditNote, id); err != nil {
					return err
				} else if irn != "" {
					return conflict("einvoice_active", "This credit note has an e-invoice on the GST portal. Cancel the e-invoice first, within 24 hours of generating it.")
				}
			}
			// Lock the document too, as approval does.
			if _, err := tx.Exec(q.ctx, `SELECT 1 FROM `+k.docTable+` WHERE id = $1 FOR UPDATE`, s.docID); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE notes SET status = 'cancelled', cancelled_by = $2, cancelled_at = now(),
				cancel_reason = $3, version = version + 1 WHERE id = $1`, id, q.p.UserID, in.Reason); err != nil {
				return err
			}
			overrode := false
			if k.resource == "sales.credit_note" && s.reason == "return" {
				need, err := stock.CreditCancelNeed(q.ctx, tx, id)
				if err != nil {
					return err
				}
				overrode, err = stock.CheckIssue(q.ctx, tx, stock.Issue{
					Company: q.company, Branch: s.branch, BranchName: s.branchNm, TypeID: &s.typeID, On: s.date,
					Hard: true, Override: in.OverrideNegativeStock, CanOverride: q.perms.CanAt(stock.NegativeStock, authz.Approve, s.branch),
				}, need)
				if err != nil {
					return issueErr(err)
				}
				if err := stock.NoteMakersShort(q.ctx, tx, id, s.branch, s.date); err != nil {
					return issueErr(err)
				}
				if err := stock.CreditCancelGodownShort(q.ctx, tx, id, s.branch, s.date); err != nil {
					return issueErr(err)
				}
			}
			if err := stock.Note(q.ctx, tx, id, q.p.UserID, true); err != nil {
				return err
			}
			if err := ledger.Reverse(q.ctx, tx, k.resource, id, q.p.UserID, in.Reason); err != nil {
				return err
			}
			if _, err := tx.Exec(q.ctx, `UPDATE `+k.docTable+` SET amount_credited = amount_credited - $2::numeric WHERE id = $1`,
				s.docID, s.total); err != nil {
				return err
			}
			details := map[string]any{"number": *s.number, "party": s.party, "reason": in.Reason}
			if overrode {
				details["negativeStockOverride"] = true
			}
			q.audit(tx, k.resource+"_cancelled", id.String(), details)
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

func (h *Handler) remove(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
		if !ok {
			return
		}
		q := begin(r)
		err := h.tx(q, k.resource, authz.Delete, func(tx pgx.Tx) error {
			s, err := lockNote(q, tx, k, id)
			if err != nil {
				return err
			}
			if !q.perms.CanAt(k.resource, authz.Delete, s.branch) {
				return forbidden(fmt.Sprintf("You cannot delete %ss at %s.", k.label, s.branchNm))
			}
			if s.status != "draft" {
				return conflict("not_draft", "A numbered "+k.label+" cannot be deleted. Cancel it instead.")
			}
			if _, err := tx.Exec(q.ctx, `UPDATE notes SET deleted_at = now(), deleted_by = $2, updated_by = $2, updated_at = now() WHERE id = $1`,
				id, q.p.UserID); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_deleted", id.String(), map[string]any{"party": s.party, "total": s.total})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
