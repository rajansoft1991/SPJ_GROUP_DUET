package notes

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/einvoice"
	"spjerp/internal/exportcap"
	"spjerp/internal/httpx"
	"spjerp/internal/listbranch"
	"spjerp/internal/listcols"
	"spjerp/internal/opscope"
	"spjerp/internal/partysnap"
	"spjerp/internal/tax"
)

type ref struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code,omitempty"`
	Name string    `json:"name"`
}

type docRef struct {
	ID     uuid.UUID `json:"id"`
	Number *string   `json:"number"`
	Date   string    `json:"date"`
	Status string    `json:"status"`
	Total  string    `json:"total"`
}

type lineView struct {
	DocLineNo   int        `json:"docLineNo"`
	ItemID      *uuid.UUID `json:"itemId"`
	Description string     `json:"description"`
	HSN         string     `json:"hsn"`
	Quantity    string     `json:"quantity"`
	Unit        string     `json:"unit"`
	Rate        string     `json:"rate"`
	DiscountPct string     `json:"discountPct"`
	Taxable     string     `json:"taxable"`
	GSTRate     string     `json:"gstRate"`
	CGST        string     `json:"cgst"`
	SGST        string     `json:"sgst"`
	IGST        string     `json:"igst"`
	Total       string     `json:"total"`
}

type noteView struct {
	ID            uuid.UUID       `json:"id"`
	Kind          string          `json:"kind"`
	Number        *string         `json:"number"`
	Status        string          `json:"status"`
	Branch        ref             `json:"branch"`
	BusinessType  ref             `json:"businessType"`
	Document      docRef          `json:"document"`
	PartyID       uuid.UUID       `json:"partyId"`
	Party         json.RawMessage `json:"party"`
	NoteDate      string          `json:"noteDate"`
	PlaceOfSupply string          `json:"placeOfSupply"`
	PlaceName     string          `json:"placeOfSupplyName"`
	SupplyType    string          `json:"supplyType"`
	ReverseCharge bool            `json:"reverseCharge"`
	Reason        string          `json:"reason"`
	ReasonLabel   string          `json:"reasonLabel"`
	Notes         string          `json:"notes"`
	Lines         []lineView      `json:"lines"`
	Subtotal      string          `json:"subtotal"`
	CGST          string          `json:"cgst"`
	SGST          string          `json:"sgst"`
	IGST          string          `json:"igst"`
	RoundOff      string          `json:"roundOff"`
	Total         string          `json:"total"`
	Version       int             `json:"version"`
	CreatedBy     string          `json:"createdBy"`
	CreatedAt     time.Time       `json:"createdAt"`
	UpdatedBy     *string         `json:"updatedBy"`
	UpdatedAt     *time.Time      `json:"updatedAt"`
	PostedBy      *string         `json:"postedBy"`
	PostedAt      *time.Time      `json:"postedAt"`
	CancelledBy   *string         `json:"cancelledBy"`
	CancelledAt   *time.Time      `json:"cancelledAt"`
	CancelReason  *string         `json:"cancelReason"`
	Can           map[string]bool `json:"can"`
}

