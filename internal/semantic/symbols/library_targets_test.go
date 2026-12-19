package symbols

import (
	"slices"
	"testing"
)

// The import targets a frozen library resolves are held for the models built over
// it only while a model changes nothing their resolution read. A model that does
// must have the library's importers resolved over its own index: it answers as an
// index built whole when its document arrives, and as the library alone once the
// document is gone.
func TestModelChangingWhatALibraryImportReadResolvesItAnew(t *testing.T) {
	const library = `
		package Std { part def FromStd; }
		package Reads { public import Std::*; }
		package Nested { package Std2 { part def Inner; } package In { public import Std2::*; } }
		package Awaits { public import Later::*; }
		package Deep { public import Std::Sub::*; }
		package Out { public import Later::*; package In { public import Brought::*; } }
		package Src { package Sub { part def Deep; } }
		package Relay { public import Src::*; }
		package Hub { package Slot { } }
		package Outer { private import Hub::*; package Veiled { private import Src::*; public import Slot::Deeper::*; public import Model::Gate::*; } }
		package Unveiled { public import Outer::Veiled::Sub::*; }
		package Named { public import Apart::Thing; package In { public import Short::*; } }
	`
	cases := []struct {
		name, user string
		// absent and present are names the model takes from and gives to the library's importers.
		absent, present []string
	}{
		{
			name:   "redefines a name a library import reads",
			user:   "package Std { part def FromUser; }",
			absent: []string{"Reads::FromStd", "Reads::FromUser"},
		},
		{
			name:   "shadows a name a library import reads with a short name",
			user:   "package <Std> Other { part def FromOther; }",
			absent: []string{"Reads::FromStd", "Reads::FromOther"},
		},
		{
			name:    "declares a name a library import found absent",
			user:    "package Later { part def Arrived; }",
			present: []string{"Awaits::Arrived", "Reads::FromStd"},
		},
		{
			name:    "brings a short name a library import found absent",
			user:    "package <Later> Long { part def Arrived; }",
			present: []string{"Awaits::Arrived"},
		},
		{
			name:    "declares a root name an inner library namespace owns",
			user:    "package Std2 { part def Outer; }",
			absent:  []string{"Nested::In::Outer"},
			present: []string{"Nested::In::Inner", "Reads::FromStd"},
		},
		{
			name:    "brings a name a library import found absent through another library import",
			user:    "package Later { package Brought { part def Through; } }",
			present: []string{"Out::In::Through"},
		},
		{
			name:    "brings a short name through another library import",
			user:    "package Later { package <Brought> Long { part def Through; } }",
			present: []string{"Out::In::Through"},
		},
		{
			name:    "hides behind an alias a name a library import reads",
			user:    "package Later { alias Std for Elsewhere; } package Elsewhere { part def There; }",
			present: []string{"Reads::FromStd", "Out::Std"},
		},
		{
			name:    "states an import of its own in a library namespace",
			user:    "package Reads { public import Elsewhere::*; } package Elsewhere { part def There; }",
			present: []string{"Reads::There", "Reads::FromStd"},
		},
		{
			name:    "states an import that brings a name into a library namespace",
			user:    "package Out { public import Elsewhere::*; } package Elsewhere { package Brought { part def Through; } }",
			present: []string{"Elsewhere::Brought::Through"},
		},
		{
			name:    "states a filter in a library namespace",
			user:    "package Out { filter @Later::M; } package Later { metadata def M; package Brought { part def Through; } }",
			present: []string{"Later::Brought::Through"},
		},
		{
			name:    "brings a nested short name a library import read",
			user:    "package Mine { package <Std> Other { part def FromOther; } }",
			present: []string{"Reads::FromStd", "Mine::Other::FromOther"},
		},
		{
			// Nothing the library registers or looked up by its qualified name changes:
			// only a name ending in the segment the named import was asked for arrives.
			name:    "gives a short name to the element a library import names",
			user:    "package Apart { package <Short> Thing { part def Through; } }",
			present: []string{"Named::In::Through"},
		},
		{
			// Outer::Veiled reads a namespace's members, so what it read is not held: only
			// Outer::Veiled::Sub, no longer private, tells Unveiled of the change.
			name:    "exports through a library import a name another one keeps private",
			user:    "package Model { alias Gate for Relay; }",
			present: []string{"Unveiled::Deep"},
		},
		{
			name:    "imports privately a name a library import reads",
			user:    "package Later { private import Elsewhere::*; } package Elsewhere { package Brought { part def Through; } }",
			present: []string{"Elsewhere::Brought::Through"},
		},
		{
			name:    "reads the library without changing it",
			user:    "package Mine { public import Reads::*; part def Std; }",
			present: []string{"Mine::FromStd", "Reads::FromStd"},
		},
	}
	base := frozenBase(t, map[string]string{baseDoc: library})
	alone := indexState(base)
	const userDoc = "user.sysml"
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			whole := buildIndex(t, map[string]string{baseDoc: library, userDoc: tc.user})
			over := NewOverlay(base)
			// Twice, so the second arrival meets an overlay that already held and dropped it.
			for range 2 {
				addDoc(t, over, userDoc, tc.user)
				assertHeldTargetsResolve(t, over)
				over.ExpandWildcardImports()
				assertHeldTargetsResolve(t, over)
				for _, name := range tc.absent {
					if got := len(over.LookupQualified(name)); got != 0 {
						t.Errorf("%s = %d symbols, want 0", name, got)
					}
				}
				for _, name := range tc.present {
					if got := len(over.LookupQualified(name)); got != 1 {
						t.Errorf("%s = %d symbols, want 1", name, got)
					}
				}
				if got, want := indexState(over), indexState(whole); got != want {
					t.Errorf("the overlay differs from an index built whole:\n%s", diffLines(want, got))
				}
				over.RemoveDocument(userDoc)
				assertHeldTargetsResolve(t, over)
				over.ExpandWildcardImports()
				if got := indexState(over); got != alone {
					t.Errorf("the overlay differs from its library once the document is gone:\n%s",
						diffLines(alone, got))
				}
			}
			if got := indexState(base); got != alone {
				t.Errorf("the model changed the library's index:\n%s", diffLines(alone, got))
			}
		})
	}
}

