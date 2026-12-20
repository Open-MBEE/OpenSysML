package symbols

import "testing"

// An alias for `$::T` is read from the root, not as the alias for the local T
// stated beside it: the import through it brings the root package's members.
func TestImportThroughARootedAliasReadsTheRootPackage(t *testing.T) {
	idx := NewIndex()
	addDoc(t, idx, "rooted.sysml", `package T { part def Root; }
package P {
	package T { }
	alias Near for T;
	alias Far for $::T;
	public import Near::*;
	public import Far::*;
}`)
	idx.ExpandWildcardImports()
	wantNamed(t, idx, "P::Root", 1)
}
