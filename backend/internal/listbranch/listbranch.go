// Package listbranch reads a branch filter without widening the result.
package listbranch

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/httpx"
)

// Err means the branch filter cannot be used as written.
var Err = &httpx.Problem{Status: http.StatusUnprocessableEntity, Code: "validation", Message: "Choose a branch of this company."}

// Parse reads ?branch=. An omitted or blank value keeps the working branch.
// A repeated value, a value that is not a branch id, or a value that disagrees
// with the working branch is refused. The caller still checks that the branch
// belongs to this company and that the user may see it.
func Parse(r *http.Request, working *uuid.UUID) (*uuid.UUID, string) {
	vals, present := r.URL.Query()["branch"]
	if len(vals) > 1 {
		return nil, "Send the branch once."
	}
	if !present || strings.TrimSpace(vals[0]) == "" {
		return working, ""
	}
	id, err := uuid.Parse(strings.TrimSpace(vals[0]))
	if err != nil {
		return nil, "Choose a branch of this company."
	}
	if working != nil && *working != id {
		return nil, "The branch in the address does not match the working branch."
	}
	return &id, ""
}

// Confirm refuses a branch that is not an active branch of this company.
func Confirm(ctx context.Context, tx pgx.Tx, company uuid.UUID, branch *uuid.UUID) error {
	if branch == nil {
		return nil
	}
	var active bool
	err := tx.QueryRow(ctx, `SELECT is_active FROM branches WHERE id = $1 AND company_id = $2`, *branch, company).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return Err
	}
	return err
}
