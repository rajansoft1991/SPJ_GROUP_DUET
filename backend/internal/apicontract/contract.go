// Package apicontract is F13's versioned API contract. contract.json describes the foundation
// endpoints of /api/v1 (method, path, access, scope, request and response fields with their
// types and nullability, errors and the tables a call may change). The package checks a live
// response against it, compares two versions of it for breaking changes, compares it with the
// client's TypeScript types, and builds the route inventory from the registered router.
package apicontract

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Field describes one JSON value.
type Field struct {
	// Type is string, uuid, timestamp, boolean, integer, number, object (any JSON object), array,
	// map (an object with free keys) or ref (a named schema).
	Type     string   `json:"type"`
	Ref      string   `json:"ref,omitempty"`
	Items    *Field   `json:"items,omitempty"` // array elements and map values
	Nullable bool     `json:"nullable,omitempty"`
	Optional bool     `json:"optional,omitempty"` // may be absent
	Enum     []string `json:"enum,omitempty"`
	Doc      string   `json:"doc,omitempty"`
}

// Schema is a named JSON object. Client names the TypeScript type that reads it.
type Schema struct {
	Client string           `json:"client,omitempty"`
	Doc    string           `json:"doc,omitempty"`
	Fields map[string]Field `json:"fields"`
}

// Response is one answer an endpoint gives.
type Response struct {
	Status int      `json:"status"`
	Schema string   `json:"schema,omitempty"` // empty: no body
	Codes  []string `json:"codes,omitempty"`  // error codes for an Error body
	When   string   `json:"when"`
	// Writes lists tables this answer may change although it is not a success, such as a failed
	// sign-in that counts the failure and is audited. Every other refusal changes nothing.
	Writes []string `json:"writes,omitempty"`
	// CoveredBy names, for an error code the foundation contract test cannot reach on a running
	// server, the test that does ("internal/backup TestGuardAnswers"). Every other declared code
	// must be reached by the contract test itself.
	CoveredBy map[string]string `json:"coveredBy,omitempty"`
}

// Endpoint is one route of the contract.
type Endpoint struct {
	ID     string `json:"id"`
	Method string `json:"method"`
	Path   string `json:"path"` // below /api/v1, with chi parameters such as {companyID}
	// Access is public, session, password-current (session and no pending password change) or
	// mfa-ready (also two-step sign-in set up when required). It must match the router.
	Access string `json:"access"`
	// Scope is none or company (/c/{companyID}: the user must hold a grant on the company; an
	// X-Branch-ID header must name a branch they may work in). It must match the router.
	Scope      string     `json:"scope"`
	Permission string     `json:"permission"`
	Request    string     `json:"request,omitempty"` // schema of the JSON body
	Responses  []Response `json:"responses"`
	// Writes lists the tables a successful call may change; every other call changes none.
	Writes        []string `json:"writes"`
	Pagination    string   `json:"pagination"`
	Compatibility string   `json:"compatibility"`
	Clients       []string `json:"clients"` // frontend files that call it, relative to frontend/src
	Doc           string   `json:"doc,omitempty"`
}

// Contract is contract.json.
type Contract struct {
	Version   string            `json:"version"`
	Base      string            `json:"base"`
	Rules     []string          `json:"rules"`
	Gaps      []string          `json:"gaps"`
	Schemas   map[string]Schema `json:"schemas"`
	Endpoints []Endpoint        `json:"endpoints"`
}

// Load reads a contract and checks it is well formed.
func Load(path string) (*Contract, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(b)
}

// Parse decodes a contract and checks it is well formed.
func Parse(b []byte) (*Contract, error) {
	var c Contract
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&c); err != nil {
		return nil, err
	}
	if errs := c.wellFormed(); len(errs) > 0 {
		return nil, fmt.Errorf("contract: %s", strings.Join(errs, "; "))
	}
	return &c, nil
}

var types = map[string]bool{"string": true, "uuid": true, "timestamp": true, "boolean": true, "integer": true,
	"number": true, "object": true, "array": true, "map": true, "ref": true}

