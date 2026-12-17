package apicontract

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// TSType is a parsed TypeScript type: an object type (Fields) or anything else (Expr).
type TSType struct {
	Name   string
	File   string
	Expr   string             // the right-hand side when it is not an object literal
	Fields map[string]TSField // object literal fields
}

// TSField is one field of an object type.
type TSField struct {
	Optional bool
	Expr     string
}

var (
	typeStartRe = regexp.MustCompile(`(?m)^export type (\w+)\s*=\s*`)
	blockCmtRe  = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineCmtRe   = regexp.MustCompile(`(?m)//[^\n]*`)
	fieldRe     = regexp.MustCompile(`(?s)^(\w+)(\?)?\s*:\s*(.+)$`)
)

// ParseTS reads the exported type aliases of TypeScript files under root.
func ParseTS(root string, files ...string) (map[string]TSType, error) {
	out := map[string]TSType{}
	for _, f := range files {
		b, err := os.ReadFile(filepath.Join(root, f))
		if err != nil {
			return nil, err
		}
		src := lineCmtRe.ReplaceAllString(blockCmtRe.ReplaceAllString(string(b), ""), "")
		for _, m := range typeStartRe.FindAllStringSubmatchIndex(src, -1) {
			name := src[m[2]:m[3]]
			rest := src[m[1]:]
			t := TSType{Name: name, File: f}
			if strings.HasPrefix(rest, "{") {
				body, ok := balanced(rest)
				if !ok {
					return nil, fmt.Errorf("%s: type %s: unbalanced braces", f, name)
				}
				t.Fields = map[string]TSField{}
				for _, part := range splitTop(body[1:len(body)-1], ';') {
					part = strings.TrimSpace(part)
					if part == "" {
						continue
					}
					fm := fieldRe.FindStringSubmatch(part)
					if fm == nil {
						return nil, fmt.Errorf("%s: type %s: cannot read field %q", f, name, part)
					}
					t.Fields[fm[1]] = TSField{Optional: fm[2] == "?", Expr: strings.TrimSpace(fm[3])}
				}
			} else {
				end := strings.Index(rest, ";")
				if end < 0 {
					return nil, fmt.Errorf("%s: type %s: no end", f, name)
				}
				t.Expr = strings.TrimSpace(rest[:end])
			}
			out[name] = t
		}
	}
	return out, nil
}

func balanced(s string) (string, bool) {
	depth := 0
	for i, r := range s {
		switch r {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[:i+1], true
			}
		}
	}
	return "", false
}

