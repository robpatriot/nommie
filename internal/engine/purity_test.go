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
// nor its tests may start a goroutine or run tests in parallel: a race here
// would go unseen.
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
			switch n := n.(type) {
			case *ast.GoStmt:
				t.Errorf("%s: go statement", fset.Position(n.Pos()))
			case *ast.CallExpr:
				if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Parallel" {
					t.Errorf("%s: call to Parallel", fset.Position(n.Pos()))
				}
			}
			return true
		})
	}
	if files == 0 {
		t.Fatal("found no Go files to check")
	}
}
