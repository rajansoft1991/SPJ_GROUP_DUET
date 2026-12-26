// Package authz decides which companies and branches a user can open, and what they may do there.
package authz

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"github.com/google/uuid"

	"spjerp/internal/httpx"
)

// Action is a bitmask; one role permission grants one bit on one resource.
type Action uint32

const (
	View Action = 1 << iota
	Read
	Create
	Edit
	Delete
	Download
	Print
	Approve
	Import
)

var actionNames = []struct {
	a    Action
	name string
}{
	{View, "VIEW"}, {Read, "READ"}, {Create, "CREATE"}, {Edit, "EDIT"}, {Delete, "DELETE"},
	{Download, "DOWNLOAD"}, {Print, "PRINT"}, {Approve, "APPROVE"}, {Import, "IMPORT"},
}

func (a Action) Names() []string {
	out := []string{}
	for _, n := range actionNames {
		if a&n.a != 0 {
			out = append(out, n.name)
		}
	}
	return out
}

func ParseAction(s string) (Action, bool) {
	for _, n := range actionNames {
		if strings.EqualFold(n.name, s) {
			return n.a, true
		}
	}
	return 0, false
}

// ---- Organisation view of one company, as the user sees it ----

type Branch struct {
	ID   uuid.UUID `json:"id"`
	Code string    `json:"code"`
	Name string    `json:"name"`
	Kind string    `json:"kind"`
	// Types lists the types of business mapped to this branch (branch_business_types). Empty
	// means none is set up: the branch is not ready for business entries (G2, G3).
	Types []uuid.UUID `json:"types"`
	// Scoped is true when a grant names this branch, its company or its group: a place the
	// user may work that the grant itself states (G1). A branch reached only through a
	// category, sub-category or type grant is not scoped; it needs an access review before
	// operational views offer it for business entries.
	Scoped bool `json:"scoped"`
}

// TypePath is one of the company's types of business with its place in the tree.
type TypePath struct {
	CategoryID    uuid.UUID `json:"categoryId"`
	Category      string    `json:"category"`
	SubCategoryID uuid.UUID `json:"subCategoryId"`
	SubCategory   string    `json:"subCategory"`
	TypeID        uuid.UUID `json:"typeId"`
	Type          string    `json:"type"`
	Primary       bool      `json:"primary"`
}

// Grant explains where a role that applies to this company was granted.
type Grant struct {
	Role  string `json:"role"`
	Level string `json:"level"` // platform | group | category | subCategory | type | company | branch
	At    string `json:"at"`
}

type Company struct {
	ID        uuid.UUID `json:"id"`
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	LegalName string    `json:"legalName"`
	Currency  string    `json:"currency"`
	// FiscalYearStart is the month (1-12) the company's financial year starts in. Voucher lists
	// count their period presets (quarters, financial years) from it (COMMON-05).
	FiscalYearStart int        `json:"fiscalYearStart"`
	GroupID         uuid.UUID  `json:"groupId"`
	Group           string     `json:"group"`
	Types           []TypePath `json:"types"`
	Branches        []Branch   `json:"branches"`    // the branches this user may work in
	AllBranches     bool       `json:"allBranches"` // true when a company-wide grant applies
	// ScopedAll is true when a grant at the company or its group (or super admin) covers it:
	// company-wide access whose place the grant states. A category, sub-category or type grant
	// also gives AllBranches today, but not ScopedAll.
	ScopedAll bool    `json:"scopedAll"`
	Grants    []Grant `json:"grants"`
}

func (c *Company) hasBranch(id uuid.UUID) bool {
	for _, b := range c.Branches {
		if b.ID == id {
			return true
		}
	}
	return false
}

// ---- Permission set of one user in one company ----

