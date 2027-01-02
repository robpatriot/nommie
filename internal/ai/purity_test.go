package ai_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// The AI framework, the players and their toolkit do nothing concurrently, and
// scripts/test relies on that to run this package's tests, which play all of
// them, without the race detector. So none of these packages nor their tests
// may start a goroutine: a race here would go unseen. Tests may run in
// parallel with each other, and nothing checks them for races, so they must
// share only values that are never changed.
func TestPackagesStartNoGoroutines(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	below, err := filepath.Glob("*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	if len(names) == 0 || len(below) == 0 {
		t.Fatalf("found %d Go files here and %d in the packages below, want some of each", len(names), len(below))
	}
	fset := token.NewFileSet()
	for _, name := range append(names, below...) {
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if stmt, ok := n.(*ast.GoStmt); ok {
				t.Errorf("%s: go statement", fset.Position(stmt.Pos()))
			}
			return true
		})
	}
}
