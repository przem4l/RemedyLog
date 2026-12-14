package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// routeInfo is one route registered in SetupRouter and the gate wrapped
// around its handler.
type routeInfo struct {
	pattern string // "METHOD /path/{param}", exactly as registered
	gate    string // gatePublic, gateAuth, or a role name for middlewareRequireRole
}

const (
	gatePublic = "public"
	gateAuth   = "auth"
)

// registeredRoutes parses main.go and returns every pattern passed to
// mux.Handle or mux.HandleFunc inside SetupRouter, with its gate. It reads
// the source, so a route added to the router is seen here without any list
// to keep in sync. It fails closed: a ServeMux use it cannot see through
// (mux passed to a helper, aliased, or captured; Handle/HandleFunc anywhere
// else in the package) or a handler expression it does not recognise stops
// the test instead of being skipped or classified as public.
func registeredRoutes(t *testing.T) []routeInfo {
	t.Helper()
	fset := token.NewFileSet()
	checkNoRoutesOutsideSetupRouter(t, fset)
	file, err := parser.ParseFile(fset, "main.go", nil, 0)
	if err != nil {
		t.Fatalf("parse main.go: %v", err)
	}
	fn := setupRouterDecl(file)
	if fn == nil {
		t.Fatal("SetupRouter not found in main.go")
	}
	muxName := checkMuxStaysInSetupRouter(t, fset, fn)
	var routes []routeInfo
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		if !ok || (sel.Sel.Name != "Handle" && sel.Sel.Name != "HandleFunc") {
			return true
		}
		if x, ok := sel.X.(*ast.Ident); !ok || x.Name != muxName {
			t.Fatalf("%s: %s called on something other than %s", fset.Position(call.Pos()), sel.Sel.Name, muxName)
		}
		if len(call.Args) != 2 {
			t.Fatalf("%s: mux.%s with %d args", fset.Position(call.Pos()), sel.Sel.Name, len(call.Args))
		}
		lit, ok := call.Args[0].(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			t.Fatalf("%s: route pattern is not a string literal", fset.Position(call.Pos()))
		}
		pattern, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("%s: unquote pattern: %v", fset.Position(call.Pos()), err)
		}
		routes = append(routes, routeInfo{pattern: pattern, gate: routeGate(t, fset, call.Args[1])})
		return true
	})
	if len(routes) == 0 {
		t.Fatal("no routes found in SetupRouter")
	}
	return routes
}

func setupRouterDecl(file *ast.File) *ast.FuncDecl {
	for _, decl := range file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "SetupRouter" {
			return fn
		}
	}
	return nil
}

// checkMuxStaysInSetupRouter finds the ServeMux variable of SetupRouter
// (`mux := http.NewServeMux()`) and fails if it is used other than as the
// receiver of Handle/HandleFunc or inside the final return statement, so no
// route can be registered where registeredRoutes does not look. It returns
// the variable name. Uses are matched by name, so a shadowing variable of
// the same name also fails the check (closed, not open).
func checkMuxStaysInSetupRouter(t *testing.T, fset *token.FileSet, fn *ast.FuncDecl) string {
	t.Helper()
	var muxName string
	for _, stmt := range fn.Body.List {
		as, ok := stmt.(*ast.AssignStmt)
		if !ok || len(as.Lhs) != 1 || len(as.Rhs) != 1 {
			continue
		}
		call, ok := as.Rhs[0].(*ast.CallExpr)
		if !ok {
			continue
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "NewServeMux" {
			if muxName != "" {
				t.Fatalf("%s: SetupRouter builds more than one ServeMux", fset.Position(as.Pos()))
			}
			id, ok := as.Lhs[0].(*ast.Ident)
			if !ok {
				t.Fatalf("%s: ServeMux is not assigned to a plain variable", fset.Position(as.Pos()))
			}
			muxName = id.Name
		}
	}
	if muxName == "" {
		t.Fatal("SetupRouter: no `mux := http.NewServeMux()` found")
	}
	last, ok := fn.Body.List[len(fn.Body.List)-1].(*ast.ReturnStmt)
	if !ok {
		t.Fatal("SetupRouter does not end with a return statement")
	}
	allowed := map[*ast.Ident]bool{}
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 {
				if id, ok := n.Lhs[0].(*ast.Ident); ok && id.Name == muxName && n.Tok == token.DEFINE {
					allowed[id] = true
				}
			}
		case *ast.SelectorExpr:
			if id, ok := n.X.(*ast.Ident); ok && id.Name == muxName && (n.Sel.Name == "Handle" || n.Sel.Name == "HandleFunc") {
				allowed[id] = true
			}
		case *ast.ReturnStmt:
			if n == last {
				ast.Inspect(n, func(m ast.Node) bool {
					if id, ok := m.(*ast.Ident); ok && id.Name == muxName {
						allowed[id] = true
					}
					return true
				})
			}
		}
		return true
	})
	ast.Inspect(fn.Body, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && id.Name == muxName && !allowed[id] {
			t.Fatalf("%s: %s escapes SetupRouter (passed, aliased, or used outside Handle/HandleFunc); routes registered through it would bypass the RBAC matrix", fset.Position(id.Pos()), muxName)
		}
		return true
	})
	return muxName
}