type PermissionSet struct {
	UserID       uuid.UUID
	Company      Company
	Version      string
	SuperAdmin   bool
	GroupAdmin   bool // holds admin.company at the group itself: may open the group setup
	Modules      []string
	Grants       map[string]Action               // company-wide
	BranchGrants map[uuid.UUID]map[string]Action // limited to one branch
	// ScopedGrants and ScopedBranchGrants hold the same rights counting only grants whose place
	// is stated: at the company, its group, a branch, or a user exception in the company. Rights
	// that come only from a category, sub-category or type grant are left out. Operational views
	// and the operational scope check use these (see docs/OPERATIONAL_VIEWS.md).
	ScopedGrants       map[string]Action
	ScopedBranchGrants map[uuid.UUID]map[string]Action
	// Limits holds the approval limits in paise: by screen, then by where the role is granted
	// (uuid.Nil for the whole company). NoLimit means a grant there has none. A screen missing
	// from the map has no limit anywhere.
	Limits map[string]map[uuid.UUID]int64
	// ScopedLimits holds the same limits counting only grants whose place is stated, as
	// ScopedGrants does. Approvals checked under the operational scope rule use these.
	ScopedLimits map[string]map[uuid.UUID]int64
	// Own lists the screens the user works on for their own records only, at some place: a grant
	// there lets them see own records only and no company-wide grant or exception gives more.
	Own map[string]bool
	// OwnExcept lists, per screen in Own, the branches where another grant gives every record
	// (CR1): own-only holds everywhere else.
	OwnExcept map[string][]uuid.UUID
	// OwnExceptPairs lists exact branch:type exceptions, never a cross product.
	OwnExceptPairs map[string][]string
	// TypeGrants holds the rights of grants narrowed by type (F24 CR1): branch, then type of
	// business, then screen. Only typed work (TypedResources) is kept. They count at the branch
	// for that type alone, on top of the rights above, and are always scoped (their place is
	// stated).
	TypeGrants map[uuid.UUID]map[uuid.UUID]map[string]Action
	// TypeLimits holds the approval limits of those grants: screen, branch, type (paise; NoLimit).
	TypeLimits map[string]map[uuid.UUID]map[uuid.UUID]int64
}

// TypedResources is typed business work: the screens whose records carry a type of business
// (sales and purchase documents and the reports built from them). A grant narrowed by type
// answers only for these, and only for its types (F22: business work carries its type; untyped
// setup work needs a grant for all types).
var TypedResources = map[string]bool{
	"sales.quotation": true, "sales.order": true, "sales.invoice": true, "sales.credit_note": true,
	"purchase.order": true, "purchase.bill": true, "purchase.debit_note": true, "purchase.goods_receipt": true,
	"reports.sales": true, "reports.purchase": true, "reports.gst": true,
}

// OwnLabels names the document screens a role can grant for own records only.
var OwnLabels = map[string]string{
	"sales.quotation":     "quotations",
	"sales.order":         "sales orders",
	"sales.invoice":       "sales invoices",
	"sales.credit_note":   "credit notes",
	"purchase.order":      "purchase orders",
	"purchase.bill":       "purchase bills",
	"purchase.debit_note": "debit notes",
}

// OwnOnly reports whether the user sees only the records they created on a screen.
func (p *PermissionSet) OwnOnly(resource string) bool {
	return !p.SuperAdmin && p.Own[resource]
}

// NoLimit marks a grant to approve with no amount limit.
const NoLimit int64 = -1

// ApprovalLimit is the most the user may approve of a screen's documents at a branch, in paise;
// ok is false when there is no limit. It takes the highest limit among the grants that let them
// approve there.
func (p *PermissionSet) ApprovalLimit(resource string, branch uuid.UUID) (limit int64, ok bool) {
	return p.approvalLimit(p.Limits, resource, branch)
}

// ScopedApprovalLimit is ApprovalLimit counting only grants whose place is stated.
func (p *PermissionSet) ScopedApprovalLimit(resource string, branch uuid.UUID) (limit int64, ok bool) {
	return p.approvalLimit(p.ScopedLimits, resource, branch)
}

func (p *PermissionSet) approvalLimit(limits map[string]map[uuid.UUID]int64, resource string, branch uuid.UUID) (limit int64, ok bool) {
	if p.SuperAdmin {
		return 0, false
	}
	l, found := limits[resource]
	if !found {
		return 0, false
	}
	best, any := int64(0), false
	for _, where := range []uuid.UUID{uuid.Nil, branch} {
		v, has := l[where]
		if !has {
			continue
		}
		if v == NoLimit {
			return 0, false
		}
		if !any || v > best {
			best, any = v, true
		}
	}
	return best, any
}