func (h *Handler) load(q *req, tx pgx.Tx, k *kind, id uuid.UUID) (*noteView, error) {
	v := &noteView{}
	err := tx.QueryRow(q.ctx, `
		SELECT n.id, n.kind, n.note_no, n.status, b.id, b.code, b.name, t.id, t.name,
		       d.id, d.`+k.docNo+`, to_char(d.`+k.docDate+`, 'YYYY-MM-DD'), d.status, d.total::text,
		       n.`+k.partyCol+`, n.party, to_char(n.note_date, 'YYYY-MM-DD'), n.place_of_supply, n.supply_type, n.reverse_charge,
		       n.reason, COALESCE(n.notes, ''), n.subtotal::text, n.cgst::text, n.sgst::text, n.igst::text, n.round_off::text, n.total::text,
		       n.version, cu.full_name, n.created_at, uu.full_name, n.updated_at, pu.full_name, n.posted_at, xu.full_name, n.cancelled_at,
		       n.cancel_reason
		  FROM notes n
		  JOIN `+k.docTable+` d  ON d.id = n.`+k.noteFK+`
		  JOIN branches b       ON b.id = n.branch_id
		  JOIN business_types t ON t.id = n.business_type_id
		  JOIN users cu         ON cu.id = n.created_by
		  LEFT JOIN users uu    ON uu.id = n.updated_by
		  LEFT JOIN users pu    ON pu.id = n.posted_by
		  LEFT JOIN users xu    ON xu.id = n.cancelled_by
		 WHERE n.id = $1 AND n.kind = $2 AND n.deleted_at IS NULL`, id, k.key).
		Scan(&v.ID, &v.Kind, &v.Number, &v.Status, &v.Branch.ID, &v.Branch.Code, &v.Branch.Name, &v.BusinessType.ID, &v.BusinessType.Name,
			&v.Document.ID, &v.Document.Number, &v.Document.Date, &v.Document.Status, &v.Document.Total,
			&v.PartyID, &v.Party, &v.NoteDate, &v.PlaceOfSupply, &v.SupplyType, &v.ReverseCharge, &v.Reason, &v.Notes,
			&v.Subtotal, &v.CGST, &v.SGST, &v.IGST, &v.RoundOff, &v.Total, &v.Version,
			&v.CreatedBy, &v.CreatedAt, &v.UpdatedBy, &v.UpdatedAt, &v.PostedBy, &v.PostedAt, &v.CancelledBy, &v.CancelledAt, &v.CancelReason)
	if err != nil {
		return nil, err
	}
	v.Party = partysnap.View(v.Party, q.perms.Can(partysnap.Resource, authz.View))
	v.PlaceName, v.ReasonLabel = tax.StateName(v.PlaceOfSupply), reasons[v.Reason]
	rows, err := tx.Query(q.ctx, `
		SELECT doc_line_no, item_id, description, hsn_code, quantity::text, unit, rate::text, discount_pct::text, taxable::text,
		       gst_rate::text, cgst::text, sgst::text, igst::text, total::text
		  FROM note_lines WHERE note_id = $1 ORDER BY line_no`, id)
	if err != nil {
		return nil, err
	}
	v.Lines, err = pgx.CollectRows(rows, pgx.RowToStructByPos[lineView])
	if err != nil {
		return nil, err
	}
	at := func(a authz.Action) bool { return q.perms.CanAt(k.resource, a, v.Branch.ID) }
	draft, posted := v.Status == "draft", v.Status == "posted"
	// A note keeps its document's branch and type, so edit and approve follow the server's own
	// decision there (docs/OPERATIONAL_VIEWS.md, section 5). Off, each is the ordinary right.
	e := opscope.ForEntry(q.ctx, tx, q.perms, v.Branch.ID, v.BusinessType.ID)
	v.Can = map[string]bool{
		"edit": draft && e.Edit(k.resource, true), "delete": draft && at(authz.Delete),
		"approve": draft && e.Eligible(k.resource, authz.Approve),
		"cancel":  posted && at(authz.Delete), "print": at(authz.Print),
		"openDocument": q.perms.CanAt(k.docResource, authz.Read, v.Branch.ID),
	}
	if e.Err != nil {
		return nil, e.Err
	}
	return v, nil
}

func (h *Handler) get(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
		if !ok {
			return
		}
		q := begin(r)
		var v *noteView
		err := h.tx(q, k.resource, authz.Read, func(tx pgx.Tx) (err error) {
			v, err = h.load(q, tx, k, id)
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, v)
	}
}

