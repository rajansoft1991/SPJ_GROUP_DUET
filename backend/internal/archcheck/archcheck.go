// Package archcheck is F12's module boundary check. The ownership file (ownership.json beside this
// file) gives every Go package, database table and frontend area exactly one owning module, and
// lists the dependencies between modules that have been reviewed: calls (Go imports), reads and
// writes of another module's tables. Check compares what the code does with that file. A
// dependency that is not listed, a call against the layer order, a cycle between modules, or
// something with no owner is a violation, so a new cross-module dependency fails CI until it is
// added to the ownership file in a reviewed change. Owners are modules and responsibilities, not
// people.
package archcheck

import (
	"fmt"
	"sort"
	"strings"
)

// Module is one accountable module or technical responsibility. Layer orders calls: a module may
// call (import) only modules of a lower layer.
type Module struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	Layer          int    `json:"layer"`
	Responsibility string `json:"responsibility"`
}

// Edge is a reviewed dependency of module From on module To, with what it is for. A read edge
// also lists the tables of To that From may read.
type Edge struct {
	From   string   `json:"from"`
	To     string   `json:"to"`
	Via    string   `json:"via"`
	Tables []string `json:"tables,omitempty"`
}

// WriteException is a reviewed write by a package to a table another module owns. Existing ones
// were recorded when F12 drew the boundaries; a new one needs the same review.
type WriteException struct {
	Package string `json:"package"`
	Table   string `json:"table"`
	Reason  string `json:"reason"`
}

// Ownership is the content of ownership.json.
type Ownership struct {
	Modules         []Module          `json:"modules"`
	Packages        map[string]string `json:"packages"`
	Tables          map[string]string `json:"tables"`
	Frontend        map[string]string `json:"frontend"`
	Calls           []Edge            `json:"calls"`
	Reads           []Edge            `json:"reads"`
	WriteExceptions []WriteException  `json:"write_exceptions"`
	DynamicWriters  []WriteException  `json:"dynamic_writers"`
}

// Facts is what the code does, gathered from the source (or made up in a test).
type Facts struct {
	Packages      []string            // every Go package, relative to backend/
	Imports       map[string][]string // package -> project packages it imports (not in tests)
	Tables        []string            // every table the migrations leave
	Writes        map[string][]string // package -> tables its SQL writes
	Reads         map[string][]string // package -> tables its SQL reads
	Dynamic       []string            // packages with SQL whose write target is built at run time
	FrontendAreas []string            // frontend areas, relative to frontend/src
}

// Violation is one finding. Kind is stable for tests.
type Violation struct {
	Kind   string
	Detail string
}

func (v Violation) String() string { return v.Kind + ": " + v.Detail }

