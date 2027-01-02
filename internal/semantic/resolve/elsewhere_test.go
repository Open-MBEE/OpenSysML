package resolve

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// A name read elsewhere than where it is written is answered for the scope its reader chose
// and leaves the written name's own answer alone, whichever is read first (KerML §8.2.3.5.4).
func TestANameReadElsewhereNeitherTakesNorLeavesTheWrittenNamesAnswer(t *testing.T) {
	for _, elsewhereFirst := range []bool{false, true} {
		idx := indexOf(t, map[string]string{
			"a.sysml": `package P { attribute x; part a { attribute x; } }`,
		})
		r := New(idx)
		declaring := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
		written := scopeOf(t, declaring, "a")
		name := qn(false, "x")
		read := func(scope *symbols.Scope, elsewhere bool) *symbols.Scope {
			t.Helper()
			var sym *symbols.Symbol
			var ok bool
			if elsewhere {
				r.Elsewhere(func() { sym, ok = r.ResolveQualified(scope, name) })
			} else {
				sym, ok = r.ResolveQualified(scope, name)
			}
			if !ok {
				t.Fatalf("elsewhere first %v: x did not resolve (elsewhere %v)", elsewhereFirst, elsewhere)
			}
			return sym.OwnerScope
		}
		for round := 0; round < 2; round++ {
			for _, elsewhere := range []bool{elsewhereFirst, !elsewhereFirst} {
				scope := written
				if elsewhere {
					scope = declaring
				}
				if got := read(scope, elsewhere); got != scope {
					t.Errorf("elsewhere first %v, round %d: x read elsewhere (%v) is %s's, want the x of the scope read in",
						elsewhereFirst, round, elsewhere, symbols.FQNOf(got.Owner()))
				}
			}
		}
		if len(r.Diagnostics) != 0 {
			t.Errorf("elsewhere first %v: %v", elsewhereFirst, r.Diagnostics)
		}
	}
}

func TestAQualifiedCallReadElsewhereKeepsItsOverloads(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"a.sysml": `package P { package L { calc def f { in x : ScalarValues::Integer; } calc def f { in x : ScalarValues::String; } } }`,
	})
	r := New(idx)
	scope := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
	name := qn(false, "L", "f")
	var elsewhere []*symbols.Symbol
	r.Elsewhere(func() { elsewhere = r.InvocationCandidates(scope, name) })
	if written := r.InvocationCandidates(scope, name); len(elsewhere) != 2 || len(written) != 2 {
		t.Errorf("L::f names %d declarations read elsewhere and %d where it is written, want 2 and 2", len(elsewhere), len(written))
	}
}

func TestANameReadElsewhereReachesWhatAnImportOfAnAliasSurfaces(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"a.sysml": `package L { part def F; alias H for F; } package P { private import L::H; }`,
	})
	r := New(idx)
	scope := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
	var sym *symbols.Symbol
	var ok bool
	r.Elsewhere(func() { sym, ok = r.ResolveQualified(scope, qn(false, "H")) })
	if !ok || sym == nil || sym.Name != "F" {
		t.Errorf("H read elsewhere through `import L::H` = %v, %v, want L::F", sym, ok)
	}
	if again, ok := r.ResolveQualified(scope, qn(false, "H")); !ok || again != sym {
		t.Errorf("H read where it is written = %v, %v, want L::F", again, ok)
	}
}

