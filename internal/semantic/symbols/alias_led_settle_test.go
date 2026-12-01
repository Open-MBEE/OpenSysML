package symbols

import "testing"

// An import led by an alias that an import beside it brought names the alias's
// target from the first derivation on: the expansion settles, without falling
// back to deriving every importer afresh with that import left to name lookup.
func TestExpandWildcardImportsSettlesAnImportLedByAnImportedAlias(t *testing.T) {
	idx := NewIndex()
	addDoc(t, idx, "lib.sysml", "package Lib { part def Real; alias Also for Lib; }")
	addDoc(t, idx, "a.sysml", "package test { private import Lib::*; private import Also::*; }")
	addDoc(t, idx, "b.sysml", "package test { private import Lib::*; private import Also::*; }")
	idx.ExpandWildcardImports()

	for _, imp := range idx.lastTargets.at("test") {
		if imp.fqn != "Lib" {
			t.Errorf("an import of test names %q, want Lib", imp.fqn)
		}
	}
	if purge, derive, _ := idx.importersToRefresh(nil, false); len(purge) != 0 || len(derive) != 0 {
		t.Errorf("the expansion did not settle: purge %v, derive %v", purge, derive)
	}
}
