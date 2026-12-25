package admin

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/codes"
)

// CodeFinding is one existing identity code that the CODE-LOCK-01 preflight lists for review. The
// preflight only reads: codes stay as they are and locked, whatever it finds.
//
//	older_rule      the code was made under an older rule (length or characters); it keeps working
//	not_canonical   the stored code has spaces or small letters, so its trimmed capital form differs
//	duplicate       another row in the same scope has the same code compared trimmed and
//	                case-insensitively (closed and deleted rows included); an owner decides
//
// A location whose code is older_rule cannot be mapped to a new branch (the new branch would take
// its code), which the screens explain at the field.
type CodeFinding struct {
	Level   string `json:"level"`
	ID      string `json:"id"`
	Code    string `json:"code"`
	Scope   string `json:"scope"`
	Closed  bool   `json:"closedOrDeleted"`
	Problem string `json:"problem"`
}

var codeReviewLevels = []struct {
	level codes.Level
	name  string
	query string
}{
	{codes.Group, "group", `SELECT id::text, code, 'all groups', false FROM company_groups`},
	{codes.Category, "category", `SELECT k.id::text, k.code, 'group ' || g.code, k.deleted_at IS NOT NULL
		FROM business_categories k JOIN company_groups g ON g.id = k.group_id`},
	{codes.SubCategory, "subCategory", `SELECT s.id::text, s.code, 'category ' || g.code || '/' || k.code, s.deleted_at IS NOT NULL
		FROM business_sub_categories s JOIN business_categories k ON k.id = s.category_id JOIN company_groups g ON g.id = k.group_id`},
	{codes.Type, "type", `SELECT t.id::text, t.code, 'sub-category ' || g.code || '/' || k.code || '/' || s.code, t.deleted_at IS NOT NULL
		FROM business_types t JOIN business_sub_categories s ON s.id = t.sub_category_id
		JOIN business_categories k ON k.id = s.category_id JOIN company_groups g ON g.id = k.group_id`},
	{codes.Company, "company", `SELECT c.id::text, c.code, 'group ' || g.code, c.status <> 'active'
		FROM companies c JOIN company_groups g ON g.id = c.group_id`},
	{codes.Branch, "branch", `SELECT b.id::text, b.code, 'company ' || g.code || '/' || c.code, NOT b.is_active
		FROM branches b JOIN companies c ON c.id = b.company_id JOIN company_groups g ON g.id = c.group_id`},
	// A company's location is unique in its company, an unassigned one in its group (G7, 00071);
	// a retired original is history and shares its code with the company copies made from it.
	{codes.Branch, "location", `SELECT l.id::text, l.code, COALESCE('company ' || g.code || '/' || c.code, 'group ' || g.code), l.deleted_at IS NOT NULL
		FROM locations l JOIN company_groups g ON g.id = l.group_id LEFT JOIN companies c ON c.id = l.company_id
		WHERE l.retired_at IS NULL`},
}

// CodeProblems lists every existing code at the six levels and locations that a new code could not
// have today, and every scope that holds the same code twice. It runs in one read-only transaction.
func CodeProblems(ctx context.Context, pool *pgxpool.Pool) ([]CodeFinding, error) {
	var out []CodeFinding
	err := pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		for _, l := range codeReviewLevels {
			rows, err := tx.Query(ctx, l.query+` ORDER BY 3, 2, 1`)
			if err != nil {
				return fmt.Errorf("%s codes: %w", l.name, err)
			}
			seen := map[string][]CodeFinding{}
			var order []string
			for rows.Next() {
				f := CodeFinding{Level: l.name}
				if err := rows.Scan(&f.ID, &f.Code, &f.Scope, &f.Closed); err != nil {
					rows.Close()
					return err
				}
				key := f.Scope + "\x00" + canonical(f.Code)
				if _, ok := seen[key]; !ok {
					order = append(order, key)
				}
				seen[key] = append(seen[key], f)
				if !codes.Conforms(l.level, f.Code) {
					f.Problem = "older_rule"
					if codes.Conforms(l.level, canonical(f.Code)) {
						f.Problem = "not_canonical"
					}
				}
				if f.Problem != "" {
					out = append(out, f)
				}
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return err
			}
			for _, k := range order {
				if same := seen[k]; len(same) > 1 {
					for _, f := range same {
						f.Problem = "duplicate"
						out = append(out, f)
					}
				}
			}
		}
		return nil
	})
	return out, err
}

// canonical is the form the database compares codes in: spaces trimmed, capital letters.
func canonical(code string) string { return strings.ToUpper(strings.Trim(code, " ")) }
