package analyze

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// A regexp anchored with "^" or "$" but without the (?m) flag matches only the
// start or the end of the entire text, not of a line. A gate that uses such a
// pattern against a whole command's output therefore never matches a
// multi-line log, and the analyzer silently reduces nothing.
//
// This has bitten the analyzers repeatedly: the cc, tsc, dotnet-build,
// staticcheck and mocha gates each had it, and each time the analyzer
// returned nothing on real output. The test walks the package's own source
// and fails if any whole-text gate is anchored without the flag.
func TestWholeTextGatesAreMultiline(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool {
		return !strings.HasSuffix(fi.Name(), "_test.go")
	}, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Collect every pattern declared with lazyre.New.
	patterns := map[string]string{}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				vs, ok := n.(*ast.ValueSpec)
				if !ok || len(vs.Names) != 1 || len(vs.Values) != 1 {
					return true
				}
				cl, ok := vs.Values[0].(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := cl.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "New" {
					return true
				}
				pkgID, ok := sel.X.(*ast.Ident)
				if !ok || pkgID.Name != "lazyre" {
					return true
				}
				lit, ok := cl.Args[0].(*ast.BasicLit)
				if !ok {
					return true
				}
				patterns[vs.Names[0].Name] = strings.Trim(lit.Value, "`\"")
				return true
			})
		}
	}
	if len(patterns) == 0 {
		t.Fatal("no patterns were found; the source walk is broken")
	}

	// Find every match against a whole-text variable.
	checked := 0
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			file := fset.Position(f.Pos()).Filename
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok {
					return true
				}
				switch sel.Sel.Name {
				case "MatchString", "FindStringSubmatch", "FindAllString", "FindAllStringSubmatch":
				default:
					return true
				}
				// The argument must be the whole text, not a single line.
				arg, ok := call.Args[0].(*ast.Ident)
				if !ok {
					return true
				}
				if arg.Name != "text" && arg.Name != "raw" {
					return true
				}
				recv, ok := sel.X.(*ast.Ident)
				if !ok {
					return true
				}
				pat, known := patterns[recv.Name]
				if !known {
					return true
				}
				checked++
				anchored := strings.Contains(pat, "^") || strings.Contains(pat, "$")
				multiline := strings.Contains(pat, "(?m)")
				if anchored && !multiline {
					t.Errorf("%s: %s is anchored without (?m) but is matched against the whole output: `%s`\n"+
						"    without the flag, \"^\" anchors to the start of the whole text, so a multi-line\n"+
						"    output never matches and the analyzer reduces nothing.",
						file, recv.Name, pat)
				}
				return true
			})
		}
	}
	if checked == 0 {
		t.Fatal("no whole-text gates were found; the source walk is broken")
	}
	t.Logf("checked %d whole-text gates", checked)
}