func (c *Contract) wellFormed() []string {
	var errs []string
	var field func(where string, f Field)
	field = func(where string, f Field) {
		if !types[f.Type] {
			errs = append(errs, where+": unknown type "+f.Type)
		}
		if f.Type == "ref" {
			if _, ok := c.Schemas[f.Ref]; !ok {
				errs = append(errs, where+": unknown schema "+f.Ref)
			}
		}
		if f.Type == "array" || f.Type == "map" {
			if f.Items == nil {
				errs = append(errs, where+": "+f.Type+" needs items")
			} else {
				field(where+"[]", *f.Items)
			}
		}
	}
	for n, s := range c.Schemas {
		for k, f := range s.Fields {
			field(n+"."+k, f)
		}
	}
	seen := map[string]bool{}
	for _, e := range c.Endpoints {
		if seen[e.ID] {
			errs = append(errs, "duplicate endpoint "+e.ID)
		}
		seen[e.ID] = true
		if e.Request != "" {
			if _, ok := c.Schemas[e.Request]; !ok {
				errs = append(errs, e.ID+": unknown request schema "+e.Request)
			}
		}
		if len(e.Responses) == 0 {
			errs = append(errs, e.ID+": no responses")
		}
		for _, r := range e.Responses {
			if _, ok := c.Schemas[r.Schema]; r.Schema != "" && !ok {
				errs = append(errs, fmt.Sprintf("%s %d: unknown schema %s", e.ID, r.Status, r.Schema))
			}
			for code, test := range r.CoveredBy {
				if !contains(r.Codes, code) {
					errs = append(errs, fmt.Sprintf("%s %d: coveredBy names code %s, which the response does not declare", e.ID, r.Status, code))
				}
				if pkg, name, ok := strings.Cut(test, " "); !ok || !strings.HasPrefix(pkg, "internal/") || !strings.HasPrefix(name, "Test") {
					errs = append(errs, fmt.Sprintf("%s %d: coveredBy %q must be \"internal/<package> Test<Name>\"", e.ID, r.Status, test))
				}
			}
			if len(r.CoveredBy) > 0 && len(r.CoveredBy) >= len(r.Codes) {
				errs = append(errs, fmt.Sprintf("%s %d: at least one code must be reached by the contract test itself", e.ID, r.Status))
			}
		}
		if e.Writes == nil || e.Clients == nil {
			errs = append(errs, e.ID+": writes and clients must be listed (empty lists allowed)")
		}
	}
	sort.Strings(errs)
	return errs
}

// Endpoint returns the endpoint with this id.
func (c *Contract) Endpoint(id string) *Endpoint {
	for i := range c.Endpoints {
		if c.Endpoints[i].ID == id {
			return &c.Endpoints[i]
		}
	}
	return nil
}

