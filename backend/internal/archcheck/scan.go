package archcheck

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// ModulePath is the Go module path in backend/go.mod.
const ModulePath = "spjerp"

// LoadOwnership reads an ownership file.
func LoadOwnership(path string) (Ownership, error) {
	var o Ownership
	b, err := os.ReadFile(path)
	if err != nil {
		return o, err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&o); err != nil {
		return o, fmt.Errorf("%s: %w", path, err)
	}
	return o, nil
}

// ident is one table name as SQL writes it: bare or double-quoted, optionally under the public
// schema (also bare or quoted). The name itself is group 1 of the pattern.
const ident = `(?:"?public"?\s*\.\s*)?"?([a-z_][a-z0-9_]*)"?`

var (
	// A write names its table straight after the keyword, in any letter case. ON CONFLICT ... DO
	// UPDATE SET and FOR UPDATE name no table, and the table filter drops them.
	writeRe = regexp.MustCompile(`(?i)\b(?:insert\s+into|update|delete\s+from|merge\s+into)\s+(?:only\s+)?` + ident)
	// TRUNCATE takes a list of tables; every one of them is a write target.
	truncateRe = regexp.MustCompile(`(?i)\btruncate\s+(?:table\s+)?((?:(?:only\s+)?` + identNoGroup + `\s*,\s*)*(?:only\s+)?` + identNoGroup + `)`)
	truncItem  = regexp.MustCompile(`(?i)^\s*(?:only\s+)?` + ident + `\s*$`)
	// A read is FROM or JOIN. DELETE FROM is a write and is skipped.
	readRe = regexp.MustCompile(`(?i)\b(delete\s+)?(?:from|join)\s+(?:only\s+)?` + ident)
	// A literal that ends in a write keyword builds its table at run time ("UPDATE " + t), in any
	// letter case. FOR UPDATE, FOR NO KEY UPDATE and DO UPDATE lock or upsert and name no table.
	dynamicTailRe = regexp.MustCompile(`(?i)(?:^|[^a-z0-9_])(insert\s+into|update|delete\s+from|merge\s+into|truncate(?:\s+table)?)(?:\s+only)?\s*$`)
	lockTailRe    = regexp.MustCompile(`(?i)\b(?:for|do|key)\s+update\s*$`)
	// A format verb in the target place builds the table at run time too
	// (fmt.Sprintf("UPDATE %s SET ...", t)). UPDATE needs its SET so that an error message such as
	// "update %s: %w" is not taken for SQL.
	dynamicVerbRe = regexp.MustCompile(`(?i)\b(?:insert\s+into|delete\s+from|merge\s+into|truncate(?:\s+table)?)\s+(?:only\s+)?"?%[a-z]|\bupdate\s+(?:only\s+)?"?%[a-z]"?\s+set\b`)
)

// identNoGroup is ident without its capture group, for use inside a list.
const identNoGroup = `(?:"?public"?\s*\.\s*)?"?[a-z_][a-z0-9_]*"?`

// sqlFacts returns the tables one string literal writes and reads, and whether it builds a write
// target at run time. It is the whole of the static SQL reading; see docs/MODULES.md for its limits.
func sqlFacts(s string) (writes, reads []string, dynamic bool) {
	for _, m := range writeRe.FindAllStringSubmatch(s, -1) {
		writes = append(writes, strings.ToLower(m[1]))
	}
	for _, m := range truncateRe.FindAllStringSubmatch(s, -1) {
		for _, item := range strings.Split(m[1], ",") {
			if t := truncItem.FindStringSubmatch(item); t != nil {
				writes = append(writes, strings.ToLower(t[1]))
			}
		}
	}
	for _, m := range readRe.FindAllStringSubmatch(s, -1) {
		if m[1] == "" {
			reads = append(reads, strings.ToLower(m[2]))
		}
	}
	dynamic = dynamicVerbRe.MatchString(s) || (dynamicTailRe.MatchString(s) && !lockTailRe.MatchString(s))
	return writes, reads, dynamic
}

