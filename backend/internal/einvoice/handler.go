package einvoice

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/audit"
	"spjerp/internal/auth"
	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
)

const (
	resInvoice    = "sales.invoice"
	resCreditNote = "sales.credit_note"
	resPOSSale    = "pos.sale"
)

// CancelWindow is how long after registration the portal lets an e-invoice be cancelled.
const CancelWindow = 24 * time.Hour

type Handler struct {
	pool *pgxpool.Pool
	// provider picks how the portal is reached; tests may replace it.
	provider func(Settings, int) Provider
	// ewb picks how the e-way bill portal is reached; tests may replace it.
	ewb func(EWBSettings) EWBProvider
}

func NewHandler(pool *pgxpool.Pool) *Handler { return &Handler{pool: pool, provider: For, ewb: ForEWB} }

// Routes mounts /sales/einvoices inside /c/{companyID}.
//
// Seeing a document's e-invoice needs Read on the document; generating one needs Approve, and
// cancelling one needs Delete, at the document's branch.
func (h *Handler) Routes(r chi.Router) {
	r.With(anyOf(authz.View)).Get("/sales/einvoices", h.list)
	r.With(anyOf(authz.Read)).Get("/sales/einvoices/{kind}/{docID}", h.get)
	r.With(anyOf(authz.Approve)).Post("/sales/einvoices/{kind}/{docID}/generate", h.generate)
	r.With(anyOf(authz.Delete)).Post("/sales/einvoices/{kind}/{docID}/cancel", h.cancel)
}

// anyOf lets the request through when the action is allowed somewhere on invoices, credit notes or counter sales;
// each handler then checks it at the document's own branch.
func anyOf(a authz.Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			if s != nil && (anywhere(s, resInvoice, a) || anywhere(s, resCreditNote, a) || anywhere(s, resPOSSale, a)) {
				next.ServeHTTP(w, r)
				return
			}
			httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		})
	}
}

func anywhere(s *authz.Scope, resource string, a authz.Action) bool {
	if s.Perms.Can(resource, a) {
		return true
	}
	if s.Branch != nil {
		return s.Perms.CanAt(resource, a, *s.Branch)
	}
	_, ids := s.Perms.Branches(resource, a)
	return len(ids) > 0
}

type req struct {
	ctx     context.Context
	r       *http.Request
	p       *auth.Principal
	scope   *authz.Scope
	perms   *authz.PermissionSet
	company uuid.UUID
}

func begin(r *http.Request) *req {
	s := authz.ScopeFrom(r.Context())
	return &req{ctx: r.Context(), r: r, p: auth.FromContext(r.Context()), scope: s, perms: s.Perms, company: s.Perms.Company.ID}
}

func (q *req) allowedAt(resource string, a authz.Action, branch uuid.UUID) bool {
	return q.perms.Can(resource, a) || q.perms.CanAt(resource, a, branch)
}

func (q *req) audit(db audit.Execer, action, entity, entityID string, details map[string]any) {
	audit.Write(q.ctx, db, audit.Entry{
		UserID: &q.p.UserID, CompanyID: &q.company, Action: action, Entity: entity, EntityID: entityID,
		IP: httpx.ClientIP(q.r), UserAgent: q.r.UserAgent(), Details: details,
	})
}

var errNoAccess = errors.New("no access")

// tx runs fn limited to the company and to the branches where the action is allowed on the resource.
func (h *Handler) tx(q *req, resource string, a authz.Action, fn func(pgx.Tx) error) error {
	all, ids := q.perms.Branches(resource, a)
	if !all && len(ids) == 0 {
		return errNoAccess
	}
	if all {
		ids = nil
	}
	return db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, func(tx pgx.Tx) error {
		if err := authz.LimitTx(q.ctx, tx, q.perms, resource, a); err != nil {
			return err
		}
		return fn(tx)
	})
}

