package hygiene

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	interpreterPackage = modulePath + "internal/exec/runtime"
	loweringPackage    = modulePath + "internal/ir/lower"
	treePackage        = modulePath + "internal/syntax/ast"
)

// interpreterTreeReads is how much of the syntax tree the interpreter's production files read.
type interpreterTreeReads struct {
	// References are the uses of a name the tree package declares.
	References int
	// Files are the files with such a use.
	Files int
	// Lookups are the reads of a field or method of lowering that hand out a tree node.
	Lookups int
	// Held are the expressions whose value is, or directly holds, a tree node.
	Held int
}

// pinnedInterpreterTreeReads is the measure at this commit; it may only fall, and the
// document below states it.
var pinnedInterpreterTreeReads = interpreterTreeReads{References: 1402, Files: 119, Lookups: 187, Held: 3724}

const interpreterTreeReadsDocument = "docs/internals/execution-ir-design.md"

// TestInterpreterTreeReadsOnlyFall holds the interpreter to the tree reads it has, so a
// syntax handle moved behind a method or an id-to-declaration lookup is not counted as gone.
func TestInterpreterTreeReadsOnlyFall(t *testing.T) {
	got := measureInterpreterTreeReads(t)
	want := pinnedInterpreterTreeReads
	if got.References > want.References || got.Files > want.Files || got.Lookups > want.Lookups || got.Held > want.Held {
		t.Fatalf("the interpreter reads more of the syntax tree: %+v, pinned %+v; read the lowered record's closed fields instead", got, want)
	}
	if got != want {
		t.Fatalf("the interpreter reads less of the syntax tree: %+v, pinned %+v; lower pinnedInterpreterTreeReads and the figures in %s",
			got, want, interpreterTreeReadsDocument)
	}
	sentence := fmt.Sprintf("%s references to the tree in %d production files, %d reads of a tree node from lowering and %s expressions holding one",
		thousands(want.References), want.Files, want.Lookups, thousands(want.Held))
	if !strings.Contains(strings.Join(strings.Fields(readRepoFile(t, interpreterTreeReadsDocument)), " "), sentence) {
		t.Errorf("%s does not state the pinned measure: %q", interpreterTreeReadsDocument, sentence)
	}
}

// thousands writes n with a comma between each group of three digits.
func thousands(n int) string {
	digits := fmt.Sprint(n)
	for at := len(digits) - 3; at > 0; at -= 3 {
		digits = digits[:at] + "," + digits[at:]
	}
	return digits
}

// measureInterpreterTreeReads type-checks the interpreter's production files against the
// compiled packages it imports and counts its reads of the tree.
func measureInterpreterTreeReads(t *testing.T) interpreterTreeReads {
	t.Helper()
	dir, sources, exports := listInterpreterPackage(t)
	fset := token.NewFileSet()
	files := make([]*ast.File, 0, len(sources))
	for _, name := range sources {
		file, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatalf("parse %s: %v", name, err)
		}
		files = append(files, file)
	}
	lookup := func(path string) (io.ReadCloser, error) {
		export, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no compiled package for %s", path)
		}
		return os.Open(export)
	}
	info := &types.Info{
		Uses:       map[*ast.Ident]types.Object{},
		Selections: map[*ast.SelectorExpr]*types.Selection{},
		Types:      map[ast.Expr]types.TypeAndValue{},
	}
	config := types.Config{Importer: importer.ForCompiler(fset, "gc", lookup)}
	if _, err := config.Check(interpreterPackage, fset, files, info); err != nil {
		t.Fatalf("type-check %s: %v", interpreterPackage, err)
	}

	var reads interpreterTreeReads
	withReference := map[string]bool{}
	for ident, object := range info.Uses {
		if object.Pkg() == nil || object.Pkg().Path() != treePackage || object.Parent() != object.Pkg().Scope() {
			continue
		}
		reads.References++
		withReference[fset.Position(ident.Pos()).Filename] = true
	}
	reads.Files = len(withReference)
	for _, selection := range info.Selections {
		object := selection.Obj()
		if object.Pkg() == nil || object.Pkg().Path() != loweringPackage {
			continue
		}
		handed := object.Type()
		if signature, ok := handed.(*types.Signature); ok {
			handed = signature.Results()
		}
		if handsOutTree(handed) {
			reads.Lookups++
		}
	}
	for _, expression := range info.Types {
		if expression.IsValue() && handsOutTree(expression.Type) {
			reads.Held++
		}
	}
	return reads
}

// handsOutTree reports whether a value of the type is, or directly holds, a tree node;
// an operator, direction or other word of the tree is not one.
func handsOutTree(handed types.Type) bool {
	switch handed := types.Unalias(handed).(type) {
	case *types.Named:
		_, word := handed.Underlying().(*types.Basic)
		return !word && handed.Obj().Pkg() != nil && handed.Obj().Pkg().Path() == treePackage
	case *types.Pointer:
		return handsOutTree(handed.Elem())
	case *types.Slice:
		return handsOutTree(handed.Elem())
	case *types.Array:
		return handsOutTree(handed.Elem())
	case *types.Map:
		return handsOutTree(handed.Key()) || handsOutTree(handed.Elem())
	case *types.Tuple:
		for i := range handed.Len() {
			if handsOutTree(handed.At(i).Type()) {
				return true
			}
		}
	}
	return false
}

// listInterpreterPackage asks the go command for the interpreter's directory and production
// files and for the compiled form of every package it depends on.
func listInterpreterPackage(t *testing.T) (dir string, sources []string, exports map[string]string) {
	t.Helper()
	cmd := exec.Command("go", "list", "-export", "-deps", "-json=ImportPath,Dir,GoFiles,Export", interpreterPackage)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("go list %s: %v", interpreterPackage, err)
	}
	exports = map[string]string{}
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	for decoder.More() {
		var listed struct {
			ImportPath, Dir, Export string
			GoFiles                 []string
		}
		if err := decoder.Decode(&listed); err != nil {
			t.Fatalf("decode go list output: %v", err)
		}
		if listed.ImportPath == interpreterPackage {
			dir, sources = listed.Dir, listed.GoFiles
			continue
		}
		if listed.Export != "" {
			exports[listed.ImportPath] = listed.Export
		}
	}
	if len(sources) == 0 {
		t.Fatalf("go list named no production file of %s", interpreterPackage)
	}
	return dir, sources, exports
}
