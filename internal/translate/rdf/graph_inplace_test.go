package rdf

import (
	"slices"
	"strconv"
	"testing"
)

// RewriteTriplesUnread leaves the graph as RewriteTriples does: triples dropped,
// the first kept of those made equal, lookups and later adds seeing the result.
func TestRewriteTriplesUnreadAgreesWithRewriteTriples(t *testing.T) {
	a, b, c := IRI(Element+"A"), IRI(Element+"B"), IRI(Element+"C")
	name := SysMLTerm("declaredName")
	triple := func(subject Term, text string) Triple {
		return Triple{Subject: subject, Predicate: name, Object: String(text)}
	}
	stated := []Triple{triple(a, "x"), triple(b, "drop"), triple(a, "y"), triple(c, "z"), triple(a, "old"), triple(c, "old")}
	rewrites := map[string]func(*Triple) bool{
		"nothing": func(*Triple) bool { return true },
		"drops":   func(triple *Triple) bool { return triple.Object.Value != "drop" },
		"changes": func(triple *Triple) bool {
			if triple.Object.Value == "x" {
				triple.Object = String("w")
			}
			return true
		},
		"drops and makes equal": func(triple *Triple) bool {
			switch triple.Object.Value {
			case "drop":
				return false
			case "old":
				triple.Object = String("y")
			case "x":
				triple.Object = String("z")
			}
			return true
		},
		"drops all": func(*Triple) bool { return false },
	}
	for label, rewrite := range rewrites {
		for _, indexed := range []bool{false, true} {
			read, unread := NewGraphOf(slices.Clone(stated), nil), NewGraphOf(slices.Clone(stated), nil)
			if indexed {
				read.Subjects()
				unread.Subjects()
			}
			read.MarkCollectionsSettled()
			unread.MarkCollectionsSettled()
			read.RewriteTriples(rewrite)
			unread.RewriteTriplesUnread(rewrite)
			if got, want := unread.Triples(), read.Triples(); !slices.Equal(got, want) {
				t.Fatalf("%s: triples = %v, want %v", label, got, want)
			}
			if unread.CollectionsSettled() {
				t.Errorf("%s: the rewritten graph still vouches for its collections", label)
			}
			if got, want := unread.Subjects(), read.Subjects(); !slices.Equal(got, want) {
				t.Errorf("%s: subjects = %v, want %v", label, got, want)
			}
			for _, subject := range []Term{a, b, c} {
				if got, want := unread.Objects(subject, name.Value), read.Objects(subject, name.Value); !slices.Equal(got, want) {
					t.Errorf("%s: objects of %v = %v, want %v", label, subject, got, want)
				}
			}
			for _, added := range []Triple{triple(a, "y"), triple(b, "drop")} {
				read.AddTriple(added)
				unread.AddTriple(added)
			}
			if got, want := unread.Triples(), read.Triples(); !slices.Equal(got, want) {
				t.Errorf("%s: adding after the rewrite = %v, want %v", label, got, want)
			}
		}
	}
}

// RewriteTriplesUnread holds no second copy of the triples it changes.
func TestRewriteTriplesUnreadRewritesWhereTheTriplesStand(t *testing.T) {
	triples := make([]Triple, 0, 4096)
	for i := range cap(triples) {
		triples = append(triples, Triple{Subject: IRI(Element + "s"), Predicate: SysMLTerm("p"), Object: String(strconv.Itoa(i))})
	}
	g := NewGraphOf(triples, nil)
	g.Subjects()
	names := [2]Term{IRI(Element + "t"), IRI(Element + "u")}
	run := 0
	allocated := testing.AllocsPerRun(1, func() {
		run++
		g.RewriteTriplesUnread(func(triple *Triple) bool {
			triple.Subject = names[run%2]
			return true
		})
	})
	if g.Triples()[0].Subject != names[run%2] {
		t.Fatal("the last rewrite changed nothing")
	}
	if &g.Triples()[0] != &triples[0] {
		t.Error("the rewritten triples are not in the graph's own storage")
	}
	// The index and the duplicate check allocate a few growing slices and one
	// map; a copy per changed triple would be thousands.
	if allocated > 200 {
		t.Errorf("rewriting %d triples made %v allocations", len(triples), allocated)
	}
}

// Inserting states each triple at its place in the graph's own storage.
func TestInsertingStatesTriplesInPlace(t *testing.T) {
	a := IRI(Element + "A")
	triple := func(text string) Triple {
		return Triple{Subject: a, Predicate: SysMLTerm("declaredName"), Object: String(text)}
	}
	held := []Triple{triple("0"), triple("1"), triple("2")}
	cases := map[string]struct {
		insertions []Insertion
		want       []Triple
	}{
		"none":   {nil, held},
		"first":  {[]Insertion{{0, triple("x")}}, []Triple{triple("x"), triple("0"), triple("1"), triple("2")}},
		"last":   {[]Insertion{{3, triple("x")}}, []Triple{triple("0"), triple("1"), triple("2"), triple("x")}},
		"middle": {[]Insertion{{2, triple("x")}}, []Triple{triple("0"), triple("1"), triple("x"), triple("2")}},
		"several at one place and others": {
			[]Insertion{{0, triple("w")}, {1, triple("x")}, {1, triple("y")}, {3, triple("z")}},
			[]Triple{triple("w"), triple("0"), triple("x"), triple("y"), triple("1"), triple("2"), triple("z")},
		},
	}
	for label, c := range cases {
		storage := make([]Triple, len(held), len(held)+len(c.insertions)+2)
		copy(storage, held)
		g := NewGraphOf(storage, map[string]string{"sysml": SysML})
		g.Subjects()
		got := g.Inserting(c.insertions, 2)
		if !slices.Equal(got.Triples(), c.want) {
			t.Errorf("%s: triples = %v, want %v", label, got.Triples(), c.want)
		}
		if &got.Triples()[0] != &storage[0] {
			t.Errorf("%s: the triples were copied though the storage had room", label)
		}
		if got.Prefixes["sysml"] != SysML {
			t.Errorf("%s: the prefixes were lost", label)
		}
		if objects := got.Objects(a, SysML+"declaredName"); len(objects) != len(c.want) {
			t.Errorf("%s: the graph reads %d objects, want %d", label, len(objects), len(c.want))
		}
		got.AddTriple(triple("0"))
		got.AddTriple(triple("new"))
		if want := append(slices.Clone(c.want), triple("new")); !slices.Equal(got.Triples(), want) {
			t.Errorf("%s: adding afterwards = %v, want %v", label, got.Triples(), want)
		}
	}
	grown := NewGraphOf(slices.Clip(slices.Clone(held)), nil).Inserting([]Insertion{{1, triple("x")}}, 0)
	if want := []Triple{triple("0"), triple("x"), triple("1"), triple("2")}; !slices.Equal(grown.Triples(), want) {
		t.Errorf("without room: triples = %v, want %v", grown.Triples(), want)
	}
	if got := cap(grown.Triples()); got != 4 {
		t.Errorf("without room: the triples stand in storage for %d, want the 4 needed", got)
	}
}