// checkNoRoutesOutsideSetupRouter fails if any non-test Go file of this
// package calls a method named Handle or HandleFunc outside SetupRouter
// (a helper that registers routes, http.HandleFunc on the default mux).
func checkNoRoutesOutsideSetupRouter(t *testing.T, fset *token.FileSet) {
	t.Helper()
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", path, err)
		}
		for _, decl := range file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && fn.Name.Name == "SetupRouter" && path == "main.go" {
				continue
			}
			ast.Inspect(decl, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				if sel, ok := call.Fun.(*ast.SelectorExpr); ok && (sel.Sel.Name == "Handle" || sel.Sel.Name == "HandleFunc") {
					t.Fatalf("%s: %s outside SetupRouter; register routes only in SetupRouter so the RBAC matrix sees them", fset.Position(call.Pos()), sel.Sel.Name)
				}
				return true
			})
		}
	}
}

// routeGate classifies the handler expression of a route. It fails on any
// shape it does not know, so a new wrapper cannot be read as public.
func routeGate(t *testing.T, fset *token.FileSet, expr ast.Expr) string {
	t.Helper()
	pos := fset.Position(expr.Pos())
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		// A bare method value such as cfg.handlerReadiness: public.
		if x, ok := e.X.(*ast.Ident); ok && x.Name == "cfg" && strings.HasPrefix(e.Sel.Name, "handler") {
			return gatePublic
		}
		t.Fatalf("%s: unknown route handler %s.%s; teach routeGate about it", pos, exprString(e.X), e.Sel.Name)
	case *ast.CallExpr:
		sel, ok := e.Fun.(*ast.SelectorExpr)
		if !ok {
			t.Fatalf("%s: route wrapper is not a selector call; teach routeGate about it", pos)
		}
		x, ok := sel.X.(*ast.Ident)
		if !ok {
			t.Fatalf("%s: unknown route wrapper %s; teach routeGate about it", pos, sel.Sel.Name)
		}
		switch {
		case x.Name == "promhttp" && sel.Sel.Name == "Handler" && len(e.Args) == 0:
			return gatePublic
		case x.Name != "cfg":
			t.Fatalf("%s: unknown route wrapper %s.%s; teach routeGate about it", pos, x.Name, sel.Sel.Name)
		case sel.Sel.Name == "middlewareAuth" && len(e.Args) == 1:
			return gateAuth
		case sel.Sel.Name == "middlewareRequireRole" && len(e.Args) == 2:
			lit, ok := e.Args[0].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				t.Fatalf("%s: middlewareRequireRole role is not a string literal", pos)
			}
			role, _ := strconv.Unquote(lit.Value)
			if getRoleLevel(role) == roleLevelNone {
				t.Fatalf("%s: unknown role %q", pos, role)
			}
			return role
		case sel.Sel.Name == "middlewareAuthRateLimit" && len(e.Args) == 2:
			// Rate limiting is not an access gate: the gate is the wrapped
			// handler's. Args[0] is the rate class.
			return routeGate(t, fset, e.Args[1])
		default:
			t.Fatalf("%s: unknown route wrapper cfg.%s with %d args; teach routeGate about it", pos, sel.Sel.Name, len(e.Args))
		}
	default:
		t.Fatalf("%s: unknown route handler expression %T; teach routeGate about it", pos, expr)
	}
	return ""
}

