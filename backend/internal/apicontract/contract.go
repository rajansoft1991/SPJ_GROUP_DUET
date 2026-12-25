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
	// Scope is none, company (/c/{companyID}: the user must hold a grant on the company; an
	// X-Branch-ID header must name a branch they may work in) or group (/g/{groupID}: the user
	// must be able to open at least one company of that group). It must match the router.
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
// old: an endpoint or response removed or changed, stricter access, or a change to the schema an
// endpoint actually uses for its request or for one of its responses.
//
// Schemas are matched by use, not by name: for every endpoint, the old request schema is compared
// with the new request schema, and the old schema of each response status with the new schema of
// the same status, field by field and through nested schemas, arrays and maps. A response may not
// lose a field or loosen one (retyped, nullable, may be absent, a value the old client does not
// know). A request must still accept every body the old one accepted: no new required field, no
// field removed (request bodies are decoded with unknown fields refused), no narrower type, no
// field that was nullable or optional becoming non-null or required, and no value restriction
// added or tightened. A named schema that no endpoint uses any more is not itself a break.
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
			} else if or.Schema != "" {
				d := differ{old: old, new: new, seen: map[string]bool{}}
				out = append(out, d.response(fmt.Sprintf("%s %d response", oe.ID, or.Status), or.Schema, nr.Schema)...)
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
		switch {
		case oe.Request == "" && ne.Request == "":
		case (oe.Request == "") != (ne.Request == ""):
			add("%s: request body added or removed", oe.ID)
		default:
			d := differ{old: old, new: new, seen: map[string]bool{}}
			out = append(out, d.request(oe.ID+" request", oe.Request, ne.Request)...)
		}
	}
	sort.Strings(out)
	return out
}

// differ compares the schema an endpoint used in old with the one it uses in new.
type differ struct {
	old, new *Contract
	seen     map[string]bool // schema pairs already compared, so recursive schemas end
}

// response reports what a client reading old schema o can no longer rely on in new schema n.
func (d differ) response(at, o, n string) []string {
	k := "r:" + o + ">" + n
	if d.seen[k] {
		return nil
	}
	d.seen[k] = true
	oldS, newS := d.old.Schemas[o], d.new.Schemas[n]
	var out []string
	if o != n {
		at += " (" + o + " to " + n + ")"
	}
	for _, f := range sortedKeys(oldS.Fields) {
		nf, ok := newS.Fields[f]
		if !ok {
			out = append(out, at+"."+f+": response field removed")
			continue
		}
		out = append(out, d.respField(at+"."+f, oldS.Fields[f], nf)...)
	}
	return out
}

func (d differ) respField(at string, o, n Field) []string {
	var out []string
	if !respType(o.Type, n.Type) {
		return append(out, fmt.Sprintf("%s: type %s became %s", at, o.Type, n.Type))
	}
	if n.Nullable && !o.Nullable {
		out = append(out, at+": became nullable")
	}
	if n.Optional && !o.Optional {
		out = append(out, at+": may now be absent")
	}
	if len(o.Enum) > 0 {
		if len(n.Enum) == 0 {
			out = append(out, at+": no longer limited to known values")
		}
		for _, v := range n.Enum {
			if !contains(o.Enum, v) {
				out = append(out, fmt.Sprintf("%s: new value %q a client of the old version does not know", at, v))
			}
		}
	}
	if o.Type == "ref" {
		out = append(out, d.response(at, o.Ref, n.Ref)...)
	}
	if o.Items != nil && n.Items != nil {
		out = append(out, d.respField(at+"[]", *o.Items, *n.Items)...)
	}
	return out
}

// request reports bodies a caller of old schema o sent that new schema n would refuse.
func (d differ) request(at, o, n string) []string {
	k := "q:" + o + ">" + n
	if d.seen[k] {
		return nil
	}
	d.seen[k] = true
	oldS, newS := d.old.Schemas[o], d.new.Schemas[n]
	var out []string
	if o != n {
		at += " (" + o + " to " + n + ")"
	}
	for _, f := range sortedKeys(oldS.Fields) {
		nf, ok := newS.Fields[f]
		if !ok {
			out = append(out, at+"."+f+": request field removed; unknown fields are refused, so old callers fail")
			continue
		}
		out = append(out, d.reqField(at+"."+f, oldS.Fields[f], nf)...)
	}
	for _, f := range sortedKeys(newS.Fields) {
		if _, ok := oldS.Fields[f]; !ok && !newS.Fields[f].Optional {
			out = append(out, at+"."+f+": new required request field")
		}
	}
	return out
}

func (d differ) reqField(at string, o, n Field) []string {
	var out []string
	if !reqType(o.Type, n.Type) {
		return append(out, fmt.Sprintf("%s: type %s became %s", at, o.Type, n.Type))
	}
	if o.Nullable && !n.Nullable {
		out = append(out, at+": null no longer accepted")
	}
	if o.Optional && !n.Optional {
		out = append(out, at+": became required")
	}
	if len(n.Enum) > 0 {
		if len(o.Enum) == 0 {
			out = append(out, fmt.Sprintf("%s: now limited to %v", at, n.Enum))
		}
		for _, v := range o.Enum {
			if !contains(n.Enum, v) {
				out = append(out, fmt.Sprintf("%s: request value %q no longer allowed", at, v))
			}
		}
	}
	if o.Type == "ref" {
		out = append(out, d.request(at, o.Ref, n.Ref)...)
	}
	if o.Items != nil && n.Items != nil {
		out = append(out, d.reqField(at+"[]", *o.Items, *n.Items)...)
	}
	return out
}

// respType: a response may keep its type or narrow it (string to uuid or timestamp, number to
// integer); a client of old still reads it.
func respType(o, n string) bool {
	return o == n || (o == "string" && (n == "uuid" || n == "timestamp")) || (o == "number" && n == "integer")
}

// reqType: a request may keep its type or widen it, so everything old callers sent is still taken.
func reqType(o, n string) bool { return respType(n, o) }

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