// A name read elsewhere answers for its segments from that read, whatever the scope it is
// written in left on it, and leaves those records as they were.
func TestSegmentsOfANameReadElsewhereAreThoseOfThatRead(t *testing.T) {
	for _, writtenFirst := range []bool{false, true} {
		idx := indexOf(t, map[string]string{
			"a.sysml": `package P {
				package L { part def F; alias H for F; calc def f { in x : ScalarValues::Integer; } calc def f { in x : ScalarValues::String; } }
				part a { package L { part def H; calc def f { in x : ScalarValues::Integer; } } }
			}`,
		})
		r := New(idx)
		outer := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
		written := scopeOf(t, outer, "a")
		outerL, writtenL := scopeOf(t, outer, "L").Owner(), scopeOf(t, written, "L").Owner()
		name, call := qn(false, "L", "H"), qn(false, "L", "f")
		readWritten := func() {
			t.Helper()
			sym, ok := r.ResolveQualified(written, name)
			qualifier, _ := r.PartSymbol(name, 0)
			_, aliased := r.PartAlias(name, 1)
			if !ok || sym.Name != "H" || qualifier != writtenL || aliased {
				t.Errorf("written first %v: L::H where it is written = %v through %v (alias %v), want a::L::H", writtenFirst, sym, qualifier, aliased)
			}
			if got := r.InvocationCandidates(written, call); len(got) != 1 || got[0].OwnerScope.Owner() != writtenL {
				t.Errorf("written first %v: L::f where it is written names %v, want the one of a::L", writtenFirst, got)
			}
		}
		if writtenFirst {
			readWritten()
		}
		r.Elsewhere(func() {
			sym, ok := r.ResolveQualified(outer, name)
			qualifier, _ := r.PartSymbol(name, 0)
			alias, aliased := r.PartAlias(name, 1)
			if !ok || sym.Name != "F" || qualifier != outerL || !aliased || alias.Name != "H" {
				t.Errorf("written first %v: L::H read elsewhere = %v through %v (alias %v), want P::L::F as H", writtenFirst, sym, qualifier, alias)
			}
			if got := r.InvocationCandidates(outer, call); len(got) != 2 || got[0].OwnerScope.Owner() != outerL {
				t.Errorf("written first %v: L::f read elsewhere names %v, want the two of P::L", writtenFirst, got)
			}
		})
		if _, left := r.PartSymbol(name, 0); left != writtenFirst {
			t.Errorf("written first %v: the read elsewhere changed whether L::H holds segments (%v)", writtenFirst, left)
		}
		readWritten()
		if len(r.Diagnostics) != 0 {
			t.Errorf("written first %v: %v", writtenFirst, r.Diagnostics)
		}
	}
}

// What a name read elsewhere last read lasts only until Elsewhere returns, so reading it
// again journals nothing more for a tracking resolver to hold until the document changes.
func TestReadingANameElsewhereAgainJournalsNothingMore(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"a.sysml": `package P { attribute x; part a { attribute x; } }`,
	})
	r := New(idx)
	r.Track()
	declaring := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
	name := qn(false, "x")
	read := func() int {
		r.Elsewhere(func() { r.ResolveQualified(declaring, name) })
		n := 0
		for _, f := range r.owners {
			n += len(f.journal)
		}
		return n
	}
	if first, again := read(), read(); again != first {
		t.Fatalf("the journal holds %d droppers after one read elsewhere and %d after a second", first, again)
	}
}

// An Elsewhere reached through a declaration's own names inside another keeps its reads to
// itself and gives the outer one's back: the outer goes on reading once it returns.
func TestAnElsewhereInsideADeclarationsOwnReadGivesTheOutersReadsBack(t *testing.T) {
	idx := indexOf(t, map[string]string{
		"a.sysml": `package P { attribute x; part a { attribute x; } }`,
	})
	r := New(idx)
	declaring := scopeOf(t, idx.DocumentRoot("a.sysml"), "P")
	written := scopeOf(t, declaring, "a")
	outer, inner := qn(false, "x"), qn(false, "x")
	r.Elsewhere(func() {
		before, _ := r.ResolveQualified(declaring, outer)
		r.whereWritten(func() {
			r.Elsewhere(func() {
				if sym, ok := r.ResolveQualified(written, inner); !ok || sym.OwnerScope != written {
					t.Fatalf("the inner read did not reach a's x")
				}
			})
		})
		if parts, _ := r.segments(outer); len(parts) != 1 || parts[0] != before {
			t.Fatalf("the outer name's segments are %v after the inner Elsewhere, want its own read", parts)
		}
		if parts, _ := r.segments(inner); len(parts) != 0 {
			t.Fatalf("the outer Elsewhere answers the inner one's read: %v", parts)
		}
		if after, ok := r.ResolveQualified(declaring, outer); !ok || after != before {
			t.Fatalf("the outer read moved after the inner Elsewhere")
		}
	})
}
