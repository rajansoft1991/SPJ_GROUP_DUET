package main

import (
	"flag"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"spjerp/internal/apicontract"
	"spjerp/internal/config"
)

var updateRoutes = flag.Bool("update", false, "rewrite the generated part of docs/API_ROUTES.md")

const (
	contractFile = "../../internal/apicontract/contract.json"
	frontendSrc  = "../../../frontend/src"
	routesDoc    = "../../../docs/API_ROUTES.md"
	routesBegin  = "<!-- apicontract:routes:begin -->"
	routesEnd    = "<!-- apicontract:routes:end -->"
)

// registeredRoutes builds the API's real router, without a database, and lists its routes.
func registeredRoutes(t *testing.T) []apicontract.Route {
	t.Helper()
	cfg := config.Config{BackupDir: t.TempDir(), MaintenanceDatabaseURL: "postgres://nobody@localhost/none_test", JWTSecret: []byte(strings.Repeat("x", 40))}
	s, err := newServer(cfg, nil, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []apicontract.Route
	err = chi.Walk(s.router, func(method, route string, _ http.Handler, mws ...func(http.Handler) http.Handler) error {
		var names []string
		for _, m := range mws {
			names = append(names, runtime.FuncForPC(reflect.ValueOf(m).Pointer()).Name())
		}
		r := apicontract.Classify(method, strings.TrimSuffix(route, "/"), names)
		for _, u := range r.Unknown {
			t.Errorf("%s %s: middleware %s is not classified; add it to permissionMW or plainMW in internal/apicontract/routes.go", method, route, u)
		}
		out = append(out, r)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Path != out[j].Path {
			return out[i].Path < out[j].Path
		}
		return out[i].Method < out[j].Method
	})
	return out
}

// TestRouteInventory derives the route inventory from the registered router, checks that every
// contract endpoint is registered with the access and scope the contract states, that every
// frontend call with a known path reaches a registered route, and keeps docs/API_ROUTES.md in step.
func TestRouteInventory(t *testing.T) {
	routes := registeredRoutes(t)
	if len(routes) < 200 {
		t.Fatalf("only %d routes found; the router walk looks incomplete", len(routes))
	}
	c, err := apicontract.Load(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	callers, err := apicontract.ScanCallers(frontendSrc)
	if err != nil {
		t.Fatal(err)
	}
	inv, problems := apicontract.Build(routes, callers, c)
	for _, p := range problems {
		t.Error(p)
	}
	b, err := os.ReadFile(routesDoc)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.ReplaceAll(string(b), "\r\n", "\n")
	i, j := strings.Index(doc, routesBegin), strings.Index(doc, routesEnd)
	if i < 0 || j < i {
		t.Fatalf("%s has no inventory markers", routesDoc)
	}
	want := routesBegin + "\n" + inv.Doc() + routesEnd
	if doc[i:j+len(routesEnd)] == want {
		return
	}
	if *updateRoutes {
		if err := os.WriteFile(routesDoc, []byte(doc[:i]+want+doc[j+len(routesEnd):]), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	t.Fatalf("the inventory in %s is out of date; run go test ./cmd/api/ -run TestRouteInventory -update", routesDoc)
}

// TestClientTypesMatchContract checks the frontend's TypeScript types against the contract.
func TestClientTypesMatchContract(t *testing.T) {
	c, err := apicontract.Load(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	ms, err := apicontract.ClientMismatches(c, frontendSrc)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms {
		t.Error(m)
	}
}

// TestCoveredByTestsExist checks that every test the contract names for a code the contract test
// cannot reach (coveredBy) exists in the package it names.
func TestCoveredByTestsExist(t *testing.T) {
	c, err := apicontract.Load(contractFile)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range c.Endpoints {
		for _, r := range e.Responses {
			for code, ref := range r.CoveredBy {
				pkg, name, _ := strings.Cut(ref, " ")
				files, err := filepath.Glob(filepath.Join("../..", pkg, "*_test.go"))
				if err != nil || len(files) == 0 {
					t.Errorf("%s %d %s: no test files in %s", e.ID, r.Status, code, pkg)
					continue
				}
				found := false
				for _, f := range files {
					b, err := os.ReadFile(f)
					if err != nil {
						t.Fatal(err)
					}
					if strings.Contains(string(b), "\nfunc "+name+"(t *testing.T)") {
						found = true
					}
				}
				if !found {
					t.Errorf("%s %d %s: %s has no test %s", e.ID, r.Status, code, pkg, name)
				}
				n++
			}
		}
	}
	if n == 0 {
		t.Fatal("the contract names no coveredBy test; this check would prove nothing")
	}
}
