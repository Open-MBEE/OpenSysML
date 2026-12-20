package identity_test

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/libs"
)

// LibraryNamesEveryRoot answers as the catalog does without building it: for every library
// document, and for documents of a model that name a library package, another, or none.
func TestLibraryNamesEveryRootAgreesWithTheCatalog(t *testing.T) {
	base, library := libs.SharedLibrary()
	idx := symbols.NewOverlay(base)
	catalog := identity.LibraryCatalog(idx)
	parsed := func(name string, text []byte) *ast.RootNamespace {
		return parser.New(source.New(name, text)).ParseFile()
	}
	roots := map[string]*ast.RootNamespace{}
	for _, name := range library.List() {
		text, err := library.Read(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		roots[name] = parsed(name, text)
	}
	for name, text := range map[string]string{
		"own.sysml":     "package Mine { part def P; }",
		"library.sysml": "package ScalarValues { }",
		"two.sysml":     "package ScalarValues { } package Base { }",
		"mixed.sysml":   "package ScalarValues { } package Mine { }",
		"member.sysml":  "part def P;",
		"empty.sysml":   "",
	} {
		roots[name] = parsed(name, []byte(text))
	}
	named := 0
	for name, root := range roots {
		want := catalog.NamesEveryRoot(root)
		if got := identity.LibraryNamesEveryRoot(idx, root); got != want {
			t.Errorf("%s: LibraryNamesEveryRoot = %v, the catalog says %v", name, got, want)
		}
		if want {
			named++
		}
	}
	if named < len(library.List())/2 || identity.LibraryNamesEveryRoot(idx, roots["own.sysml"]) {
		t.Errorf("%d of %d documents name library packages at every root", named, len(roots))
	}
}