func (h *Handler) print(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "noteID")
		if !ok {
			return
		}
		q := begin(r)
		var v *noteView
		var einv *einvoice.Printed
		var company struct {
			LegalName string          `json:"legalName"`
			GSTIN     string          `json:"gstin"`
			Address   json.RawMessage `json:"address"`
		}
		var branch struct {
			Name      string          `json:"name"`
			Address   json.RawMessage `json:"address"`
			StateCode string          `json:"stateCode"`
			State     string          `json:"state"`
		}
		err := h.tx(q, k.resource, authz.Print, func(tx pgx.Tx) (err error) {
			if v, err = h.load(q, tx, k, id); err != nil {
				return err
			}
			if !v.Can["print"] {
				return forbidden(fmt.Sprintf("You cannot print %ss at %s.", k.label, v.Branch.Name))
			}
			var state, branchGSTIN, companyGSTIN string
			if err := tx.QueryRow(q.ctx, `
				SELECT c.legal_name, COALESCE(b.gstin, ''), COALESCE(c.tax_id, ''),
				       COALESCE((SELECT h.address FROM branches h WHERE h.company_id = c.id AND h.kind = 'head_office' AND h.is_active LIMIT 1), '{}'),
				       b.name, COALESCE(b.address, '{}'), COALESCE(b.address->>'state', '')
				  FROM companies c JOIN branches b ON b.company_id = c.id WHERE c.id = $1 AND b.id = $2`, q.company, v.Branch.ID).
				Scan(&company.LegalName, &branchGSTIN, &companyGSTIN, &company.Address, &branch.Name, &branch.Address, &state); err != nil {
				return err
			}
			branch.StateCode = tax.BranchTaxState(state, branchGSTIN, companyGSTIN)
			company.GSTIN = tax.BranchGSTIN(branch.StateCode, branchGSTIN, companyGSTIN)
			if company.GSTIN == "" {
				company.GSTIN = companyGSTIN
			}
			branch.State = tax.StateName(branch.StateCode)
			if _, err := tx.Exec(q.ctx, `UPDATE notes SET print_count = print_count + 1 WHERE id = $1 AND status = 'posted'`, id); err != nil {
				return err
			}
			q.audit(tx, k.resource+"_printed", id.String(), map[string]any{"number": v.Number})
			if k.resource == einvoice.DocCreditNote {
				einv, err = einvoice.ForPrint(q.ctx, tx, einvoice.DocCreditNote, id)
			}
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"note": v, "company": company, "branch": branch, "einvoice": einv})
	}
}

// ---- Lists ----

type listFilter struct {
	status, search, from, to string
	branch, doc              *uuid.UUID
}

func readFilter(r *http.Request, q *req) (listFilter, map[string]string) {
	v := r.URL.Query()
	f := listFilter{status: v.Get("status"), search: strings.TrimSpace(v.Get("q")), from: v.Get("from"), to: v.Get("to")}
	bad := map[string]string{}
	switch f.status {
	case "", "draft", "posted", "cancelled":
	default:
		bad["status"] = "Unknown status."
	}
	for key, d := range map[string]string{"from": f.from, "to": f.to} {
		if d != "" {
			if _, err := time.Parse(tax.DateLayout, d); err != nil {
				bad[key] = "Use a date like 2026-04-01."
			}
		}
	}
	if httpx.CharCount(f.search) > 80 {
		f.search = httpx.ClipChars(f.search, 80)
	}
	var branchMsg string
	f.branch, branchMsg = listbranch.Parse(r, q.scope.Branch)
	if branchMsg != "" {
		bad["branch"] = branchMsg
	}
	if d := v.Get("document"); d != "" {
		if id, err := uuid.Parse(d); err == nil {
			f.doc = &id
		} else {
			bad["document"] = "Unknown document."
		}
	}
	return f, bad
}

// listWhere: $1..$6 are kind, search, from, to, branch, document.
func listWhere(k *kind) string {
	return `n.kind = $1 AND n.deleted_at IS NULL
	AND ($2 = '' OR n.note_no ILIKE '%' || $2 || '%' OR n.party->>'name' ILIKE '%' || $2 || '%'
	     OR d.` + k.docNo + ` ILIKE '%' || $2 || '%' OR n.party->>'gstin' ILIKE $2 || '%'
	     OR EXISTS (SELECT 1 FROM voucher_number_rewrites r WHERE r.company_id = n.company_id AND r.new_no = n.note_no AND r.old_no ILIKE '%' || $2 || '%'))
	AND ($3 = '' OR n.note_date >= $3::date)
	AND ($4 = '' OR n.note_date <= $4::date)
	AND ($5::uuid IS NULL OR n.branch_id = $5)
	AND ($6::uuid IS NULL OR n.` + k.noteFK + ` = $6)`
}

func (f listFilter) args(k *kind) []any {
	return []any{k.key, f.search, f.from, f.to, f.branch, f.doc}
}