// ApprovalLimitType is ApprovalLimit for a record of one type of business (F24 CR1): the limits
// of grants for every type at the branch and of grants narrowed to that type; the highest wins,
// as before. A grant narrowed to another type does not lift it. scoped counts only grants whose
// place is stated.
func (p *PermissionSet) ApprovalLimitType(resource string, branch, typ uuid.UUID, scoped bool) (limit int64, ok bool) {
	if p.SuperAdmin {
		return 0, false
	}
	base := p.Limits
	if scoped {
		base = p.ScopedLimits
	}
	// Limits and ScopedLimits hold only grants for every type (narrowed grants are in
	// TypeLimits), so an entry for the company or the branch means such a grant approves here.
	untyped := false
	if m, found := base[resource]; found {
		_, co := m[uuid.Nil]
		_, br := m[branch]
		untyped = co || br
	}
	best, any := int64(0), false
	if untyped {
		l, lok := p.approvalLimit(base, resource, branch)
		if !lok {
			return 0, false
		}
		best, any = l, true
	}
	if p.typedAt(resource, Approve, branch, typ) {
		v, has := p.TypeLimits[resource][branch][typ]
		if !has || v == NoLimit {
			return 0, false
		}
		if !any || v > best {
			best, any = v, true
		}
	}
	return best, any
}

// CheckLimitType refuses an approval of a record of one type above the user's limit for it.
// amount is in rupees ("12500.00").
func (p *PermissionSet) CheckLimitType(resource string, branch, typ uuid.UUID, amount string, scoped bool) error {
	limit, ok := p.ApprovalLimitType(resource, branch, typ, scoped)
	return limitProblem(resource, limit, ok, paiseOf(amount))
}

// LimitLabels names the documents that can carry an approval limit, as people say them.
var LimitLabels = map[string]string{
	"sales.quotation":     "quotations",
	"sales.order":         "sales orders",
	"sales.invoice":       "sales invoices",
	"sales.credit_note":   "credit notes",
	"purchase.order":      "purchase orders",
	"purchase.bill":       "purchase bills",
	"purchase.debit_note": "debit notes",
	"finance.payment":     "payments and receipts",
	"finance.journal":     "journal vouchers",
}

// CheckLimit refuses an approval above the user's limit for the screen at the branch. amount is
// in paise. The error is an httpx.Problem (403 approval_limit) naming both amounts.
func (p *PermissionSet) CheckLimit(resource string, branch uuid.UUID, amount int64) error {
	limit, ok := p.ApprovalLimit(resource, branch)
	return limitProblem(resource, limit, ok, amount)
}

// CheckScopedLimit is CheckLimit counting only grants whose place is stated.
func (p *PermissionSet) CheckScopedLimit(resource string, branch uuid.UUID, amount int64) error {
	limit, ok := p.ScopedApprovalLimit(resource, branch)
	return limitProblem(resource, limit, ok, amount)
}

func limitProblem(resource string, limit int64, ok bool, amount int64) error {
	if !ok || amount <= limit {
		return nil
	}
	what := LimitLabels[resource]
	if what == "" {
		what = "these documents"
	}
	return &httpx.Problem{Status: http.StatusForbidden, Code: "approval_limit", Message: fmt.Sprintf(
		"You can approve %s up to ₹%s. This one is ₹%s, so someone with a higher limit needs to approve it.",
		what, rupees(limit), rupees(amount))}
}

// rupees writes paise as rupees with Indian digit grouping: 1250000 is "12,500.00".
func rupees(paise int64) string {
	neg := paise < 0
	if neg {
		paise = -paise
	}
	whole, frac := paise/100, paise%100
	s := strconv.FormatInt(whole, 10)
	if len(s) > 3 {
		head, tail := s[:len(s)-3], s[len(s)-3:]
		var parts []string
		for len(head) > 2 {
			parts = append([]string{head[len(head)-2:]}, parts...)
			head = head[:len(head)-2]
		}
		if head != "" {
			parts = append([]string{head}, parts...)
		}
		s = strings.Join(parts, ",") + "," + tail
	}
	if neg {
		s = "-" + s
	}
	return fmt.Sprintf("%s.%02d", s, frac)
}

// Can reports whether the action is allowed company-wide.
func (p *PermissionSet) Can(resource string, a Action) bool {
	return p.Grants[resource]&a == a
}

// CanSeeSaved reports whether the caller may still read a document already saved at branch.
// A create replay returns that saved result only while present read or create scope covers it.
// A nil type means the document has no type of business. A zero branch is company-common.
func (p *PermissionSet) CanSeeSaved(resource string, branch uuid.UUID, typ *uuid.UUID) bool {
	if branch == uuid.Nil {
		return p.Can(resource, Read) || p.Can(resource, Create)
	}
	if typ != nil && *typ != uuid.Nil {
		return p.CanAtType(resource, Read, branch, *typ) || p.CanAtType(resource, Create, branch, *typ)
	}
	return p.CanAt(resource, Read, branch) || p.CanAt(resource, Create, branch)
}

