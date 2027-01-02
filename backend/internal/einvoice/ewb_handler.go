package einvoice

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/db"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

const resTransfer = DocTransfer

// EWBCancelWindow is how long after it is made the portal lets an e-way bill be cancelled.
const EWBCancelWindow = 24 * time.Hour

// EWBRoutes mounts /sales/ewaybills inside /c/{companyID}.
//
// An e-way bill belongs to a sales invoice or a stock transfer. Seeing it needs Read on the
// document; making one or changing its vehicle needs Approve, and cancelling one needs Delete, at
// the document's branch (for a transfer, the branch the goods leave).
func (h *Handler) EWBRoutes(r chi.Router) {
	r.With(ewbAnyOf(authz.View)).Get("/sales/ewaybills", h.ewbList)
	r.With(ewbAnyOf(authz.Read)).Get("/sales/ewaybills/{kind}/{docID}", h.ewbGet)
	r.With(ewbAnyOf(authz.Approve)).Post("/sales/ewaybills/{kind}/{docID}/generate", h.ewbGenerate)
	r.With(ewbAnyOf(authz.Approve)).Post("/sales/ewaybills/{kind}/{docID}/vehicle", h.ewbVehicle)
	r.With(ewbAnyOf(authz.Delete)).Post("/sales/ewaybills/{kind}/{docID}/cancel", h.ewbCancel)
}

func ewbAnyOf(a authz.Action) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s := authz.ScopeFrom(r.Context())
			if s != nil && (anywhere(s, resInvoice, a) || anywhere(s, resTransfer, a)) {
				next.ServeHTTP(w, r)
				return
			}
			httpx.Fail(w, http.StatusForbidden, "forbidden", "You do not have permission for this action.")
		})
	}
}

func ewbTarget(w http.ResponseWriter, r *http.Request) (docType string, id uuid.UUID, ok bool) {
	switch chi.URLParam(r, "kind") {
	case "invoice":
		docType, ok = DocInvoice, true
	case "transfer":
		docType, ok = DocTransfer, true
	}
	if ok {
		var err error
		if id, err = uuid.Parse(chi.URLParam(r, "docID")); err != nil {
			ok = false
		}
	}
	if !ok {
		httpx.Fail(w, http.StatusNotFound, "not_found", "Not found.")
	}
	return docType, id, ok
}

func ewbNoun(docType string) string {
	if docType == DocTransfer {
		return "stock transfer"
	}
	return "invoice"
}

// ewbAuditPrefix keeps e-way bill entries with the rest of their document's module.
func ewbAuditPrefix(docType string) string {
	if docType == DocTransfer {
		return "inventory."
	}
	return "sales."
}

// ewbEnd is one end of the movement as the panel shows it.
type ewbEnd struct {
	Name  string `json:"name"`
	GSTIN string `json:"gstin"`
	Place string `json:"place"`
	PIN   string `json:"pin"`
	State string `json:"state"`
}

func endOf(p EWBParty) ewbEnd {
	e := ewbEnd{Name: p.Name, GSTIN: p.GSTIN, Place: p.Address.City, PIN: p.Address.PostalCode, State: tax.StateName(p.StateCode)}
	if p.Abroad {
		e.State = "Outside India"
	}
	if e.GSTIN == "" {
		e.GSTIN = "URP"
	}
	return e
}

// ewbView is one document's e-way bills as the screens show them.
type ewbView struct {
	DocType    string    `json:"docType"`
	DocID      uuid.UUID `json:"docId"`
	Number     string    `json:"number"`
	Date       string    `json:"date"`
	Status     string    `json:"docStatus"`
	From       ewbEnd    `json:"from"`
	To         ewbEnd    `json:"to"`
	Value      string    `json:"value"`
	Threshold  string    `json:"threshold"`
	Applicable bool      `json:"applicable"`
	Required   bool      `json:"required"`
	Reason     string    `json:"reason,omitempty"`
	// Problems are what stops the portal taking the document as it stands; a delivery address
	// given when making the e-way bill can settle the ones about the receiver's address.
	Problems    []Problem       `json:"problems"`
	Export      bool            `json:"export"`
	Record      *EWBRecord      `json:"record"`
	Payload     json.RawMessage `json:"payload"`
	History     []EWBRecord     `json:"history"`
	Mode        string          `json:"mode"`
	CancelBy    *time.Time      `json:"cancelBy"`
	Expired     bool            `json:"expired"`
	PartBDue    bool            `json:"partBPending"`
	FromPlace   string          `json:"fromPlace"`
	Can         map[string]bool `json:"can"`
	ReasonCodes map[string]any  `json:"codes"`
}

