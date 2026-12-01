package repl

import "testing"

// A quoted name is one segment whatever it spells: `Far::pkg::T` names the T of a
// pkg, not the member `'pkg::T'`, and `Far::'pkg::T'` names that member alone.
func TestLookupTellsAQuotedNameFromAPath(t *testing.T) {
	for _, tc := range []struct{ name, src string }{
		{"owned", `package Far { part def <Spare> 'pkg::T'; }`},
		{"imported", `
			package Lib { part def <Spare> 'pkg::T'; }
			package Far { public import Lib::*; }`},
		{"imported twice", `
			package Lib { part def <Spare> 'pkg::T'; }
			package Rec { public import Lib::*; part def T; }
			package Far { public import Rec::*; }`},
		{"aliased", `
			package Lib { part def Spare; }
			package Far { alias 'pkg::T' for Lib::Spare; }`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := loadSource(t, tc.src)
			for _, name := range []string{"Far::'pkg::T'", "Far::Spare"} {
				if tc.name == "aliased" && name == "Far::Spare" {
					continue
				}
				if _, _, err := s.lookupSymbol(name); err != nil {
					t.Errorf("%s did not resolve: %v", name, err)
				}
			}
			if sym, fqn, err := s.lookupSymbol("Far::pkg::T"); err == nil {
				t.Errorf("Far::pkg::T resolved to %s (%s)", sym.Name, fqn)
			}
		})
	}
}

// A member of a namespace named like the quoted name's spelling is not that name.
func TestLookupOfAQuotedNameBesideANamespaceOfItsSpelling(t *testing.T) {
	s := loadSource(t, `
		package Lib { part def 'pkg::T'; }
		package Far { public import Lib::*; package pkg { part def T; } }`)
	sym, fqn, err := s.lookupSymbol("Far::pkg::T")
	if err != nil || sym.Name != "T" {
		t.Errorf("Far::pkg::T = %v (%s), %v; want the T of Far::pkg", sym, fqn, err)
	}
	if sym, _, err := s.lookupSymbol("Far::'pkg::T'"); err == nil && sym.Name != "pkg::T" {
		t.Errorf("Far::'pkg::T' resolved to %s, which is not the quoted name", sym.Name)
	}
}

// A name holding `::` is found under its whole name through each import that brings
// it, as name lookup finds it, and under no part of it.
func TestLookupOfAQuotedNameThroughEachImport(t *testing.T) {
	for _, imported := range []string{"Lib::*", "Lib::'pkg::T'", "Lib::**"} {
		s := loadSource(t, `
			package Lib { part def 'pkg::T'; }
			package Rec { public import `+imported+`; }
			package Far { public import Rec::*; }`)
		for _, ns := range []string{"Rec", "Far"} {
			if sym, _, err := s.lookupSymbol(ns + "::'pkg::T'"); err != nil || sym.Name != "pkg::T" {
				t.Errorf("import %s: %s::'pkg::T' = %v, %v; want the quoted name", imported, ns, sym, err)
			}
			for _, name := range []string{ns + "::pkg::T", ns + "::T"} {
				if sym, fqn, err := s.lookupSymbol(name); err == nil {
					t.Errorf("import %s: %s resolved to %s (%s)", imported, name, sym.Name, fqn)
				}
			}
		}
	}
}