// untypedAt reports whether a grant that covers every type allows the action at a branch.
func (p *PermissionSet) untypedAt(resource string, a Action, branch uuid.UUID) bool {
	return p.Can(resource, a) || p.BranchGrants[branch][resource]&a == a
}

// typedAt reports whether a grant narrowed to the type allows the action at the branch.
func (p *PermissionSet) typedAt(resource string, a Action, branch, typ uuid.UUID) bool {
	return p.TypeGrants[branch][typ][resource]&a == a
}

// anyTypeAt reports whether a grant narrowed by type allows the action at the branch for at
// least one of its types.
func (p *PermissionSet) anyTypeAt(resource string, a Action, branch uuid.UUID) bool {
	for _, g := range p.TypeGrants[branch] {
		if g[resource]&a == a {
			return true
		}
	}
	return false
}

// CanAt reports whether the action is allowed at a branch for some type of business there
// (company-wide grants count too). For typed work it says only that the user may work at the
// branch: the record's own type is checked with CanAtType, and lists are limited to the allowed
// types by row-level security (LimitTx).
func (p *PermissionSet) CanAt(resource string, a Action, branch uuid.UUID) bool {
	return p.untypedAt(resource, a, branch) || p.anyTypeAt(resource, a, branch)
}

// CanAtEveryType reports whether a grant for every type of business allows the action at the
// branch. A user who holds the action there only through grants narrowed by type must say which
// type each entry is for; nothing picks one for them (F22 CR1b).
func (p *PermissionSet) CanAtEveryType(resource string, a Action, branch uuid.UUID) bool {
	return p.untypedAt(resource, a, branch)
}

// CanAtType reports whether the action is allowed at a branch for a record of one type of
// business: a grant for every type there, or a grant narrowed to that type (F24 CR1).
func (p *PermissionSet) CanAtType(resource string, a Action, branch, typ uuid.UUID) bool {
	return p.untypedAt(resource, a, branch) || p.typedAt(resource, a, branch, typ)
}

// CanScoped reports whether the action is allowed at a branch through a grant whose place is
// stated (company, group, branch or a user exception), ignoring rights that come only from a
// category, sub-category or type grant. A grant narrowed by type states its place.
func (p *PermissionSet) CanScoped(resource string, a Action, branch uuid.UUID) bool {
	return p.ScopedGrants[resource]&a == a || p.ScopedBranchGrants[branch][resource]&a == a || p.anyTypeAt(resource, a, branch)
}

// CanScopedType is CanScoped for a record of one type of business.
func (p *PermissionSet) CanScopedType(resource string, a Action, branch, typ uuid.UUID) bool {
	return p.ScopedGrants[resource]&a == a || p.ScopedBranchGrants[branch][resource]&a == a || p.typedAt(resource, a, branch, typ)
}

// Branches returns where the action is allowed: all=true for the whole company,
// otherwise the list of branches (empty = nowhere). Used to set app.branch_ids for RLS.
func (p *PermissionSet) Branches(resource string, a Action) (all bool, ids []uuid.UUID) {
	if p.Can(resource, a) {
		return true, nil
	}
	seen := map[uuid.UUID]bool{}
	for b, g := range p.BranchGrants {
		if g[resource]&a == a {
			ids = append(ids, b)
			seen[b] = true
		}
	}
	for b := range p.TypeGrants {
		if !seen[b] && p.anyTypeAt(resource, a, b) {
			ids = append(ids, b)
		}
	}
	return false, ids
}

// TypeScope lists, for an action on a screen, the branches where the user holds it only through
// grants narrowed by type, and there the allowed (branch, type) pairs as "branch:type". Rows of
// those branches with another type are hidden by row-level security (LimitTx).
func (p *PermissionSet) TypeScope(resource string, a Action) (branches []uuid.UUID, pairs []string) {
	if !TypedResources[resource] {
		return nil, nil
	}
	for b, byType := range p.TypeGrants {
		if p.untypedAt(resource, a, b) {
			continue
		}
		var ok []string
		for t, g := range byType {
			if g[resource]&a == a {
				ok = append(ok, b.String()+":"+t.String())
			}
		}
		if len(ok) > 0 {
			branches = append(branches, b)
			pairs = append(pairs, ok...)
		}
	}
	sort.Slice(branches, func(i, j int) bool { return branches[i].String() < branches[j].String() })
	sort.Strings(pairs)
	return branches, pairs
}