var ewbCodes = map[string]any{"transModes": TransModes, "vehicleReasons": VehicleReasons, "cancelReasons": EWBCancelReasons}

func (h *Handler) ewbLoad(q *req, tx pgx.Tx, docType string, id uuid.UUID, lock bool) (*ewbView, *ewbInfo, EWBSettings, error) {
	s, err := LoadEWBSettings(q.ctx, tx, q.company)
	if err != nil {
		return nil, nil, s, err
	}
	d, err := loadEWBDoc(q.ctx, tx, docType, id)
	if err != nil {
		return nil, nil, s, err
	}
	if !q.allowedAt(docType, authz.Read, d.branch) {
		return nil, nil, s, forbidden("You cannot see " + ewbNoun(docType) + "s at " + d.branchNm + ".")
	}
	recs, err := loadEWBRecords(q.ctx, tx, docType, id, lock)
	if err != nil {
		return nil, nil, s, err
	}
	v := &ewbView{DocType: docType, DocID: id, Number: d.doc.Number, Date: d.date.Format(tax.DateLayout), Status: d.status,
		From: endOf(d.doc.From), To: endOf(d.doc.To), Value: tax.Money(d.value), Threshold: s.Threshold, Mode: s.Mode,
		Export: d.doc.To.Abroad, FromPlace: d.doc.From.Address.City, Problems: []Problem{}, History: []EWBRecord{},
		ReasonCodes: ewbCodes}
	v.Applicable, v.Required, v.Reason = appliesEWB(s, d)
	if d.status != "draft" && len(Goods(d.doc.Lines)) > 0 {
		_, probs := BuildEWB(&d.doc, &Trans{Mode: "1", DistanceKm: 1})
		for _, p := range probs {
			if p.Field != "shipTo" {
				v.Problems = append(v.Problems, p)
			}
		}
	}
	if len(recs) > 0 {
		v.Record = &recs[0]
		v.History = recs[1:]
		if len(recs[0].Payload) > 0 {
			v.Payload = recs[0].Payload
		}
	}
	rec := v.Record
	standing := rec != nil && rec.Status == "generated"
	now := time.Now()
	if standing && rec.EWBAt != nil {
		by := rec.EWBAt.Add(EWBCancelWindow)
		v.CancelBy = &by
	}
	if standing {
		v.PartBDue = rec.ValidUpto == nil
		v.Expired = rec.ValidUpto != nil && now.After(*rec.ValidUpto)
	}
	v.Can = map[string]bool{
		"generate": v.Applicable && !standing && d.status == "posted" && q.allowedAt(docType, authz.Approve, d.branch),
		"vehicle":  standing && !v.Expired && q.allowedAt(docType, authz.Approve, d.branch),
		"cancel":   standing && v.CancelBy != nil && now.Before(*v.CancelBy) && q.allowedAt(docType, authz.Delete, d.branch),
	}
	return v, d, s, nil
}

