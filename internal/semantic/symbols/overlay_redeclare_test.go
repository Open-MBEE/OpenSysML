package symbols

import (
	"fmt"
	"testing"
)

// A model that states imports through a namespace its library declares changes what
// the library's own imports there name. Once the model is gone the overlay holds what
// the library alone holds, and a re-export the model's import displaced is not kept
// beside the one that replaced it.
func TestOverlayDropsWhatARedeclaredLibraryNamespaceImported(t *testing.T) {
	const library = `package Hub { package Slot { } } package Outer { private import Hub::*; }`
	const elsewhere = ` package Std { part def F; } package Else { package Hub { package Slot { } } }`
	cases := []struct{ name, user string }{
		{
			name: "names the library import's target anew",
			user: `package Outer { public import Else::Hub; }` + elsewhere,
		},
		{
			name: "redeclares the namespace twice",
			user: `package Outer { public import Std::*; } package Outer { public import Else::Hub; }` + elsewhere,
		},
		{
			name: "imports as the library does from a namespace of its own",
			user: `package Mine { private import Hub::*; public import Else::Hub; }` + elsewhere,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertOverlayFollowsAddAndRemove(t, library, tc.user)
		})
	}
}

// Every model of one or two blocks redeclaring a library namespace, added to and
// removed from an overlay twice over, leaves the index a build of the whole holds and
// then the one the library alone holds.
func TestOverlayFollowsModelsRedeclaringALibraryNamespace(t *testing.T) {
	const elsewhere = ` package Std { part def F; package Slot { } } package Else { package Hub { package Slot { } part def G; } }`
	imports := []string{
		"",
		"public import Std::*;",
		"private import Std::*;",
		"public import Else::Hub;",
		"private import Else::Hub;",
		"public import Else::*;",
		"private import Hub::*;",
		"public import Hub::*;",
	}
	models := 0
	for _, visibility := range []string{"private", "public"} {
		library := fmt.Sprintf(`package Hub { package Slot { } } package Outer { %s import Hub::*; }`, visibility)
		for _, namespace := range []string{"Outer", "Mine"} {
			for _, first := range imports {
				for _, second := range append([]string{"-"}, imports...) {
					user := fmt.Sprintf("package %s { %s }", namespace, first)
					if second != "-" {
						user += fmt.Sprintf(" package %s { %s }", namespace, second)
					}
					models++
					assertOverlayFollowsAddAndRemove(t, library, user+elsewhere)
				}
			}
		}
	}
	if want := 288; models != want {
		t.Errorf("%d models, want %d", models, want)
	}
}

// assertOverlayFollowsAddAndRemove adds user to an overlay of library and removes it,
// twice so the second arrival meets an overlay that already held and dropped it,
// comparing the index state with a fresh build's each time.
func assertOverlayFollowsAddAndRemove(t *testing.T, library, user string) {
	t.Helper()
	const userDoc = "user.sysml"
	base := frozenBase(t, map[string]string{baseDoc: library})
	alone := indexState(base)
	whole := indexState(buildIndex(t, map[string]string{baseDoc: library, userDoc: user}))
	over := NewOverlay(base)
	for round := range 2 {
		addDoc(t, over, userDoc, user)
		over.ExpandWildcardImports()
		if got := indexState(over); got != whole {
			t.Errorf("round %d: the overlay differs from an index built whole on\n%s\n%s\n%s",
				round, library, user, diffLines(whole, got))
		}
		over.RemoveDocument(userDoc)
		over.ExpandWildcardImports()
		if got := indexState(over); got != alone {
			t.Errorf("round %d: the overlay differs from its library once the model is gone on\n%s\n%s\n%s",
				round, library, user, diffLines(alone, got))
		}
	}
}
