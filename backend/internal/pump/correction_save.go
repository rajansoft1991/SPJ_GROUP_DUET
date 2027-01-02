package pump

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

// correctionSave tells the screen whether a correction of the posted sale, money and meters can be
// saved in place, and why not (FP-28). Rajan's rule (C-AMEND-1) is to correct the same posted
// vouchers in place; that needs Common's amendment of posted vouchers, which this branch does not
// carry. So the screen shows the correction form, and its save is refused here with the reason,
// before anything changes. The integration patch over Common (#140) answers supported.
type correctionSave struct {
	Supported bool   `json:"supported"`
	Reason    string `json:"reason,omitempty"`
}

// amendOutcome is the outcome of a correction save: whether it was a retry of a correction already
// saved, and the amendment's result as it was first recorded.
type amendOutcome struct {
	Replay bool            `json:"replay"`
	Result json.RawMessage `json:"result"`
}

func correctionSaveOf() correctionSave {
	return correctionSave{Reason: "Saving a correction of the posted sale, money and meters needs Common's amendment of posted vouchers (C-AMEND-1), which is not in this build. Nothing is changed; the posted vouchers stay as they are."}
}

// hasCorrections: the save carries a correction (an empty or null one is none).
func hasCorrections(raw json.RawMessage) bool {
	t := string(raw)
	return t != "" && t != "null" && t != "{}"
}

// correctionStatus (FP-34) answers what became of a correction save whose answer never arrived, by
// its exact request key, for the operator who sent it and only on a shift of a branch they may edit.
// It reads and changes nothing. found says a correction with that key is committed (its result as first
// recorded); otherwise the shift's version and round show whether it can still commit: a save is sent
// at one version, so once the version has moved without that key the save was not, and will not be,
// saved. At the same version the answer is not yet known (the save may still be on its way).
func (h *Handler) correctionStatus(w http.ResponseWriter, r *http.Request) {
	h.correctionOutcome(w, r, false)
}

// correctionRelease (FP-35) is the way out when a save's answer never arrived and the status read
// stays at the same version: it settles, under the shift's lock, that the save will never commit.
// Saves and this release lock the same shift row, so exactly one of two things holds: the save
// committed first (its record is found and answered, nothing changes), or it did not, and the shift's
// version moves on by one, so the save, which carries the version it was read at, is refused if it
// arrives later. A read at the same version alone never proves that; this does.
func (h *Handler) correctionRelease(w http.ResponseWriter, r *http.Request) {
	h.correctionOutcome(w, r, true)
}

func (h *Handler) correctionOutcome(w http.ResponseWriter, r *http.Request, release bool) {
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	var in struct {
		RequestKey string `json:"requestKey"`
		Version    *int   `json:"version"`
	}
	if release {
		if !httpx.Decode(w, r, &in) {
			return
		}
	} else {
		in.RequestKey = r.URL.Query().Get("requestKey")
	}
	key, err := uuid.Parse(in.RequestKey)
	if err != nil {
		reply(w, r, problem(http.StatusUnprocessableEntity, "invalid", "Send the request key of the save as a UUID."))
		return
	}
	q := begin(r)
	if release && in.Version == nil {
		reply(w, r, problem(http.StatusUnprocessableEntity, "invalid", "Send the version the save was sent at."))
		return
	}
	out := map[string]any{"found": false}
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, release)
		if err != nil {
			return err
		}
		if !q.branchAllowed(ResShift, authz.Edit, v.BranchID) {
			return errNoAccess
		}
		out["version"], out["correctionRound"] = v.Version, v.Round
		// The record of committed correction saves comes with Common's amendment (the integration
		// patch over #140). Without it no correction can have been saved.
		var has bool
		if err := tx.QueryRow(q.ctx, `SELECT to_regclass('pump_shift_amend_requests') IS NOT NULL`).Scan(&has); err != nil {
			return err
		}
		if has {
			var result json.RawMessage
			var round int
			err = tx.QueryRow(q.ctx, `SELECT round, result FROM pump_shift_amend_requests WHERE company_id = $1 AND shift_id = $2 AND request_key = $3 AND created_by = $4`,
				q.company, id, key, q.p.UserID).Scan(&round, &result)
			if err == nil {
				out["found"], out["round"], out["result"] = true, round, result
				return nil
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
		}
		if !release {
			return nil
		}
		if *in.Version > v.Version {
			return problem(http.StatusConflict, "changed_meanwhile", "The shift is not at the version this save was sent at. Open it again.")
		}
		if *in.Version < v.Version {
			return nil // it moved on already: the save was not, and will not be, saved
		}
		if _, err := tx.Exec(q.ctx, `UPDATE pump_shifts SET version = version + 1 WHERE id = $1`, id); err != nil {
			return err
		}
		q.audit(tx, "correction_released", "pump_shift", id.String(), map[string]any{"requestKey": key.String(), "version": v.Version})
		out["version"], out["released"] = v.Version+1, true
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