// assertHeldTargetsResolve fails when idx holds the library's import targets while
// one of its importers resolves otherwise over idx.
func assertHeldTargetsResolve(t *testing.T, idx *Index) {
	t.Helper()
	for importer, held := range idx.libraryTargetsHeld() {
		if now := idx.resolveImports(importer); !slices.Equal(now, held) {
			t.Errorf("%s resolves its imports to %v, held as %v", importer, now, held)
		}
	}
}

// A library import's resolution reads how a name is exported as well as whether it
// is registered. A model's expansion writing a name's claim and marks always
// registers or deregisters a name the resolution read too, so no model tells the
// two apart; these write each alone, the way the expansion writes it.
func TestLibraryTargetsAreHeldOnlyOverTheReexportsTheyRead(t *testing.T) {
	const library = `
		package Hub { package Slot { package Deeper { part def Reached; } } }
		package Outer { private import Hub::*; }
		package Reader { public import Outer::Slot::Deeper::*; }
	`
	base := frozenBase(t, map[string]string{baseDoc: library})
	slot := base.LookupQualified("Hub::Slot")
	if len(slot) != 1 {
		t.Fatalf("Hub::Slot = %d symbols, want 1", len(slot))
	}
	held := func(idx *Index) bool { return idx.libraryTargetsHeld() != nil }

	t.Run("a claim widened on a name an import reads", func(t *testing.T) {
		over := NewOverlay(base)
		if !held(over) {
			t.Fatal("an overlay changing nothing does not hold the library's import targets")
		}
		// Outer::Slot stays registered as it was: only its claim and its hidden mark change.
		over.reexportGated("Outer::Slot", slot[0], baseDoc, []importHop{{from: "Hub", all: true}}, []gateRoute{{}})
		if over.fqn.touches("Outer::Slot") {
			t.Fatal("exporting Outer::Slot registered the name anew: the row no longer tells the claim apart")
		}
		if held(over) {
			t.Error("the library's import targets are held over a re-export that is exported otherwise")
		}
	})

	t.Run("every importer derived afresh", func(t *testing.T) {
		over := NewOverlay(base)
		// As expandToFixpoint leaves it for the rounds that bind each import as they go.
		over.leftToLookup = map[namedIn]bool{}
		if held(over) {
			t.Error("the library's import targets are held while every importer is derived afresh")
		}
	})
}
