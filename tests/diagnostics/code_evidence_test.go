package diagnostics_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// productionCodes collects the codes the module's production Go sources emit (tests, testdata, tools
// and the registry left out): the evidence for a code no model in the tree happens to raise.
func productionCodes(t *testing.T) map[string]bool {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "-z", "--", "*.go", ":!:*_test.go", ":!:*/testdata/*", ":!:tools/*", ":!:internal/check/codes/*")
	cmd.Dir = repoRoot
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git ls-files: %v", err)
	}
	sources := map[string]string{}
	for _, name := range strings.Split(strings.TrimRight(string(out), "\x00"), "\x00") {
		src, err := os.ReadFile(filepath.Join(repoRoot, name))
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		sources[name] = string(src)
	}
	found, err := emittedLiterals(sources)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// emittedLiterals returns the string literals the sources use as a code: a Code field, an argument or
// result named code, or a constant or variable read outside its own declaration.
func emittedLiterals(sources map[string]string) (map[string]bool, error) {
	files := make(map[string]*ast.File, len(sources))
	fset := token.NewFileSet()
	// Per package directory, the position of each function's parameter named code.
	params := map[string]int{}
	reads := map[string]int{}
	for name, src := range sources {
		file, err := parser.ParseFile(fset, name, src, parser.SkipObjectResolution)
		if err != nil {
			return nil, err
		}
		files[name] = file
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				reads[n.Name]++
			case *ast.ValueSpec:
				for _, id := range n.Names {
					reads[id.Name]--
				}
			case *ast.FuncDecl:
				if at := codeIndex(n.Type.Params); at >= 0 {
					params[path.Dir(name)+"."+n.Name.Name] = at
				}
			}
			return true
		})
	}

	found := map[string]bool{}
	add := func(expr ast.Expr) {
		if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if value, err := strconv.Unquote(lit.Value); err == nil {
				found[value] = true
			}
		}
	}
	for name, file := range files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Code" {
					add(n.Value)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if len(n.Rhs) == len(n.Lhs) && isCode(calledName(lhs)) {
						add(n.Rhs[i])
					}
				}
			case *ast.CallExpr:
				if at, ok := params[path.Dir(name)+"."+calledName(n.Fun)]; ok && at < len(n.Args) {
					add(n.Args[at])
				}
			case *ast.FuncDecl:
				if at := codeIndex(n.Type.Results); at >= 0 && n.Body != nil {
					ast.Inspect(n.Body, func(n ast.Node) bool {
						if ret, ok := n.(*ast.ReturnStmt); ok && at < len(ret.Results) {
							add(ret.Results[at])
						}
						return true
					})
				}
			case *ast.ValueSpec:
				for i, id := range n.Names {
					if i < len(n.Values) && reads[id.Name] > 0 {
						add(n.Values[i])
					}
				}
			}
			return true
		})
	}
	return found, nil
}

func isCode(name string) bool { return strings.EqualFold(name, "code") }

// calledName is the last name of a call's function or an assignment's target.
func calledName(expr ast.Expr) string {
	switch expr := expr.(type) {
	case *ast.Ident:
		return expr.Name
	case *ast.SelectorExpr:
		return expr.Sel.Name
	}
	return ""
}

// codeIndex is the position of the field named code in a parameter or result list, or -1.
func codeIndex(fields *ast.FieldList) int {
	if fields == nil {
		return -1
	}
	at := 0
	for _, field := range fields.List {
		if i := slices.IndexFunc(field.Names, func(id *ast.Ident) bool { return isCode(id.Name) }); i >= 0 {
			return at + i
		}
		at += max(len(field.Names), 1)
	}
	return -1
}

// A string that only happens to spell a code is no evidence that anything emits it.
func TestEmittedLiterals(t *testing.T) {
	found, err := emittedLiterals(map[string]string{"p/p.go": `package p
import "import-path"
const used, unread = "used-constant", "unread-constant"
func report(span int, code, message string) {}
func classify() (message, code string) { return "result-message", "result-code" }
func f() {
	report(1, "argument-code", "argument-message")
	_ = D{Code: "field-code", Message: "field-message"}
	code := "assigned-code"
	g("other-argument", code, used)
}`})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for literal := range found {
		got = append(got, literal)
	}
	slices.Sort(got)
	want := []string{"argument-code", "assigned-code", "field-code", "result-code", "used-constant"}
	if !slices.Equal(got, want) {
		t.Errorf("emitted literals = %v, want %v", got, want)
	}
}
