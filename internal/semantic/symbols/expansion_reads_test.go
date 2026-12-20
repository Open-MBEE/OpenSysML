package symbols

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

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

// importerBody renders the members of a random package: definitions, nested
// packages, aliases and wildcard imports over a few colliding names.
func importerBody(r *rand.Rand, depth int) string {
	var b strings.Builder
	packages, names := []string{"P0", "P1", "P2", "P3"}, []string{"X", "Y", "Z"}
	used := map[string]bool{}
	unused := func() string {
		for _, i := range r.Perm(len(names)) {
			if !used[names[i]] {
				used[names[i]] = true
				return names[i]
			}
		}
		return ""
	}
	for range 1 + r.Intn(4) {
		visibility := []string{"", "public ", "private "}[r.Intn(3)]
		switch r.Intn(8) {
		case 0:
			if name := unused(); name != "" {
				fmt.Fprintf(&b, "part def %s; ", name)
			}
		case 1:
			fmt.Fprintf(&b, "%simport %s::*; ", visibility, packages[r.Intn(4)])
		case 2:
			fmt.Fprintf(&b, "%simport %s::*; ", visibility, names[r.Intn(3)])
		case 3:
			fmt.Fprintf(&b, "%simport %s::%s::*; ", visibility, names[r.Intn(3)], names[r.Intn(3)])
		case 4:
			fmt.Fprintf(&b, "%simport %s::%s::*; ", visibility, packages[r.Intn(4)], names[r.Intn(3)])
		case 5, 6:
			if name := unused(); depth < 2 && name != "" {
				fmt.Fprintf(&b, "package %s { %s} ", name, importerBody(r, depth+1))
			}
		case 7:
			if name := unused(); name != "" {
				fmt.Fprintf(&b, "alias %s for %s; ", name, packages[r.Intn(4)])
			}
		}
	}
	return b.String()
}

// An edit leaves the same index under an idle recorder as under one keeping its
// reads: what one importer's imports resolved to decides nothing for the next.
func TestExpansionUnderAnIdleRecorderLeavesTheSameIndex(t *testing.T) {
	for seed := range int64(500) {
		r := rand.New(rand.NewSource(seed))
		document := func(i int) (name, source string) {
			return fmt.Sprintf("d%d.sysml", i), fmt.Sprintf("package P%d { %s}", i, importerBody(r, 0))
		}
		docs := map[string]string{}
		for i := range 4 {
			name, source := document(i)
			docs[name] = source
		}
		var edits [3][2]string
		for i := range edits {
			edits[i][0], edits[i][1] = document(r.Intn(4))
		}
		after := func(idle bool) []string {
			idx := buildIndex(t, docs)
			idx.SetReadRecorder(&idleReads{idle: idle})
			var states []string
			for _, edit := range edits {
				addDoc(t, idx, edit[0], edit[1])
				idx.ExpandWildcardImports()
				states = append(states, indexState(idx))
			}
			return states
		}
		kept, idle := after(false), after(true)
		for i := range kept {
			if kept[i] != idle[i] {
				t.Fatalf("seed %d: edit %d of %v to %v leaves under an idle recorder:\n%s\nunder one keeping its reads:\n%s",
					seed, i+1, edits, docs, idle[i], kept[i])
			}
		}
	}
}
