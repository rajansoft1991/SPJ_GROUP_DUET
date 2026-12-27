package ledger

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// HoldClosedLedgers refuses a new create, edit or approval that uses an account linked to a
// group ledger closed for this company and branch. When the group-ledger schema is not
// installed, nothing is held. Reports and lines already posted are not checked here.
// A nil branch checks the company scope only.
func HoldClosedLedgers(ctx context.Context, tx pgx.Tx, company uuid.UUID, branch *uuid.UUID, accounts []uuid.UUID) (string, error) {
	if len(accounts) == 0 {
		return "", nil
	}
	var ready bool
	if err := tx.QueryRow(ctx, `SELECT to_regprocedure('group_ledger_open(uuid,uuid,uuid)') IS NOT NULL
		AND EXISTS (SELECT 1 FROM information_schema.columns WHERE table_schema = 'public' AND table_name = 'accounts' AND column_name = 'group_ledger_id')`).Scan(&ready); err != nil {
		return "", err
	}
	if !ready {
		return "", nil
	}
	rows, err := tx.Query(ctx, `
		SELECT DISTINCT a.code || ' ' || a.name
		  FROM accounts a
		 WHERE a.id = ANY($1) AND a.company_id = $2 AND a.group_ledger_id IS NOT NULL
		   AND NOT COALESCE(group_ledger_open($2, $3, a.group_ledger_id), false)
		 ORDER BY 1`, accounts, company, branch)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var closed []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
		closed = append(closed, name)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(closed) == 0 {
		return "", nil
	}
	return fmt.Sprintf("This entry uses a group ledger that is closed for this company or branch: %s.", closed[0]), nil
}