type noteRow struct {
	ID       uuid.UUID `json:"id"`
	Number   *string   `json:"number"`
	Status   string    `json:"status"`
	NoteDate string    `json:"noteDate"`
	Document docRef    `json:"document"`
	Party    string    `json:"party"`
	GSTIN    string    `json:"gstin"`
	Branch   ref       `json:"branch"`
	Reason   string    `json:"reason"`
	Subtotal string    `json:"subtotal"`
	Tax      string    `json:"tax"`
	Total    string    `json:"total"`
	// DUET-FIX 11: quantity per unit, who made it, and who last changed it (nil when never changed).
	Quantity  []listcols.UnitQty `json:"quantity"`
	CreatedBy string             `json:"createdBy"`
	CreatedAt time.Time          `json:"createdAt"`
	UpdatedBy *string            `json:"updatedBy"`
	UpdatedAt *time.Time         `json:"updatedAt"`
}

var sorts = map[string]string{
	"date": "n.note_date, n.created_at", "-date": "n.note_date DESC, n.created_at DESC",
	"number": "n.note_no NULLS LAST", "-number": "n.note_no DESC NULLS LAST",
	"party": "n.party->>'name', n.note_date DESC", "-party": "n.party->>'name' DESC, n.note_date DESC",
	"total": "n.total, n.note_date DESC", "-total": "n.total DESC, n.note_date DESC",
}

func (h *Handler) list(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		f, bad := readFilter(r, q)
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		order, ok := sorts[r.URL.Query().Get("sort")]
		if !ok {
			order = sorts["-date"]
		}
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = max(page, 1)
		size := httpx.PageSize(r, 25)
		list := []noteRow{}
		counts := map[string]int{"all": 0, "draft": 0, "posted": 0, "cancelled": 0}
		var postedValue string
		var total int
		from := `FROM notes n JOIN ` + k.docTable + ` d ON d.id = n.` + k.noteFK + ` WHERE ` + listWhere(k)
		err := h.tx(q, k.resource, authz.View, func(tx pgx.Tx) error {
			if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `SELECT n.status, count(*) `+from+` GROUP BY 1`, f.args(k)...)
			if err != nil {
				return err
			}
			for rows.Next() {
				var s string
				var n int
				if err := rows.Scan(&s, &n); err != nil {
					rows.Close()
					return err
				}
				counts[s] += n
				counts["all"] += n
			}
			rows.Close()
			total = counts["all"]
			if f.status != "" {
				total = counts[f.status]
			}
			if err := tx.QueryRow(q.ctx, `SELECT COALESCE(sum(n.total), 0)::numeric(18,2)::text `+from+` AND n.status = 'posted'`,
				f.args(k)...).Scan(&postedValue); err != nil {
				return err
			}
			rows, err = tx.Query(q.ctx, `
				SELECT n.id, n.note_no, n.status, to_char(n.note_date, 'YYYY-MM-DD'), d.id, d.`+k.docNo+`, to_char(d.`+k.docDate+`, 'YYYY-MM-DD'),
				       d.status, d.total::text, n.party->>'name', COALESCE(n.party->>'gstin', ''), b.id, b.code, b.name, n.reason,
				       n.subtotal::text, (n.cgst + n.sgst + n.igst)::text, n.total::text,
				       cu.full_name, n.created_at, uu.full_name, n.updated_at, `+listcols.QtyByUnit("note_lines l", "note_id", "n", "l.quantity", "l.unit")+`
				  FROM notes n JOIN `+k.docTable+` d ON d.id = n.`+k.noteFK+` JOIN branches b ON b.id = n.branch_id
				  JOIN users cu ON cu.id = n.created_by LEFT JOIN users uu ON uu.id = n.updated_by
				 WHERE `+listWhere(k)+` AND ($7 = '' OR n.status = $7)
				 ORDER BY `+order+` LIMIT `+strconv.Itoa(size)+` OFFSET `+strconv.Itoa((page-1)*size), append(f.args(k), f.status)...)
			if err != nil {
				return err
			}
			list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (noteRow, error) {
				var x noteRow
				err := row.Scan(&x.ID, &x.Number, &x.Status, &x.NoteDate, &x.Document.ID, &x.Document.Number, &x.Document.Date,
					&x.Document.Status, &x.Document.Total, &x.Party, &x.GSTIN, &x.Branch.ID, &x.Branch.Code, &x.Branch.Name, &x.Reason,
					&x.Subtotal, &x.Tax, &x.Total, &x.CreatedBy, &x.CreatedAt, &x.UpdatedBy, &x.UpdatedAt, &x.Quantity)
				return x, err
			})
			return err
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"items": list, "total": total, "page": page, "pageSize": size, "counts": counts, "postedValue": postedValue,
			"reasons": reasons,
			"can": map[string]bool{
				"create":   opscope.Offered(q.scope, k.resource, authz.Create),
				"download": anywhere(q.scope, k.resource, authz.Download),
			},
		})
	}
}

