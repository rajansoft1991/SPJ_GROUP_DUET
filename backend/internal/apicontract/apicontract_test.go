package apicontract

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const base = `{
 "version": "v1", "base": "/api/v1", "rules": [], "gaps": [],
 "schemas": {
  "Thing": {"client": "lib/types.ts#Thing", "fields": {
   "id": {"type": "uuid"},
   "name": {"type": "string"},
   "note": {"type": "string", "nullable": true},
   "mode": {"type": "string", "enum": ["a", "b"]},
   "tags": {"type": "array", "items": {"type": "string"}, "optional": true},
   "nested": {"type": "object"}
  }},
  "Error": {"fields": {"error": {"type": "object"}}}
 },
 "endpoints": [
  {"id": "thing", "method": "GET", "path": "/thing", "access": "session", "scope": "none",
   "responses": [{"status": 200, "schema": "Thing"}, {"status": 401, "schema": "Error", "codes": ["unauthenticated"]}],
   "writes": [], "clients": ["lib/types.ts"]}
 ]
}`

func mustParse(t *testing.T, s string) *Contract {
	t.Helper()
	c, err := Parse([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// edit applies f to the JSON form of base and parses the result.
func edit(t *testing.T, f func(m map[string]any)) *Contract {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(base), &m); err != nil {
		t.Fatal(err)
	}
	f(m)
	b, _ := json.Marshal(m)
	return mustParse(t, string(b))
}

func thing(m map[string]any) map[string]any {
	return m["schemas"].(map[string]any)["Thing"].(map[string]any)["fields"].(map[string]any)
}

func endpoint(m map[string]any) map[string]any {
	return m["endpoints"].([]any)[0].(map[string]any)
}

func TestParseRejectsMalformed(t *testing.T) {
	for name, s := range map[string]string{
		"unknown key":   strings.Replace(base, `"gaps": []`, `"gaps": [], "extra": 1`, 1),
		"unknown type":  strings.Replace(base, `{"type": "uuid"}`, `{"type": "uuidish"}`, 1),
		"missing ref":   strings.Replace(base, `"schema": "Thing"`, `"schema": "Nope"`, 1),
		"nil writes":    strings.Replace(base, `"writes": [],`, ``, 1),
		"no responses":  strings.Replace(base, `"responses": [{"status": 200, "schema": "Thing"}, {"status": 401, "schema": "Error", "codes": ["unauthenticated"]}]`, `"responses": []`, 1),
		"array no item": strings.Replace(base, `"items": {"type": "string"}, `, ``, 1),
	} {
		if _, err := Parse([]byte(s)); err == nil {
			t.Errorf("%s: parsed, want an error", name)
		}
	}
}

func TestValidateSchema(t *testing.T) {
	c := mustParse(t, base)
	good := map[string]any{"id": "0b8f3a2e-6d1c-4c55-9f3e-2a1b0c9d8e7f", "name": "n", "note": nil, "mode": "a", "nested": map[string]any{}}
	if p := c.ValidateSchema("Thing", good, "$"); len(p) != 0 {
		t.Fatalf("good value refused: %v", p)
	}
	cases := map[string]func(v map[string]any){
		"missing field":     func(v map[string]any) { delete(v, "name") },
		"extra field":       func(v map[string]any) { v["department"] = "x" },
		"bad uuid":          func(v map[string]any) { v["id"] = "42" },
		"null not nullable": func(v map[string]any) { v["name"] = nil },
		"bad enum":          func(v map[string]any) { v["mode"] = "c" },
		"wrong type":        func(v map[string]any) { v["tags"] = "x" },
		"bad item":          func(v map[string]any) { v["tags"] = []any{1.0} },
	}
	for name, f := range cases {
		v := map[string]any{}
		for k, x := range good {
			v[k] = x
		}
		f(v)
		if p := c.ValidateSchema("Thing", v, "$"); len(p) == 0 {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBreaking(t *testing.T) {
	old := mustParse(t, base)
	if b := Breaking(old, mustParse(t, base)); len(b) != 0 {
		t.Fatalf("same contract reported breaking: %v", b)
	}
	compatible := map[string]func(m map[string]any){
		"new optional field": func(m map[string]any) { thing(m)["extra"] = map[string]any{"type": "string", "optional": true} },
		"new response field": func(m map[string]any) { thing(m)["extra"] = map[string]any{"type": "string"} },
		"new error code": func(m map[string]any) {
			r := endpoint(m)["responses"].([]any)[1].(map[string]any)
			r["codes"] = []any{"unauthenticated", "token_expired"}
		},
	}
	for name, f := range compatible {
		if b := Breaking(old, edit(t, f)); len(b) != 0 {
			t.Errorf("%s reported breaking: %v", name, b)
		}
	}
	breaking := map[string]func(m map[string]any){
		"field removed":   func(m map[string]any) { delete(thing(m), "name") },
		"field retyped":   func(m map[string]any) { thing(m)["name"] = map[string]any{"type": "integer"} },
		"became nullable": func(m map[string]any) { thing(m)["name"] = map[string]any{"type": "string", "nullable": true} },
		"became optional": func(m map[string]any) { thing(m)["name"] = map[string]any{"type": "string", "optional": true} },
		"new enum value": func(m map[string]any) {
			thing(m)["mode"] = map[string]any{"type": "string", "enum": []any{"a", "b", "c"}}
		},
		"endpoint removed": func(m map[string]any) { m["endpoints"] = []any{} },
		"path moved":       func(m map[string]any) { endpoint(m)["path"] = "/thing2" },
		"stricter access":  func(m map[string]any) { endpoint(m)["access"] = "mfa-ready" },
		"code removed": func(m map[string]any) {
			endpoint(m)["responses"].([]any)[1].(map[string]any)["codes"] = []any{"token_expired"}
		},
	}
	for name, f := range breaking {
		if b := Breaking(old, edit(t, f)); len(b) == 0 {
			t.Errorf("%s not reported as breaking", name)
		}
	}
}

func TestClientMismatches(t *testing.T) {
	c := mustParse(t, base)
	if p, err := ClientMismatches(c, "testdata/fe"); err != nil || len(p) != 0 {
		t.Fatalf("matching client: %v %v", p, err)
	}
	// The client reads a field that the contract does not promise.
	c2 := edit(t, func(m map[string]any) { delete(thing(m), "note") })
	if p, _ := ClientMismatches(c2, "testdata/fe"); len(p) == 0 {
		t.Error("client field missing from the contract was not reported")
	}
	// The contract allows null where the client does not expect it.
	c3 := edit(t, func(m map[string]any) { thing(m)["name"] = map[string]any{"type": "string", "nullable": true} })
	if p, _ := ClientMismatches(c3, "testdata/fe"); len(p) == 0 {
		t.Error("nullable field the client treats as present was not reported")
	}
	// An enum value the client does not know.
	c4 := edit(t, func(m map[string]any) {
		thing(m)["mode"] = map[string]any{"type": "string", "enum": []any{"a", "b", "c"}}
	})
	if p, _ := ClientMismatches(c4, "testdata/fe"); len(p) == 0 {
		t.Error("unknown enum value was not reported")
	}
}

func TestScanAndMatch(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dir, "lib", "a.ts"), []byte("export const f = () => api<X>(`/c/${companyId}/me/permissions`);\nconst g = () => api(\"/me\");\n"), 0o644)
	cs, err := ScanCallers(dir)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, c := range cs {
		paths = append(paths, c.Path)
	}
	got := strings.Join(paths, ",")
	if !strings.Contains(got, "/c/*/me/permissions") || !strings.Contains(got, "/me") {
		t.Fatalf("callers = %s", got)
	}
	if !Matches("/c/*/me/permissions", "/c/{companyID}/me/permissions") || Matches("/c/*/me", "/c/{companyID}/me/permissions") {
		t.Error("Matches")
	}
	routes := []Route{{Method: "GET", Path: "/me", Access: "session", Scope: "none"}}
	_, problems := Build(routes, []Caller{{File: "x.ts", Path: "/nope", Exact: true}}, &Contract{})
	if len(problems) == 0 {
		t.Error("a caller of an unregistered path was not reported")
	}
	r := Classify("GET", "/api/v1/c/{companyID}/x", []string{"spjerp/internal/auth.(*Service).Authenticate-fm", "spjerp/internal/auth.RequireMFAReady", "spjerp/internal/authz.(*Engine).CompanyScope-fm", "spjerp/internal/authz.Require.func1", "spjerp/internal/sales.mystery"})
	if r.Access != "mfa-ready" || r.Scope != "company" || !r.Checked || len(r.Unknown) != 1 {
		t.Errorf("Classify = %+v", r)
	}
}

// TestNoBreakingChange compares contract.json with the copy on main (CI passes its path in
// SPJ_CONTRACT_BASE). A v1 change that would break a v1 client fails here.
func TestNoBreakingChange(t *testing.T) {
	base := os.Getenv("SPJ_CONTRACT_BASE")
	if base == "" {
		t.Skip("SPJ_CONTRACT_BASE is not set")
	}
	old, err := Load(base)
	if err != nil {
		t.Fatal(err)
	}
	cur, err := Load("contract.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range Breaking(old, cur) {
		t.Errorf("breaking change to API %s: %s", cur.Version, b)
	}
}

// TestContractFileIsWellFormed loads the real contract.
func TestContractFileIsWellFormed(t *testing.T) {
	c, err := Load("contract.json")
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != "v1" || c.Base != "/api/v1" || len(c.Endpoints) == 0 || len(c.Gaps) == 0 {
		t.Fatalf("contract = %s %s with %d endpoints and %d gaps", c.Version, c.Base, len(c.Endpoints), len(c.Gaps))
	}
}

// TestBreakingOnCurrentContract changes the real v1 contract one thing at a time, keeping every
// named schema present, so the comparison must follow the schema each endpoint actually uses
// (Correction Round 1 of PR #42, finding 2). It needs no copy of main, so it runs on every PR,
// including the first one where main has no contract yet.
func TestBreakingOnCurrentContract(t *testing.T) {
	raw, err := os.ReadFile("contract.json")
	if err != nil {
		t.Fatal(err)
	}
	old := mustParse(t, string(raw))
	change := func(f func(m map[string]any)) *Contract {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			t.Fatal(err)
		}
		f(m)
		b, _ := json.Marshal(m)
		return mustParse(t, string(b))
	}
	fields := func(m map[string]any, schema string) map[string]any {
		return m["schemas"].(map[string]any)[schema].(map[string]any)["fields"].(map[string]any)
	}
	login := func(m map[string]any) map[string]any {
		for _, e := range m["endpoints"].([]any) {
			if e.(map[string]any)["id"] == "auth.login" {
				return e.(map[string]any)
			}
		}
		t.Fatal("auth.login is not in the contract")
		return nil
	}
	status := func(e map[string]any, code float64) map[string]any {
		for _, r := range e["responses"].([]any) {
			if r.(map[string]any)["status"] == code {
				return r.(map[string]any)
			}
		}
		t.Fatalf("no response %v", code)
		return nil
	}
	if b := Breaking(old, change(func(map[string]any) {})); len(b) != 0 {
		t.Fatalf("unchanged contract reported breaking: %v", b)
	}
	breaking := []struct {
		name, want string
		f          func(m map[string]any)
	}{
		{"auth.login 200 LoginResponse to Preferences", "auth.login 200 response (LoginResponse to Preferences).challenge: response field removed",
			func(m map[string]any) { status(login(m), 200)["schema"] = "Preferences" }},
		{"auth.login request LoginRequest to EmailRequest", "auth.login request (LoginRequest to EmailRequest).password: request field removed",
			func(m map[string]any) { login(m)["request"] = "EmailRequest" }},
		{"LoginRequest.email string to number", "auth.login request.email: type string became number",
			func(m map[string]any) { fields(m, "LoginRequest")["email"] = map[string]any{"type": "number"} }},
		{"LoginRequest.password removed", "auth.login request.password: request field removed",
			func(m map[string]any) { delete(fields(m, "LoginRequest"), "password") }},
		{"LoginRequest.email narrowed to one value", "auth.login request.email: now limited to [a@example.test]",
			func(m map[string]any) {
				fields(m, "LoginRequest")["email"] = map[string]any{"type": "string", "enum": []any{"a@example.test"}}
			}},
		{"positive control: Preferences.theme removed", ".theme: response field removed",
			func(m map[string]any) { delete(fields(m, "Preferences"), "theme") }},
		{"enum narrowed on a schema that is also a request body", "me.preferences.put request.theme: request value \"system\" no longer allowed",
			func(m map[string]any) {
				fields(m, "Preferences")["theme"] = map[string]any{"type": "string", "enum": []any{"dark", "light"}}
			}},
		{"request field became required", "auth.login request.password: became required",
			func(m map[string]any) {
				fields(m, "LoginRequest")["password"] = map[string]any{"type": "string", "optional": true}
			}},
	}
	for _, c := range breaking {
		t.Run("breaking/"+c.name, func(t *testing.T) {
			o, n := old, change(c.f)
			if c.name == "request field became required" {
				o, n = n, old // optional in the old version, required in the new
			}
			b := Breaking(o, n)
			found := false
			for _, x := range b {
				if strings.Contains(x, c.want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("want a finding containing %q, got %v", c.want, b)
			}
		})
	}
	compatible := []struct {
		name string
		f    func(m map[string]any)
	}{
		{"new optional request field", func(m map[string]any) {
			fields(m, "LoginRequest")["remember"] = map[string]any{"type": "boolean", "optional": true}
		}},
		{"request field becomes optional", func(m map[string]any) {
			fields(m, "LoginRequest")["password"] = map[string]any{"type": "string", "optional": true}
		}},
		{"request field accepts null", func(m map[string]any) {
			fields(m, "LoginRequest")["email"] = map[string]any{"type": "string", "nullable": true}
		}},
		{"new response field", func(m map[string]any) {
			fields(m, "LoginResponse")["hint"] = map[string]any{"type": "string", "optional": true}
		}},
		{"response-only enum narrowed", func(m map[string]any) {
			fields(m, "Branch")["kind"] = map[string]any{"type": "string", "enum": []any{"branch", "head_office"}}
		}},
		{"same shape under a new name", func(m map[string]any) {
			s := m["schemas"].(map[string]any)
			s["SignInRequest"] = s["LoginRequest"]
			login(m)["request"] = "SignInRequest"
		}},
	}
	for _, c := range compatible {
		t.Run("compatible/"+c.name, func(t *testing.T) {
			if b := Breaking(old, change(c.f)); len(b) != 0 {
				t.Fatalf("compatible change reported breaking: %v", b)
			}
		})
	}
}
