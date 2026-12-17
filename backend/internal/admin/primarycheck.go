package admin

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PrimaryProblem is one company that does not meet the F16 rule: every company has
// exactly one valid primary type of business, and every type linked to it is valid (not deleted,
// under a sub-category and category that are not deleted, in the company's own group).
type PrimaryProblem struct {
	Group   string    `json:"group"`
	Company uuid.UUID `json:"companyId"`
	Code    string    `json:"code"`
	Name    string    `json:"name"`
	// Problem is no_primary, invalid_primary or invalid_link (company_primary_problem, 00044).
	Problem string `json:"problem"`
}

// PrimaryTypeProblems lists every company that breaks the F16 rule. It only reads, inside a
// read-only transaction, and changes nothing: the database refuses new breaks at commit, and
// rows that were already inconsistent before migration 00044 stay as they are until an
// administrator fixes them on the company's types screen. Closed companies are listed too:
// closing or reopening one is refused until its types are valid.
func PrimaryTypeProblems(ctx context.Context, pool *pgxpool.Pool) ([]PrimaryProblem, error) {
	var out []PrimaryProblem
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `
			SELECT g.code, c.id, c.code, c.short_name, company_primary_problem(c.id)
			  FROM companies c JOIN company_groups g ON g.id = c.group_id
			 WHERE company_primary_problem(c.id) IS NOT NULL
			 ORDER BY g.code, c.code`)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PrimaryProblem])
		return err
	})
	return out, err
}
