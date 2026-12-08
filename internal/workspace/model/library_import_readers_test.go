package model

import "testing"

// namedCounts checks how many elements each qualified name reads as over the workspace.
func namedCounts(t *testing.T, ws *Workspace, label string, want map[string]int) {
	t.Helper()
	err := ws.Read(func(r *Reading) error {
		for name, count := range want {
			if got := r.Index().LookupUniqueCandidates(name); len(got) != count {
				t.Errorf("%s: %s names %d elements, want %d", label, name, len(got), count)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A namespace that publicly imports the members of a quoted namespace spelled as its own
// qualified name brings them under that name; without the import it holds none of them.
func TestPublicImportOfANamespaceOfTheSameSpellingIsRead(t *testing.T) {
	for _, root := range []string{"ScalarValues", "Model"} {
		for imported, count := range map[string]int{"public import " + root + "::'A::B'::*;": 1, "": 0} {
			ws := NewWorkspace()
			ws.Open("file:///a.sysml", []byte("package "+root+" { package 'A::B' { part def y; } package A { package B { "+imported+" } } }"), 1)
			namedCounts(t, ws, root+" "+imported, map[string]int{root + "::A::B::y": count, root + "::'A::B'::y": 1})
		}
	}
	// A membership import of one member named with separators brings it alone.
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package A { package B { part def 'C::D'; part def E; } } package 'A::B' { public import A::B::'C::D'; }"), 1)
	namedCounts(t, ws, "membership import", map[string]int{"'A::B'::'C::D'": 1, "A::B::'C::D'": 1, "A::B::E": 1, "'A::B'::E": 0})
}

// An imported short name is read under a quoted namespace whose name spells the
// importing path of the member's own name holding `::`.
func TestImportedShortNameUnderAQuotedNamespaceIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package P { part def <s> 'N::x'; } package 'P::N' { public import P::*; }"), 1)
	namedCounts(t, ws, "quoted importer", map[string]int{"'P::N'::s": 1, "'P::N'::'N::x'": 1, "P::s": 1})
}

// An import naming a root namespace the workspace declares under a library's name reads
// the loaded one, inside it and from another package; the library's members are not brought.
func TestImportNamingALoadedRootOfALibraryNameIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///m.sysml", []byte("package M { public import ScalarValues::*; }"), 1)
	namedCounts(t, ws, "library alone", map[string]int{"M::Real": 1, "M::Q": 0})

	ws.Open("file:///a.sysml", []byte("package ScalarValues { package K { public import ScalarValues::W::*; } package W { part def Q; } part def Q; }"), 1)
	namedCounts(t, ws, "loaded root", map[string]int{"ScalarValues::K::Q": 1, "ScalarValues::W::Q": 1, "M::Q": 1, "M::K": 1, "M::Real": 0})

	ws.Open("file:///b.sysml", []byte("package ScalarValues { part def Q; }"), 1)
	namedCounts(t, ws, "two loaded roots", map[string]int{"ScalarValues": 2, "M::Real": 0})

	ws.Close("file:///b.sysml")
	ws.Close("file:///a.sysml")
	namedCounts(t, ws, "library again", map[string]int{"M::Real": 1, "M::Q": 0, "ScalarValues::K::Q": 0})
}

// A library namespace a loaded package re-exports under a name no library declares stays
// one an import reads through that package.
func TestImportThroughALoadedPackageReexportingALibraryNamespaceIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package W { public import NPR7120::*; }"+
		" package M { public import W::KeyDecisionPoints::UncoupledAndLooselyCoupledProgram::*; }"+
		" package N { public import W::KeyDecisionPoints::*; }"), 1)
	namedCounts(t, ws, "re-exported library namespace", map[string]int{"M::ProgramKDP0": 1, "N::UncoupledAndLooselyCoupledProgram": 1})
}

// What a loaded root of a library name imports is passed on as the loaded package imports it:
// privately it stays inside, though the library's package of the name imports it publicly.
func TestImportOfALoadedRootOfALibraryNamePassesOnItsOwnImportsAlone(t *testing.T) {
	for visibility, count := range map[string]int{"private": 0, "public": 1} {
		ws := NewWorkspace()
		ws.Open("file:///a.sysml", []byte("package ISQ { "+visibility+" import ISQBase::*; part def Own; } package M { public import ISQ::*; }"), 1)
		namedCounts(t, ws, visibility+" import", map[string]int{"M::LengthValue": count, "M::Own": 1, "M::SpeedValue": 0})
	}
}

// A loaded root named as a library package's short name is the one an import of that name reads.
func TestImportOfALoadedRootOfALibraryShortNameIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package USCU { part def Own; } package M { public import USCU::*; }"), 1)
	namedCounts(t, ws, "short name", map[string]int{"M::Own": 1, "USCU::Own": 1, "M::'ft'": 0})
}

// A namespace of another library that a loaded root of a library name re-exports is one an
// import reads through that root.
func TestImportThroughALoadedRootOfALibraryNameReexportingAnotherLibraryIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package ScalarValues { public import NPR7120::*; }"+
		" package M { public import ScalarValues::KeyDecisionPoints::UncoupledAndLooselyCoupledProgram::*; }"+
		" package N { public import ScalarValues::KeyDecisionPoints::*; }"), 1)
	namedCounts(t, ws, "another library's namespace", map[string]int{"M::ProgramKDP0": 1, "N::UncoupledAndLooselyCoupledProgram": 1, "M::Real": 0})
}

// What the library's package imports is not a member of the loaded root of its name: a loaded
// SI that imports nothing has no member of the loaded ISQ the library's SI imports.
func TestLibraryImportIntoALoadedRootOfItsNameIsNotRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package ISQ { attribute def MassValue :> ScalarValues::Real; }"+
		" package SI { attribute kg : ISQ::MassValue; }"+
		" package M { public import SI::*; }"), 1)
	namedCounts(t, ws, "library import", map[string]int{"SI::MassValue": 0, "M::MassValue": 0, "ISQ::MassValue": 1, "SI::kg": 1, "M::kg": 1})
}

// A namespace a loaded root of a library name imports privately is not one an import reads through
// that root, though the library's package of the name imports it publicly.
func TestImportThroughAPrivateImportOfALoadedRootOfALibraryNameIsNotRead(t *testing.T) {
	for visibility, count := range map[string]int{"private": 0, "public": 1} {
		ws := NewWorkspace()
		ws.Open("file:///a.sysml", []byte("package ISQBase { package N { part def x; } }"+
			" package ISQ { "+visibility+" import ISQBase::*; }"+
			" package M { public import ISQ::N::*; }"), 1)
		namedCounts(t, ws, visibility+" import", map[string]int{"M::x": count, "ISQ::N": count, "ISQBase::N::x": 1})
	}
}

// A namespace a loaded root of a library name re-exports is read through it, though the library's
// package of the name re-exports another namespace of that name.
func TestImportThroughALoadedRootReexportingANamesakeOfALibraryReexportIsRead(t *testing.T) {
	ws := NewWorkspace()
	ws.Open("file:///a.sysml", []byte("package Mine { package LengthValue { part def x; } }"+
		" package ISQ { public import Mine::*; }"+
		" package M { public import ISQ::LengthValue::*; }"), 1)
	namedCounts(t, ws, "namesake of a library re-export", map[string]int{"M::x": 1, "ISQ::LengthValue": 1, "M::num": 0})
}
