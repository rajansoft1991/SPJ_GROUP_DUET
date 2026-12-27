package pump

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// ---------- Complaint register ----------

// The oil companies' marketing discipline rules have a retail outlet keep a complaint and
// suggestion register: every complaint (quality, quantity, behaviour, facilities) with the action
// taken and when it was closed.

var complaintKinds = map[string]bool{"quality": true, "quantity": true, "behaviour": true, "facility": true, "billing": true, "other": true}

type complaintRow struct {
	ID         uuid.UUID  `json:"id"`
	ReceivedAt time.Time  `json:"receivedAt"`
	Kind       string     `json:"kind"`
	Customer   string     `json:"customer"`
	Contact    *string    `json:"contact"`
	Details    string     `json:"details"`
	Status     string     `json:"status"` // open or closed
	Action     *string    `json:"action"`
	ClosedAt   *time.Time `json:"closedAt"`
	ClosedBy   *string    `json:"closedBy"`
}

func (h *Handler) listComplaints(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []complaintRow{}
	err = h.tx(q, ResDay, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `SELECT c.id, c.received_at, c.kind, c.customer, c.contact, c.details, c.status, c.action, c.closed_at, u.full_name
			FROM pump_complaints c LEFT JOIN users u ON u.id = c.closed_by WHERE c.branch_id = $1 ORDER BY c.status = 'open' DESC, c.received_at DESC LIMIT 300`, branch)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (complaintRow, error) {
			var x complaintRow
			return x, r.Scan(&x.ID, &x.ReceivedAt, &x.Kind, &x.Customer, &x.Contact, &x.Details, &x.Status, &x.Action, &x.ClosedAt, &x.ClosedBy)
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func (h *Handler) recordComplaint(w http.ResponseWriter, r *http.Request) {
	var in struct {
		BranchID   string     `json:"branchId"`
		ReceivedAt *time.Time `json:"receivedAt"`
		Kind       string     `json:"kind"`
		Customer   string     `json:"customer"`
		Contact    string     `json:"contact"`
		Details    string     `json:"details"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		f["branchId"] = "Choose a branch."
	}
	if !complaintKinds[in.Kind] {
		f["kind"] = "Choose what the complaint is about."
	}
	cust, contact, details := strings.TrimSpace(in.Customer), strings.TrimSpace(in.Contact), strings.TrimSpace(in.Details)
	if cust == "" || len([]rune(cust)) > 80 {
		f["customer"] = "Give who complained, up to 80 characters."
	}
	if len([]rune(contact)) > 60 {
		f["contact"] = "Use up to 60 characters."
	}
	if details == "" || len([]rune(details)) > 500 {
		f["details"] = "Write the complaint, up to 500 characters."
	}
	at := time.Now()
	if in.ReceivedAt != nil {
		if in.ReceivedAt.After(time.Now().Add(time.Minute)) {
			f["receivedAt"] = "Give when it was received, not later than now."
		}
		at = *in.ReceivedAt
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResDay, authz.Create, branch) {
		reply(w, r, errNoAccess)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResDay, authz.Create, func(tx pgx.Tx) error {
		out.ID = uuid.New()
		if _, err := tx.Exec(q.ctx, `INSERT INTO pump_complaints (id, company_id, branch_id, received_at, kind, customer, contact, details, status, recorded_by)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, 'open', $9)`, out.ID, q.company, branch, at, in.Kind, cust, contact, details, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "complaint_recorded", "pump_complaint", out.ID.String(), map[string]any{"kind": in.Kind})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}

// closeComplaint records the action taken and closes a complaint.
func (h *Handler) closeComplaint(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "complaintID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		Action string `json:"action"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	action := strings.TrimSpace(in.Action)
	if action == "" || len([]rune(action)) > 500 {
		reply(w, r, fieldErrors{"action": "Write the action taken, up to 500 characters."})
		return
	}
	q := begin(r)
	err = h.tx(q, ResDay, authz.Approve, func(tx pgx.Tx) error {
		var branch uuid.UUID
		var status string
		if err := tx.QueryRow(q.ctx, `SELECT branch_id, status FROM pump_complaints WHERE id = $1 FOR UPDATE`, id).Scan(&branch, &status); err != nil {
			return err
		}
		if !q.branchAllowed(ResDay, authz.Approve, branch) {
			return errNoAccess
		}
		if status != "open" {
			return problem(http.StatusConflict, "complaint_closed", "This complaint is already closed.")
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_complaints SET status = 'closed', action = $2, closed_by = $3, closed_at = now() WHERE id = $1`, id, action, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "complaint_closed", "pump_complaint", id.String(), nil)
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
