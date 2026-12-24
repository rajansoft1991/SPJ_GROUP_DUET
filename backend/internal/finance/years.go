package finance

import (
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
	"spjerp/internal/ledger"
	"spjerp/internal/tax"
)

// Financial years are company books records. Each company starts and closes its own.
// The group list-date filter stays 1 April to 31 March and is not this master.

type yearRow struct {
	FY        string `json:"fiscalYear"`
	Label     string `json:"label"`
	Start     string `json:"start"`
	End       string `json:"end"`
	Status    string `json:"status"` // open | closed
	StartedAt string `json:"startedAt"`
	start     time.Time
	end       time.Time
}

func yearStartOf(d time.Time, startMonth int) time.Time {
	y := d.Year()
	if int(d.Month()) < startMonth {
		y--
	}
	s, _ := yearBounds(y, startMonth)
	return s
}

func startedYears(q *req, tx pgx.Tx) ([]yearRow, error) {
	rows, err := tx.Query(q.ctx, `
		SELECT y.fiscal_year, y.start_date, y.end_date, y.started_at,
		       EXISTS (SELECT 1 FROM fiscal_closings f WHERE f.company_id = y.company_id AND f.fiscal_year = y.fiscal_year AND f.reopened_at IS NULL)
		  FROM company_financial_years y
		 ORDER BY y.start_date DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []yearRow{}
	for rows.Next() {
		var y yearRow
		var closed bool
		var at time.Time
		if err := rows.Scan(&y.FY, &y.start, &y.end, &at, &closed); err != nil {
			return nil, err
		}
		y.Label = ledger.FYLabel(y.start)
		y.Start = y.start.Format(tax.DateLayout)
		y.End = y.end.Format(tax.DateLayout)
		y.StartedAt = at.UTC().Format(time.RFC3339)
		y.Status = "open"
		if closed {
			y.Status = "closed"
		}
		out = append(out, y)
	}
	return out, rows.Err()
}

func yearCanStart(start, today time.Time, started []yearRow) bool {
	if start.After(today) {
		return false
	}
	for _, y := range started {
		if y.FY == tax.FiscalYear(start, int(start.Month())) {
			return false
		}
		// A later year starts only after every started year that begins before it has ended.
		if y.start.Before(start) && !y.end.Before(today) {
			return false
		}
	}
	return true
}

func startChoices(startMonth int, today time.Time, started []yearRow) []map[string]string {
	cur := yearStartOf(today, startMonth)
	out := []map[string]string{}
	for i := 6; i >= 0; i-- {
		s, e := yearBounds(cur.Year()-i, startMonth)
		if !yearCanStart(s, today, started) {
			continue
		}
		out = append(out, map[string]string{
			"fiscalYear": tax.FiscalYear(s, startMonth),
			"label":      ledger.FYLabel(s),
			"start":      s.Format(tax.DateLayout),
			"end":        e.Format(tax.DateLayout),
		})
	}
	return out
}

// listYears is open to every user who can open the company, so the working-year selector works
// without the year-end right. Starting a year still needs finance.period APPROVE.
func (h *Handler) listYears(w http.ResponseWriter, r *http.Request) {
	q := begin(r)
	startMonth, err := h.companyStartMonth(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var years []yearRow
	err = h.companyTx(q, func(tx pgx.Tx) error {
		var err error
		years, err = startedYears(q, tx)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	approve, _ := q.perms.Branches(resPeriod, authz.Approve)
	reopen, _ := q.perms.Branches(resPeriod, authz.Delete)
	view, _ := q.perms.Branches(resPeriod, authz.View)
	today := tax.Today()
	httpx.JSON(w, http.StatusOK, map[string]any{
		"startMonth": startMonth,
		"today":      today.Format(tax.DateLayout),
		"years":      years,
		"canStart":   startChoices(startMonth, today, years),
		"can":        map[string]bool{"start": approve, "close": approve, "reopen": reopen, "manage": view},
	})
}

func (h *Handler) startYear(w http.ResponseWriter, r *http.Request) {
	var in struct {
		FiscalYear string `json:"fiscalYear"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	q := begin(r)
	if all, _ := q.perms.Branches(resPeriod, authz.Approve); !all {
		fail(w, r, forbidden("Starting a financial year covers every branch, so it needs the right for the whole company."))
		return
	}
	startMonth, err := h.companyStartMonth(q)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	var out yearRow
	err = h.companyTx(q, func(tx pgx.Tx) error {
		if _, err := tx.Exec(q.ctx, `SELECT 1 FROM companies WHERE id = $1 FOR UPDATE`, q.company); err != nil {
			return err
		}
		years, err := startedYears(q, tx)
		if err != nil {
			return err
		}
		today := tax.Today()
		var start, end time.Time
		found := false
		for _, c := range startChoices(startMonth, today, years) {
			if c["fiscalYear"] == in.FiscalYear {
				start, _ = time.Parse(tax.DateLayout, c["start"])
				end, _ = time.Parse(tax.DateLayout, c["end"])
				found = true
				break
			}
		}
		if !found {
			for _, y := range years {
				if y.FY == in.FiscalYear {
					return conflict("already_started", "FY "+y.Label+" is already started.")
				}
			}
			return invalid(map[string]string{"fiscalYear": "That financial year cannot be started yet. A year starts only after its first day, and the next year starts only after the current year has ended."})
		}
		id, err := uuid.NewV7()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(q.ctx, `
			INSERT INTO company_financial_years (id, company_id, fiscal_year, start_date, end_date, started_by)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, q.company, in.FiscalYear, start, end, q.p.UserID); err != nil {
			return err
		}
		q.audit(tx, "finance.year_started", "fiscal_year", id.String(), map[string]any{
			"fiscalYear": ledger.FYLabel(start), "start": start.Format(tax.DateLayout), "end": end.Format(tax.DateLayout),
		})
		out = yearRow{FY: in.FiscalYear, Label: ledger.FYLabel(start), Start: start.Format(tax.DateLayout), End: end.Format(tax.DateLayout), Status: "open"}
		return nil
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, http.StatusCreated, out)
}
