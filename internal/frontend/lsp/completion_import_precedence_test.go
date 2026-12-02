package lsp

import "testing"

// Completion after `v.` offers the members of the type name lookup reads v's type as: a
// namespace's own member before one its import brings, wherever it is declared, and also
// when its declaration is what follows the unfinished `v.` being completed.
func TestCompletionOnDotReadsTheTypeNameLookupReads(t *testing.T) {
	const own = `part def T { attribute fromMem = 1; }`
	for _, tc := range []struct{ name, body string }{
		{"declared after its use", `private import Q::*; part v : T; ` + own + ` attribute zz = v.`},
		{"declared before its use", `private import Q::*; ` + own + ` part v : T; attribute zz = v.`},
		{"declared after the name being completed", `private import Q::*; part v : T; attribute zz = v. ` + own},
		{"declared on the line after the name being completed", "private import Q::*; part v : T; attribute zz = v.\n\t" + own},
		{"a usage after the name being completed", `private import Q::*; ` + own + ` part v : T; attribute zz = v. part w : T;`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := completionAt(t, `package Q { part def T { attribute fromQ = 1; } }
package P {
	part def T { attribute fromP = 1; }
	package Mem { `+tc.body+`
	}
}
`, "zz = v.")
			if _, ok := items["fromMem"]; !ok {
				t.Errorf("completion after 'v.' misses 'fromMem'; got %v", labelsOf(items))
			}
			for _, other := range []string{"fromQ", "fromP"} {
				if _, ok := items[other]; ok {
					t.Errorf("completion after 'v.' offers %q, a member of another T", other)
				}
			}
		})
	}
}

// Completion after `Far::` offers what an import of a namespace an enclosing type may
// inherit brings, read as name lookup reads it: the inherited namespace's members where
// one is inherited, the outer one's where none is.
func TestCompletionOffersWhatAnImportOfAnInheritableNamespaceBrings(t *testing.T) {
	for _, tc := range []struct {
		name, base, from string
		want, not        []string
	}{
		{"inherited, through another import", " :> Base", "Far", []string{"T"}, []string{"Outer"}},
		{"inherited, in the importing namespace", " :> Base", "P::D::K", []string{"T"}, []string{"Outer"}},
		{"not inherited", "", "Far", []string{"T", "Outer"}, nil},
		{"not inherited, in the importing namespace", "", "P::D::K", []string{"T", "Outer"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := completionAt(t, `package P {
	package X { part def T; part def Outer; }
	part def Base { package X { part def T; } }
	part def D`+tc.base+` { package K { public import X::*; } }
}
package Far { public import P::D::K::*; }
package Use { part c : `+tc.from+`::
}
`, "part c : "+tc.from+"::")
			for _, name := range tc.want {
				if _, ok := items[name]; !ok {
					t.Errorf("completion after %s:: misses %q; got %v", tc.from, name, labelsOf(items))
				}
			}
			for _, name := range tc.not {
				if _, ok := items[name]; ok {
					t.Errorf("completion after %s:: offers %q, which name lookup does not read there", tc.from, name)
				}
			}
		})
	}
}

// A wildcard import carries onward what a named import of its target brings, so
// qualified completion into the importer offers it, and not what a private one brings.
func TestCompletionOffersWhatANamedImportBelowAWildcardImportBrings(t *testing.T) {
	src := "package X { part def Top; package Inner { part def Nested; } }\npackage M { public import X::**; }\npackage A { part def Only; part def Plain; part def Kept; }\npackage Both { public import M::Nested; public import A::Plain; private import A::Kept; }\npackage Far { public import Both::*; }\npart f : Far::\n"
	items := completionAt(t, src, "part f : Far::")
	for _, label := range []string{"Nested", "Plain"} {
		if _, ok := items[label]; !ok {
			t.Errorf("completion under Far:: missing %q; got %v", label, labelsOf(items))
		}
	}
	for _, label := range []string{"Kept", "Top", "Only"} {
		if _, ok := items[label]; ok {
			t.Errorf("completion under Far:: offers %q, which no import brings there", label)
		}
	}
}
