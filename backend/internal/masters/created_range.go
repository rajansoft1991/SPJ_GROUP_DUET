package masters

// LIST-03 (COMMON-05, Rajan's decision 2-A, 22 Dec 2026): every Universal Master View List can be
// limited to the masters created in a period of the group's April-March calendar, in India's time.
// The list screens send the dates of the chosen preset; with no dates there is no limit, so pickers
// and forms that read the same lists see every master ("list filters never restrict master
// availability").

import (
	"net/http"
	"net/url"
	"time"

	"spjerp/internal/httpx"
	"spjerp/internal/tax"
)

// createdSQL limits alias.created_at, read as a day in India, to $from..$to; a NULL bound is open.
func createdSQL(alias, from, to string) string {
	day := `(` + alias + `.created_at AT TIME ZONE 'Asia/Kolkata')::date`
	return ` AND (` + from + `::date IS NULL OR ` + day + ` >= ` + from + `::date) AND (` + to + `::date IS NULL OR ` + day + ` <= ` + to + `::date)`
}

// createdRange reads the from and to dates of a master list. It answers the refusal itself and
// reports false when a date is not a date or the start comes after the end.
func createdRange(w http.ResponseWriter, v url.Values) (from, to *time.Time, ok bool) {
	bad := map[string]string{}
	read := func(key string) *time.Time {
		s := v.Get(key)
		if s == "" {
			return nil
		}
		t, err := time.Parse(tax.DateLayout, s)
		if err != nil {
			bad[key] = "Use a date like 2026-04-01."
			return nil
		}
		return &t
	}
	from, to = read("from"), read("to")
	if from != nil && to != nil && from.After(*to) {
		bad["from"] = "The start comes after the end."
	}
	if len(bad) > 0 {
		httpx.FailFields(w, http.StatusUnprocessableEntity, "validation", "Please correct the dates.", bad)
		return nil, nil, false
	}
	return from, to, true
}
