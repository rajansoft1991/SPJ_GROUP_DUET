// Package opscope is the common eligibility rule for business-specific entries made in an
// operational context (Company, Branch, Type of Business): sales invoices, purchase bills and
// quotations/orders. It is the server side of operational views 04, 05 and 07; see
// docs/OPERATIONAL_VIEWS.md.
//
// For a combination to be eligible, all of these must hold:
//   - the branch belongs to the company and is active;
//   - the type of business is one of the company's types and is not in the recycle bin;
//   - the type is mapped to the branch (branch_business_types). A branch with no mapping is not
//     ready for business entries (G2, G3: empty means none);
//   - the user holds the action through a grant whose place is stated: the company, its group,
//     the branch, or a user exception in the company (G1). Rights that come only from a
//     category, sub-category or type grant do not count here; such access needs an admin review.
//
// Enforcement is off unless the API runs with OPERATIONAL_SCOPE=enforce, so existing data is
// not restricted before an administrator has reviewed mappings and grants (scripts/
// operational-scope-review.sql). When off, the rule is still worked out for the screens (which
// combinations the operational views offer) but requests are not refused for it, and a missing
// type falls back to the company's primary type as before (docs/ARCHITECTURE.md C6).
package opscope

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"spjerp/internal/authz"
	"spjerp/internal/httpx"
)

var enforce atomic.Bool

// SetEnforce turns enforcement on or off (OPERATIONAL_SCOPE=enforce at start-up).
func SetEnforce(on bool) { enforce.Store(on) }

// Enforced reports whether requests are refused when the rule fails.
func Enforced() bool { return enforce.Load() }

// Querier is a transaction or a pool.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Error is a refusal by the rule. Field, when set, names the form field to highlight.
type Error struct {
	Status  int
	Code    string
	Field   string
	Message string
}

func (e *Error) Error() string { return e.Message }

// Write answers with the refusal when err is one, and reports whether it did.
func Write(w http.ResponseWriter, err error) bool {
	var oe *Error
	if !errors.As(err, &oe) {
		return false
	}
	if oe.Field != "" {
		httpx.FailFields(w, oe.Status, oe.Code, oe.Message, map[string]string{oe.Field: oe.Message})
	} else {
		httpx.Fail(w, oe.Status, oe.Code, oe.Message)
	}
	return true
}

// Mapped returns the types of business mapped to a branch, leaving out types in the recycle bin.
func Mapped(ctx context.Context, q Querier, branch uuid.UUID) ([]uuid.UUID, error) {
	rows, err := q.Query(ctx, `
		SELECT bbt.business_type_id
		  FROM branch_business_types bbt
		  JOIN business_types t ON t.id = bbt.business_type_id AND t.deleted_at IS NULL
		 WHERE bbt.branch_id = $1
		 ORDER BY t.sort_order, t.name`, branch)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
}

// ResolveType picks the type of business for an entry being created or edited at a branch and,
// when enforced, checks the whole combination.
//
//   - requested set: it must be one of the company's types; it is never replaced.
//   - requested empty, keep set (a draft being edited): the draft keeps its own type.
//   - linked (a draft made from another document): the type is the source's and cannot change;
//     a different requested type is refused.
//   - requested empty otherwise: when enforced, the branch's only mapped type is used, and a
//     branch with several needs a deliberate choice; when not enforced, the company's primary
//     type is used, as older forms always did.
func ResolveType(ctx context.Context, tx pgx.Tx, ps *authz.PermissionSet, resource string, action authz.Action,
	branch uuid.UUID, branchName string, requested, keep *uuid.UUID, linked bool) (uuid.UUID, error) {
	var typeID uuid.UUID
	if linked && keep != nil {
		if requested != nil && *requested != *keep {
			return uuid.Nil, &Error{http.StatusUnprocessableEntity, "validation", "businessTypeId",
				"This draft was made from another document and keeps that document's line of business."}
		}
		requested = nil
	}
	switch {
	case requested != nil:
		var name string
		err := tx.QueryRow(ctx, `
			SELECT t.name FROM company_business_types cbt JOIN business_types t ON t.id = cbt.business_type_id
			 WHERE cbt.company_id = $1 AND cbt.business_type_id = $2 AND t.deleted_at IS NULL`,
			ps.Company.ID, *requested).Scan(&name)
		if errors.Is(err, pgx.ErrNoRows) {
			return uuid.Nil, &Error{http.StatusUnprocessableEntity, "validation", "businessTypeId", "Choose one of the company's lines of business."}
		}
		if err != nil {
			return uuid.Nil, err
		}
		typeID = *requested
	case keep != nil:
		typeID = *keep
	case Enforced():
		types, err := Mapped(ctx, tx, branch)
		if err != nil {
			return uuid.Nil, err
		}
		switch len(types) {
		case 0:
			return uuid.Nil, notReady(branchName)
		case 1:
			typeID = types[0]
		default:
			return uuid.Nil, &Error{http.StatusUnprocessableEntity, "validation", "businessTypeId",
				branchName + " runs more than one line of business. Choose the one this entry belongs to."}
		}
	default:
		err := tx.QueryRow(ctx, `SELECT business_type_id FROM company_business_types WHERE company_id = $1 AND is_primary`,
			ps.Company.ID).Scan(&typeID)
		if err != nil {
			return uuid.Nil, err
		}
	}
	if err := Check(ctx, tx, ps, resource, action, branch, branchName, typeID); err != nil {
		return uuid.Nil, err
	}
	return typeID, nil
}