type clientError struct {
	status  int
	code    string
	message string
	extra   map[string]any
	fields  map[string]string
}

func (e *clientError) Error() string { return e.message }

func conflict(code, msg string) error {
	return &clientError{status: http.StatusConflict, code: code, message: msg}
}

func forbidden(msg string) error {
	return &clientError{status: http.StatusForbidden, code: "forbidden", message: msg}
}

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var ce *clientError
	switch {
	case errors.As(err, &ce):
		if ce.fields != nil {
			httpx.FailFields(w, ce.status, ce.code, ce.message, ce.fields)
			return
		}
		if ce.extra != nil {
			body := map[string]any{"code": ce.code, "message": ce.message, "status": ce.status}
			for k, v := range ce.extra {
				body[k] = v
			}
			httpx.JSON(w, ce.status, body)
			return
		}
		httpx.Fail(w, ce.status, ce.code, ce.message)
	case errors.Is(err, errNoAccess):
		httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	default:
		httpx.Internal(w, r, err)
	}
}

// kind reads {kind} from the path: invoice, credit-note or pos-sale (a B2B counter sale).
func kind(r *http.Request) (docType, resource string, ok bool) {
	switch chi.URLParam(r, "kind") {
	case "invoice":
		return DocInvoice, resInvoice, true
	case "credit-note":
		return DocCreditNote, resCreditNote, true
	case "pos-sale":
		return DocPOSSale, resPOSSale, true
	}
	return "", "", false
}

func target(w http.ResponseWriter, r *http.Request) (docType, resource string, id uuid.UUID, ok bool) {
	docType, resource, ok = kind(r)
	if ok {
		var err error
		if id, err = uuid.Parse(chi.URLParam(r, "docID")); err != nil {
			ok = false
		}
	}
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	}
	return docType, resource, id, ok
}

func noun(docType string) string {
	switch docType {
	case DocCreditNote:
		return "credit note"
	case DocPOSSale:
		return "counter sale"
	}
	return "invoice"
}

// view is one document's e-invoice as the screens show it.
type view struct {
	DocType    string    `json:"docType"`
	DocID      uuid.UUID `json:"docId"`
	Number     string    `json:"number"`
	Status     string    `json:"docStatus"`
	Applicable bool      `json:"applicable"`
	Reason     string    `json:"reason,omitempty"`
	Problems   []Problem `json:"problems"`
	Payload    *Payload  `json:"payload"`
	Record     *Record   `json:"record"`
	Mode       string    `json:"mode"`
	// CancelBy is when the portal stops taking a cancellation of the standing e-invoice.
	CancelBy *time.Time      `json:"cancelBy"`
	Can      map[string]bool `json:"can"`
}

func (h *Handler) load(q *req, tx pgx.Tx, docType, resource string, id uuid.UUID, lock bool) (*view, *docInfo, Settings, error) {
	s, err := LoadSettings(q.ctx, tx, q.company)
	if err != nil {
		return nil, nil, s, err
	}
	d, err := loadDoc(q.ctx, tx, q.company, docType, id)
	if err != nil {
		return nil, nil, s, err
	}
	if !q.allowedAt(resource, authz.Read, d.branch) {
		return nil, nil, s, forbidden("You cannot see " + noun(docType) + "s at " + d.branchNm + ".")
	}
	rec, err := loadRecord(q.ctx, tx, docType, id, lock)
	if err != nil {
		return nil, nil, s, err
	}
	v := &view{DocType: docType, DocID: id, Number: d.doc.Number, Status: d.status, Record: rec, Mode: s.Mode, Problems: []Problem{}}
	v.Applicable, v.Reason = applies(s, d)
	if d.status != "draft" {
		v.Payload, v.Problems = Build(&d.doc)
		if v.Problems == nil {
			v.Problems = []Problem{}
		}
		if docType == DocPOSSale && d.doc.Buyer.GSTIN != "" && strings.TrimSpace(d.doc.Buyer.Address.Line1) == "" {
			// A counter sale keeps only the buyer's name and GSTIN; the address comes from the customer master.
			v.Problems = append([]Problem{{"buyer", "Add this buyer (GSTIN " + d.doc.Buyer.GSTIN +
				") under Sales → Customers with their address: a counter sale takes the buyer's address from there."}}, v.Problems...)
		}
	}
	standing := rec != nil && rec.Status == "generated"
	if standing && rec.AckAt != nil {
		by := rec.AckAt.Add(CancelWindow)
		v.CancelBy = &by
	}
	open := rec == nil || rec.Status == "failed"
	v.Can = map[string]bool{
		"generate": v.Applicable && open && d.status == "posted" && q.allowedAt(resource, authz.Approve, d.branch),
		"cancel":   standing && v.CancelBy != nil && time.Now().Before(*v.CancelBy) && q.allowedAt(resource, authz.Delete, d.branch),
	}
	return v, d, s, nil
}

