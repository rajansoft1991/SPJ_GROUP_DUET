package authz

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// LimitTx applies, for the rest of a transaction scoped by db.InCompanyTx, the parts of the
// user's right to an action on a screen that the branch list alone does not carry (F24 CR1):
//
//   - types of business: at branches where the user holds the action only through grants
//     narrowed by type, rows of typed work with another type are hidden (row policy type_limit,
//     settings app.type_branches and app.type_pairs);
//   - own records: where the screen is granted for own records only, rows others created are
//     hidden, except at the branches where another grant gives every record (row policy
//     own_records, settings app.own_only and app.own_except).
//
// Every module that reads or writes typed work calls it inside its transaction helper.
func LimitTx(ctx context.Context, tx pgx.Tx, p *PermissionSet, resource string, a Action) error {
	branches, pairs := p.TypeScope(resource, a)
	if len(branches) > 0 {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.type_branches', $1, true), set_config('app.type_pairs', $2, true)`,
			uuidList(branches), "{"+strings.Join(pairs, ",")+"}"); err != nil {
			return err
		}
	}
	if p.OwnOnly(resource) {
		if _, err := tx.Exec(ctx, `SELECT set_config('app.own_only', $1, true), set_config('app.own_except', $2, true), set_config('app.own_except_pairs', $3, true)`,
			resource, uuidList(p.OwnExcept[resource]), "{"+strings.Join(p.OwnExceptPairs[resource], ",")+"}"); err != nil {
			return err
		}
	}
	return nil
}

func uuidList(ids []uuid.UUID) string {
	if len(ids) == 0 {
		return ""
	}
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return "{" + strings.Join(parts, ",") + "}"
}
