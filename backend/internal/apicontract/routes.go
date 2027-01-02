package apicontract

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Route is one registered route, as the router reports it.
type Route struct {
	Method string
	Path   string // below /api/v1
	Access string // public, session, password-current, mfa-ready
	Scope  string // none, company or group
	// Checked is true when a middleware on the route itself checks a permission
	// (authz.Require or a module's own check). False routes check inside the handler, if at all.
	Checked bool
	// Unknown lists middlewares that Classify does not know; each must be added to
	// permissionMW or plainMW so that no check goes unrecorded.
	Unknown []string `json:"-"`
}

// Key is "METHOD path".
func (r Route) Key() string { return r.Method + " " + r.Path }

// Classify turns the names of a route's middlewares (runtime function names) into its access,
// scope and permission check.
func Classify(method, path string, middlewares []string) Route {
	r := Route{Method: method, Path: strings.TrimPrefix(path, "/api/v1"), Access: "public", Scope: "none"}
	for _, m := range middlewares {
		switch {
		case strings.Contains(m, "auth.(*Service).Authenticate"):
			if r.Access == "public" {
				r.Access = "session"
			}
		case strings.Contains(m, "auth.RequirePasswordCurrent"):
			r.Access = "password-current"
		case strings.Contains(m, "auth.RequireMFAReady"):
			r.Access = "mfa-ready"
		case strings.Contains(m, "authz.(*Engine).CompanyScope"):
			r.Scope = "company"
		case strings.Contains(m, "authz.(*Engine).GroupScope"):
			r.Scope = "group"
		case permissionMW.MatchString(m):
			r.Checked = true
		case !plainMW.MatchString(m):
			r.Unknown = append(r.Unknown, m)
		}
	}
	return r
}

// permissionMW names the middlewares that check a permission on the route itself.
var permissionMW = regexp.MustCompile(`^spjerp/internal/(authz\.Require|\w+\.requireAny|\w+\.need|masters\.needView|masters\.needAnyView|backup\.superAdminOnly|einvoice\.anyOf|einvoice\.ewbAnyOf)(\.|$)`)

// plainMW names the middlewares that grant or refuse nothing by permission.
var plainMW = regexp.MustCompile(`^(github\.com/go-chi/chi/v5/middleware\.(RequestID|RealIP|Recoverer)|spjerp/internal/(httpx\.(Logger|SecurityHeaders|RequireXHR)|backup\.\(\*Handler\)\.Guard-fm|authz\.ProtectDownload|xlsx\.Middleware|readiness\.\(\*Monitor\)\.Gate-fm|plugin\.Gate\.(func)?1|(pump|handling)\.\(\*Handler\)\.activeBranches-fm))$`)

// Caller is a place in the frontend that names an API path.
type Caller struct {
	File string
	Path string // normalised: placeholders are *, no query string, leading /
	// Exact is true for an absolute path (api("/me"), fetch("/api/v1/..."), downloadFile(...)) or
	// a module hook whose module is known. Inexact callers are reported but not enforced.
	Exact bool
}

var (
	apiCallRe      = regexp.MustCompile("\\b(?:api|downloadFile)(?:<[^>()]*>)?\\(\\s*([\"`])([^\"`]*)[\"`]")
	fetchRe        = regexp.MustCompile("\\bfetch\\(\\s*([\"`])/api/v1([^\"`]*)[\"`]")
	queryHookRe    = regexp.MustCompile(`export function (use\w+)<T>\(path: string[^)]*\)[^{]*\{\s*return useModuleQuery<T>\("(\w+)", path,`)
	callHookRe     = regexp.MustCompile(`export function (use\w+)\([^)]*\)[^{]*\{\s*return useModuleCall\("(\w+)"`)
	peopleCallRe   = regexp.MustCompile(`\busePeopleCall\(\s*"(hr|payroll)"\s*\)`)
	placeRe        = regexp.MustCompile(`\$\{[^}]*\}`)
	namedCallHooks = map[string]string{
		"useAdminCall":   "admin",
		"useMastersCall": "masters",
		"useMfgCall":     "manufacturing",
		"usePOSCall":     "pos",
	}
	// Shared screens call a wrapper that adds a path prefix. One file can serve more than one module.
	wrapperCallHooks = map[string][][2]string{
		"useNotesCall":    {{"sales", "credit-notes"}, {"purchase", "debit-notes"}},
		"useOrdersCall":   {{"sales", "quotations"}, {"sales", "orders"}, {"purchase", "orders"}},
		"useReceiptsCall": {{"purchase", "receipts"}},
	}
)

