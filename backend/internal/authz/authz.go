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
	ID          uuid.UUID  `json:"id"`
	Code        string     `json:"code"`
	Name        string     `json:"name"`
	LegalName   string     `json:"legalName"`
	Currency    string     `json:"currency"`
	GroupID     uuid.UUID  `json:"groupId"`
	Group       string     `json:"group"`
	Types       []TypePath `json:"types"`
	Branches    []Branch   `json:"branches"`    // the branches this user may work in
	AllBranches bool       `json:"allBranches"` // true when a company-wide grant applies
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
	// Own lists the screens the user may work on for their own records only: every role that
	// lets them see the screen grants it for own records, and no exception allows more.
	Own map[string]bool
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

// CanAt reports whether the action is allowed at a branch (company-wide grants count too).
func (p *PermissionSet) CanAt(resource string, a Action, branch uuid.UUID) bool {
	return p.Can(resource, a) || p.BranchGrants[branch][resource]&a == a
}

// CanScoped reports whether the action is allowed at a branch through a grant whose place is
// stated (company, group, branch or a user exception), ignoring rights that come only from a
// category, sub-category or type grant.
func (p *PermissionSet) CanScoped(resource string, a Action, branch uuid.UUID) bool {
	return p.ScopedGrants[resource]&a == a || p.ScopedBranchGrants[branch][resource]&a == a
}

// Branches returns where the action is allowed: all=true for the whole company,
// otherwise the list of branches (empty = nowhere). Used to set app.branch_ids for RLS.
func (p *PermissionSet) Branches(resource string, a Action) (all bool, ids []uuid.UUID) {
	if p.Can(resource, a) {
		return true, nil
	}
	for b, g := range p.BranchGrants {
		if g[resource]&a == a {
			ids = append(ids, b)
		}
	}
	return false, ids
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
	branchPerms := map[string]map[string][]string{}
	for b, g := range p.BranchGrants {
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
	scopedBranch := map[string]map[string][]string{}
	for b, g := range p.ScopedBranchGrants {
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