// OperationalScope reports the server's operational scope mode for the web app ("enforce" or
// "off"), so screens can say which rule applies. main sets it from OPERATIONAL_SCOPE; authz
// cannot import opscope, which builds on it.
var OperationalScope = func() string { return "off" }

// View is the JSON returned to the web app.
func (p *PermissionSet) View() map[string]any {
	perms := map[string][]string{}
	for r, a := range p.Grants {
		perms[r] = a.Names()
	}
	// Branch rights for the screens, with rights narrowed by type merged in per branch (the
	// server still checks each record's type); branchTypePermissions gives them per type.
	merged := map[uuid.UUID]map[string]Action{}
	for b, g := range p.BranchGrants {
		merged[b] = map[string]Action{}
		for r, a := range g {
			merged[b][r] |= a
		}
	}
	typePerms := map[string]map[string]map[string][]string{}
	for b, byType := range p.TypeGrants {
		if merged[b] == nil {
			merged[b] = map[string]Action{}
		}
		typePerms[b.String()] = map[string]map[string][]string{}
		for t, g := range byType {
			m := map[string][]string{}
			for r, a := range g {
				merged[b][r] |= a
				m[r] = a.Names()
			}
			typePerms[b.String()][t.String()] = m
		}
	}
	branchPerms := map[string]map[string][]string{}
	for b, g := range merged {
		m := map[string][]string{}
		for r, a := range g {
			m[r] = a.Names()
		}
		branchPerms[b.String()] = m
	}
	scoped := map[string][]string{}
	for r, a := range p.ScopedGrants {
		scoped[r] = a.Names()
	}
	scopedMerged := map[uuid.UUID]map[string]Action{}
	for b, g := range p.ScopedBranchGrants {
		scopedMerged[b] = map[string]Action{}
		for r, a := range g {
			scopedMerged[b][r] |= a
		}
	}
	for b, byType := range p.TypeGrants {
		if scopedMerged[b] == nil {
			scopedMerged[b] = map[string]Action{}
		}
		for _, g := range byType {
			for r, a := range g {
				scopedMerged[b][r] |= a
			}
		}
	}
	scopedBranch := map[string]map[string][]string{}
	for b, g := range scopedMerged {
		m := map[string][]string{}
		for r, a := range g {
			m[r] = a.Names()
		}
		scopedBranch[b.String()] = m
	}
	return map[string]any{
		"operationalScope":        OperationalScope(),
		"scopedPermissions":       scoped,
		"scopedBranchPermissions": scopedBranch,
		"company":                 p.Company,
		"version":                 p.Version,
		"superAdmin":              p.SuperAdmin,
		"groupAdmin":              p.GroupAdmin,
		"modules":                 p.Modules,
		"permissions":             perms,
		"branchPermissions":       branchPerms,
		"branchTypePermissions":   typePerms,
		"ownOnly":                 p.ownList(),
	}
}

// ownList is the screens seen for own records only, sorted.
func (p *PermissionSet) ownList() []string {
	out := []string{}
	for r := range p.Own {
		if p.OwnOnly(r) {
			out = append(out, r)
		}
	}
	sort.Strings(out)
	return out
}

// CheckLimitText is CheckLimit for an amount written in rupees ("12500.00"), as documents keep it.
func (p *PermissionSet) CheckLimitText(resource string, branch uuid.UUID, amount string) error {
	return p.CheckLimit(resource, branch, paiseOf(amount))
}

// CheckScopedLimitText is CheckScopedLimit for an amount written in rupees.
func (p *PermissionSet) CheckScopedLimitText(resource string, branch uuid.UUID, amount string) error {
	return p.CheckScopedLimit(resource, branch, paiseOf(amount))
}

// paiseOf reads rupees with up to two decimals as paise; anything unreadable is 0.
func paiseOf(s string) int64 {
	s = strings.TrimSpace(s)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	whole, frac, _ := strings.Cut(s, ".")
	frac = (frac + "00")[:2]
	w, err1 := strconv.ParseInt(whole, 10, 64)
	f, err2 := strconv.ParseInt(frac, 10, 64)
	if err1 != nil || err2 != nil {
		return 0
	}
	v := w*100 + f
	if neg {
		v = -v
	}
	return v
}
