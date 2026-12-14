package symbols

import "testing"

// idleReads is a recorder that keeps nothing of what it is told while idle.
type idleReads struct {
	recordedReads
	idle bool
}

func (r *idleReads) Idle() bool { return r.idle }

// An expansion with nothing to derive reads the imports of every importer. Under
// a recorder keeping nothing, the importers share one reading of a namespace
// they all import; a recorder keeping its reads is told every one.
func TestExpansionSharesOneReadingUnderAnIdleRecorder(t *testing.T) {
	docs := map[string]string{
		"hub.sysml": `package Hub { part def Wheel; } package Mid { public import Hub::*; }`,
		"a.sysml":   `package A { import Mid::*; package In { import Wheel::*; } }`,
		"b.sysml":   `package B { import Mid::*; package In { import Wheel::*; } }`,
		"c.sysml":   `package C { import Mid::*; package In { import Wheel::*; } }`,
	}
	told := func(idle bool) int {
		t.Helper()
		idx := buildIndex(t, docs)
		before := indexState(idx)
		reads := &idleReads{idle: idle}
		idx.SetReadRecorder(reads)
		idx.ExpandWildcardImports()
		if after := indexState(idx); after != before {
			t.Fatalf("an expansion with nothing changed moved the index:\n%s\nwas:\n%s", after, before)
		}
		return len(reads.names)
	}
	kept, idle := told(false), told(true)
	if idle >= kept {
		t.Fatalf("the importers read %d name(s) under an idle recorder, %d under one keeping them", idle, kept)
	}
}