func uniqueStrings(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// ScanCallers reads the frontend sources (frontend/src) for API paths.
func ScanCallers(src string) ([]Caller, error) {
	files := map[string]string{}
	err := filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" || d.Name() == "test" {
				return filepath.SkipDir
			}
			return nil
		}
		if !(strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".tsx")) || strings.Contains(p, ".test.") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		files[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil {
		return nil, err
	}
	queryHooks, callHooks := map[string]string{}, map[string]string{}
	for _, body := range files {
		for _, m := range queryHookRe.FindAllStringSubmatch(body, -1) {
			queryHooks[m[1]] = m[2]
		}
		for _, m := range callHookRe.FindAllStringSubmatch(body, -1) {
			callHooks[m[1]] = m[2]
		}
	}
	var out []Caller
	for _, f := range sortedKeys(files) {
		body := files[f]
		for _, m := range apiCallRe.FindAllStringSubmatch(body, -1) {
			if strings.HasPrefix(m[2], "/") {
				out = append(out, Caller{File: f, Path: Normalise(m[2]), Exact: true})
			}
		}
		for _, m := range fetchRe.FindAllStringSubmatch(body, -1) {
			out = append(out, Caller{File: f, Path: Normalise(m[2]), Exact: true})
		}
		for hook, mod := range queryHooks {
			re := regexp.MustCompile("\\b" + hook + "(?:<[^>()]*>)?\\(\\s*([\"`])([^\"`]*)[\"`]")
			for _, m := range re.FindAllStringSubmatch(body, -1) {
				out = append(out, Caller{File: f, Path: Normalise("/c/${companyId}/" + mod + "/" + m[2]), Exact: true})
			}
		}
		// call(path, method) belongs to the one module hook the file uses, if it uses one.
		var mods []string
		for hook, mod := range callHooks {
			if regexp.MustCompile("\\b" + hook + "\\(").MatchString(body) {
				mods = append(mods, mod)
			}
		}
		for hook, mod := range namedCallHooks {
			if regexp.MustCompile("\\b" + hook + "\\(").MatchString(body) {
				mods = append(mods, mod)
			}
		}
		if m := peopleCallRe.FindStringSubmatch(body); m != nil {
			mods = append(mods, m[1])
		}
		mods = uniqueStrings(mods)
		var wraps [][2]string
		for hook, dests := range wrapperCallHooks {
			if regexp.MustCompile("\\b" + hook + "\\(").MatchString(body) {
				wraps = append(wraps, dests...)
			}
		}
		callRe := regexp.MustCompile("\\bcall(?:<[^>()]*>)?\\(\\s*([\"`])([^\"`]*)[\"`]\\s*,\\s*\"(POST|PUT|DELETE)\"")
		for _, m := range callRe.FindAllStringSubmatch(body, -1) {
			switch {
			case len(wraps) > 0 && len(mods) == 0:
				for _, d := range wraps {
					path := d[1]
					if m[2] != "" {
						path += "/" + m[2]
					}
					out = append(out, Caller{File: f, Path: Normalise("/c/${companyId}/" + d[0] + "/" + path), Exact: true})
				}
			case len(mods) == 1 && len(wraps) == 0:
				out = append(out, Caller{File: f, Path: Normalise("/c/${companyId}/" + mods[0] + "/" + m[2]), Exact: true})
			default:
				out = append(out, Caller{File: f, Path: Normalise("${prefix}/" + m[2])})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].File < out[j].File
	})
	return out, nil
}

// Normalise turns a frontend path literal into a pattern: placeholders become *, the query
// string goes, and repeated or empty segments are folded.
func Normalise(p string) string {
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	p = placeRe.ReplaceAllString(p, "*")
	var segs []string
	for _, s := range strings.Split(p, "/") {
		if s == "" {
			continue
		}
		if strings.Contains(s, "*") {
			s = "*"
		}
		segs = append(segs, s)
	}
	return "/" + strings.Join(segs, "/")
}

// Matches says whether a caller pattern names a route path. A * stands for one segment; a
// leading * (a prefix built at run time) stands for one or more.
func Matches(pattern, route string) bool {
	ps := strings.Split(strings.Trim(pattern, "/"), "/")
	rs := strings.Split(strings.Trim(route, "/"), "/")
	if len(ps) > 0 && ps[0] == "*" && len(ps) > 1 {
		tail := ps[1:]
		if len(rs) <= len(tail) {
			return false
		}
		return segsMatch(tail, rs[len(rs)-len(tail):])
	}
	return len(ps) == len(rs) && segsMatch(ps, rs)
}

