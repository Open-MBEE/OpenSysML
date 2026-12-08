package model

import (
	"slices"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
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
		// A name both declare, the package's own included, is the model's: its package replaces the library's.
		for _, name := range []string{"ScalarValues", "ScalarValues::Boolean"} {
			if workspace, library := declaredIn(idx.LookupQualified(name)); workspace != 1 || library != 0 {
				t.Errorf("%s reads as %d model and %d library elements, want the model's one", name, workspace, library)
			}
			if got := idx.LookupUniqueCandidates(name); len(got) != 1 || idx.IsLibraryDocument(got[0].DocName) {
				t.Errorf("%s names %d elements, want the model's one", name, len(got))
			}
			if workspace, library := declaredIn(idx.LookupReported(name)); workspace != 1 || library != 1 {
				t.Errorf("%s is reported of %d model and %d library elements, want one of each", name, workspace, library)
			}
		}
		for _, name := range []string{"ScalarValues", "ScalarValues::Integer", "ScalarValues::Real", "ScalarValues::Boolean"} {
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

// Two documents of the workspace declaring a package of a library package's name are two
// declarations a name is ambiguous between; the library's is still not one of them.
func TestQualifiedNameUnderTwoModelPackagesOfALibraryNameStaysAmbiguous(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package ScalarValues { attribute def Boolean; }"), 1)
	ws.Open("file:///b.sysml", []byte("package ScalarValues { attribute def Boolean; }"), 1)
	err := ws.Read(func(r *Reading) error {
		idx := r.Index()
		for _, name := range []string{"ScalarValues", "ScalarValues::Boolean"} {
			for reader, got := range map[string][]*symbols.Symbol{
				"LookupQualified": idx.LookupQualified(name), "LookupUniqueCandidates": idx.LookupUniqueCandidates(name),
			} {
				if len(got) != 2 || slices.ContainsFunc(got, idx.Library) {
					t.Errorf("%s(%s) = %d elements, want the two the workspace declares", reader, name, len(got))
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A model package of a library package's name does not unname the library feature a nested
// usage implicitly subsets: the rule names the library's element, not a name read in the model.
func TestImplicitSubsettingBesideAModelPackageOfALibraryName(t *testing.T) {
	const doc = "file:///model.sysml"
	ws := NewWorkspace()
	ws.Open(doc, []byte(`
		package Items { part def Crate; }
		package P { part def Wheel; part vehicle { part wheels : Wheel; } }
	`), 1)
	err := ws.Read(func(r *Reading) error {
		wheels := r.Declared(doc, "P::vehicle::wheels")
		if wheels == nil {
			t.Fatal("P::vehicle::wheels is not declared")
		}
		// A model over the index alone records no reads, so the name is read as the index answers it.
		got := semantics.NewModel(resolve.New(r.Index())).ImplicitSubsettings(wheels)
		if len(got) != 1 || symbols.FQNOf(got[0]) != "Items::Item::subparts" || !r.Index().IsLibraryDocument(got[0].DocName) {
			t.Errorf("wheels implicitly subsets %v, want the library's Items::Item::subparts", got)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A copy standing in for a bundled file and a plain package of its name are two loaded
// declarations: a name is ambiguous between them, and only the copy is reported as a replacement.
func TestStandInBesideALoadedPackageOfItsNameStaysAmbiguous(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///copy.sysml", ws.LibraryDocument("OpenSysML Libraries/QVTSView.sysml").Content, 1)
	ws.Open("file:///plain.sysml", []byte("package QVTSView { part def Outcome; }"), 1)
	if !ws.StandsIn("file:///copy.sysml") {
		t.Fatal("the copy does not stand in for the bundled file")
	}
	err := ws.Read(func(r *Reading) error {
		idx := r.Index()
		for _, name := range []string{"QVTSView", "QVTSView::Outcome"} {
			if got := idx.LookupQualified(name); len(got) != 2 {
				t.Errorf("LookupQualified(%s) = %d elements, want the two loaded", name, len(got))
			}
			if got := idx.LookupUniqueCandidates(name); len(got) != 2 {
				t.Errorf("LookupUniqueCandidates(%s) = %d elements, want the two loaded", name, len(got))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var reported []string
	for _, f := range ws.WorkspaceFindings() {
		if f.Diagnostic.Code == "library-replaced" {
			reported = append(reported, f.Document)
		}
	}
	if !slices.Equal(reported, []string{"file:///copy.sysml"}) {
		t.Errorf("library-replaced on %v, want the copy alone", reported)
	}
}

// What a loaded document registers under a library member's name itself is still read
// beside the loaded package's members: a private member, and a root named with `::`.
func TestLoadedDeclarationsUnderALibraryMemberNameAreRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package ScalarValues { private attribute def Boolean; private attribute def <Real> Ratio; }\npackage 'ScalarValues::Integer';"), 1)
	err := ws.Read(func(r *Reading) error {
		idx := r.Index()
		private := idx.LookupQualified("ScalarValues::Boolean")
		if len(private) != 1 || idx.Library(private[0]) {
			t.Errorf("LookupQualified(ScalarValues::Boolean) = %d elements, want the private one the workspace declares", len(private))
		}
		short := idx.LookupQualified("ScalarValues::Real")
		if len(short) != 1 || idx.Library(short[0]) || short[0].Name != "Ratio" {
			t.Errorf("LookupQualified(ScalarValues::Real) = %d elements, want the private one of that short name", len(short))
		}
		quoted := idx.LookupUniqueCandidates("'ScalarValues::Integer'")
		if len(quoted) != 1 || idx.Library(quoted[0]) || quoted[0].Name != "ScalarValues::Integer" {
			t.Errorf("LookupUniqueCandidates('ScalarValues::Integer') = %d elements, want the root of that name", len(quoted))
		}
		if got := idx.LookupUniqueCandidates("ScalarValues::Integer"); len(got) != 0 {
			t.Errorf("LookupUniqueCandidates(ScalarValues::Integer) = %d elements, want none: the loaded package declares no Integer", len(got))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A member a stand-in declares and one another loaded package of its name imports are two:
// the name is read package by package, as beside a bundled file.
func TestStandInMemberBesideAnImportedOneStaysAmbiguous(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///copy.sysml", ws.LibraryDocument("OpenSysML Libraries/QVTSView.sysml").Content, 1)
	ws.Open("file:///plain.sysml", []byte("package QVTSView { public import Other::*; }\npackage Other { part def Outcome; }"), 1)
	err := ws.Read(func(r *Reading) error {
		idx := r.Index()
		if got := idx.LookupQualified("QVTSView::Outcome"); len(got) != 2 {
			t.Errorf("LookupQualified = %d elements, want the stand-in's and the imported one", len(got))
		}
		if got := idx.LookupUniqueCandidates("QVTSView::Outcome"); len(got) != 2 {
			t.Errorf("LookupUniqueCandidates = %d elements, want the stand-in's and the imported one", len(got))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A namespace named with `::` and a nested one of the same spelling keep their members apart,
// under a package replacing a library's as under any other: a name reads through its own owner.
func TestMembersOfAQuotedAndANestedNamespaceOfOneSpellingStayApart(t *testing.T) {
	for _, root := range []string{"ScalarValues", "Model"} {
		ws := NewWorkspace()
		ws.Open("file:///a.sysml", []byte("package "+root+" { package 'A::B' { private part def <x> X1; part def y; } package A { package B { part def x; } } }"), 1)
		err := ws.Read(func(r *Reading) error {
			idx := r.Index()
			for name, want := range map[string]string{"::A::B::x": "x", "::'A::B'::x": "X1", "::'A::B'::y": "y", "::A::B::y": ""} {
				got := idx.LookupUniqueCandidates(root + name)
				if want == "" && len(got) != 0 || want != "" && (len(got) != 1 || got[0].Name != want) {
					t.Errorf("%s%s names %d elements, want %q alone", root, name, len(got), want)
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A name holding `::` does not make its member one of the namespace its first part spells:
// the member is still read by its short name where that namespace imports it.
func TestImportedShortNameOfAMemberNamedWithSeparatorsIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package N { package M { public import N::*; } part def <s> 'M::Long'; }"), 1)
	err := ws.Read(func(r *Reading) error {
		for _, name := range []string{"N::M::s", "N::s", "N::'M::Long'", "N::M::'M::Long'"} {
			if got := r.Index().LookupUniqueCandidates(name); len(got) != 1 || got[0].ShortName != "s" {
				t.Errorf("%s names %d elements, want the one of short name s", name, len(got))
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
