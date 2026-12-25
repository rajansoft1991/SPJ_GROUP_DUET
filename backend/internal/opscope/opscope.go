// Package opscope is the common eligibility rule for business-specific entries made in an
// operational context (Company, Branch, Type of Business): sales invoices, purchase bills,
// quotations/orders, POS, stock, production and payroll. Journals and payments stay common
// entries (G6a). It is the server side of operational views 04, 05 and 07; see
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
		if err := CommonOnlyAtHeadOffice(ctx, tx, branch, branchName); err != nil {
			return uuid.Nil, err
		}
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
	case authz.TypedResources[resource] && !ps.CanAtEveryType(resource, action, branch):
		// Rights here come only from grants narrowed by type: the entry must say its type, and
		// the company's primary type is not assumed for it (F24 CR1, F22 CR1b).
		return uuid.Nil, &Error{http.StatusUnprocessableEntity, "validation", "businessTypeId",
			"Choose the line of business this entry belongs to. Your access at " + branchName + " covers only some lines of business."}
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
	if err := typeAllowed(ps, resource, action, branch, branchName, typeID); err != nil {
		return err
	}
	if !Enforced() {
		return nil
	}
	if err := CommonOnlyAtHeadOffice(ctx, q, branch, branchName); err != nil {
		return err
	}
	return check(ctx, q, ps, resource, action, branch, branchName, typeID)
}

// typeAllowed refuses, in both modes, an action on a record of a type of business that the
// user's grants at the branch do not cover: a grant narrowed to Retail never opens Wholesale at
// the same branch (F24 CR1). A grant for every type covers every type, as before.
func typeAllowed(ps *authz.PermissionSet, resource string, action authz.Action, branch uuid.UUID, branchName string, typeID uuid.UUID) error {
	if !authz.TypedResources[resource] || ps.CanAtType(resource, action, branch, typeID) || ps.CanScopedType(resource, action, branch, typeID) {
		return nil
	}
	if Enforced() && !ps.CanAt(resource, action, branch) && !ps.CanScoped(resource, action, branch) {
		return nil // no right at the branch at all: check names the access review
	}
	where := branchName
	if where == "" {
		where = "this branch"
	}
	return &Error{http.StatusForbidden, "type_not_allowed", "businessTypeId",
		"Your access at " + where + " does not cover this line of business, so you cannot " + verb(action) + " this entry."}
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
	if !ps.CanScopedType(resource, action, branch, typeID) {
		return &Error{http.StatusForbidden, "access_review", "",
			"Your right to " + verb(action) + " here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. An administrator needs to review your access to " + branchName + " first."}
	}
	return nil
}