// Scan gathers the facts from the repository root (the directory holding backend/ and frontend/).
func Scan(root string) (Facts, error) {
	f := Facts{Imports: map[string][]string{}, Writes: map[string][]string{}, Reads: map[string][]string{}}
	tables, err := migrationTables(filepath.Join(root, "backend", "internal", "db", "migrations"))
	if err != nil {
		return f, err
	}
	// Duet D3 (demo): a plug-in business module carries its own schema in internal/<module>/migrations.
	pluginDirs, err := filepath.Glob(filepath.Join(root, "backend", "internal", "*", "migrations"))
	if err != nil {
		return f, err
	}
	for _, d := range pluginDirs {
		if filepath.Base(filepath.Dir(d)) == "db" {
			continue
		}
		more, err := migrationTables(d)
		if err != nil {
			return f, err
		}
		tables = append(tables, more...)
	}
	sort.Strings(tables)
	f.Tables = tables
	known := map[string]bool{}
	for _, t := range tables {
		known[t] = true
	}

	backend := filepath.Join(root, "backend")
	pkgs := map[string]bool{}
	imports := map[string]map[string]bool{}
	writes := map[string]map[string]bool{}
	reads := map[string]map[string]bool{}
	dynamic := map[string]bool{}
	fset := token.NewFileSet()
	err = filepath.WalkDir(backend, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || n == "node_modules" || (strings.HasPrefix(n, ".") && path != backend) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, _ := filepath.Rel(backend, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
		if err != nil {
			return err
		}
		if strings.HasSuffix(file.Name.Name, "_test") {
			return nil
		}
		pkgs[pkg] = true
		for _, im := range file.Imports {
			p, _ := strconv.Unquote(im.Path.Value)
			if strings.HasPrefix(p, ModulePath+"/") {
				addTo(imports, pkg, strings.TrimPrefix(p, ModulePath+"/"))
			}
		}
		ast.Inspect(file, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			w, r, dyn := sqlFacts(s)
			for _, t := range w {
				if known[t] {
					addTo(writes, pkg, t)
				}
			}
			for _, t := range r {
				if known[t] {
					addTo(reads, pkg, t)
				}
			}
			if dyn {
				dynamic[pkg] = true
			}
			return true
		})
		return nil
	})
	if err != nil {
		return f, err
	}
	f.Packages = keys(pkgs)
	for p, s := range imports {
		f.Imports[p] = keys(s)
	}
	for p, s := range writes {
		f.Writes[p] = keys(s)
	}
	for p, s := range reads {
		f.Reads[p] = keys(s)
	}
	f.Dynamic = keys(dynamic)

	src := filepath.Join(root, "frontend", "src")
	err = filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(src, path)
		f.FrontendAreas = append(f.FrontendAreas, filepath.ToSlash(rel))
		return nil
	})
	sort.Strings(f.FrontendAreas)
	return f, err
}

var (
	createRe  = regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?(?:public\.)?([a-z_][a-z0-9_]*)`)
	dropRe    = regexp.MustCompile(`(?i)\bdrop\s+table\s+(?:if\s+exists\s+)?((?:[a-z_][a-z0-9_.]*\s*,\s*)*[a-z_][a-z0-9_.]*)`)
	renameRe  = regexp.MustCompile(`(?i)\balter\s+table\s+(?:if\s+exists\s+)?(?:only\s+)?(?:public\.)?([a-z_][a-z0-9_]*)\s+rename\s+to\s+([a-z_][a-z0-9_]*)`)
	commentRe = regexp.MustCompile(`--[^\n]*`)
)

// migrationTables applies the Up part of every goose migration, in file order, and returns the
// tables that are left.
func migrationTables(dir string) ([]string, error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range ents {
		if strings.HasSuffix(e.Name(), ".sql") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	tables := map[string]bool{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			return nil, err
		}
		up := string(b)
		if i := strings.Index(up, "-- +goose Down"); i >= 0 {
			up = up[:i]
		}
		up = commentRe.ReplaceAllString(up, "")
		type ev struct {
			at   int
			kind string
			a, b string
		}
		var evs []ev
		for _, m := range createRe.FindAllStringSubmatchIndex(up, -1) {
			evs = append(evs, ev{m[0], "create", strings.ToLower(up[m[2]:m[3]]), ""})
		}
		for _, m := range dropRe.FindAllStringSubmatchIndex(up, -1) {
			for _, t := range strings.Split(up[m[2]:m[3]], ",") {
				t = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(t), "public."))
				evs = append(evs, ev{m[0], "drop", t, ""})
			}
		}
		for _, m := range renameRe.FindAllStringSubmatchIndex(up, -1) {
			evs = append(evs, ev{m[0], "rename", strings.ToLower(up[m[2]:m[3]]), strings.ToLower(up[m[4]:m[5]])})
		}
		sort.SliceStable(evs, func(i, j int) bool { return evs[i].at < evs[j].at })
		for _, e := range evs {
			switch e.kind {
			case "create":
				tables[e.a] = true
			case "drop":
				delete(tables, e.a)
			case "rename":
				if tables[e.a] {
					delete(tables, e.a)
					tables[e.b] = true
				}
			}
		}
	}
	return keys(tables), nil
}

func addTo(m map[string]map[string]bool, k, v string) {
	if m[k] == nil {
		m[k] = map[string]bool{}
	}
	m[k][v] = true
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
