// Package category holds independent voucher entry when a company or branch turns a category off.
// Postings made by an already authorised bill do not call this.
package category

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const (
	Accounting = "accounting"
	Inventory  = "inventory"
	Adjustment = "adjustment"
)

// Hold is the refusal text, or empty when the category is on. A nil branch checks the company only.
func Hold(ctx context.Context, tx pgx.Tx, company uuid.UUID, branch *uuid.UUID, cat string) (string, error) {
	var hold *string
	err := tx.QueryRow(ctx, `SELECT category_hold($1, $2, $3)`, company, branch, cat).Scan(&hold)
	if err != nil {
		return "", err
	}
	if hold == nil {
		return "", nil
	}
	return *hold, nil
}