// Check returns every violation, sorted.
func Check(o Ownership, f Facts) []Violation {
	var out []Violation
	add := func(kind, format string, a ...any) { out = append(out, Violation{kind, fmt.Sprintf(format, a...)}) }

	mods := map[string]Module{}
	for _, m := range o.Modules {
		if _, dup := mods[m.ID]; dup {
			add("duplicate-module", "%s", m.ID)
		}
		mods[m.ID] = m
	}
	known := func(kind, what, m string) bool {
		if _, ok := mods[m]; !ok {
			add(kind, "%s names unknown module %q", what, m)
			return false
		}
		return true
	}
	for p, m := range o.Packages {
		known("unknown-module", "package "+p, m)
	}
	for t, m := range o.Tables {
		known("unknown-module", "table "+t, m)
	}
	for a, m := range o.Frontend {
		known("unknown-module", "frontend area "+a, m)
	}

	// Ownership is complete and has no stale entries.
	seen := map[string]bool{}
	for _, p := range f.Packages {
		seen[p] = true
		if _, ok := o.Packages[p]; !ok {
			add("unowned-package", "%s has no owning module", p)
		}
	}
	for p := range o.Packages {
		if !seen[p] {
			add("stale-package", "%s is in the ownership file but not in the code", p)
		}
	}
	seen = map[string]bool{}
	for _, t := range f.Tables {
		seen[t] = true
		if _, ok := o.Tables[t]; !ok {
			add("unowned-table", "%s has no owning module", t)
		}
	}
	for t := range o.Tables {
		if !seen[t] {
			add("stale-table", "%s is in the ownership file but the migrations do not leave it", t)
		}
	}
	areaSeen := map[string]bool{}
	for _, a := range f.FrontendAreas {
		k := frontendOwnerKey(o.Frontend, a)
		if k == "" {
			add("unowned-frontend", "%s has no owning module", a)
			continue
		}
		areaSeen[k] = true
	}
	for k := range o.Frontend {
		if !areaSeen[k] {
			add("stale-frontend", "%s is in the ownership file but matches no frontend area", k)
		}
	}

	// Calls: listed, downward in the layer order, and no cycle.
	calls := edgeSet(o.Calls)
	used := map[string]bool{}
	graph := map[string]map[string]bool{}
	for _, p := range sortedKeys(f.Imports) {
		from := o.Packages[p]
		for _, q := range f.Imports[p] {
			to := o.Packages[q]
			if from == "" || to == "" || from == to {
				continue
			}
			k := from + ">" + to
			if !calls[k] {
				add("unlisted-call", "%s (%s) imports %s (%s): module call %s -> %s is not a reviewed dependency", p, from, q, to, from, to)
				continue
			}
			used[k] = true
		}
	}
	for _, e := range o.Calls {
		if !known("unknown-module", "call", e.From) || !known("unknown-module", "call", e.To) {
			continue
		}
		if mods[e.From].Layer <= mods[e.To].Layer {
			add("upward-call", "%s (layer %d) -> %s (layer %d): a module may only call a lower layer", e.From, mods[e.From].Layer, e.To, mods[e.To].Layer)
		}
		if graph[e.From] == nil {
			graph[e.From] = map[string]bool{}
		}
		graph[e.From][e.To] = true
		if !used[e.From+">"+e.To] {
			add("unused-call", "%s -> %s is listed but no package import needs it", e.From, e.To)
		}
	}
	if c := findCycle(graph); c != nil {
		add("cycle", "%s", strings.Join(c, " -> "))
	}

	// Reads of another module's tables are listed, table by table.
	readOK := map[string]bool{}
	readUsed := map[string]bool{}
	for _, e := range o.Reads {
		known("unknown-module", "read", e.From)
		known("unknown-module", "read", e.To)
		if len(e.Tables) == 0 {
			add("read-without-tables", "%s -> %s lists no tables", e.From, e.To)
		}
		for _, t := range e.Tables {
			if o.Tables[t] != e.To {
				add("read-wrong-owner", "%s -> %s lists %s, which %s does not own", e.From, e.To, t, e.To)
			}
			readOK[e.From+">"+t] = true
		}
	}
	for _, p := range sortedKeys(f.Reads) {
		from := o.Packages[p]
		for _, t := range f.Reads[p] {
			to := o.Tables[t]
			if from == "" || to == "" || from == to {
				continue
			}
			k := from + ">" + t
			if !readOK[k] {
				add("unlisted-read", "%s (%s) reads %s, owned by %s: this read is not reviewed", p, from, t, to)
				continue
			}
			readUsed[k] = true
		}
	}
	for _, e := range o.Reads {
		for _, t := range e.Tables {
			if !readUsed[e.From+">"+t] {
				add("unused-read", "%s -> %s lists %s but nothing in %s reads it", e.From, e.To, t, e.From)
			}
		}
	}

	// Writes to another module's table need a reviewed exception.
	exc := map[string]bool{}
	usedExc := map[string]bool{}
	for _, w := range o.WriteExceptions {
		exc[w.Package+">"+w.Table] = true
		if strings.TrimSpace(w.Reason) == "" {
			add("exception-without-reason", "%s writes %s", w.Package, w.Table)
		}
	}
	for _, p := range sortedKeys(f.Writes) {
		from := o.Packages[p]
		for _, t := range f.Writes[p] {
			to := o.Tables[t]
			if from == "" || to == "" || from == to {
				continue
			}
			k := p + ">" + t
			if !exc[k] {
				add("unreviewed-write", "%s (%s) writes %s, owned by %s: a cross-module write needs a reviewed exception", p, from, t, to)
				continue
			}
			usedExc[k] = true
		}
	}
	for _, w := range o.WriteExceptions {
		if !usedExc[w.Package+">"+w.Table] {
			add("unused-exception", "%s writes %s is listed but the code no longer does", w.Package, w.Table)
		}
	}
	dyn := map[string]bool{}
	for _, w := range o.DynamicWriters {
		dyn[w.Package] = true
		if _, ok := o.Tables[w.Table]; !ok {
			add("unknown-table", "dynamic writer %s lists %s, which is not a table", w.Package, w.Table)
		}
		if strings.TrimSpace(w.Reason) == "" {
			add("exception-without-reason", "dynamic writer %s, table %s", w.Package, w.Table)
		}
	}
	usedDyn := map[string]bool{}
	for _, p := range f.Dynamic {
		if !dyn[p] {
			add("unreviewed-dynamic-write", "%s builds the table of an INSERT, UPDATE or DELETE at run time; list it with the tables it can reach", p)
		}
		usedDyn[p] = true
	}
	for p := range dyn {
		if !usedDyn[p] {
			add("unused-exception", "dynamic writer %s is listed but the code no longer builds a write target", p)
		}
	}

	sort.Slice(out, func(i, j int) bool { return out[i].String() < out[j].String() })
	return out
}