const exportLimit = 20000

func (h *Handler) export(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		f, bad := readFilter(r, q)
		if len(bad) > 0 {
			httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the filters.", bad)
			return
		}
		var buf bytes.Buffer
		buf.Write([]byte{0xEF, 0xBB, 0xBF})
		cw := tax.NewCSVWriter(&buf)
		partyHead, docHead := "Customer", "Invoice"
		if k.purchase {
			partyHead, docHead = "Supplier", "Bill"
		}
		_ = cw.Write([]string{"Number", "Status", "Date", docHead, docHead + " date", partyHead, partyHead + " GSTIN", "Place of supply",
			"Branch", "Reason", "Taxable value", "CGST", "SGST", "IGST", "Round off", "Total",
			"Quantity", "Created by", "Created at", "Updated by", "Updated at"})
		n := 0
		err := h.tx(q, k.resource, authz.Download, func(tx pgx.Tx) error {
			if err := listbranch.Confirm(q.ctx, tx, q.company, f.branch); err != nil {
				return err
			}
			rows, err := tx.Query(q.ctx, `
				SELECT COALESCE(n.note_no, 'Draft'), n.status, to_char(n.note_date, 'YYYY-MM-DD'), COALESCE(d.`+k.docNo+`, ''),
				       to_char(d.`+k.docDate+`, 'YYYY-MM-DD'), n.party->>'name', COALESCE(n.party->>'gstin', ''), n.place_of_supply, b.name,
				       n.reason, n.subtotal::text, n.cgst::text, n.sgst::text, n.igst::text, n.round_off::text, n.total::text,
				       `+listcols.QtyText("note_lines l", "note_id", "n", "l.quantity", "l.unit")+`, `+listcols.Audit("n")+`
				  FROM notes n JOIN `+k.docTable+` d ON d.id = n.`+k.noteFK+` JOIN branches b ON b.id = n.branch_id
				  JOIN users cu ON cu.id = n.created_by LEFT JOIN users uu ON uu.id = n.updated_by
				 WHERE `+listWhere(k)+` AND ($7 = '' OR n.status = $7)
				 ORDER BY n.note_date, n.note_no NULLS LAST LIMIT `+fmt.Sprint(exportLimit+1), append(f.args(k), f.status)...)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				rec := make([]string, 21)
				ptrs := make([]any, 21)
				for i := range rec {
					ptrs[i] = &rec[i]
				}
				if err := rows.Scan(ptrs...); err != nil {
					return err
				}
				rec[1] = map[string]string{"draft": "Draft", "posted": "Approved", "cancelled": "Cancelled"}[rec[1]]
				rec[7] = rec[7] + " " + tax.StateName(rec[7])
				rec[9] = reasons[rec[9]]
				for _, i := range []int{5, 17, 19} {
					rec[i] = tax.SafeCell(rec[i])
				}
				_ = cw.Write(rec)
				n++
				if n > exportLimit {
					return exportcap.ErrTooLarge
				}
			}
			if err := rows.Err(); err != nil {
				return err
			}
			q.audit(tx, k.resource+"s_exported", "", map[string]any{"rows": n})
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		cw.Flush()
		name := fmt.Sprintf("%ss-%s.csv", strings.ReplaceAll(k.label, " ", "-"), tax.Today().Format("20060102"))
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`"`)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(buf.Bytes())
	}
}

// ---- Form support ----

func formAction(q *req, k *kind) authz.Action {
	if anywhere(q.scope, k.resource, authz.Create) {
		return authz.Create
	}
	return authz.Edit
}