func segsMatch(ps, rs []string) bool {
	for i := range ps {
		if ps[i] != "*" && ps[i] != rs[i] && !strings.HasPrefix(rs[i], "{") {
			return false
		}
	}
	return true
}

// Inventory joins routes, callers and the contract.
type Inventory struct {
	Routes   []Route
	Callers  map[string][]string // route key -> caller files (path level, any method)
	Covered  map[string]string   // route key -> contract endpoint id
	Missing  []Caller            // exact callers that name no route
	Inexact  int
	Contract *Contract
}

// Build makes the inventory and reports contract endpoints that do not match the router.
func Build(routes []Route, callers []Caller, c *Contract) (*Inventory, []string) {
	inv := &Inventory{Routes: routes, Callers: map[string][]string{}, Covered: map[string]string{}, Contract: c}
	var problems []string
	byKey := map[string]Route{}
	for _, r := range routes {
		byKey[r.Key()] = r
	}
	for _, e := range c.Endpoints {
		k := e.Method + " " + e.Path
		r, ok := byKey[k]
		if !ok {
			problems = append(problems, fmt.Sprintf("contract endpoint %s (%s) is not registered in the router", e.ID, k))
			continue
		}
		if r.Access != e.Access || r.Scope != e.Scope {
			problems = append(problems, fmt.Sprintf("contract endpoint %s says %s/%s but the router gives %s/%s", e.ID, e.Access, e.Scope, r.Access, r.Scope))
		}
		inv.Covered[k] = e.ID
	}
	for _, cl := range callers {
		if !cl.Exact {
			inv.Inexact++
			continue
		}
		found := false
		for _, r := range routes {
			if Matches(cl.Path, r.Path) {
				found = true
				if !containsStr(inv.Callers[r.Key()], cl.File) {
					inv.Callers[r.Key()] = append(inv.Callers[r.Key()], cl.File)
				}
			}
		}
		if !found {
			inv.Missing = append(inv.Missing, cl)
		}
	}
	for _, e := range c.Endpoints {
		k := e.Method + " " + e.Path
		for _, f := range e.Clients {
			if !containsStr(inv.Callers[k], f) {
				problems = append(problems, fmt.Sprintf("contract endpoint %s lists client %s, which does not call %s", e.ID, f, e.Path))
			}
		}
	}
	for _, m := range inv.Missing {
		problems = append(problems, fmt.Sprintf("%s calls %s, which no registered route serves", m.File, m.Path))
	}
	sort.Strings(problems)
	return inv, problems
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// Doc is docs/API_ROUTES.md's generated part.
func (inv *Inventory) Doc() string {
	var b strings.Builder
	area := func(p string) string {
		segs := strings.Split(strings.Trim(p, "/"), "/")
		if segs[0] == "c" && len(segs) > 2 {
			if segs[2] == "me" {
				return "c/me"
			}
			return "c/" + segs[2]
		}
		return segs[0]
	}
	counts := map[string][3]int{}
	for _, r := range inv.Routes {
		a := area(r.Path)
		x := counts[a]
		x[0]++
		if _, ok := inv.Covered[r.Key()]; ok {
			x[1]++
		}
		if len(inv.Callers[r.Key()]) > 0 {
			x[2]++
		}
		counts[a] = x
	}
	covered := len(inv.Covered)
	fmt.Fprintf(&b, "%d routes are registered under /api/v1; %d are in the contract. %d frontend call sites name a path whose module could not be worked out and are not checked.\n\n",
		len(inv.Routes), covered, inv.Inexact)
	b.WriteString("| Area | Routes | In the contract | With a frontend caller found |\n|---|---|---|---|\n")
	for _, a := range sortedKeys(counts) {
		x := counts[a]
		fmt.Fprintf(&b, "| %s | %d | %d | %d |\n", a, x[0], x[1], x[2])
	}
	b.WriteString("\n| Method | Path | Access | Scope | Permission middleware | Contract | Frontend callers |\n|---|---|---|---|---|---|---|\n")
	for _, r := range inv.Routes {
		con := inv.Covered[r.Key()]
		if con == "" {
			con = "not yet"
		}
		perm := "in handler or none"
		if r.Checked {
			perm = "yes"
		}
		callers := strings.Join(inv.Callers[r.Key()], ", ")
		if callers == "" {
			callers = "none found"
		}
		fmt.Fprintf(&b, "| %s | `%s` | %s | %s | %s | %s | %s |\n", r.Method, r.Path, r.Access, r.Scope, perm, con, callers)
	}
	return b.String()
}