// CheckLimit refuses an approval above the user's limit for the screen at the branch. While the
// rule is enforced only grants whose place is stated count, so a higher or unlimited right that
// comes only from a category, sub-category or type grant does not lift the branch's limit.
// Otherwise the ordinary limit applies, as before. amount is in rupees ("12500.00").
// The limit is the one for the entry's type of business: a limit given only for another type
// at the branch does not apply (F24 CR1).
func CheckLimit(ps *authz.PermissionSet, resource string, branch, typeID uuid.UUID, amount string) error {
	return ps.CheckLimitType(resource, branch, typeID, amount, Enforced())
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

// Scoped refuses, when enforced, an action at a branch that the user holds only through a
// category, sub-category or type grant. Imports use it for the second right they need: an import
// creates drafts, so it needs CREATE as well as IMPORT, both through grants whose place is stated
// and both at the branch each draft goes to. Off, it allows everything; callers keep their
// ordinary CanAt check for that mode.
func Scoped(ps *authz.PermissionSet, resource string, action authz.Action, branch uuid.UUID, branchName string) error {
	if !Enforced() || ps.CanScoped(resource, action, branch) {
		return nil
	}
	return &Error{http.StatusForbidden, "access_review", "",
		"Your right to " + verb(action) + " here comes only from a category, sub-category or type grant, which does not say which company or branch it covers. An administrator needs to review your access to " + branchName + " first."}
}

// Can reports the right the rule asks for at a branch: while enforced, only grants whose place
// is stated count; otherwise the ordinary CanAt. It says nothing about the branch being open or
// the type being mapped there, so it suits a right that does not depend on them, such as
// correcting an unlinked draft, which may move to another branch or type.
func Can(ps *authz.PermissionSet, resource string, a authz.Action, branch uuid.UUID) bool {
	if Enforced() {
		return ps.CanScoped(resource, a, branch)
	}
	return ps.CanAt(resource, a, branch)
}

// Eligible reports whether the server would accept the action at the branch for the type, as
// Check decides it, so detail pages offer only what a save will accept. Off, it is the ordinary
// CanAt, as before. The amount limit is not part of it; the server still checks that.
func Eligible(ctx context.Context, q Querier, ps *authz.PermissionSet, resource string, a authz.Action,
	branch, typeID uuid.UUID) (bool, error) {
	if !ps.CanAt(resource, a, branch) {
		return false, nil
	}
	if typeAllowed(ps, resource, a, branch, "", typeID) != nil {
		return false, nil
	}
	if !Enforced() {
		return true, nil
	}
	err := check(ctx, q, ps, resource, a, branch, "", typeID)
	var oe *Error
	if errors.As(err, &oe) {
		return false, nil
	}
	return err == nil, err
}

// Together reports whether all the actions are allowed at one branch through grants whose place
// is stated: the working branch when one is chosen, otherwise any branch. Lists use it while
// enforced for buttons that need two rights at the same branch, such as import (IMPORT and
// CREATE).
func Together(s *authz.Scope, resource string, actions ...authz.Action) bool {
	ps := s.Perms
	all := func(b uuid.UUID) bool {
		for _, a := range actions {
			if !ps.CanScoped(resource, a, b) {
				return false
			}
		}
		return true
	}
	if s.Branch != nil {
		return all(*s.Branch)
	}
	wide := true
	for _, a := range actions {
		if ps.ScopedGrants[resource]&a != a {
			wide = false
		}
	}
	if wide {
		return true
	}
	for b := range ps.ScopedBranchGrants {
		if all(b) {
			return true
		}
	}
	return false
}

// Offered reports whether a list offers a button that needs all the actions on a covered
// entry. While enforced it is Together. Off, each action counts on its own, at the working
// branch or any branch, as lists did before.
func Offered(s *authz.Scope, resource string, actions ...authz.Action) bool {
	if Enforced() {
		return Together(s, resource, actions...)
	}
	for _, a := range actions {
		if s.Perms.Can(resource, a) {
			continue
		}
		if s.Branch != nil {
			if !s.Perms.CanAt(resource, a, *s.Branch) {
				return false
			}
			continue
		}
		if _, ids := s.Perms.Branches(resource, a); len(ids) == 0 {
			return false
		}
	}
	return true
}

// Entry decides the action buttons of one saved entry from its own branch and type, the way the
// server decides the actions themselves. Off, every answer is the ordinary CanAt at that branch,
// as before. Err keeps the first database error.
type Entry struct {
	ctx    context.Context
	q      Querier
	ps     *authz.PermissionSet
	branch uuid.UUID
	typeID uuid.UUID
	Err    error
}

// ForEntry starts the decisions for an entry saved at branch with typeID.
func ForEntry(ctx context.Context, q Querier, ps *authz.PermissionSet, branch, typeID uuid.UUID) *Entry {
	return &Entry{ctx: ctx, q: q, ps: ps, branch: branch, typeID: typeID}
}

// Eligible is the package Eligible at the entry's branch and type: for approving it, and for
// making another entry from it that keeps its branch and type (a note, an order, an invoice, a
// goods receipt, a bill).
func (e *Entry) Eligible(resource string, a authz.Action) bool {
	ok, err := Eligible(e.ctx, e.q, e.ps, resource, a, e.branch, e.typeID)
	if err != nil && e.Err == nil {
		e.Err = err
	}
	return ok
}

// Edit decides correcting a draft. A draft that keeps its source's branch and type (linked) can
// only be saved where it is, so it must be eligible there. An unlinked draft may move to another
// branch or type, so a closed branch or an unmapped type does not stop its correction; it needs
// the edit right at the branch where it is saved, which the server checks first.
func (e *Entry) Edit(resource string, linked bool) bool {
	if linked {
		return e.Eligible(resource, authz.Edit)
	}
	return e.ps.CanAt(resource, authz.Edit, e.branch) && typeAllowed(e.ps, resource, authz.Edit, e.branch, "", e.typeID) == nil &&
		Can(e.ps, resource, authz.Edit, e.branch)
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
	if !ps.CanScopedType(resource, action, branch, typeID) {
		return false
	}
	for _, t := range mapped {
		if t == typeID {
			return true
		}
	}
	return false
}

// CheckReady refuses a business-specific entry at a branch with no mapping, when enforced.
// Journals, payments and payroll stay common entries and do not call this (G6a).
func CheckReady(ctx context.Context, q Querier, company, branch uuid.UUID, branchName string) error {
	if !Enforced() {
		return nil
	}
	if err := CommonOnlyAtHeadOffice(ctx, q, branch, branchName); err != nil {
		return err
	}
	var active bool
	err := q.QueryRow(ctx, `SELECT is_active FROM branches WHERE id = $1 AND company_id = $2`, branch, company).Scan(&active)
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
	return nil
}

// CommonOnlyAtHeadOffice refuses a business entry at a company's active Head Office that has no
// line of business mapped. Such an admin-only Head Office may stay unmapped (G2) and may post only
// journal vouchers, receipts, payments, contra and refund vouchers (COMMON-05 decision 5, Rajan
// 22 Dec 2026, "Sirf JV, RC, PY, CT, RF"); those are common entries that never come here. Check and
// CheckReady ask it only while OPERATIONAL_SCOPE is enforced, like the rest of the rule (F23: off
// restricts nothing until an administrator has reviewed mappings); it names what the Head Office
// may still post. A Head Office with a mapped line of business is an ordinary branch here.
func CommonOnlyAtHeadOffice(ctx context.Context, q Querier, branch uuid.UUID, branchName string) error {
	var unmapped bool
	err := q.QueryRow(ctx, `
		SELECT b.kind = 'head_office' AND b.is_active AND NOT EXISTS (
		         SELECT 1 FROM branch_business_types bbt
		           JOIN business_types t ON t.id = bbt.business_type_id AND t.deleted_at IS NULL
		          WHERE bbt.branch_id = b.id)
		  FROM branches b WHERE b.id = $1`, branch).Scan(&unmapped)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !unmapped) {
		return nil
	}
	if err != nil {
		return err
	}
	where := branchName
	if where == "" {
		where = "This branch"
	}
	return &Error{http.StatusUnprocessableEntity, "head_office_common_only", "branchId",
		where + " is the Head Office and has no line of business, so only journal vouchers, receipts, payments, contra and refund vouchers can be made there. An administrator maps a line of business to it in Group Business before other entries can be made there."}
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
	case authz.Import:
		return "import"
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
