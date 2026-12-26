package masters

import "time"

// DUET-FIX 09: one rule for when a party's registration counts, used by every way an account joins
// a party: the automatic link when an account is created (party03_auto_link, in the database), the
// review list's exact match, a manual link and a new account made from the party. A registration
// counts on a day when it is active, took effect on or before that day and was not cancelled by
// then. The day is the Indian calendar day. A registration that does not count yet, or any more,
// is no exact match: only its PAN matches, which a master approver of parties confirms. Links made
// earlier stay as they are, so the accounts' history is unbroken.

// effectiveOn tells whether a registration counts on day (YYYY-MM-DD dates compare as text).
func (g PartyGSTIN) effectiveOn(day time.Time) bool {
	d := day.Format("2006-01-02")
	return g.Active && g.ValidFrom != "" && g.ValidFrom <= d && (g.CancelledFrom == nil || *g.CancelledFrom > d)
}

// gstinEffectiveSQL is the same rule in SQL for the party_gstins row g (migration 00084).
const gstinEffectiveSQL = `party_gstin_in_effect(g.is_active, g.valid_from, g.cancelled_from)`
