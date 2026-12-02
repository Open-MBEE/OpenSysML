package hygiene

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// registeredNameReaders are the shipped files outside the index and name lookup that
// may read registered names alone, each with why name lookup has nothing to add.
var registeredNameReaders = map[string]string{
	"internal/check/edit/locate.go": "finds the declarations of a name chain, never what an import brings",
}

// TestQualifiedNamesAreReadThroughLookupQualified keeps every reader of a qualified name
// outside the index and name lookup on Index.LookupQualified, the one entry point that
// asks name lookup where a filter decides an import: LookupQualifiedFrom answers with
// registered names alone, so a reader on it would miss what such an import brings.
func TestQualifiedNamesAreReadThroughLookupQualified(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", "{{.Dir}}\t{{join .GoFiles \" \"}}", "./...")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		dir, files, _ := strings.Cut(line, "\t")
		rel, err := filepath.Rel(root, dir)
		if err != nil {
			t.Fatal(err)
		}
		rel = filepath.ToSlash(rel)
		if rel == "internal/semantic/symbols" || rel == "internal/semantic/resolve" {
			continue
		}
		for _, name := range strings.Fields(files) {
			file, err := parser.ParseFile(token.NewFileSet(), filepath.Join(dir, name), nil, 0)
			if err != nil {
				t.Fatalf("%s/%s: %v", rel, name, err)
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "LookupQualifiedFrom" {
					found[rel+"/"+name] = true
				}
				return true
			})
		}
	}
	for path := range found {
		if _, allowed := registeredNameReaders[path]; !allowed {
			t.Errorf("%s reads registered names with LookupQualifiedFrom: read the name with LookupQualified", path)
		}
	}
	for path := range registeredNameReaders {
		if !found[path] {
			t.Errorf("%s no longer calls LookupQualifiedFrom: remove it from registeredNameReaders", path)
		}
	}
}

// TestCommandsRegisterTheNameLookup checks that every shipped command reading the index
// links the semantic model, which registers the name lookup LookupQualified asks.
func TestCommandsRegisterTheNameLookup(t *testing.T) {
	const index = "github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	const model = "github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	cmd := exec.Command("go", "list", "-f", "{{.ImportPath}}\t{{join .Deps \" \"}}", "./cmd/...")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	reading := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, deps, _ := strings.Cut(line, "\t")
		linked := map[string]bool{}
		for _, dep := range strings.Fields(deps) {
			linked[dep] = true
		}
		if !linked[index] {
			continue
		}
		reading++
		if !linked[model] {
			t.Errorf("%s reads the index without the semantic model that registers its name lookup", pkg)
		}
	}
	if reading == 0 {
		t.Error("no command under ./cmd depends on the index: the check read nothing")
	}
}