// Check applies the rule to a stored or chosen combination, when enforced. Callers have already
// checked the branch belongs to the company and the ordinary right (CanAt).
func Check(ctx context.Context, q Querier, ps *authz.PermissionSet, resource string, action authz.Action,
	branch uuid.UUID, branchName string, typeID uuid.UUID) error {
	if !Enforced() {
		return nil
	}
	return check(ctx, q, ps, resource, action, branch, branchName, typeID)
}

func check(ctx context.Context, q Querier, ps *authz.PermissionSet, resource string, action authz.Action,
	branch uuid.UUID, branchName string, typeID uuid.UUID) error {
	var active bool
	err := q.QueryRow(ctx, `SELECT is_active FROM branches WHERE id = $1 AND company_id = $2`, branch, ps.Company.ID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) {
		return &Error{http.StatusUnprocessableEntity, "validation", "branchId", "Choose a branch of this company."}
	}
	if err != nil {
		return err
	}
	if !active {
		return &Error{http.StatusUnprocessableEntity, "validation", "branchId", branchName + " is closed."}
	}
	types, err := Mapped(ctx, q, branch)
	if err != nil {
		return err
	}
	if len(types) == 0 {
		return notReady(branchName)
	}
	found := false
	for _, t := range types {
		if t == typeID {
			found = true
			break
		}
	}
	if !found {
		return &Error{http.StatusUnprocessableEntity, "type_not_at_branch", "businessTypeId",
			"This line of business is not set up at " + branchName + ". Choose one that is, or ask an administrator to map it to the branch."}
	}
	if !ps.CanScoped(resource, action, branch) {
		return &Error{http.StatusForbidden, "access_review", "",
			"Your right to " + verb(action) + " here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. An administrator needs to review your access to " + branchName + " first."}
	}
	return nil
}

// CheckLimit refuses an approval above the user's limit for the screen at the branch. While the
// rule is enforced only grants whose place is stated count, so a higher or unlimited right that
// comes only from a category, sub-category or type grant does not lift the branch's limit.
// Otherwise the ordinary limit applies, as before. amount is in rupees ("12500.00").
func CheckLimit(ps *authz.PermissionSet, resource string, branch uuid.UUID, amount string) error {
	if Enforced() {
		return ps.CheckScopedLimitText(resource, branch, amount)
	}
	return ps.CheckLimitText(resource, branch, amount)
}

// CheckSource refuses, when enforced, a change to a saved entry unless the user may edit it at
// the branch where it is saved, through a grant whose place is stated. A right at the branch the
// change would move it to does not stand in for this. Callers have already checked CanAt at the
// saved branch.
func CheckSource(ps *authz.PermissionSet, resource string, saved uuid.UUID, savedName string) error {
	if !Enforced() || ps.CanScoped(resource, authz.Edit, saved) {
		return nil
	}
	return &Error{http.StatusForbidden, "access_review", "",
		"Your right to edit entries at " + savedName + ", where this one is saved, comes only from a category, sub-category or type grant. An administrator needs to review your access there first."}
}

// LinkedBranch refuses moving an entry made from another document (a quotation, an order, a
// goods receipt) to another branch: it keeps its source's branch. Applies in both modes, as
// the type lock already does.
func LinkedBranch(linked bool, saved, requested uuid.UUID) error {
	if !linked || requested == uuid.Nil || requested == saved {
		return nil
	}
	return &Error{http.StatusUnprocessableEntity, "validation", "branchId",
		"This entry was made from another document, so it keeps that document's branch."}
}

// Allowed reports whether the rule allows the combination, enforced or not. Screens use it to
// decide which combinations to offer.
func Allowed(ps *authz.PermissionSet, resource string, action authz.Action, branch uuid.UUID, mapped []uuid.UUID, typeID uuid.UUID) bool {
	if !ps.CanScoped(resource, action, branch) {
		return false
	}
	for _, t := range mapped {
		if t == typeID {
			return true
		}
	}
	return false
}

func notReady(branchName string) error {
	return &Error{http.StatusUnprocessableEntity, "branch_not_ready", "branchId",
		branchName + " has no line of business set up yet, so business entries cannot be made there. An administrator maps the branch's lines of business in Group Business first."}
}

func verb(a authz.Action) string {
	switch a {
	case authz.Create:
		return "create"
	case authz.Edit:
		return "edit"
	case authz.Approve:
		return "approve"
	}
	return "work"
}

// TypeOption is one type of business as screens list it, with its place in the tree so that
// equal names stay apart.
type TypeOption struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	SubCategory string    `json:"subCategory"`
	Category    string    `json:"category"`
	Primary     bool      `json:"primary"`
}

// Types lists the company's types of business for a form.
func Types(ps *authz.PermissionSet) []TypeOption {
	out := make([]TypeOption, 0, len(ps.Company.Types))
	for _, t := range ps.Company.Types {
		out = append(out, TypeOption{t.TypeID, t.Type, t.SubCategory, t.Category, t.Primary})
	}
	return out
}

// BranchMapping returns the mapped types of the branches the user may work in, from the
// permission set (already loaded with the company).
func BranchMapping(ps *authz.PermissionSet, branch uuid.UUID) []uuid.UUID {
	for _, b := range ps.Company.Branches {
		if b.ID == branch {
			return b.Types
		}
	}
	return []uuid.UUID{}
}