// lookupDocs finds approved invoices (bills) to make a note against, newest first.
func (h *Handler) lookupDocs(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		q := begin(r)
		search := strings.TrimSpace(r.URL.Query().Get("q"))
		if httpx.CharCount(search) > 80 {
			search = httpx.ClipChars(search, 80)
		}
		type docOpt struct {
			ID     uuid.UUID `json:"id"`
			Number string    `json:"number"`
			Date   string    `json:"date"`
			Party  string    `json:"party"`
			Branch string    `json:"branch"`
			Total  string    `json:"total"`
		}
		list := []docOpt{}
		a := formAction(q, k)
		err := h.tx(q, k.resource, a, func(tx pgx.Tx) error {
			rows, err := tx.Query(q.ctx, `
				SELECT d.id, d.`+k.docNo+`, to_char(d.`+k.docDate+`, 'YYYY-MM-DD'), COALESCE(d.`+k.partyJSON+`->>'name', ''), b.name,
				       d.total::text, d.branch_id
				  FROM `+k.docTable+` d JOIN branches b ON b.id = d.branch_id
				 WHERE d.status = 'posted' AND d.deleted_at IS NULL
				   AND ($1 = '' OR d.`+k.docNo+` ILIKE '%' || $1 || '%' OR d.`+k.partyJSON+`->>'name' ILIKE '%' || $1 || '%')
				 ORDER BY d.`+k.docDate+` DESC, d.`+k.docNo+` DESC LIMIT 20`, search)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var o docOpt
				var branch uuid.UUID
				if err := rows.Scan(&o.ID, &o.Number, &o.Date, &o.Party, &o.Branch, &o.Total, &branch); err != nil {
					return err
				}
				if q.perms.CanAt(k.resource, a, branch) {
					list = append(list, o)
				}
			}
			return rows.Err()
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": list})
	}
}

// source returns a document's lines with what is left to return and to credit on each, for the
// form. ?note= leaves that note's own lines out of what is used.
func (h *Handler) source(k *kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := urlID(w, r, "docID")
		if !ok {
			return
		}
		exclude := uuid.Nil
		if n, err := uuid.Parse(r.URL.Query().Get("note")); err == nil {
			exclude = n
		}
		q := begin(r)
		type line struct {
			LineNo      int        `json:"lineNo"`
			ItemID      *uuid.UUID `json:"itemId"`
			Description string     `json:"description"`
			HSN         string     `json:"hsn"`
			Unit        string     `json:"unit"`
			Quantity    string     `json:"quantity"`
			Rate        string     `json:"rate"`
			DiscountPct string     `json:"discountPct"`
			GSTRate     string     `json:"gstRate"`
			Taxable     string     `json:"taxable"`
			ReturnLeft  string     `json:"returnLeft"`
			CreditLeft  string     `json:"creditLeft"`
		}
		var out map[string]any
		err := h.tx(q, k.resource, formAction(q, k), func(tx pgx.Tx) error {
			d, err := lockDoc(q, tx, k, id, exclude)
			if err != nil {
				return err
			}
			if d.status != "posted" {
				return conflict("not_posted", "Notes can only be made against an approved "+k.docLabel+".")
			}
			if !q.perms.CanAt(k.resource, authz.Create, d.branch) && !q.perms.CanAt(k.resource, authz.Edit, d.branch) {
				return forbidden(fmt.Sprintf("You cannot make %ss at %s.", k.label, d.branchNm))
			}
			lines := []line{}
			for _, no := range d.order {
				l := d.lines[no]
				lines = append(lines, line{LineNo: l.no, ItemID: l.itemID, Description: l.desc, HSN: l.hsn, Unit: l.unit,
					Quantity: tax.FormatFixed(l.qty, tax.ScaleQty), Rate: tax.Money(l.rate), DiscountPct: tax.FormatFixed(l.disc, tax.ScalePct),
					GSTRate: tax.FormatFixed(l.gst, tax.ScalePct), Taxable: tax.Money(l.taxable),
					ReturnLeft: tax.FormatFixed(max(l.qty-l.usedQty, 0), tax.ScaleQty), CreditLeft: tax.Money(max(l.taxable-l.usedTaxable, 0))})
			}
			out = map[string]any{"id": d.id, "number": d.number, "date": d.date.Format(tax.DateLayout), "branch": d.branchNm, "branchId": d.branch,
				"party": partysnap.View(d.party, q.perms.Can(partysnap.Resource, authz.View)), "placeOfSupply": d.pos, "placeOfSupplyName": tax.StateName(d.pos), "supplyType": supply(d.intra),
				"reverseCharge": d.reverse, "lines": lines, "reasons": reasons, "today": tax.Today().Format(tax.DateLayout)}
			return nil
		})
		if err != nil {
			fail(w, r, err)
			return
		}
		httpx.JSON(w, http.StatusOK, out)
	}
}