func exprString(e ast.Expr) string {
	if id, ok := e.(*ast.Ident); ok {
		return id.Name
	}
	return fmt.Sprintf("%T", e)
}

// roleBelow returns the role one level below role.
func roleBelow(role string) string {
	switch role {
	case "junior":
		return "client"
	case "mid":
		return "junior"
	case "senior":
		return "mid"
	case "admin":
		return "senior"
	}
	return ""
}

// TestRBACMatrixCoversEveryRoute fails when a route registered in
// SetupRouter has no row in the access matrix, when a row names a route that
// is not registered, or when a route lacks the rows that pin its gate:
// anonymous -> 401 for authenticated routes, the role just below the minimum
// -> 403 and the minimum role allowed past the gate for role-gated routes.
// It needs no database, so it runs in every `go test`.
func TestRBACMatrixCoversEveryRoute(t *testing.T) {
	checkMatrixCoverage(t, registeredRoutes(t), rbacMatrixRows())
}

func checkMatrixCoverage(t *testing.T, routes []routeInfo, rows []matrixRow) {
	t.Helper()
	byRoute := map[string][]matrixRow{}
	for _, row := range rows {
		byRoute[row.route] = append(byRoute[row.route], row)
	}
	registered := map[string]bool{}
	for _, rt := range routes {
		if registered[rt.pattern] {
			t.Errorf("route %q registered twice", rt.pattern)
		}
		registered[rt.pattern] = true
		rs := byRoute[rt.pattern]
		if len(rs) == 0 {
			t.Errorf("route %q (gate %s) has no row in the RBAC matrix", rt.pattern, rt.gate)
			continue
		}
		has := func(pred func(matrixRow) bool) bool {
			for _, r := range rs {
				if pred(r) {
					return true
				}
			}
			return false
		}
		switch rt.gate {
		case gatePublic:
			if !has(func(r matrixRow) bool { return r.caller == callerAnon }) {
				t.Errorf("public route %q has no anonymous row", rt.pattern)
			}
		default:
			if !has(func(r matrixRow) bool { return r.caller == callerAnon && r.want == http.StatusUnauthorized }) {
				t.Errorf("route %q has no anonymous -> 401 row", rt.pattern)
			}
			if !has(func(r matrixRow) bool { return r.caller != callerAnon && r.want < 400 }) {
				t.Errorf("route %q has no row where an allowed caller succeeds", rt.pattern)
			}
			if rt.gate == gateAuth {
				continue
			}
			below := roleBelow(rt.gate)
			if !has(func(r matrixRow) bool { return matrixCallerRole[r.caller] == below && r.want == http.StatusForbidden }) {
				t.Errorf("route %q (min %s) has no %s -> 403 row", rt.pattern, rt.gate, below)
			}
			if !has(func(r matrixRow) bool {
				return matrixCallerRole[r.caller] == rt.gate && r.want != http.StatusUnauthorized && r.want != http.StatusForbidden
			}) {
				t.Errorf("route %q (min %s) has no row where %s passes the gate", rt.pattern, rt.gate, rt.gate)
			}
		}
	}
	var stale []string
	for route := range byRoute {
		if !registered[route] {
			stale = append(stale, route)
		}
	}
	sort.Strings(stale)
	for _, route := range stale {
		t.Errorf("matrix row names route %q, which SetupRouter does not register", route)
	}
	for _, row := range rows {
		if _, ok := matrixCallerRole[row.caller]; !ok {
			t.Errorf("row %q: unknown caller %q", row.name, row.caller)
		}
		if len(strings.Fields(row.route)) != 2 {
			t.Errorf("row %q: route %q is not METHOD PATH", row.name, row.route)
		}
	}
}
