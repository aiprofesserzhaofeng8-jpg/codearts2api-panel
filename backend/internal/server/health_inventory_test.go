package server

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"codearts2api/internal/usage"
)

// Every settlement entry point has a health population. Keep this inventory
// alongside the fixtures so a new caller must choose its denominator.
func TestHealthSettlementInventory(t *testing.T) {
	types := map[string]string{
		"blockingChat": "inference", "streamChat": "inference", "blockingAnthropic": "inference", "streamAnthropic": "inference",
		"handleResponses": "inference", "handleSystemOne": "inference", "handleSearchMessages": "search",
		"serveNativeAlphaSearch": "search", "runGrowthChat": "growth", "recordRejectedInference": "client_rejection",
	}
	seen := map[string]bool{}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "record" {
					return true
				}
				if _, registered := types[fn.Name.Name]; !registered {
					t.Errorf("register %s.%s in the settlement inventory", name, fn.Name.Name)
				}
				seen[fn.Name.Name] = true
				return true
			})
		}
	}
	for name, kind := range types {
		if !seen[name] {
			t.Errorf("stale settlement entry %s", name)
		}
		e := usage.LogEntry{RequestKind: kind, Status: 200}
		if kind == "client_rejection" {
			e.RequestKind = "inference"
			e.Status = 400
			e.ClientRejected = true
		}
		r := usage.PassiveHealth([]usage.LogEntry{e}, usage.HealthQuery{})
		if (r.Final.Known == 1) != (kind == "inference") || (r.ClientRejected == 1) != (kind == "client_rejection") {
			t.Errorf("%s has wrong population: %+v", name, r)
		}
	}
}
