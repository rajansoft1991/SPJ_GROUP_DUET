package ledger

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/db"
	"spjerp/internal/tax"
)

// YearError refuses an entry whose financial year is not started, or whose date is outside
// the working year the user chose.
type YearError struct {
	Code string
	Msg  string
}

func (e *YearError) Error() string { return e.Msg }

func workingYear(ctx context.Context) string {
	return db.WorkingYear(ctx)
}

// CheckYear refuses a date whose company year has not been started, and a date outside the
// working year when one is chosen. A closed year is refused by CheckOpen.
func CheckYear(ctx context.Context, tx pgx.Tx, company uuid.UUID, date time.Time) error {
	var startMonth int
	if err := tx.QueryRow(ctx, `SELECT fiscal_year_start FROM companies WHERE id = $1`, company).Scan(&startMonth); err != nil {
		return err
	}
	fy := tax.FiscalYear(date, startMonth)
	if want := workingYear(ctx); want != "" && want != fy {
		return &YearError{Code: "year_mismatch", Msg: "This date is outside the working financial year. Choose that year, or use a date inside the year you are working in."}
	}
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
