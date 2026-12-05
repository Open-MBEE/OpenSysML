package model

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A qualified name under a model package of a library package's name reads as a reference
// by it resolves: the model package's member, or nothing where it brings none.
func TestQualifiedNameUnderAModelPackageOfALibraryNameReadsAsItResolves(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///model.sysml", []byte(`
		package Other { part def Real { attribute mine = 1; } }
		package ScalarValues { public import Other::Real; attribute def Boolean; }
		package Use { attribute i : ScalarValues::Integer; }
	`), 1)
	err := ws.Read(func(r *Reading) error {
		idx := r.Index()
		declaredIn := func(syms []*symbols.Symbol) (workspace, library int) {
			for _, sym := range syms {
				if idx.IsLibraryDocument(sym.DocName) {
					library++
				} else {
					workspace++
				}
			}
			return workspace, library
		}
		for _, name := range []string{"ScalarValues::Integer", "ScalarValues::String", "ScalarValues::Integer::self"} {
			if got := idx.LookupQualified(name); len(got) != 0 {
				t.Errorf("%s reads as %d elements, want none: the model package brings no such member", name, len(got))
			}
		}
		if workspace, library := declaredIn(idx.LookupQualified("ScalarValues::Real")); workspace != 1 || library != 0 {
			t.Errorf("ScalarValues::Real reads as %d model and %d library elements, want the model's one", workspace, library)
		}
		// A name both declare stays both declarations'.
		if workspace, _ := declaredIn(idx.LookupQualified("ScalarValues::Boolean")); workspace != 1 {
			t.Errorf("ScalarValues::Boolean reads as %d model elements, want the model's one", workspace)
		}
		for _, name := range []string{"ScalarValues::Integer", "ScalarValues::Real", "ScalarValues::Boolean"} {
			if workspace, library := declaredIn(idx.LookupLibrary(name)); workspace != 0 || library != 1 {
				t.Errorf("the library's %s reads as %d model and %d library elements, want the library's one", name, workspace, library)
			}
		}
		if workspace, library := declaredIn(idx.LookupLibrary("Other::Real")); workspace != 1 || library != 0 {
			t.Errorf("Other::Real, which no library declares, reads as %d model and %d library elements", workspace, library)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	doc := ws.Document("file:///model.sysml")
	for _, sym := range ws.MembersOnPath(doc.Scope, []string{"ScalarValues"}, false) {
		if sym.Name == "Integer" {
			t.Error("completion below ScalarValues offers the library's Integer")
		}
	}
}
