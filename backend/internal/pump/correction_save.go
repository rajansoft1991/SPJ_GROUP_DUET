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
	id, err := uuid.Parse(chi.URLParam(r, "shiftID"))
	if err != nil {
		reply(w, r, pgx.ErrNoRows)
		return
	}
	key, err := uuid.Parse(r.URL.Query().Get("requestKey"))
	if err != nil {
		reply(w, r, problem(http.StatusUnprocessableEntity, "invalid", "Send the request key of the save as a UUID."))
		return
	}
	q := begin(r)
	out := map[string]any{"found": false}
	err = h.tx(q, ResShift, authz.Edit, func(tx pgx.Tx) error {
		v, _, err := loadShift(q, tx, id, false)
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
		if err := tx.QueryRow(q.ctx, `SELECT to_regclass('pump_shift_amend_requests') IS NOT NULL`).Scan(&has); err != nil || !has {
			return err
		}
		var result json.RawMessage
		var round int
		err = tx.QueryRow(q.ctx, `SELECT round, result FROM pump_shift_amend_requests WHERE company_id = $1 AND shift_id = $2 AND request_key = $3 AND created_by = $4`,
			q.company, id, key, q.p.UserID).Scan(&round, &result)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		out["found"], out["round"], out["result"] = true, round, result
		return nil
	})
	if err != nil {
		reply(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}
