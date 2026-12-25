package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/tax"
)

// YearError refuses an entry whose financial year is not started.
type YearError struct {
	Code string
	Msg  string
}

func (e *YearError) Error() string { return e.Msg }

// CheckYear refuses a date whose company year has not been started.
// The working year chosen on screen does not bind the date. A closed year is refused by CheckOpen.
func CheckYear(ctx context.Context, tx pgx.Tx, company uuid.UUID, date time.Time) error {
	var startMonth int
	if err := tx.QueryRow(ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, company).Scan(&startMonth); err != nil {
		return err
	}
	fy := tax.FiscalYear(date, startMonth)
	var started bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM company_financial_years WHERE company_id = $1 AND fiscal_year = $2)`, company, fy).Scan(&started); err != nil {
		return err
	}
	if !started {
		return &YearError{Code: "year_not_started", Msg: "Start this financial year before entering a date in it."}
	}
	return nil
}