func (h *Handler) ewbGet(w http.ResponseWriter, r *http.Request) {
	docType, id, ok := ewbTarget(w, r)
	if !ok {
		return
	}
	q := begin(r)
	var v *ewbView
	err := h.tx(q, docType, authz.Read, func(tx pgx.Tx) (err error) {
		v, _, _, err = h.ewbLoad(q, tx, docType, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func invalidFields(msg string, f map[string]string) error {
	return &clientError{status: http.StatusUnprocessableEntity, code: "validation", message: msg, fields: f}
}

func ewbProviderErr(err error, what string) error {
	var refused *RefusedError
	switch {
	case errors.Is(err, ErrEWBLiveNotReady):
		return conflict("live_not_ready", "Live e-way bills aren't connected yet. Until your GSP's connection is added, switch to sandbox under Admin → Company settings to try the flow.")
	case errors.As(err, &refused):
		return &clientError{status: http.StatusBadGateway, code: "portal_refused", message: "The portal refused " + what + ": " + refused.Message}
	}
	return err
}

// ewbGenerate makes an e-way bill for the document, with Part B now or, by road, later by the
// transporter named.
func (h *Handler) ewbGenerate(w http.ResponseWriter, r *http.Request) {
	docType, id, ok := ewbTarget(w, r)
	if !ok {
		return
	}
	var t Trans
	if !httpx.Decode(w, r, &t) {
		return
	}
	q := begin(r)
	var v *ewbView
	err := h.tx(q, docType, authz.Approve, func(tx pgx.Tx) error {
		// Lock the document so it cannot be cancelled while its e-way bill is being made.
		table := "sales_invoices"
		if docType == DocTransfer {
			table = "stock_docs"
		}
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM `+table+` WHERE id = $1 FOR UPDATE`, id); err != nil {
			return err
		}
		cur, d, s, err := h.ewbLoad(q, tx, docType, id, true)
		if err != nil {
			return err
		}
		noun := ewbNoun(docType)
		if !q.allowedAt(docType, authz.Approve, d.branch) {
			return forbidden("You cannot make e-way bills for " + noun + "s at " + d.branchNm + ".")
		}
		switch {
		case cur.Record != nil && cur.Record.Status == "generated":
			return conflict("already_generated", "This "+noun+" already has an e-way bill. Cancel it first to make a new one.")
		case d.status == "cancelled":
			return conflict("doc_cancelled", "A cancelled "+noun+" gets no e-way bill.")
		case !cur.Applicable:
			return conflict("not_applicable", cur.Reason)
		}
		if bad := t.Check(d.date); len(bad) > 0 {
			return invalidFields("Please correct the highlighted fields.", bad)
		}
		payload, probs := BuildEWB(&d.doc, &t)
		if len(probs) > 0 {
			f := map[string]string{}
			for _, p := range probs {
				if f[p.Field] == "" {
					f[p.Field] = p.Message
				}
			}
			return invalidFields("Fix these before making the e-way bill.", f)
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		res, perr := h.ewb(s).GenerateEWB(q.ctx, payload)
		var refused *RefusedError
		if errors.As(perr, &refused) {
			if err := ewbSaveFailure(q, tx, cur, d, docType, s.Mode, &t, raw, refused.Message); err != nil {
				return err
			}
			return ewbProviderErr(perr, "it")
		}
		if perr != nil {
			return ewbProviderErr(perr, "it")
		}
		vehicles := []VehicleEntry{}
		if t.VehicleNo != "" || t.TransDocNo != "" {
			vehicles = append(vehicles, VehicleEntry{VehicleNo: t.VehicleNo, TransMode: t.Mode, TransDocNo: t.TransDocNo,
				FromPlace: d.doc.From.Address.City, Reason: "", Remark: "Given with the e-way bill", At: res.At, By: q.p.FullName})
		}
		vj, _ := json.Marshal(vehicles)
		rid, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if cur.Record != nil && cur.Record.Status == "failed" {
			rid = cur.Record.ID
			if _, err := tx.Exec(q.ctx, `DELETE FROM ewaybills WHERE id = $1`, rid); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(q.ctx, `INSERT INTO ewaybills (id, company_id, branch_id, doc_type, doc_id, doc_no, doc_date, status, mode,
			ewb_no, ewb_at, valid_upto, distance_km, trans_mode, vehicle_no, vehicle_type, transporter_id, transporter_name,
			trans_doc_no, trans_doc_date, payload, vehicles, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'generated', $8, $9, $10, $11, $12, $13, NULLIF($14, ''), $15, NULLIF($16, ''),
			        NULLIF($17, ''), NULLIF($18, ''), $19::date, $20, $21, $22)`,
			rid, q.company, d.branch, docType, id, d.doc.Number, d.date, s.Mode, res.No, res.At, res.ValidUpto, t.DistanceKm,
			t.Mode, t.VehicleNo, t.VehicleType, t.TransporterID, t.TransporterName, t.TransDocNo, t.TransDocDate, raw, vj,
			q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, ewbAuditPrefix(docType)+"ewaybill_generated", strings.ReplaceAll(docType, ".", "_"), id.String(), map[string]any{
			"number": d.doc.Number, "ewbNo": res.No, "mode": s.Mode, "kind": noun, "vehicleNo": t.VehicleNo,
			"transMode": TransModes[t.Mode], "distanceKm": t.DistanceKm})
		v, _, _, err = h.ewbLoad(q, tx, docType, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func ewbSaveFailure(q *req, tx pgx.Tx, cur *ewbView, d *ewbInfo, docType, mode string, t *Trans, raw []byte, msg string) error {
	if cur.Record != nil && cur.Record.Status == "failed" {
		_, err := tx.Exec(q.ctx, `UPDATE ewaybills SET mode = $2, payload = $3, error = $4, distance_km = $5, trans_mode = $6,
			updated_at = now() WHERE id = $1`, cur.Record.ID, mode, raw, msg, t.DistanceKm, t.Mode)
		return err
	}
	rid, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = tx.Exec(q.ctx, `INSERT INTO ewaybills (id, company_id, branch_id, doc_type, doc_id, doc_no, doc_date, status, mode,
		distance_km, trans_mode, payload, error, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'failed', $8, $9, $10, $11, $12, $13)`,
		rid, q.company, d.branch, docType, d.id, d.doc.Number, d.date, mode, t.DistanceKm, t.Mode, raw, msg, q.p.UserID)
	return err
}

// ewbVehicle changes Part B: a new vehicle on the way, or the first one when the e-way bill was
// made with only the transporter.
func (h *Handler) ewbVehicle(w http.ResponseWriter, r *http.Request) {
	docType, id, ok := ewbTarget(w, r)
	if !ok {
		return
	}
	var in struct {
		TransMode    string  `json:"transMode"`
		VehicleNo    string  `json:"vehicleNo"`
		VehicleType  string  `json:"vehicleType"`
		TransDocNo   string  `json:"transDocNo"`
		TransDocDate *string `json:"transDocDate"`
		FromPlace    string  `json:"fromPlace"`
		Reason       string  `json:"reason"`
		Remark       string  `json:"remark"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	var v *ewbView
	err := h.tx(q, docType, authz.Approve, func(tx pgx.Tx) error {
		cur, d, s, err := h.ewbLoad(q, tx, docType, id, true)
		if err != nil {
			return err
		}
		noun := ewbNoun(docType)
		if !q.allowedAt(docType, authz.Approve, d.branch) {
			return forbidden("You cannot change e-way bills for " + noun + "s at " + d.branchNm + ".")
		}
		rec := cur.Record
		switch {
		case rec == nil || rec.Status != "generated" || rec.EWBNo == nil:
			return conflict("no_ewaybill", "This "+noun+" has no e-way bill standing on the portal.")
		case cur.Expired:
			return conflict("ewaybill_expired", "This e-way bill's validity is over. The portal lets the transporter extend it near the end; otherwise make a new one.")
		case rec.Mode != s.Mode:
			return conflict("mode_changed", fmt.Sprintf("This e-way bill was made in %s mode, but the company is now in %s mode. Switch back to change it.", rec.Mode, s.Mode))
		}
		first := cur.PartBDue
		vt := in.VehicleType
		if vt == "" && rec.VehicleType != nil {
			vt = *rec.VehicleType
		}
		t := Trans{Mode: in.TransMode, DistanceKm: max(rec.DistanceKm, 1), VehicleNo: in.VehicleNo, VehicleType: vt,
			TransDocNo: in.TransDocNo, TransDocDate: in.TransDocDate}
		bad := t.Check(d.date)
		delete(bad, "distanceKm")
		if t.Mode == "1" && t.VehicleNo == "" {
			bad["vehicleNo"] = "Enter the vehicle number."
		}
		in.FromPlace, in.Remark = strings.TrimSpace(in.FromPlace), strings.TrimSpace(in.Remark)
		if httpx.CharCount(in.FromPlace) < 3 || httpx.CharCount(in.FromPlace) > 50 {
			bad["fromPlace"] = "Enter the place the goods are now, 3 to 50 characters."
		}
		if first {
			in.Reason = "4"
		} else if _, ok := VehicleReasons[in.Reason]; !ok || in.Reason == "4" {
			bad["reason"] = "Choose why the vehicle changes."
		}
		if in.Reason == "3" && httpx.CharCount(in.Remark) < 3 {
			bad["remark"] = "Say why, in a few words."
		}
		if httpx.CharCount(in.Remark) > 50 {
			bad["remark"] = "The portal takes up to 50 characters."
		}
		if len(bad) > 0 {
			return invalidFields("Please correct the highlighted fields.", bad)
		}
		valid, perr := h.ewb(s).UpdateVehicle(q.ctx, *rec.EWBNo, VehicleUpdate{VehicleNo: t.VehicleNo, FromPlace: in.FromPlace,
			Reason: in.Reason, Remark: in.Remark, TransMode: t.Mode, TransDocNo: t.TransDocNo, TransDocDate: deref(t.TransDocDate),
			First: first, DistanceKm: t.DistanceKm, VehicleType: t.VehicleType})
		if perr != nil {
			return ewbProviderErr(perr, "the change")
		}
		entry := VehicleEntry{VehicleNo: t.VehicleNo, TransMode: t.Mode, TransDocNo: t.TransDocNo, FromPlace: in.FromPlace,
			Reason: in.Reason, Remark: in.Remark, At: time.Now().UTC(), By: q.p.FullName}
		ej, _ := json.Marshal([]VehicleEntry{entry})
		if _, err := tx.Exec(q.ctx, `UPDATE ewaybills SET trans_mode = $2, vehicle_no = NULLIF($3, ''), vehicle_type = $4,
			trans_doc_no = NULLIF($5, ''), trans_doc_date = $6::date, valid_upto = COALESCE($7, valid_upto),
			vehicles = $8::jsonb || vehicles, updated_at = now() WHERE id = $1`,
			rec.ID, t.Mode, t.VehicleNo, t.VehicleType, t.TransDocNo, t.TransDocDate, valid, ej); err != nil {
			return err
		}
		q.audit(tx, ewbAuditPrefix(docType)+"ewaybill_vehicle_updated", strings.ReplaceAll(docType, ".", "_"), id.String(), map[string]any{
			"number": d.doc.Number, "ewbNo": *rec.EWBNo, "vehicleNo": t.VehicleNo, "transMode": TransModes[t.Mode],
			"reason": VehicleReasons[in.Reason], "fromPlace": in.FromPlace, "kind": noun})
		v, _, _, err = h.ewbLoad(q, tx, docType, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// ewbCancel cancels the document's e-way bill, within 24 hours of making it. The document stays
// as it is; it can be cancelled afterwards, or given a new e-way bill.
func (h *Handler) ewbCancel(w http.ResponseWriter, r *http.Request) {
	docType, id, ok := ewbTarget(w, r)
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
	if _, ok := EWBCancelReasons[in.Reason]; !ok {
		bad["reason"] = "Choose a reason."
	}
	if httpx.CharCount(in.Remark) < 3 || httpx.CharCount(in.Remark) > 50 {
		bad["remark"] = "Give a remark of 3 to 50 characters."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the highlighted fields.", bad)
		return
	}
	q := begin(r)
	var v *ewbView
	err := h.tx(q, docType, authz.Delete, func(tx pgx.Tx) error {
		cur, d, s, err := h.ewbLoad(q, tx, docType, id, true)
		if err != nil {
			return err
		}
		noun := ewbNoun(docType)
		if !q.allowedAt(docType, authz.Delete, d.branch) {
			return forbidden("You cannot cancel e-way bills for " + noun + "s at " + d.branchNm + ".")
		}
		rec := cur.Record
		switch {
		case rec == nil || rec.Status != "generated" || rec.EWBNo == nil:
			return conflict("no_ewaybill", "This "+noun+" has no e-way bill standing on the portal.")
		case cur.CancelBy == nil || !time.Now().Before(*cur.CancelBy):
			return conflict("cancel_window_over", "The portal takes cancellations only within 24 hours of making the e-way bill.")
		case rec.Mode != s.Mode:
			return conflict("mode_changed", fmt.Sprintf("This e-way bill was made in %s mode, but the company is now in %s mode. Switch back to cancel it.", rec.Mode, s.Mode))
		}
		at, perr := h.ewb(s).CancelEWB(q.ctx, *rec.EWBNo, in.Reason, in.Remark)
		if perr != nil {
			return ewbProviderErr(perr, "the cancellation")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE ewaybills SET status = 'cancelled', cancel_reason = $2, cancel_remark = $3, cancelled_at = $4,
			cancelled_by = $5, updated_at = now() WHERE id = $1`, rec.ID, in.Reason, in.Remark, at, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, ewbAuditPrefix(docType)+"ewaybill_cancelled", strings.ReplaceAll(docType, ".", "_"), id.String(), map[string]any{
			"number": d.doc.Number, "ewbNo": *rec.EWBNo, "reason": EWBCancelReasons[in.Reason], "remark": in.Remark, "kind": noun})
		v, _, _, err = h.ewbLoad(q, tx, docType, id, false)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, v)
}

// ewbRow is one document on the e-way bills screen.
type ewbRow struct {
	DocType   string     `json:"docType"`
	DocID     uuid.UUID  `json:"docId"`
	Number    string     `json:"number"`
	Date      string     `json:"date"`
	Branch    string     `json:"branch"`
	Party     string     `json:"party"`
	Value     string     `json:"value"`
	Required  bool       `json:"required"`
	Status    string     `json:"status"` // pending | generated | failed | cancelled
	EWBNo     *string    `json:"ewbNo"`
	EWBAt     *time.Time `json:"ewbAt"`
	ValidUpto *time.Time `json:"validUpto"`
	VehicleNo *string    `json:"vehicleNo"`
	Mode      *string    `json:"mode"`
	Error     *string    `json:"error"`
}

// ewbList shows the documents that need or have an e-way bill, newest first: approved invoices and
// transfers whose goods are worth more than the limit, and any document an e-way bill was made for.
func (h *Handler) ewbList(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	status := r.URL.Query().Get("status")
	if !listStatuses[status] {
		status = ""
	}
	kindFilter := r.URL.Query().Get("kind")
	search := strings.TrimSpace(r.URL.Query().Get("q"))
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	page = max(page, 1)
	size := httpx.PageSize(r, 50)
	invoices := anywhere(q.scope, resInvoice, authz.View) && kindFilter != "transfer"
	transfers := anywhere(q.scope, resTransfer, authz.View) && kindFilter != "invoice"
	var branch *uuid.UUID
	if q.scope.Branch != nil {
		branch = q.scope.Branch
	} else if b, err := uuid.Parse(r.URL.Query().Get("branch")); err == nil {
		branch = &b
	}
	// Each kind is listed only at the branches where it may be seen; nil means everywhere.
	invAll, invIDs := q.perms.Branches(resInvoice, authz.View)
	trAll, trIDs := q.perms.Branches(resTransfer, authz.View)
	if invAll {
		invIDs = nil
	}
	if trAll {
		trIDs = nil
	}
	var ids []uuid.UUID
	if !invAll && !trAll {
		ids = append(append(ids, invIDs...), trIDs...)
	}
	out := map[string]any{}
	err := db.InCompanyTx(q.ctx, h.pool, q.p.UserID, []uuid.UUID{q.company}, ids, func(tx pgx.Tx) error {
		if err := authz.LimitTx(q.ctx, tx, q.perms, resInvoice, authz.View); err != nil {
			return err
		}
		s, err := LoadEWBSettings(q.ctx, tx, q.company)
		if err != nil {
			return err
		}
		out["settings"] = map[string]any{"enabled": s.Enabled, "threshold": s.Threshold, "mode": s.Mode}
		var parts []string
		latest := `LEFT JOIN LATERAL (SELECT e.status, e.ewb_no, e.ewb_at, e.valid_upto, e.vehicle_no, e.mode, e.error
		                FROM ewaybills e WHERE e.doc_type = %s AND e.doc_id = %s ORDER BY e.created_at DESC LIMIT 1) e ON true`
		if invoices {
			parts = append(parts, `SELECT 'sales.invoice' AS doc_type, i.id, COALESCE(i.invoice_no, '') AS no, i.invoice_date AS dt,
			       i.branch_id, b.name AS branch, COALESCE(i.customer->>'name', '') AS party, i.status AS doc_status,
			       (SELECT COALESCE(sum(l.total), 0) FROM sales_invoice_lines l LEFT JOIN items it ON it.id = l.item_id
			         WHERE l.invoice_id = i.id AND COALESCE(it.kind, 'goods') <> 'service' AND COALESCE(l.hsn_code, '') NOT LIKE '99%') AS value,
			       e.status AS e_status, e.ewb_no, e.ewb_at, e.valid_upto, e.vehicle_no, e.mode, e.error
			  FROM sales_invoices i JOIN branches b ON b.id = i.branch_id `+fmt.Sprintf(latest, "'sales.invoice'", "i.id")+`
			 WHERE i.status IN ('posted', 'cancelled') AND i.deleted_at IS NULL
			   AND ($6::uuid[] IS NULL OR i.branch_id = ANY($6))`)
		}
		if transfers {
			parts = append(parts, `SELECT 'inventory.stock_transfer' AS doc_type, d.id, COALESCE(d.doc_no, '') AS no, d.doc_date AS dt,
			       d.branch_id, b.name AS branch, tb.name AS party, d.status AS doc_status,
			       (SELECT COALESCE(sum(abs(l.value)), 0) FROM stock_doc_lines l JOIN items it ON it.id = l.item_id
			         WHERE l.doc_id = d.id AND it.kind <> 'service' AND COALESCE(it.hsn_code, '') NOT LIKE '99%') AS value,
			       e.status AS e_status, e.ewb_no, e.ewb_at, e.valid_upto, e.vehicle_no, e.mode, e.error
			  FROM stock_docs d JOIN branches b ON b.id = d.branch_id JOIN branches tb ON tb.id = d.to_branch_id
			       `+fmt.Sprintf(latest, "'inventory.stock_transfer'", "d.id")+`
			 WHERE d.kind = 'transfer' AND d.status IN ('posted', 'cancelled') AND d.deleted_at IS NULL
			   AND ($7::uuid[] IS NULL OR d.branch_id = ANY($7))`)
		}
		if len(parts) == 0 {
			return errNoAccess
		}
		base := `WITH docs AS (` + strings.Join(parts, " UNION ALL ") + `),
			rows AS (SELECT *, COALESCE(e_status, 'pending') AS st, value > $4::numeric AS required FROM docs
			          WHERE (e_status IS NOT NULL OR (doc_status = 'posted' AND value > $4::numeric AND $5))
			            AND ($1::uuid IS NULL OR branch_id = $1)
			            AND ($2 = '' OR no ILIKE '%' || $2 || '%' OR party ILIKE '%' || $2 || '%' OR ewb_no ILIKE '%' || $2 || '%'
			                 OR vehicle_no ILIKE '%' || $2 || '%')
			            AND $3::text IS NOT DISTINCT FROM $3::text
			            AND $6::uuid[] IS NOT DISTINCT FROM $6::uuid[] AND $7::uuid[] IS NOT DISTINCT FROM $7::uuid[])`
		args := []any{branch, search, status, s.Threshold, s.Enabled, invIDs, trIDs}
		counts := map[string]int{"": 0, "pending": 0, "generated": 0, "failed": 0, "cancelled": 0}
		crow, err := tx.Query(q.ctx, base+` SELECT st, count(*) FROM rows GROUP BY st`, args...)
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
			SELECT doc_type, id, no, to_char(dt, 'YYYY-MM-DD'), branch, party, value::numeric(18,2)::text, required, st,
			       ewb_no, ewb_at, valid_upto, vehicle_no, mode, error
			  FROM rows WHERE ($3 = '' OR st = $3)
			 ORDER BY (st = 'pending') DESC, dt DESC, no DESC LIMIT $8 OFFSET $9`, append(args, size, (page-1)*size)...)
		if err != nil {
			return err
		}
		list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ewbRow, error) {
			var l ewbRow
			err := row.Scan(&l.DocType, &l.DocID, &l.Number, &l.Date, &l.Branch, &l.Party, &l.Value, &l.Required, &l.Status,
				&l.EWBNo, &l.EWBAt, &l.ValidUpto, &l.VehicleNo, &l.Mode, &l.Error)
			return l, err
		})
		if err != nil {
			return err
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