// Response returns the endpoint's response for a status.
func (e *Endpoint) Response(status int) *Response {
	for i := range e.Responses {
		if e.Responses[i].Status == status {
			return &e.Responses[i]
		}
	}
	return nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// Validate checks a decoded JSON value against a field. Every field of a schema must be present
// (unless optional) with its type, and the value may hold no field the contract does not list.
func (c *Contract) Validate(f Field, v any, at string) []string {
	var errs []string
	bad := func(format string, a ...any) { errs = append(errs, at+": "+fmt.Sprintf(format, a...)) }
	if v == nil {
		if !f.Nullable {
			bad("is null but the contract says it is never null")
		}
		return errs
	}
	switch f.Type {
	case "string", "uuid", "timestamp":
		s, ok := v.(string)
		if !ok {
			bad("want %s, got %T", f.Type, v)
			break
		}
		if f.Type == "uuid" && !uuidRe.MatchString(s) {
			bad("%q is not a UUID", s)
		}
		if f.Type == "timestamp" {
			if _, err := time.Parse(time.RFC3339Nano, s); err != nil {
				bad("%q is not an RFC 3339 time", s)
			}
		}
		if len(f.Enum) > 0 && !contains(f.Enum, s) {
			bad("%q is not one of %v", s, f.Enum)
		}
	case "boolean":
		if _, ok := v.(bool); !ok {
			bad("want boolean, got %T", v)
		}
	case "integer", "number":
		n, ok := v.(float64)
		if !ok {
			bad("want %s, got %T", f.Type, v)
		} else if f.Type == "integer" && n != float64(int64(n)) {
			bad("want integer, got %v", n)
		}
	case "object":
		if _, ok := v.(map[string]any); !ok {
			bad("want object, got %T", v)
		}
	case "array":
		a, ok := v.([]any)
		if !ok {
			bad("want array, got %T", v)
			break
		}
		for i, x := range a {
			errs = append(errs, c.Validate(*f.Items, x, fmt.Sprintf("%s[%d]", at, i))...)
		}
	case "map":
		m, ok := v.(map[string]any)
		if !ok {
			bad("want object map, got %T", v)
			break
		}
		for _, k := range sortedKeys(m) {
			errs = append(errs, c.Validate(*f.Items, m[k], at+"["+k+"]")...)
		}
	case "ref":
		errs = append(errs, c.ValidateSchema(f.Ref, v, at)...)
	}
	return errs
}

// ValidateSchema checks a value against a named schema.
func (c *Contract) ValidateSchema(name string, v any, at string) []string {
	s, ok := c.Schemas[name]
	if !ok {
		return []string{at + ": unknown schema " + name}
	}
	m, ok := v.(map[string]any)
	if !ok {
		return []string{fmt.Sprintf("%s: want %s object, got %T", at, name, v)}
	}
	var errs []string
	for _, k := range sortedKeys(s.Fields) {
		f := s.Fields[k]
		x, present := m[k]
		if !present {
			if !f.Optional {
				errs = append(errs, at+"."+k+": missing")
			}
			continue
		}
		errs = append(errs, c.Validate(f, x, at+"."+k)...)
	}
	for _, k := range sortedKeys(m) {
		if _, ok := s.Fields[k]; !ok {
			errs = append(errs, at+"."+k+": not in the contract (add it to "+name+")")
		}
	}
	return errs
}

// Breaking lists the changes from old to new that would break a client or caller of version
// old: an endpoint or response removed or changed, a response field removed, retyped, made
// nullable or optional, a request field added as required or an allowed value removed, or
// stricter access.
func Breaking(old, new *Contract) []string {
	var out []string
	add := func(format string, a ...any) { out = append(out, fmt.Sprintf(format, a...)) }
	if old.Version != new.Version {
		return nil // a new version is a new contract; the old one is kept by its own path
	}
	rank := map[string]int{"public": 0, "session": 1, "password-current": 2, "mfa-ready": 3}
	for _, oe := range old.Endpoints {
		ne := new.Endpoint(oe.ID)
		if ne == nil {
			add("%s: endpoint removed", oe.ID)
			continue
		}
		if oe.Method != ne.Method || oe.Path != ne.Path {
			add("%s: %s %s became %s %s", oe.ID, oe.Method, oe.Path, ne.Method, ne.Path)
		}
		if rank[ne.Access] > rank[oe.Access] || (oe.Scope == "none" && ne.Scope != "none") {
			add("%s: access became stricter (%s/%s to %s/%s)", oe.ID, oe.Access, oe.Scope, ne.Access, ne.Scope)
		}
		for _, or := range oe.Responses {
			nr := ne.Response(or.Status)
			if nr == nil {
				add("%s: response %d removed", oe.ID, or.Status)
				continue
			}
			if (or.Schema == "") != (nr.Schema == "") {
				add("%s %d: body added or removed", oe.ID, or.Status)
			}
			for _, code := range or.Codes {
				if !contains(nr.Codes, code) {
					add("%s %d: error code %s removed", oe.ID, or.Status, code)
				}
			}
		}
		for _, nr := range ne.Responses {
			if oe.Response(nr.Status) == nil && nr.Status < 300 {
				add("%s: new success status %d", oe.ID, nr.Status)
			}
		}
		if oe.Request != "" || ne.Request != "" {
			if (oe.Request == "") != (ne.Request == "") {
				add("%s: request body added or removed", oe.ID)
			}
		}
	}
	// Schemas are compared by how they are used: response schemas may not lose or loosen a
	// field; request schemas may not gain a required field or lose an allowed value.
	resp, req := map[string]bool{}, map[string]bool{}
	var mark func(c *Contract, name string, into map[string]bool)
	mark = func(c *Contract, name string, into map[string]bool) {
		if into[name] {
			return
		}
		into[name] = true
		for _, f := range c.Schemas[name].Fields {
			for g := &f; g != nil; g = g.Items {
				if g.Type == "ref" {
					mark(c, g.Ref, into)
				}
			}
		}
	}
	for _, e := range old.Endpoints {
		for _, r := range e.Responses {
			if r.Schema != "" {
				mark(old, r.Schema, resp)
			}
		}
		if e.Request != "" {
			mark(old, e.Request, req)
		}
	}
	for _, name := range sortedKeys(old.Schemas) {
		ns, ok := new.Schemas[name]
		if !ok {
			add("schema %s removed", name)
			continue
		}
		prev := old.Schemas[name]
		if resp[name] {
			for _, k := range sortedKeys(prev.Fields) {
				nf, ok := ns.Fields[k]
				if !ok {
					add("%s.%s: response field removed", name, k)
					continue
				}
				out = append(out, looser(name+"."+k, prev.Fields[k], nf)...)
			}
		}
		if req[name] {
			for _, k := range sortedKeys(ns.Fields) {
				of, ok := prev.Fields[k]
				if !ok && !ns.Fields[k].Optional {
					add("%s.%s: new required request field", name, k)
				}
				if ok {
					for _, v := range of.Enum {
						if len(ns.Fields[k].Enum) > 0 && !contains(ns.Fields[k].Enum, v) {
							add("%s.%s: request value %q no longer allowed", name, k, v)
						}
					}
				}
			}
		}
	}
	sort.Strings(out)
	return out
}

// looser reports a response field that a client of old can no longer rely on.
func looser(at string, o, n Field) []string {
	var out []string
	if o.Type != n.Type || o.Ref != n.Ref {
		out = append(out, fmt.Sprintf("%s: type %s%s became %s%s", at, o.Type, o.Ref, n.Type, n.Ref))
		return out
	}
	if n.Nullable && !o.Nullable {
		out = append(out, at+": became nullable")
	}
	if n.Optional && !o.Optional {
		out = append(out, at+": may now be absent")
	}
	if len(o.Enum) > 0 {
		for _, v := range n.Enum {
			if !contains(o.Enum, v) {
				out = append(out, fmt.Sprintf("%s: new value %q a client of the old version does not know", at, v))
			}
		}
		if len(n.Enum) == 0 {
			out = append(out, at+": no longer limited to known values")
		}
	}
	if o.Items != nil && n.Items != nil {
		out = append(out, looser(at+"[]", *o.Items, *n.Items)...)
	}
	return out
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}