// frontendOwnerKey returns the longest ownership key that is the area or a parent of it.
func frontendOwnerKey(m map[string]string, area string) string {
	best := ""
	for k := range m {
		if (area == k || strings.HasPrefix(area, k+"/")) && len(k) > len(best) {
			best = k
		}
	}
	return best
}

func edgeSet(es []Edge) map[string]bool {
	s := map[string]bool{}
	for _, e := range es {
		s[e.From+">"+e.To] = true
	}
	return s
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

// findCycle returns one cycle in the graph as a path that starts and ends at the same node.
func findCycle(g map[string]map[string]bool) []string {
	const (
		white = iota
		grey
		black
	)
	color := map[string]int{}
	var stack []string
	var cycle []string
	var visit func(n string) bool
	visit = func(n string) bool {
		color[n] = grey
		stack = append(stack, n)
		for _, m := range sortedKeys(g[n]) {
			switch color[m] {
			case grey:
				for i, s := range stack {
					if s == m {
						cycle = append(append([]string{}, stack[i:]...), m)
					}
				}
				return true
			case white:
				if visit(m) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
		return false
	}
	for _, n := range sortedKeys(g) {
		if color[n] == white && visit(n) {
			return cycle
		}
	}
	return nil
}

// Diagram is the module call graph as a Mermaid flowchart, layer by layer.
func Diagram(o Ownership) string {
	var b strings.Builder
	b.WriteString("```mermaid\nflowchart TD\n")
	byLayer := map[int][]Module{}
	var layers []int
	for _, m := range o.Modules {
		if byLayer[m.Layer] == nil {
			layers = append(layers, m.Layer)
		}
		byLayer[m.Layer] = append(byLayer[m.Layer], m)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(layers)))
	for _, l := range layers {
		fmt.Fprintf(&b, "  subgraph L%d[\"Layer %d\"]\n", l, l)
		ms := byLayer[l]
		sort.Slice(ms, func(i, j int) bool { return ms[i].ID < ms[j].ID })
		for _, m := range ms {
			fmt.Fprintf(&b, "    %s[\"%s\"]\n", mermaidID(m.ID), m.Name)
		}
		b.WriteString("  end\n")
	}
	es := append([]Edge{}, o.Calls...)
	sort.Slice(es, func(i, j int) bool { return es[i].From+es[i].To < es[j].From+es[j].To })
	for _, e := range es {
		fmt.Fprintf(&b, "  %s --> %s\n", mermaidID(e.From), mermaidID(e.To))
	}
	b.WriteString("```\n")
	return b.String()
}

func mermaidID(s string) string { return strings.ReplaceAll(s, "-", "_") }

// Generated is the part of docs/MODULES.md that comes from the ownership file: the diagram and
// the ownership, call, read and write tables.
func Generated(o Ownership) string {
	var b strings.Builder
	b.WriteString(Diagram(o))
	mods := append([]Module{}, o.Modules...)
	sort.SliceStable(mods, func(i, j int) bool {
		if mods[i].Layer != mods[j].Layer {
			return mods[i].Layer < mods[j].Layer
		}
		return mods[i].ID < mods[j].ID
	})
	group := func(m map[string]string, id string) string {
		var xs []string
		for k, v := range m {
			if v == id {
				xs = append(xs, "`"+k+"`")
			}
		}
		sort.Strings(xs)
		if len(xs) == 0 {
			return "none"
		}
		return strings.Join(xs, ", ")
	}
	b.WriteString("\n### Ownership\n\n")
	for _, m := range mods {
		fmt.Fprintf(&b, "**%s** (`%s`, layer %d). %s\n\n", m.Name, m.ID, m.Layer, m.Responsibility)
		fmt.Fprintf(&b, "- Go packages: %s\n- Tables: %s\n- Frontend: %s\n\n", group(o.Packages, m.ID), group(o.Tables, m.ID), group(o.Frontend, m.ID))
	}
	b.WriteString("### Allowed calls (Go imports between modules)\n\n| From | To | For |\n|---|---|---|\n")
	for _, e := range o.Calls {
		fmt.Fprintf(&b, "| %s | %s | %s |\n", e.From, e.To, e.Via)
	}
	b.WriteString("\n### Allowed reads of another module's tables\n\n| From | To | Tables | For |\n|---|---|---|---|\n")
	for _, e := range o.Reads {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", e.From, e.To, strings.Join(e.Tables, ", "), e.Via)
	}
	b.WriteString("\n### Existing cross-module writes (reviewed exceptions)\n\n| Package | Table | Owner | Reason |\n|---|---|---|---|\n")
	for _, w := range o.WriteExceptions {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", w.Package, w.Table, o.Tables[w.Table], w.Reason)
	}
	b.WriteString("\n### Writes whose table is chosen at run time\n\n| Package | Table | Owner | Reason |\n|---|---|---|---|\n")
	for _, w := range o.DynamicWriters {
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", w.Package, w.Table, o.Tables[w.Table], w.Reason)
	}
	return b.String()
}
