package authz

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"spjerp/internal/auth"
)

var ErrNoAccess = errors.New("no access to this company")

// Engine loads and caches permission sets. A cache key includes the user's perm_version
// and a global epoch, so any grant or role change is picked up on the next request.
type Engine struct {
	pool  *pgxpool.Pool
	epoch atomic.Int64
	mu    sync.RWMutex
	cache map[string]cached
}

type cached struct {
	ps  *PermissionSet
	exp time.Time
}

// cacheTTL bounds how long a cached set can outlive a change that no perm_version bump covers on
// another server (an org or module change there). Expiry changes AuthorityKey on the first request.
// BumpEpoch clears only this server's cache, so this is the cross-server limit: the owner's rule
// is at most 60 seconds (B05 F26, docs/F26_REVOCATION.md).
const cacheTTL = 30 * time.Second

func NewEngine(pool *pgxpool.Pool) *Engine {
	e := &Engine{pool: pool, cache: map[string]cached{}}
	e.epoch.Store(time.Now().Unix())
	return e
}

// BumpEpoch invalidates every cached permission set (role edits, module list changes, ...).
func (e *Engine) BumpEpoch() { e.epoch.Add(1) }

type assignment struct {
	role                                                   string
	group, category, subCategory, bizType, company, branch *uuid.UUID
	types                                                  []uuid.UUID // the types narrowing a company or branch grant (F24)
}

// accessScope is the ACCESS_SCOPE mode (B05 F24): when on, only grants whose place is stated
// count; a grant at a category, sub-category or type of business alone opens no company and
// gives no rights (G1). main sets it at start-up; off keeps today's reach.
var accessScope atomic.Bool

// SetAccessScope turns the ACCESS_SCOPE rule on or off.
func SetAccessScope(enforce bool) { accessScope.Store(enforce) }

// AccessScopeEnforced reports whether only grants whose place is stated count.
func AccessScopeEnforced() bool { return accessScope.Load() }

