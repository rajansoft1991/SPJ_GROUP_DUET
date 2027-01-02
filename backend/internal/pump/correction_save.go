package pump

import "encoding/json"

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
