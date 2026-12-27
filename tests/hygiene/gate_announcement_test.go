package hygiene

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A gate that skips, a sweep that reads a corpus subset and a benchmark's timer each
// have to say what they really covered, so a green run is not mistaken for a full one.
func TestTestsSayWhatTheyLeaveOut(t *testing.T) {
	for _, path := range trackedFiles(t) {
		if !strings.HasSuffix(path, "_test.go") || strings.HasPrefix(path, "tests/testutil/") {
			continue
		}
		source, err := os.ReadFile(filepath.Join(repoRoot, path))
		if err != nil {
			t.Fatal(err)
		}
		findings, err := unannounced(path, source)
		if err != nil {
			t.Fatal(err)
		}
		for _, finding := range findings {
			t.Error(finding)
		}
	}
}

// unannounced lists what the functions of a test file leave unsaid.
func unannounced(path string, source []byte) ([]string, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, source, parser.SkipObjectResolution)
	if err != nil {
		return nil, err
	}
	var findings []string
	report := func(at token.Pos, message string) {
		findings = append(findings, fset.Position(at).String()+": "+message)
	}
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		reads, skips, banner := token.NoPos, false, false
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BasicLit:
				banner = banner || strings.Contains(n.Value, "GATE NOT RUN")
			case *ast.CallExpr:
				switch name := selected(n); name {
				case "testgate.Required", "testgate.Value":
					reads = n.Pos()
				case "corpussubset.Load":
					report(n.Pos(), "reads the corpus subset with corpussubset.Load; corpussubset.Must announces what the subset leaves unchecked")
				default:
					_, method, _ := strings.Cut(name, ".")
					skips = skips || slices.Contains([]string{"Skip", "Skipf", "SkipNow"}, method)
				}
			case *ast.BlockStmt:
				for i := 1; i < len(n.List); i++ {
					if calls(n.List[i-1], "StopTimer") && calls(n.List[i], "StartTimer") {
						report(n.List[i].Pos(), "stops and starts the benchmark timer around nothing")
					}
				}
			}
			return true
		})
		if reads.IsValid() && skips && !banner {
			report(reads, "skips an optional gate without the GATE NOT RUN banner; use testgate.Missing")
		}
	}
	return findings, nil
}

// selected is the receiver and name of a call written x.Name, or empty.
func selected(call *ast.CallExpr) string {
	if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
		if x, ok := sel.X.(*ast.Ident); ok {
			return x.Name + "." + sel.Sel.Name
		}
	}
	return ""
}

func calls(stmt ast.Stmt, method string) bool {
	expr, ok := stmt.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expr.X.(*ast.CallExpr)
	return ok && strings.HasSuffix(selected(call), "."+method)
}

func TestUnannounced(t *testing.T) {
	for name, tc := range map[string]struct{ body, want string }{
		"silent skip":       {`if testgate.Required("X") { t.Fatal() }; t.Skip("absent")`, "GATE NOT RUN"},
		"silent value skip": {`if v := testgate.Value("X"); v != "" { t.Fatal(v) }; t.Skipf("absent")`, "GATE NOT RUN"},
		"own banner":        {`if testgate.Required("X") { t.Fatal() }; print("!!! GATE NOT RUN"); t.Skip("absent")`, ""},
		"shared helper":     {`testgate.Missing(t, "X", "absent")`, ""},
		"unrelated skip":    {`t.Skip("needs a POSIX shell")`, ""},
		"quiet subset":      {`corpussubset.Load("..")`, "corpussubset.Must"},
		"announced subset":  {`corpussubset.Must(t, "..")`, ""},
		"empty timer pause": {`for { b.StopTimer(); b.StartTimer(); work() }`, "around nothing"},
		"timer around work": {`for { b.StopTimer(); setup(); b.StartTimer(); work() }`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := unannounced("x_test.go", []byte("package x\nfunc f() { "+tc.body+" }\n"))
			if err != nil {
				t.Fatal(err)
			}
			if tc.want == "" && len(got) != 0 || tc.want != "" && (len(got) != 1 || !strings.Contains(got[0], tc.want)) {
				t.Errorf("findings = %q, want one naming %q", got, tc.want)
			}
		})
	}
}
