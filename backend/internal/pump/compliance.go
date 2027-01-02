package pump

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// ---------- Compliance register ----------

// complianceKinds are the licences, stampings and checks a fuel station keeps valid.
var complianceKinds = map[string]string{
	"explosives_licence": "Explosives (PESO) licence",
	"stamping":           "Legal Metrology stamping",
	"fire_safety":        "Fire safety check",
	"trade_licence":      "Trade licence",
	"pollution":          "Pollution consent",
	"tank_calibration":   "Tank calibration",
	"other":              "Other",
}

type complianceRow struct {
	ID         uuid.UUID  `json:"id"`
	Kind       string     `json:"kind"`
	KindName   string     `json:"kindName"`
	NozzleID   *uuid.UUID `json:"nozzleId"`
	Nozzle     *string    `json:"nozzle"`
	TankID     *uuid.UUID `json:"tankId"`
	Tank       *string    `json:"tank"`
	Reference  string     `json:"reference"`
	ValidUntil string     `json:"validUntil"`
	DaysLeft   int        `json:"daysLeft"`
	Status     string     `json:"status"` // overdue, due (within 30 days) or valid
	Note       *string    `json:"note"`
}

// listCompliance lists a branch's licences, stampings and checks with what falls due, the most
// urgent first.
func (h *Handler) listCompliance(w http.ResponseWriter, r *http.Request) {
	branch, err := uuid.Parse(r.URL.Query().Get("branch"))
	if err != nil {
		reply(w, r, fieldErrors{"branch": "Choose a branch."})
		return
	}
	q := begin(r)
	out := []complianceRow{}
	err = h.tx(q, ResSetup, authz.View, func(tx pgx.Tx) error {
		rows, err := tx.Query(q.ctx, `
			SELECT c.id, c.kind, c.nozzle_id, n.code, c.tank_id, t.code, c.reference, c.valid_until::text, (c.valid_until - $2::date)::int, c.note
			  FROM pump_compliance c LEFT JOIN pump_nozzles n ON n.id = c.nozzle_id LEFT JOIN pump_tanks t ON t.id = c.tank_id
			 WHERE c.branch_id = $1 ORDER BY c.valid_until, c.kind`, branch, tax.Today())
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (complianceRow, error) {
			var x complianceRow
			err := r.Scan(&x.ID, &x.Kind, &x.NozzleID, &x.Nozzle, &x.TankID, &x.Tank, &x.Reference, &x.ValidUntil, &x.DaysLeft, &x.Note)
			x.KindName = complianceKinds[x.Kind]
			switch {
			case x.DaysLeft < 0:
				x.Status = "overdue"
			case x.DaysLeft <= 30:
				x.Status = "due"
			default:
				x.Status = "valid"
			}
			return x, err
		})
		return err
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

type complianceInput struct {
	BranchID   string `json:"branchId"`
	Kind       string `json:"kind"`
	NozzleID   string `json:"nozzleId"`
	TankID     string `json:"tankId"`
	Reference  string `json:"reference"`
	ValidUntil string `json:"validUntil"`
	Note       string `json:"note"`
}

// saveCompliance adds a licence, stamping or check (POST) or renews one (PUT with its id): its
// reference and the date it is valid until. A stamping names its nozzle, a tank calibration its tank.
func (h *Handler) saveCompliance(w http.ResponseWriter, r *http.Request) {
	var id *uuid.UUID
	if s := chi.URLParam(r, "complianceID"); s != "" {
		v, err := uuid.Parse(s)
		if err != nil {
			reply(w, r, pgx.ErrNoRows)
			return
		}
		id = &v
	}
	var in complianceInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	f := fieldErrors{}
	branch, err := uuid.Parse(in.BranchID)
	if err != nil {
		f["branchId"] = "Choose a branch."
	}
	if _, ok := complianceKinds[in.Kind]; !ok {
		f["kind"] = "Choose what this is."
	}
	ref, note := strings.TrimSpace(in.Reference), strings.TrimSpace(in.Note)
	if ref == "" || len([]rune(ref)) > 60 {
		f["reference"] = "Give the licence or certificate number, up to 60 characters."
	}
	if len([]rune(note)) > 200 {
		f["note"] = "Use up to 200 characters."
	}
	until, err := time.Parse("2006-01-02", in.ValidUntil)
	if err != nil {
		f["validUntil"] = "Give the date it is valid until."
	}
	var nozzle, tank *uuid.UUID
	if in.NozzleID != "" {
		v, err := uuid.Parse(in.NozzleID)
		if err != nil {
			f["nozzleId"] = "Choose a nozzle."
		}
		nozzle = &v
	}
	if in.TankID != "" {
		v, err := uuid.Parse(in.TankID)
		if err != nil {
			f["tankId"] = "Choose a tank."
		}
		tank = &v
	}
	if in.Kind == "stamping" && nozzle == nil {
		f["nozzleId"] = "A stamping is for one nozzle; choose it."
	}
	if in.Kind == "tank_calibration" && tank == nil {
		f["tankId"] = "A tank calibration is for one tank; choose it."
	}
	if len(f) > 0 {
		reply(w, r, f)
		return
	}
	q := begin(r)
	if !q.branchAllowed(ResSetup, authz.Edit, branch) {
		reply(w, r, errNoAccess)
		return
	}
	var out struct {
		ID uuid.UUID `json:"id"`
	}
	err = h.tx(q, ResSetup, authz.Edit, func(tx pgx.Tx) error {
		check := func(sql string, v *uuid.UUID, field, msg string) error {
			if v == nil {
				return nil
			}
			var ok bool
			if err := tx.QueryRow(q.ctx, sql, *v, branch).Scan(&ok); err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if !ok {
				return fieldErrors{field: msg}
			}
			return nil
		}
		if err := check(`SELECT true FROM pump_nozzles WHERE id = $1 AND branch_id = $2`, nozzle, "nozzleId", "Choose a nozzle of this branch."); err != nil {
			return err
		}
		if err := check(`SELECT true FROM pump_tanks WHERE id = $1 AND branch_id = $2`, tank, "tankId", "Choose a tank of this branch."); err != nil {
			return err
		}
		if id == nil {
			out.ID = uuid.New()
			if _, err := tx.Exec(q.ctx, `INSERT INTO pump_compliance (id, company_id, branch_id, kind, nozzle_id, tank_id, reference, valid_until, note, updated_by)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NULLIF($9, ''), $10)`, out.ID, q.company, branch, in.Kind, nozzle, tank, ref, until, note, q.p.UserID); err != nil {
				return err
			}
		} else {
			out.ID = *id
			tag, err := tx.Exec(q.ctx, `UPDATE pump_compliance SET kind = $3, nozzle_id = $4, tank_id = $5, reference = $6, valid_until = $7, note = NULLIF($8, ''),
				updated_by = $9, updated_at = now() WHERE id = $1 AND branch_id = $2`, *id, branch, in.Kind, nozzle, tank, ref, until, note, q.p.UserID)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				return pgx.ErrNoRows
			}
		}
		q.audit(tx, "compliance_saved", "pump_compliance", out.ID.String(), map[string]any{"kind": in.Kind, "reference": ref, "validUntil": in.ValidUntil})
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	status := http.StatusCreated
	if id != nil {
		status = http.StatusOK
	}
	httpx.JSON(w, status, out)
}
