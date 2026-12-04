package engine_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// The engine does nothing concurrently (D-12), and scripts/test relies on
// that to run this package without the race detector. So neither the package
// nor its tests may start a goroutine: a race here would go unseen. Tests may
// run in parallel with each other, and nothing checks them for races, so
// they must share only values that are never changed.
func TestPackageStartsNoGoroutines(t *testing.T) {
	names, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	files := 0
	for _, name := range names {
		file, err := parser.ParseFile(fset, name, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		files++
		ast.Inspect(file, func(n ast.Node) bool {
			if stmt, ok := n.(*ast.GoStmt); ok {
				t.Errorf("%s: go statement", fset.Position(stmt.Pos()))
			}
			return true
		})
	}
	if files == 0 {
		t.Fatal("found no Go files to check")
	}
}