// narrowedHit reports whether a branch mapped to mapped is reached by a grant narrowed to want,
// counting only types the company still has (company).
func narrowedHit(want, mapped []uuid.UUID, company []TypePath) bool {
	for _, w := range want {
		has := false
		for _, t := range company {
			if t.TypeID == w {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		for _, m := range mapped {
			if m == w {
				return true
			}
		}
	}
	return false
}

// Companies lists the companies the user can open, with their types, allowed branches and the grants that apply.
func (e *Engine) Companies(ctx context.Context, p *auth.Principal) ([]Company, error) {
	rows, err := e.pool.Query(ctx,
		`SELECT r.name, ra.group_id, ra.category_id, ra.sub_category_id, ra.business_type_id, ra.company_id, ra.branch_id,
		        ARRAY(SELECT rat.business_type_id FROM role_assignment_types rat WHERE rat.assignment_id = ra.id)
		   FROM role_assignments ra JOIN roles r ON r.id = ra.role_id
		  WHERE ra.user_id = $1 AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')`, p.UserID)
	if err != nil {
		return nil, err
	}
	assignments, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (assignment, error) {
		var a assignment
		err := r.Scan(&a.role, &a.group, &a.category, &a.subCategory, &a.bizType, &a.company, &a.branch, &a.types)
		return a, err
	})
	if err != nil {
		return nil, err
	}
	if len(assignments) == 0 && !p.SuperAdmin {
		return []Company{}, nil
	}

	// All active companies with their group.
	rows, err = e.pool.Query(ctx,
		`SELECT c.id, c.code, c.short_name, c.legal_name, c.base_currency, g.id, g.name
		   FROM companies c JOIN company_groups g ON g.id = c.group_id
		  WHERE c.status = 'active' AND g.status = 'active'
		  ORDER BY g.name, c.short_name`)
	if err != nil {
		return nil, err
	}
	all, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (Company, error) {
		var c Company
		err := r.Scan(&c.ID, &c.Code, &c.Name, &c.LegalName, &c.Currency, &c.GroupID, &c.Group)
		c.Types, c.Branches, c.Grants = []TypePath{}, []Branch{}, []Grant{}
		return c, err
	})
	if err != nil {
		return nil, err
	}
	byID := make(map[uuid.UUID]*Company, len(all))
	for i := range all {
		byID[all[i].ID] = &all[i]
	}

	// Each company's types of business, with their sub-category and category.
	rows, err = e.pool.Query(ctx,
		`SELECT cbt.company_id, k.id, k.name, s.id, s.name, t.id, t.name, cbt.is_primary
		   FROM company_business_types cbt
		   JOIN business_types t          ON t.id = cbt.business_type_id
		   JOIN business_sub_categories s ON s.id = t.sub_category_id
		   JOIN business_categories k     ON k.id = s.category_id
		  ORDER BY cbt.is_primary DESC, k.sort_order, s.sort_order, t.sort_order`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var cid uuid.UUID
		var tp TypePath
		if err := rows.Scan(&cid, &tp.CategoryID, &tp.Category, &tp.SubCategoryID, &tp.SubCategory, &tp.TypeID, &tp.Type, &tp.Primary); err != nil {
			rows.Close()
			return nil, err
		}
		if c := byID[cid]; c != nil {
			c.Types = append(c.Types, tp)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Active branches, head office first.
	branches := map[uuid.UUID][]Branch{}
	branchCompany := map[uuid.UUID]uuid.UUID{}
	rows, err = e.pool.Query(ctx,
		`SELECT id, company_id, code, name, kind FROM branches
		  WHERE is_active ORDER BY (kind = 'head_office') DESC, name`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var b Branch
		var cid uuid.UUID
		if err := rows.Scan(&b.ID, &cid, &b.Code, &b.Name, &b.Kind); err != nil {
			rows.Close()
			return nil, err
		}
		b.Types = []uuid.UUID{}
		branches[cid] = append(branches[cid], b)
		branchCompany[b.ID] = cid
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The types of business mapped to each branch. Only types the company still has, and that
	// are not in the recycle bin, count.
	mapped := map[uuid.UUID][]uuid.UUID{}
	rows, err = e.pool.Query(ctx,
		`SELECT bbt.branch_id, bbt.business_type_id
		   FROM branch_business_types bbt
		   JOIN business_types t ON t.id = bbt.business_type_id AND t.deleted_at IS NULL
		  ORDER BY t.sort_order, t.name`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var bid, tid uuid.UUID
		if err := rows.Scan(&bid, &tid); err != nil {
			rows.Close()
			return nil, err
		}
		mapped[bid] = append(mapped[bid], tid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for cid, list := range branches {
		for i := range list {
			if t := mapped[list[i].ID]; t != nil {
				list[i].Types = t
			}
		}
		branches[cid] = list
	}

	out := []Company{}
	for i := range all {
		c := &all[i]
		wide := p.SuperAdmin
		scopedAll := p.SuperAdmin
		allowed := map[uuid.UUID]bool{}
		for _, a := range assignments {
			if len(a.types) > 0 {
				// A company or branch grant narrowed by type reaches only the branches of its place
				// mapped to one of its types (F24). It never opens the whole company.
				inCompany := (a.company != nil && *a.company == c.ID) || (a.branch != nil && branchCompany[*a.branch] == c.ID)
				if !inCompany {
					continue
				}
				for _, b := range branches[c.ID] {
					if (a.branch == nil || b.ID == *a.branch) && narrowedHit(a.types, b.Types, c.Types) {
						allowed[b.ID] = true
						c.Grants = append(c.Grants, Grant{Role: a.role, Level: "branch", At: b.Name})
					}
				}
				continue
			}
			g, ok := matchWide(a, c)
			if ok && AccessScopeEnforced() && g.Level != "group" && g.Level != "company" {
				ok = false // ACCESS_SCOPE=enforce: a category, sub-category or type grant gives nothing (G1)
			}
			if ok {
				wide = true
				// A group or company grant states the place; a category, sub-category or type
				// grant does not (G1), so it opens the company without scoping it.
				if g.Level == "group" || g.Level == "company" {
					scopedAll = true
				}
				c.Grants = append(c.Grants, g)
			} else if a.branch != nil && branchCompany[*a.branch] == c.ID {
				allowed[*a.branch] = true
				for _, b := range branches[c.ID] {
					if b.ID == *a.branch {
						c.Grants = append(c.Grants, Grant{Role: a.role, Level: "branch", At: b.Name})
					}
				}
			}
		}
		if p.SuperAdmin && len(c.Grants) == 0 {
			c.Grants = append(c.Grants, Grant{Role: "Super Admin", Level: "platform", At: "All companies"})
		}
		c.ScopedAll = scopedAll
		switch {
		case wide:
			c.AllBranches = true
			for _, b := range branches[c.ID] {
				b.Scoped = scopedAll || allowed[b.ID]
				c.Branches = append(c.Branches, b)
			}
		case len(allowed) > 0:
			for _, b := range branches[c.ID] {
				if allowed[b.ID] {
					b.Scoped = true
					c.Branches = append(c.Branches, b)
				}
			}
		default:
			continue
		}
		out = append(out, *c)
	}
	return out, nil
}

// matchWide reports whether a grant at group, category, sub-category, type or company level covers c.
func matchWide(a assignment, c *Company) (Grant, bool) {
	switch {
	case a.group != nil && *a.group == c.GroupID:
		return Grant{Role: a.role, Level: "group", At: c.Group}, true
	case a.company != nil && *a.company == c.ID:
		return Grant{Role: a.role, Level: "company", At: c.Name}, true
	}
	for _, t := range c.Types {
		switch {
		case a.category != nil && *a.category == t.CategoryID:
			return Grant{Role: a.role, Level: "category", At: t.Category}, true
		case a.subCategory != nil && *a.subCategory == t.SubCategoryID:
			return Grant{Role: a.role, Level: "subCategory", At: t.SubCategory}, true
		case a.bizType != nil && *a.bizType == t.TypeID:
			return Grant{Role: a.role, Level: "type", At: t.Type}, true
		}
	}
	return Grant{}, false
}

// Load returns the user's permission set in a company, from cache when possible.
func (e *Engine) Load(ctx context.Context, p *auth.Principal, companyID uuid.UUID) (*PermissionSet, error) {
	version := fmt.Sprintf("%d.%d", p.PermVersion, e.epoch.Load())
	key := fmt.Sprintf("%s:%s:%s:%t", p.UserID, companyID, version, p.SuperAdmin) + ":" + p.AuthorityKey

	e.mu.RLock()
	c, ok := e.cache[key]
	e.mu.RUnlock()
	if ok && time.Now().Before(c.exp) {
		return c.ps, nil
	}

	ps, err := e.load(ctx, p, companyID, version)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	if len(e.cache) > 50000 {
		e.cache = map[string]cached{}
	}
	e.cache[key] = cached{ps: ps, exp: time.Now().Add(cacheTTL)}
	e.mu.Unlock()
	return ps, nil
}

func (e *Engine) load(ctx context.Context, p *auth.Principal, companyID uuid.UUID, version string) (*PermissionSet, error) {
	companies, err := e.Companies(ctx, p)
	if err != nil {
		return nil, err
	}
	var company *Company
	for i := range companies {
		if companies[i].ID == companyID {
			company = &companies[i]
			break
		}
	}
	if company == nil {
		return nil, ErrNoAccess
	}

	ps := &PermissionSet{
		UserID: p.UserID, Company: *company, Version: version, SuperAdmin: p.SuperAdmin,
		Grants: map[string]Action{}, BranchGrants: map[uuid.UUID]map[string]Action{},
	}

	rows, err := e.pool.Query(ctx,
		`SELECT m.code FROM company_enabled_modules em JOIN modules m ON m.id = em.module_id
		  WHERE em.company_id = $1 ORDER BY m.sort_order`, companyID)
	if err != nil {
		return nil, err
	}
	if ps.Modules, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
		return nil, err
	}

	ps.GroupAdmin = p.SuperAdmin
	if !p.SuperAdmin {
		if err := e.pool.QueryRow(ctx, groupAdminSQL, p.UserID, companyID).Scan(&ps.GroupAdmin); err != nil {
			return nil, err
		}
	}

	if p.SuperAdmin {
		rows, err = e.pool.Query(ctx, superAdminSQL, companyID)
	} else if AccessScopeEnforced() {
		rows, err = e.pool.Query(ctx, scopedSQL, p.UserID, companyID, !AccessScopeEnforced()) // only grants whose place is stated
	} else {
		rows, err = e.pool.Query(ctx, effectiveSQL, p.UserID, companyID, !AccessScopeEnforced())
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			resource string
			branch   *uuid.UUID
			mask     int64
		)
		if err := rows.Scan(&resource, &branch, &mask); err != nil {
			return nil, err
		}
		if branch == nil {
			ps.Grants[resource] |= Action(mask)
			continue
		}
		if ps.BranchGrants[*branch] == nil {
			ps.BranchGrants[*branch] = map[string]Action{}
		}
		ps.BranchGrants[*branch][resource] |= Action(mask)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()

	// The same rights, counting only grants whose place is stated (G1). A super admin's rights
	// are all scoped.
	ps.ScopedGrants, ps.ScopedBranchGrants = map[string]Action{}, map[uuid.UUID]map[string]Action{}
	if p.SuperAdmin {
		for r, a := range ps.Grants {
			ps.ScopedGrants[r] = a
		}
	} else {
		srows, err := e.pool.Query(ctx, scopedSQL, p.UserID, companyID, !AccessScopeEnforced())
		if err != nil {
			return nil, err
		}
		for srows.Next() {
			var (
				resource string
				branch   *uuid.UUID
				mask     int64
			)
			if err := srows.Scan(&resource, &branch, &mask); err != nil {
				srows.Close()
				return nil, err
			}
			if branch == nil {
				ps.ScopedGrants[resource] |= Action(mask)
				continue
			}
			if ps.ScopedBranchGrants[*branch] == nil {
				ps.ScopedBranchGrants[*branch] = map[string]Action{}
			}
			ps.ScopedBranchGrants[*branch][resource] |= Action(mask)
		}
		srows.Close()
		if err := srows.Err(); err != nil {
			return nil, err
		}
	}
	if !p.SuperAdmin {
		lq, oq := limitsSQL, ownSQL
		if AccessScopeEnforced() {
			lq, oq = scopedLimitsSQL, scopedOwnSQL
		}
		if ps.Limits, err = e.limits(ctx, lq, p.UserID, companyID); err != nil {
			return nil, err
		}
		if ps.ScopedLimits, err = e.limits(ctx, scopedLimitsSQL, p.UserID, companyID); err != nil {
			return nil, err
		}
		if ps.Own, ps.OwnExcept, err = e.own(ctx, oq, p.UserID, companyID); err != nil {
			return nil, err
		}
		if err := e.typed(ctx, ps, p.UserID, companyID); err != nil {
			return nil, err
		}
	}
	return ps, nil
}

// typed reads the rights and approval limits of grants narrowed by type (F24 CR1), per branch
// and type. Only typed work keeps them: a grant narrowed to a type of business gives nothing on
// untyped setup work (masters, administration, stock, finance, HR), which needs a grant for all
// types (F22: fail closed).
func (e *Engine) typed(ctx context.Context, ps *PermissionSet, user, company uuid.UUID) error {
	ps.TypeGrants = map[uuid.UUID]map[uuid.UUID]map[string]Action{}
	rows, err := e.pool.Query(ctx, typedSQL, user, company)
	if err != nil {
		return err
	}
	for rows.Next() {
		var res string
		var branch, typ uuid.UUID
		var mask int64
		if err := rows.Scan(&res, &branch, &typ, &mask); err != nil {
			rows.Close()
			return err
		}
		if !TypedResources[res] {
			continue
		}
		if ps.TypeGrants[branch] == nil {
			ps.TypeGrants[branch] = map[uuid.UUID]map[string]Action{}
		}
		if ps.TypeGrants[branch][typ] == nil {
			ps.TypeGrants[branch][typ] = map[string]Action{}
		}
		ps.TypeGrants[branch][typ][res] |= Action(mask)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	ps.TypeLimits = map[string]map[uuid.UUID]map[uuid.UUID]int64{}
	rows, err = e.pool.Query(ctx, typedLimitsSQL, user, company)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var res string
		var branch, typ uuid.UUID
		var limit *int64
		if err := rows.Scan(&res, &branch, &typ, &limit); err != nil {
			return err
		}
		if !TypedResources[res] {
			continue
		}
		if ps.TypeLimits[res] == nil {
			ps.TypeLimits[res] = map[uuid.UUID]map[uuid.UUID]int64{}
		}
		if ps.TypeLimits[res][branch] == nil {
			ps.TypeLimits[res][branch] = map[uuid.UUID]int64{}
		}
		v := NoLimit
		if limit != nil {
			v = *limit
		}
		ps.TypeLimits[res][branch][typ] = v
	}
	return rows.Err()
}

// limits reads the approval limits of the user's grants to approve: per screen and per place
// granted, the highest limit, or NoLimit when a role there has none. An allow exception to
// approve has no limit. query is limitsSQL, or scopedLimitsSQL to count only grants whose place
// is stated.
func (e *Engine) limits(ctx context.Context, query string, user, company uuid.UUID) (map[string]map[uuid.UUID]int64, error) {
	rows, err := e.pool.Query(ctx, query, user, company, !AccessScopeEnforced())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]map[uuid.UUID]int64{}
	for rows.Next() {
		var res string
		var branch *uuid.UUID
		var limit *int64
		if err := rows.Scan(&res, &branch, &limit); err != nil {
			return nil, err
		}
		where := uuid.Nil
		if branch != nil {
			where = *branch
		}
		if out[res] == nil {
			out[res] = map[uuid.UUID]int64{}
		}
		prev, seen := out[res][where]
		switch {
		case limit == nil || prev == NoLimit:
			out[res][where] = NoLimit
		case !seen || *limit > prev:
			out[res][where] = *limit
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Screens where nothing is limited need no entry.
	for res, m := range out {
		limited := false
		for _, v := range m {
			if v != NoLimit {
				limited = true
			}
		}
		if !limited {
			delete(out, res)
		}
	}
	return out, nil
}

// own works out, per screen, whether the user works on their own records only, and where not
// (CR1). Each row is a place a grant covers (NULL = the whole company) and whether every role
// granting View there is for own records. Own records apply when some place is own-only and no
// company-wide grant gives every record; except lists the branches where another grant there
// gives every record. Before CR1 one grant for every record anywhere lifted own-only everywhere,
// and the reverse could not be expressed.
func (e *Engine) own(ctx context.Context, query string, user, company uuid.UUID) (map[string]bool, map[string][]uuid.UUID, error) {
	rows, err := e.pool.Query(ctx, query, user, company, !AccessScopeEnforced())
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	type place struct {
		companyAll *bool
		branchAll  map[uuid.UUID]bool // branch -> every grant there is own-only
	}
	by := map[string]*place{}
	for rows.Next() {
		var code string
		var branch *uuid.UUID
		var allOwn bool
		if err := rows.Scan(&code, &branch, &allOwn); err != nil {
			return nil, nil, err
		}
		if _, ok := OwnLabels[code]; !ok {
			continue
		}
		pl := by[code]
		if pl == nil {
			pl = &place{branchAll: map[uuid.UUID]bool{}}
			by[code] = pl
		}
		if branch == nil {
			v := allOwn
			if pl.companyAll != nil {
				v = v && *pl.companyAll
			}
			pl.companyAll = &v
			continue
		}
		if prev, seen := pl.branchAll[*branch]; seen {
			allOwn = allOwn && prev
		}
		pl.branchAll[*branch] = allOwn
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	own, except := map[string]bool{}, map[string][]uuid.UUID{}
	for code, pl := range by {
		if pl.companyAll != nil && !*pl.companyAll {
			continue // a company-wide grant gives every record
		}
		anyOwn := pl.companyAll != nil
		var ex []uuid.UUID
		for b, allOwn := range pl.branchAll {
			if allOwn {
				anyOwn = true
			} else {
				ex = append(ex, b)
			}
		}
		if !anyOwn {
			continue
		}
		own[code] = true
		sort.Slice(ex, func(i, j int) bool { return ex[i].String() < ex[j].String() })
		except[code] = ex
	}
	return own, except, nil
}

// A role granted at the company's group that can view company settings makes a group administrator.
const groupAdminSQL = `
SELECT EXISTS (
  SELECT 1
  FROM role_assignments ra
  JOIN role_permissions rp ON rp.role_id = ra.role_id
  JOIN resources r         ON r.id = rp.resource_id AND r.code = 'admin.company'
  JOIN actions a           ON a.id = rp.action_id AND a.code = 'VIEW'
  WHERE ra.user_id = $1
    AND ra.group_id = (SELECT c.group_id FROM companies c WHERE c.id = $2)
    AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity'))`

// Super Admin: every supported action on every resource of the company's enabled modules.
const superAdminSQL = `
SELECT r.code, NULL::uuid, bit_or(a.bit)
FROM resource_actions ra
JOIN resources r ON r.id = ra.resource_id
JOIN actions a   ON a.id = ra.action_id
JOIN company_enabled_modules em ON em.company_id = $1 AND em.module_id = r.module_id
GROUP BY r.code`

// grantsCTE picks the user's ($1) role assignments that apply to the company ($2): at the
// company, one of its branches, its group, or a category, sub-category or type on its path.
const grantsCTE = `
WITH paths AS (
  SELECT s.category_id, t.sub_category_id, t.id AS business_type_id
  FROM company_business_types cbt
  JOIN business_types t          ON t.id = cbt.business_type_id
  JOIN business_sub_categories s ON s.id = t.sub_category_id
  WHERE cbt.company_id = $2
),
grants AS (
  SELECT DISTINCT ra.role_id, ra.branch_id
  FROM role_assignments ra
  WHERE ra.user_id = $1
    AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
    AND NOT EXISTS (SELECT 1 FROM role_assignment_types rat WHERE rat.assignment_id = ra.id)
    AND (   ra.company_id = $2
         OR ra.branch_id IN (SELECT b.id FROM branches b WHERE b.company_id = $2 AND b.is_active)
         OR ra.group_id  = (SELECT c.group_id FROM companies c WHERE c.id = $2)
         OR EXISTS (SELECT 1 FROM paths p
                    WHERE ra.category_id      = p.category_id
                       OR ra.sub_category_id  = p.sub_category_id
                       OR ra.business_type_id = p.business_type_id))
)`

// Effective permissions: roles granted on any of the company's paths up the tree,
// plus allow overrides, limited to enabled modules, minus deny overrides.
const effectiveSQL = grantsCTE + effectiveTail

// scopedGrantsCTE is grantsCTE without the category, sub-category and type paths: only grants
// whose place is stated (the company, one of its branches, or its group).
const scopedGrantsCTE = `
WITH grants AS (
  SELECT DISTINCT ra.role_id, ra.branch_id
  FROM role_assignments ra
  WHERE ra.user_id = $1
    AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
    AND NOT EXISTS (SELECT 1 FROM role_assignment_types rat WHERE rat.assignment_id = ra.id)
    AND (   ra.company_id = $2
         OR ra.branch_id IN (SELECT b.id FROM branches b WHERE b.company_id = $2 AND b.is_active)
         OR ra.group_id  = (SELECT c.group_id FROM companies c WHERE c.id = $2))
)`

// tgrantsCTE is the company and branch grants narrowed by type (F24, CR1): each reaches the
// active branches of its place mapped to one of its types, as (role, branch, type), counting only
// types the company still has and that are not in the recycle bin. The type stays with the
// right: a grant narrowed to one type never answers for another type at the same branch, and
// "All" never stands for a missing type.
const tgrantsCTE = `
tgrants AS (
  SELECT DISTINCT ra.role_id, b.id AS branch_id, rat.business_type_id AS type_id
  FROM role_assignments ra
  JOIN role_assignment_types rat  ON rat.assignment_id = ra.id
  JOIN company_business_types cbt ON cbt.company_id = $2 AND cbt.business_type_id = rat.business_type_id
  JOIN business_types t           ON t.id = rat.business_type_id AND t.deleted_at IS NULL
  JOIN branch_business_types bbt  ON bbt.business_type_id = rat.business_type_id
  JOIN branches b                 ON b.id = bbt.branch_id AND b.company_id = $2 AND b.is_active
  WHERE ra.user_id = $1
    AND current_date BETWEEN ra.valid_from AND COALESCE(ra.valid_to, 'infinity')
    AND (ra.company_id = $2 OR ra.branch_id = b.id)
)`

// typedSQL: the rights of narrowed grants per branch and type, limited to enabled modules, minus
// deny exceptions. Only typed work (TypedResources) keeps them; see Engine.load.
const typedSQL = `WITH ` + tgrantsCTE + `
SELECT r.code, g.branch_id, g.type_id, bit_or(a.bit)
FROM tgrants g
JOIN role_permissions rp ON rp.role_id = g.role_id
JOIN actions a           ON a.id = rp.action_id
JOIN resources r         ON r.id = rp.resource_id
JOIN company_enabled_modules em ON em.company_id = $2 AND em.module_id = r.module_id
WHERE NOT EXISTS (
  SELECT 1 FROM user_permission_overrides d JOIN actions da ON da.id = d.action_id
  WHERE d.user_id = $1 AND d.company_id = $2 AND d.effect = 'deny'
    AND d.resource_id = rp.resource_id AND da.bit = a.bit
    AND (d.expires_at IS NULL OR d.expires_at > now()))
GROUP BY r.code, g.branch_id, g.type_id`

// typedLimitsSQL: approval limits of narrowed grants per screen, branch and type.
const typedLimitsSQL = `WITH ` + tgrantsCTE + `
SELECT r.code, g.branch_id, g.type_id,
       CASE WHEN bool_or(l.role_id IS NULL) THEN NULL ELSE max((l.max_amount * 100)::bigint) END
FROM tgrants g
JOIN role_permissions rp ON rp.role_id = g.role_id
JOIN actions a           ON a.id = rp.action_id AND a.code = 'APPROVE'
JOIN resources r         ON r.id = rp.resource_id
LEFT JOIN role_approval_limits l ON l.role_id = g.role_id AND l.resource_id = rp.resource_id
GROUP BY r.code, g.branch_id, g.type_id`

// Scoped permissions: effectiveSQL counting only grants whose place is stated. Exceptions
// (allow and deny) apply exactly as in effectiveSQL.
const scopedSQL = scopedGrantsCTE + effectiveTail

// $3 permits legacy company-wide allows only in compatibility mode.
// In enforce mode these lack a branch and ceiling. Denies apply in both modes.
const effectiveTail = `,
role_bits AS (
  SELECT g.branch_id, rp.resource_id, a.bit
  FROM grants g
  JOIN role_permissions rp ON rp.role_id = g.role_id
  JOIN actions a           ON a.id = rp.action_id
),
overrides AS (
  SELECT o.resource_id, a.bit, o.effect
  FROM user_permission_overrides o
  JOIN actions a ON a.id = o.action_id
  WHERE o.user_id = $1 AND o.company_id = $2
    AND (o.expires_at IS NULL OR o.expires_at > now())
)
SELECT r.code, x.branch_id, bit_or(x.bit)
FROM (
  SELECT branch_id, resource_id, bit FROM role_bits
  UNION
  SELECT NULL, resource_id, bit FROM overrides WHERE effect = 'allow' AND $3::boolean
) x
JOIN resources r ON r.id = x.resource_id
JOIN company_enabled_modules em ON em.company_id = $2 AND em.module_id = r.module_id
WHERE NOT EXISTS (
  SELECT 1 FROM overrides d
  WHERE d.effect = 'deny' AND d.resource_id = x.resource_id AND d.bit = x.bit)
GROUP BY r.code, x.branch_id`

// Own records per screen and place (CR1): for each place a grant covers (NULL = the whole
// company), whether every role granting View there does so for own records only. Narrowed grants
// count at the branches they reach. A screen with an allow exception to view is left out: the
// exception lets the user see every record.
const ownSQL = grantsCTE + `,` + tgrantsCTE + ownTail

// The same, counting only grants whose place is stated (ACCESS_SCOPE=enforce).
const scopedOwnSQL = scopedGrantsCTE + `,` + tgrantsCTE + ownTail

const ownTail = `
SELECT r.code, x.branch_id, bool_and(rp.scope = 'own')
FROM (SELECT role_id, branch_id FROM grants UNION SELECT role_id, branch_id FROM tgrants) x
JOIN role_permissions rp ON rp.role_id = x.role_id
JOIN actions a           ON a.id = rp.action_id AND a.code = 'VIEW'
JOIN resources r         ON r.id = rp.resource_id
WHERE NOT EXISTS (
  SELECT 1 FROM user_permission_overrides o JOIN actions oa ON oa.id = o.action_id AND oa.code = 'VIEW'
  WHERE o.user_id = $1 AND o.company_id = $2 AND o.resource_id = r.id AND o.effect = 'allow' AND $3::boolean
    AND (o.expires_at IS NULL OR o.expires_at > now()))
GROUP BY r.code, x.branch_id`

// Approval limits per screen and place granted: NULL when a role granting Approve there has no
// limit for the screen, otherwise the highest limit in paise. An allow exception to approve
// counts as no limit, company-wide; a deny exception removes the right, so it needs no row.
const limitsSQL = grantsCTE + limitsTail

// Approval limits counting only grants whose place is stated (scopedGrantsCTE). While the
// operational scope rule is enforced, approving a covered entry uses these, so a higher or
// unlimited right that comes only from a category, sub-category or type grant cannot lift a
// branch's limit (docs/OPERATIONAL_VIEWS.md).
const scopedLimitsSQL = scopedGrantsCTE + limitsTail

const limitsTail = `
SELECT r.code, g.branch_id,
       CASE WHEN bool_or(l.role_id IS NULL) THEN NULL ELSE max((l.max_amount * 100)::bigint) END
FROM grants g
JOIN role_permissions rp ON rp.role_id = g.role_id
JOIN actions a           ON a.id = rp.action_id AND a.code = 'APPROVE'
JOIN resources r         ON r.id = rp.resource_id
LEFT JOIN role_approval_limits l ON l.role_id = g.role_id AND l.resource_id = rp.resource_id
GROUP BY r.code, g.branch_id
UNION ALL
SELECT r.code, NULL::uuid, NULL::bigint
FROM user_permission_overrides o
JOIN actions a   ON a.id = o.action_id AND a.code = 'APPROVE'
JOIN resources r ON r.id = o.resource_id
WHERE o.user_id = $1 AND o.company_id = $2 AND o.effect = 'allow' AND $3::boolean
  AND (o.expires_at IS NULL OR o.expires_at > now())`