func (h *Handler) get(w http.ResponseWriter, r *http.Request) {
	docType, resource, id, ok := target(w, r)
	if !ok {
		return
	}
	q := begin(r)
	var v *view
	err := h.tx(q, resource, authz.Read, func(tx pgx.Tx) (err error) {
		v, _, _, err = h.load(q, tx, docType, resource, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// generate reports the document to the portal and keeps the IRN it answers with.
func (h *Handler) generate(w http.ResponseWriter, r *http.Request) {
	docType, resource, id, ok := target(w, r)
	if !ok {
		return
	}
	q := begin(r)
	var v *view
	err := h.tx(q, resource, authz.Approve, func(tx pgx.Tx) error {
		// Lock the document so it cannot be cancelled while it is being reported.
		table := "sales_invoices"
		switch docType {
		case DocCreditNote:
			table = "notes"
		case DocPOSSale:
			table = "pos_sales"
		}
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM `+table+` WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		cur, d, s, err := h.load(q, tx, docType, resource, id, true)
		if err != nil {
			return err
		}
		if !q.allowedAt(resource, authz.Approve, d.branch) {
			return forbidden("You cannot report " + noun(docType) + "s at " + d.branchNm + ".")
		}
		switch {
		case cur.Record != nil && cur.Record.Status == "generated":
			return conflict("already_generated", "This "+noun(docType)+" already has an e-invoice.")
		case cur.Record != nil && cur.Record.Status == "cancelled":
			return conflict("irn_cancelled", "Its e-invoice was cancelled on the portal, and the portal never takes the same number twice. Issue a new "+noun(docType)+".")
		case d.status == "cancelled":
			return conflict("doc_cancelled", "A cancelled "+noun(docType)+" is not reported.")
		case !cur.Applicable:
			return conflict("not_applicable", cur.Reason)
		case len(cur.Problems) > 0:
			return &clientError{status: http.StatusUnprocessableEntity, code: "einvoice_invalid",
				message: "Fix these before generating the e-invoice.", extra: map[string]any{"problems": cur.Problems}}
		}
		res, perr := h.provider(s, d.doc.FiscalStart).Generate(q.ctx, cur.Payload)
		var refused *RefusedError
		switch {
		case errors.Is(perr, ErrLiveNotReady):
			return conflict("live_not_ready", "Live e-invoicing isn't connected yet. Until your GSP's connection is added, switch to sandbox under Admin → Company settings to try the flow.")
		case errors.As(perr, &refused):
			if err := saveFailure(q, tx, cur, d, docType, s.Mode, refused.Message); err != nil {
				return err
			}
			v, _, _, err = h.load(q, tx, docType, resource, id, false)
			if err != nil {
				return err
			}
			return &clientError{status: http.StatusBadGateway, code: "portal_refused", message: "The portal refused it: " + refused.Message,
				extra: map[string]any{"einvoice": v}}
		case perr != nil:
			return perr
		}
		if err := saveResult(q, tx, cur, d, docType, s.Mode, res); err != nil {
			return err
		}
		q.audit(tx, "sales.einvoice_generated", strings.ReplaceAll(docType, ".", "_"), id.String(), map[string]any{
			"number": d.doc.Number, "irn": res.IRN, "ackNo": res.AckNo, "mode": s.Mode, "kind": noun(docType)})
		v, _, _, err = h.load(q, tx, docType, resource, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func saveResult(q *req, tx pgx.Tx, cur *view, d *docInfo, docType, mode string, res *Result) error {
	if cur.Record != nil {
		_, err := tx.Exec(q.ctx, `UPDATE einvoices SET status = 'generated', mode = $2, irn = $3, ack_no = $4, ack_at = $5,
			signed_invoice = $6, signed_qr = $7, payload = $8, error = NULL, created_by = $9, created_at = now(), updated_at = now()
			WHERE id = $1`, cur.Record.ID, mode, res.IRN, res.AckNo, res.AckAt, res.SignedInvoice, res.SignedQR, cur.Payload, q.p.UserID)
		return err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO einvoices (id, company_id, branch_id, doc_type, doc_id, doc_no, doc_date, status, mode,
		irn, ack_no, ack_at, signed_invoice, signed_qr, payload, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'generated', $8, $9, $10, $11, $12, $13, $14, $15)`,
		rid, q.company, d.branch, docType, d.id, d.doc.Number, d.date, mode, res.IRN, res.AckNo, res.AckAt, res.SignedInvoice,
		res.SignedQR, cur.Payload, q.p.UserID)
	return err
}

func saveFailure(q *req, tx pgx.Tx, cur *view, d *docInfo, docType, mode, msg string) error {
	if cur.Record != nil {
		_, err := tx.Exec(q.ctx, `UPDATE einvoices SET status = 'failed', mode = $2, payload = $3, error = $4, updated_at = now() WHERE id = $1`,
			cur.Record.ID, mode, cur.Payload, msg)
		return err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO einvoices (id, company_id, branch_id, doc_type, doc_id, doc_no, doc_date, status, mode, payload, error, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'failed', $8, $9, $10, $11)`,
		rid, q.company, d.branch, docType, d.id, d.doc.Number, d.date, mode, cur.Payload, msg, q.p.UserID)
	return err
}

// cancel cancels the document's e-invoice on the portal, within 24 hours of registration. The
// document itself stays approved; it can be cancelled afterwards.
func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	docType, resource, id, ok := target(w, r)
	if !ok {
		return
	}
	var in struct {
		Reason string `json:"reason"`
		Remark string `json:"remark"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Remark = strings.TrimSpace(in.Remark)
	bad := map[string]string{}
	if _, ok := CancelReasons[in.Reason]; !ok {
		bad["reason"] = "Choose a reason."
	}
	if httpx.CharCount(in.Remark) < 3 || httpx.CharCount(in.Remark) > 100 {
		bad["remark"] = "Give a remark of 3 to 100 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	var v *view
	err := h.tx(q, resource, authz.Delete, func(tx pgx.Tx) error {
		cur, d, s, err := h.load(q, tx, docType, resource, id, true)
		if err != nil {
			return err
		}
		if !q.allowedAt(resource, authz.Delete, d.branch) {
			return forbidden("You cannot cancel " + noun(docType) + "s at " + d.branchNm + ".")
		}
		rec := cur.Record
		if rec == nil || rec.Status != "generated" || rec.IRN == nil {
			return conflict("no_einvoice", "This "+noun(docType)+" has no e-invoice standing on the portal.")
		}
		if cur.CancelBy == nil || !time.Now().Before(*cur.CancelBy) {
			return conflict("cancel_window_over", "The portal takes cancellations only within 24 hours of the IRN. Issue a credit note instead.")
		}
		if rec.Mode != s.Mode {
			return conflict("mode_changed", fmt.Sprintf("This e-invoice was made in %s mode, but the company is now in %s mode. Switch back to cancel it.", rec.Mode, s.Mode))
		}
		at, perr := h.provider(s, d.doc.FiscalStart).Cancel(q.ctx, *rec.IRN, in.Reason, in.Remark)
		var refused *RefusedError
		switch {
		case errors.Is(perr, ErrLiveNotReady):
			return conflict("live_not_ready", "Live e-invoicing isn't connected yet.")
		case errors.As(perr, &refused):
			return &clientError{status: http.StatusBadGateway, code: "portal_refused", message: "The portal refused the cancellation: " + refused.Message}
		case perr != nil:
			return perr
		}
		if _, err := tx.Exec(q.ctx, `UPDATE einvoices SET status = 'cancelled', cancel_reason = $2, cancel_remark = $3, cancelled_at = $4,
			cancelled_by = $5, updated_at = now() WHERE id = $1`, rec.ID, in.Reason, in.Remark, at, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "sales.einvoice_cancelled", strings.ReplaceAll(docType, ".", "_"), id.String(), map[string]any{
			"number": d.doc.Number, "irn": *rec.IRN, "reason": CancelReasons[in.Reason], "remark": in.Remark, "kind": noun(docType)})
		v, _, _, err = h.load(q, tx, docType, resource, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// listRow is one document on the e-invoices screen.
type listRow struct {
	DocType  string     `json:"docType"`
	DocID    uuid.UUID  `json:"docId"`
	Number   string     `json:"number"`
	Date     string     `json:"date"`
	Branch   string     `json:"branch"`
	Customer string     `json:"customer"`
	GSTIN    string     `json:"gstin"`
	Total    string     `json:"total"`
	Status   string     `json:"status"` // pending | generated | failed | cancelled
	IRN      *string    `json:"irn"`
	AckNo    *string    `json:"ackNo"`
	AckAt    *time.Time `json:"ackAt"`
	Mode     *string    `json:"mode"`
	Error    *string    `json:"error"`
}

var listStatuses = map[string]bool{"": true, "pending": true, "generated": true, "failed": true, "cancelled": true}

// list shows the documents e-invoicing covers, newest first: those still to report and those reported.
func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	status := r.URL.Query().Get("status")
	if !listStatuses[status] {
		status = ""
	}
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	invoices, notes := anywhere(q.scope, resInvoice, authz.View), anywhere(q.scope, resCreditNote, authz.View)
	counter := anywhere(q.scope, resPOSSale, authz.View)
	resource := resInvoice
	switch {
	case invoices:
	case notes:
		resource = resCreditNote
	default:
		resource = resPOSSale
	}
	var branch *uuid.UUID
	if q.scope.Branch != nil {
		branch = q.scope.Branch
	} else if b, err := uuid.Parse(r.URL.Query().Get("branch")); err == nil {
		branch = &b
	}
	out := map[string]any{}
	err := h.tx(q, resource, authz.View, func(tx pgx.Tx) error {
		s, err := LoadSettings(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		out["settings"] = map[string]any{"enabled": s.Enabled, "mode": s.Mode, "appliesFrom": s.AppliesFrom}
		parts := []string{}
		if invoices {
			parts = append(parts, `
			SELECT 'sales.invoice' AS doc_type, i.id, i.invoice_no AS no, i.invoice_date AS dt, i.branch_id, b.name AS branch,
			       i.customer->>'name' AS customer, COALESCE(i.customer->>'gstin', '') AS gstin, i.total, i.status AS doc_status,
			       e.status AS e_status, e.irn, e.ack_no, e.ack_at, e.mode, e.error
			  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id
			  LEFT JOIN einvoices e ON e.doc_type = 'sales.invoice' AND e.doc_id = i.id
			 WHERE i.status IN ('posted', 'cancelled') AND i.deleted_at IS NULL
			   AND (COALESCE(i.customer->>'gstin', '') <> '' OR i.place_of_supply = '96')`)
		}
		if notes {
			parts = append(parts, `
			SELECT 'sales.credit_note', n.id, n.note_no, n.note_date, n.branch_id, b.name,
			       n.party->>'name', COALESCE(n.party->>'gstin', ''), n.total, n.status,
			       e.status, e.irn, e.ack_no, e.ack_at, e.mode, e.error
			  FROM notes n JOIN branches b ON b.id = n.branch_id
			  LEFT JOIN einvoices e ON e.doc_type = 'sales.credit_note' AND e.doc_id = n.id
			 WHERE n.kind = 'credit_note' AND n.status IN ('posted', 'cancelled') AND n.deleted_at IS NULL
			   AND (COALESCE(n.party->>'gstin', '') <> '' OR n.place_of_supply = '96')`)
		}
		if counter {
			parts = append(parts, `
			SELECT 'pos.sale', p.id, p.sale_no, p.sale_date, p.branch_id, b.name,
			       p.customer_name, p.customer_gstin, p.total, p.status,
			       e.status, e.irn, e.ack_no, e.ack_at, e.mode, e.error
			  FROM pos_sales p JOIN branches b ON b.id = p.branch_id
			  LEFT JOIN einvoices e ON e.doc_type = 'pos.sale' AND e.doc_id = p.id
			 WHERE p.status IN ('posted', 'cancelled') AND p.customer_gstin <> ''`)
		}
		base := `WITH docs AS (` + strings.Join(parts, " UNION ALL ") + `),
			rows AS (SELECT *, COALESCE(e_status, 'pending') AS st FROM docs
			          WHERE (e_status IS NOT NULL OR doc_status = 'posted')
			            AND ($1::date IS NULL OR dt >= $1)
			            AND ($2::uuid IS NULL OR branch_id = $2)
			            AND ($3 = '' OR search_match($3, no, customer, coalesce(gstin, '') || ' ' || coalesce(irn, ''), coalesce(gstin, '') || ' ' || coalesce(irn, ''))))`
		var from *string
		if s.AppliesFrom != nil {
			from = s.AppliesFrom
		}
		counts := map[string]int{"": 0, "pending": 0, "generated": 0, "failed": 0, "cancelled": 0}
		crow, err := tx.Query(q.ctx, base+` SELECT st, count(*) FROM rows GROUP BY st`, from, branch, search)
		if err != nil {
			return err
		}
		for crow.Next() {
			var st string
			var n int
			if err := crow.Scan(&st, &n); err != nil {
				crow.Close()
				return err
			}
			counts[st] = n
			counts[""] += n
		}
		crow.Close()
		if err := crow.Err(); err != nil {
			return err
		}
		rows, err := tx.Query(q.ctx, base+`
			SELECT doc_type, id, no, to_char(dt, 'YYYY-MM-DD'), branch, customer, gstin, total::text, st, irn, ack_no, ack_at, mode, error
			  FROM rows WHERE ($4 = '' OR st = $4)
			 ORDER BY (st = 'pending') DESC, dt DESC, no DESC LIMIT $5 OFFSET $6`, from, branch, search, status, size, (page-1)*size)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (listRow, error) {
			var l listRow
			err := row.Scan(&l.DocType, &l.DocID, &l.Number, &l.Date, &l.Branch, &l.Customer, &l.GSTIN, &l.Total, &l.Status,
				&l.IRN, &l.AckNo, &l.AckAt, &l.Mode, &l.Error)
			if l.IRN != nil {
				t := strings.TrimSpace(*l.IRN)
				l.IRN = &t
			}
			return l, err
		})
		if err != nil {
			return err
		}
		if !s.Enabled && counts[""] == 0 {
			list = []listRow{}
		}
		out["items"], out["counts"], out["page"], out["pageSize"] = list, counts, page, size
		out["total"] = counts[status]
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