// splitTop splits at sep outside brackets, braces and angle brackets.
func splitTop(s string, sep rune) []string {
	var out []string
	depth, start := 0, 0
	for i, r := range s {
		switch r {
		case '{', '<', '(', '[':
			depth++
		case '}', '>', ')', ']':
			depth--
		case sep:
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

var litRe = regexp.MustCompile(`^"([^"]*)"$`)

// tsShape is what a TypeScript type expression accepts.
type tsShape struct {
	kind     string // string, number, boolean, array, map, object, ref, unknown
	nullable bool
	enum     []string // string literal union
	ref      string   // object type name
	items    *tsShape
}

func shapeOf(expr string, types map[string]TSType, depth int) tsShape {
	expr = strings.TrimSpace(expr)
	var parts []string
	for _, p := range splitTop(expr, '|') {
		if p = strings.TrimSpace(p); p != "" {
			parts = append(parts, p)
		}
	}
	var sh tsShape
	var rest []string
	for _, p := range parts {
		if p == "null" || p == "undefined" {
			sh.nullable = true
			continue
		}
		rest = append(rest, p)
	}
	if len(rest) > 1 {
		var lits []string
		for _, p := range rest {
			m := litRe.FindStringSubmatch(p)
			if m == nil {
				return tsShape{kind: "unknown", nullable: sh.nullable}
			}
			lits = append(lits, m[1])
		}
		sort.Strings(lits)
		sh.kind, sh.enum = "string", lits
		return sh
	}
	if len(rest) == 0 {
		return tsShape{kind: "unknown"}
	}
	p := rest[0]
	switch {
	case litRe.MatchString(p):
		sh.kind, sh.enum = "string", []string{litRe.FindStringSubmatch(p)[1]}
	case p == "string" || p == "number" || p == "boolean":
		sh.kind = p
	case strings.HasSuffix(p, "[]"):
		it := shapeOf(strings.TrimSuffix(p, "[]"), types, depth)
		sh.kind, sh.items = "array", &it
	case strings.HasPrefix(p, "Record<string,") && strings.HasSuffix(p, ">"):
		it := shapeOf(strings.TrimSuffix(strings.TrimPrefix(p, "Record<string,"), ">"), types, depth)
		sh.kind, sh.items = "map", &it
	case strings.HasPrefix(p, "Partial<"), strings.HasPrefix(p, "{"):
		// A partial or inline object: the client reads it loosely, so it is compared only as an object.
		sh.kind = "object"
	default:
		t, ok := types[p]
		switch {
		case !ok || depth > 8:
			sh.kind = "unknown"
		case t.Fields != nil:
			sh.kind, sh.ref = "ref", p
		default:
			inner := shapeOf(t.Expr, types, depth+1)
			inner.nullable = inner.nullable || sh.nullable
			return inner
		}
	}
	return sh
}

// ClientMismatches compares the TypeScript types named by the contract's schemas (Schema.Client,
// "file#Type") with the contract. A response type may read only fields the contract promises,
// with the same type, never null or absent where the client does not allow it, and must know
// every value of an enumerated field. A request type may send only fields and values the
// contract accepts.
func ClientMismatches(c *Contract, frontendSrc string) ([]string, error) {
	files := map[string]bool{}
	for _, s := range c.Schemas {
		if f, _, ok := strings.Cut(s.Client, "#"); ok {
			files[f] = true
		}
	}
	var list []string
	for f := range files {
		list = append(list, f)
	}
	sort.Strings(list)
	// Aliases can live in other files the types import; read every lib file.
	libs, _ := filepath.Glob(filepath.Join(frontendSrc, "lib", "*.ts"))
	for _, l := range libs {
		rel, _ := filepath.Rel(frontendSrc, l)
		if !files[filepath.ToSlash(rel)] && !strings.HasSuffix(l, ".test.ts") {
			list = append(list, filepath.ToSlash(rel))
		}
	}
	types, err := ParseTS(frontendSrc, list...)
	if err != nil {
		return nil, err
	}
	req := map[string]bool{}
	for _, e := range c.Endpoints {
		if e.Request != "" {
			req[e.Request] = true
		}
	}
	var out []string
	for _, name := range sortedKeys(c.Schemas) {
		s := c.Schemas[name]
		if s.Client == "" {
			continue
		}
		_, tname, _ := strings.Cut(s.Client, "#")
		t, ok := types[tname]
		if !ok || t.Fields == nil {
			out = append(out, fmt.Sprintf("%s: client type %s not found as an object type", name, s.Client))
			continue
		}
		for _, k := range sortedKeys(t.Fields) {
			tf := t.Fields[k]
			cf, ok := s.Fields[k]
			at := fmt.Sprintf("%s.%s (client %s)", name, k, tname)
			if !ok {
				out = append(out, at+": the client uses a field the contract does not have")
				continue
			}
			sh := shapeOf(tf.Expr, types, 0)
			out = append(out, compareShape(c, at, cf, sh, req[name], types)...)
			if !req[name] && cf.Optional && !tf.Optional {
				out = append(out, at+": the contract allows it to be absent but the client requires it")
			}
		}
		if req[name] {
			for _, k := range sortedKeys(s.Fields) {
				if _, ok := t.Fields[k]; !ok && !s.Fields[k].Optional {
					out = append(out, fmt.Sprintf("%s.%s (client %s): required by the contract but the client does not send it", name, k, tname))
				}
			}
		}
	}
	return out, nil
}

func compareShape(c *Contract, at string, f Field, sh tsShape, request bool, types map[string]TSType) []string {
	var out []string
	if sh.kind == "unknown" {
		return []string{at + ": cannot read the client type"}
	}
	if f.Nullable && !sh.nullable && !request {
		out = append(out, at+": the contract allows null but the client type does not")
	}
	want := map[string]string{"string": "string", "uuid": "string", "timestamp": "string", "boolean": "boolean",
		"integer": "number", "number": "number", "array": "array", "map": "map", "object": "object", "ref": "ref"}[f.Type]
	if want == "object" && sh.kind == "ref" {
		return out // a typed view of a free-form object
	}
	if want != sh.kind {
		return append(out, fmt.Sprintf("%s: contract type %s, client type %s", at, f.Type, sh.kind))
	}
	switch f.Type {
	case "ref":
		s := c.Schemas[f.Ref]
		if _, tname, _ := strings.Cut(s.Client, "#"); tname != sh.ref {
			out = append(out, fmt.Sprintf("%s: contract schema %s is read as %s, not %s", at, f.Ref, tname, sh.ref))
		}
	case "array", "map":
		if f.Items != nil && sh.items != nil {
			out = append(out, compareShape(c, at+"[]", *f.Items, *sh.items, request, types)...)
		}
	}
	if sh.enum != nil {
		if request {
			for _, v := range sh.enum {
				if len(f.Enum) > 0 && !contains(f.Enum, v) {
					out = append(out, fmt.Sprintf("%s: the client sends %q, which the contract does not accept", at, v))
				}
			}
		} else {
			if len(f.Enum) == 0 {
				out = append(out, at+": the client accepts only fixed values but the contract does not limit them")
			}
			for _, v := range f.Enum {
				if !contains(sh.enum, v) {
					out = append(out, fmt.Sprintf("%s: the server may send %q, which the client type does not know", at, v))
				}
			}
		}
	}
	return out
}
