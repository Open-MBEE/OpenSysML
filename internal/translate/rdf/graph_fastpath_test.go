package rdf

import (
	"slices"
	"strconv"
	"testing"
)

// A graph made by NewGraphOf reads its triples in order, and once added to it
// still drops a triple it already holds.
func TestNewGraphOfDropsDuplicatesOnceAddedTo(t *testing.T) {
	p := IRI(Element + "P")
	t1 := Triple{Subject: p, Predicate: SysMLTerm("declaredName"), Object: String("P")}
	t2 := Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__A")}
	t3 := Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__B")}
	g := NewGraphOf([]Triple{t1, t2}, map[string]string{"sysml": SysML})
	if !slices.Equal(g.Triples(), []Triple{t1, t2}) || g.Prefixes["sysml"] != SysML {
		t.Fatalf("the graph does not hold its triples and prefixes as given: %v %v", g.Triples(), g.Prefixes)
	}
	if !g.Has(t2) || g.Has(t3) {
		t.Errorf("Has(t2) = %v, Has(t3) = %v", g.Has(t2), g.Has(t3))
	}
	g.AddTriple(t1)
	g.AddTriple(t3)
	g.AddTriple(t3)
	if !slices.Equal(g.Triples(), []Triple{t1, t2, t3}) {
		t.Errorf("adding a held triple or one twice changed the graph: %v", g.Triples())
	}
	if got := g.Objects(p, SysML+"ownedMember"); len(got) != 2 {
		t.Errorf("ownedMember = %v", got)
	}
}

func TestGraphBuilderPreservesOrderAndDropsDuplicates(t *testing.T) {
	p := IRI(Element + "P")
	first := Triple{Subject: p, Predicate: SysMLTerm("declaredName"), Object: String("P")}
	second := Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__A")}
	builder := NewGraphBuilder(3)
	builder.AddTriple(first)
	builder.AddTriple(second)
	builder.AddTriple(first)

	graph := builder.Build()
	if !slices.Equal(graph.Triples(), []Triple{first, second}) {
		t.Fatalf("built triples = %v, want %v", graph.Triples(), []Triple{first, second})
	}
	if graph.Prefixes["sysml"] != SysML || !graph.Has(first) {
		t.Fatalf("built graph prefixes or membership are incorrect: %v", graph.Prefixes)
	}
	builder.Add(IRI(Element+"Q"), SysMLTerm("declaredName"), String("Q"))
	if !slices.Equal(graph.Triples(), []Triple{first, second}) {
		t.Fatalf("adding to a used builder changed its graph: %v", graph.Triples())
	}
}

func TestHasBuildsIndexWhenNoCacheExists(t *testing.T) {
	triple := Triple{Subject: IRI(Element + "P"), Predicate: SysMLTerm("declaredName"), Object: String("P")}
	graph := NewGraphOf([]Triple{triple}, nil)
	if graph.index != nil || !graph.Has(triple) || graph.index == nil {
		t.Fatalf("Has did not build and use the subject index: index=%v", graph.index)
	}
}

func TestCompactKeepsGraphQueriesAndDropsDuplicateSet(t *testing.T) {
	p := IRI(Element + "P")
	t1 := Triple{Subject: p, Predicate: SysMLTerm("declaredName"), Object: String("P")}
	t2 := Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__A")}
	g := NewGraphOf([]Triple{t1, t2}, map[string]string{"sysml": SysML})
	if got := g.Objects(p, SysML+"ownedMember"); !slices.Equal(got, []Term{t2.Object}) {
		t.Fatalf("ownedMember before compact = %v", got)
	}
	g.Compact()
	if !g.Has(t1) || g.Has(Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__B")}) {
		t.Fatal("Has changed after compact")
	}
	g.AddTriple(t2)
	if !slices.Equal(g.Triples(), []Triple{t1, t2}) {
		t.Fatalf("adding a held triple after compact changed the graph: %v", g.Triples())
	}
}

func TestCompactReleasesExcessTripleCapacity(t *testing.T) {
	builder := NewGraphBuilder(10)
	builder.Add(IRI(Element+"A"), SysMLTerm("declaredName"), String("A"))
	builder.Add(IRI(Element+"B"), SysMLTerm("declaredName"), String("B"))
	graph := builder.Build()
	if cap(graph.triples) <= len(graph.triples)+len(graph.triples)/2 {
		t.Fatalf("test graph capacity %d is not excessive for %d triples", cap(graph.triples), len(graph.triples))
	}

	graph.Compact()
	if cap(graph.triples) != len(graph.triples) {
		t.Fatalf("compacted capacity = %d, want %d", cap(graph.triples), len(graph.triples))
	}
}

func TestRewriteTriplesRebuildsGraphIndexesAndDuplicateSet(t *testing.T) {
	a, b := IRI(Element+"A"), IRI(Element+"B")
	predicate := SysMLTerm("declaredName")
	first := Triple{Subject: a, Predicate: predicate, Object: String("A")}
	second := Triple{Subject: a, Predicate: predicate, Object: String("B")}
	removed := Triple{Subject: b, Predicate: predicate, Object: String("B")}
	g := NewGraph()
	g.AddTriple(first)
	g.AddTriple(second)
	g.AddTriple(removed)
	g.Subjects()
	g.Objects(a, predicate.Value)

	g.RewriteTriples(func(triple *Triple) bool {
		if got := g.Objects(a, predicate.Value); !slices.Equal(got, []Term{first.Object, second.Object}) {
			t.Errorf("lookup during rewrite = %v, want the original objects", got)
		}
		if triple.Subject == b {
			return false
		}
		triple.Object = first.Object
		return true
	})
	if got := g.Triples(); !slices.Equal(got, []Triple{first}) {
		t.Fatalf("rewritten triples = %v, want the duplicate-free first triple", got)
	}
	if got := g.Subjects(); !slices.Equal(got, []Term{a}) {
		t.Fatalf("rewritten subjects = %v, want only %v", got, a)
	}
	g.AddTriple(first)
	g.AddTriple(second)
	if got := g.Triples(); !slices.Equal(got, []Triple{first, second}) {
		t.Fatalf("adding after rewrite = %v, want the original and a new triple", got)
	}
}

func TestRewriteTriplesDoesNotBuildDuplicateSetForUnchangedUniqueTriples(t *testing.T) {
	a, b := IRI(Element+"A"), IRI(Element+"B")
	graph := NewGraphOf([]Triple{
		{Subject: a, Predicate: SysMLTerm("declaredName"), Object: String("A")},
		{Subject: b, Predicate: SysMLTerm("declaredName"), Object: String("B")},
	}, nil)
	graph.Subjects()

	graph.RewriteTriples(func(triple *Triple) bool {
		return triple.Subject == a
	})
	if graph.seen != nil {
		t.Fatal("rewrite built a duplicate set for unchanged unique triples")
	}
	if got := graph.Triples(); !slices.Equal(got, []Triple{
		{Subject: a, Predicate: SysMLTerm("declaredName"), Object: String("A")},
	}) {
		t.Fatalf("rewritten triples = %v, want only subject %v", got, a)
	}
}

func TestSubjectsCachesInsertionOrderAcrossGraphGrowth(t *testing.T) {
	a, b := IRI(Element+"A"), IRI(Element+"B")
	g := NewGraphOf([]Triple{
		{Subject: a, Predicate: SysMLTerm("declaredName"), Object: String("A")},
		{Subject: b, Predicate: SysMLTerm("declaredName"), Object: String("B")},
	}, nil)
	got := g.Subjects()
	got[0] = b
	g.Add(a, SysMLTerm("qualifiedName"), String("A"))
	g.Add(IRI(Element+"C"), SysMLTerm("declaredName"), String("C"))
	if want := []Term{a, b, IRI(Element + "C")}; !slices.Equal(g.Subjects(), want) {
		t.Fatalf("Subjects after mutation = %v, want %v", g.Subjects(), want)
	}
}

func TestGraphViewsPreserveQueryOrder(t *testing.T) {
	a, b := IRI(Element+"A"), IRI(Element+"B")
	first := Triple{Subject: a, Predicate: SysMLTerm("declaredName"), Object: String("A")}
	second := Triple{Subject: a, Predicate: SysMLTerm("ownedMember"), Object: b}
	third := Triple{Subject: b, Predicate: SysMLTerm("declaredName"), Object: String("B")}
	graph := NewGraphOf([]Triple{first, second, third}, nil)

	if got, want := graph.SubjectsView(), graph.Subjects(); !slices.Equal(got, want) {
		t.Fatalf("subject view = %v, want %v", got, want)
	}
	if got, want := graph.PredicatesView(a), graph.Predicates(a); !slices.Equal(got, want) {
		t.Fatalf("predicate view = %v, want %v", got, want)
	}
	if got, want := graph.ObjectsView(a, second.Predicate.Value), graph.Objects(a, second.Predicate.Value); !slices.Equal(got, want) {
		t.Fatalf("object view = %v, want %v", got, want)
	}
}

func TestSubjectsDeduplicatesBySubjectValue(t *testing.T) {
	iri := IRI(Element + "same")
	literal := String(iri.Value)
	other := IRI(Element + "other")
	graph := NewGraphOf([]Triple{
		{Subject: iri, Predicate: SysMLTerm("declaredName"), Object: String("same")},
	}, nil)
	graph.Subjects()
	graph.Add(literal, SysMLTerm("declaredName"), String("literal subject"))
	graph.Add(other, SysMLTerm("declaredName"), String("other"))
	if got, want := graph.Subjects(), []Term{iri, other}; !slices.Equal(got, want) {
		t.Fatalf("Subjects = %v, want %v", got, want)
	}
	graph.RewriteTriples(func(triple *Triple) bool {
		if triple.Subject == other {
			triple.Subject = String(iri.Value)
		}
		return true
	})
	if got, want := graph.Subjects(), []Term{iri}; !slices.Equal(got, want) {
		t.Fatalf("Subjects after rewrite = %v, want %v", got, want)
	}
}

func TestNewGraphOfWithIndexOverlayCopiesOnlyChangedSubjects(t *testing.T) {
	p := IRI(Element + "P")
	q := IRI(Element + "Q")
	a := IRI(Element + "P__A")
	b := IRI(Element + "P__B")
	first := Triple{Subject: p, Predicate: SysMLTerm("declaredName"), Object: String("P")}
	existing := Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: a}
	unmodified := Triple{Subject: q, Predicate: SysMLTerm("declaredName"), Object: String("Q")}
	base := NewGraphOf([]Triple{first, existing, unmodified}, map[string]string{"sysml": SysML})
	base.ObjectsView(p, SysML+"declaredName")
	base.ObjectsView(q, SysML+"declaredName")

	added := []Triple{
		{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: b},
		{Subject: p, Predicate: SysMLTerm("owner"), Object: q},
		{Subject: IRI(Element + "M"), Predicate: SysMLTerm("memberElement"), Object: p},
	}
	triples := []Triple{added[1], first, added[0], existing, unmodified, added[2]}
	graph := NewGraphOfWithIndexOverlay(triples, base.Prefixes, base, added)
	if graph.index[q] != base.index[q] {
		t.Error("the graph copied an unchanged subject index")
	}
	if graph.index[p] == base.index[p] {
		t.Error("the graph reused an index it needed to update")
	}
	if got := graph.PredicatesView(p); !slices.Equal(got, []string{SysML + "owner", SysML + "declaredName", SysML + "ownedMember"}) {
		t.Errorf("predicates = %v", got)
	}
	if got := graph.ObjectsView(p, SysML+"ownedMember"); !slices.Equal(got, []Term{b, a}) {
		t.Errorf("ownedMember = %v, want [B A]", got)
	}
	if got := graph.ObjectsView(p, SysML+"owner"); !slices.Equal(got, []Term{q}) {
		t.Errorf("owner = %v, want [Q]", got)
	}
	if got := graph.SubjectsView(); !slices.Equal(got, []Term{p, q, IRI(Element + "M")}) {
		t.Errorf("subjects = %v", got)
	}
	if got := base.ObjectsView(p, SysML+"ownedMember"); !slices.Equal(got, []Term{a}) {
		t.Errorf("base ownedMember was changed: %v", got)
	}
	if base.Has(added[0]) || base.Has(added[1]) {
		t.Error("the base graph acquired an added statement")
	}
	graph.Add(p, SysMLTerm("ownedMember"), IRI(Element+"P__C"))
	if got := graph.ObjectsView(p, SysML+"ownedMember"); !slices.Equal(got, []Term{b, a, IRI(Element + "P__C")}) {
		t.Errorf("ownedMember after append = %v", got)
	}
	if base.Has(Triple{Subject: p, Predicate: SysMLTerm("ownedMember"), Object: IRI(Element + "P__C")}) {
		t.Error("adding to the overlay changed the base graph's index")
	}
}

// A graph whose typed triples already state each annotated collection in
// annotation order is returned as it is; one whose annotation orders them
// differently is rewritten in annotation order, leaving the input alone.
func TestReconcileRewritesOnlyWhatIsOutOfOrder(t *testing.T) {
	p := IRI(Element + "P")
	a, b := IRI(Element+"P__A"), IRI(Element+"P__B")
	build := func(annotation string) *Graph {
		g := NewGraph()
		g.Add(p, IRI(RDFType), SysMLTerm("Package"))
		g.Add(p, SysMLTerm("ownedMember"), b)
		g.Add(p, SysMLTerm("ownedMember"), a)
		g.Add(p, AnnotationJSONTerm("ownedMember"), String(annotation))
		return g
	}

	inOrder := build(`[{"@id":"P__B"},{"@id":"P__A"}]`)
	out, err := ReconcileCollections(inOrder)
	if err != nil {
		t.Fatal(err)
	}
	if out != inOrder {
		t.Errorf("a graph already in annotation order was copied")
	}

	reordered := build(`[{"@id":"P__A"},{"@id":"P__B"}]`)
	before := slices.Clone(reordered.Triples())
	out, err = ReconcileCollections(reordered)
	if err != nil {
		t.Fatal(err)
	}
	if out == reordered {
		t.Fatal("a graph out of annotation order was returned as it is")
	}
	if got := out.Objects(p, SysML+"ownedMember"); !slices.Equal(got, []Term{a, b}) {
		t.Errorf("ownedMember = %v, want the annotation's order [A B]", got)
	}
	if !slices.Equal(reordered.Triples(), before) {
		t.Errorf("reconciling changed its input")
	}
}

// ReorderObjects restates a property's objects in the order given, each
// triple keeping its place, and leaves the graph as it was for any list that
// is not a permutation of them.
func TestReorderObjectsPermutesInPlace(t *testing.T) {
	p := IRI(Element + "P")
	owned := SysMLTerm("ownedRelationship")
	a, b, c := IRI(Element+"P_a"), IRI(Element+"P_b"), IRI(Element+"P_c")
	g := NewGraph()
	g.Add(p, owned, a)
	g.Add(p, SysMLTerm("declaredName"), String("P"))
	g.Add(p, owned, b)
	g.Add(p, owned, c)
	g.ReorderObjects(p, SysML+"ownedRelationship", []Term{c, a, b})
	if got := g.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{c, a, b}) {
		t.Fatalf("Objects after ReorderObjects = %v", got)
	}
	if got := g.Triples()[1].Object; got != String("P") {
		t.Errorf("the other triple moved: %v", got)
	}
	if !g.Has(Triple{Subject: p, Predicate: owned, Object: a}) || g.Len() != 4 {
		t.Errorf("the graph lost or gained a triple: %d", g.Len())
	}
	for _, bad := range [][]Term{{a, b}, {a, b, b}, {a, b, IRI(Element + "P_d")}} {
		g.ReorderObjects(p, SysML+"ownedRelationship", bad)
		if got := g.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{c, a, b}) {
			t.Errorf("ReorderObjects(%v) changed the graph: %v", bad, got)
		}
	}
}

// A reorder withdraws the settled claim, sees a statement added after an
// earlier reorder, and follows the triples through a rewrite.
func TestReorderObjectsTracksLaterStatements(t *testing.T) {
	p, q := IRI(Element+"P"), IRI(Element+"Q")
	owned := SysMLTerm("ownedRelationship")
	a, b, c := IRI(Element+"P_a"), IRI(Element+"P_b"), IRI(Element+"P_c")
	g := NewGraph()
	g.Add(p, owned, a)
	g.Add(q, owned, c)
	g.Add(p, owned, b)
	g.MarkCollectionsSettled()
	g.ReorderObjects(p, SysML+"ownedRelationship", []Term{b, a})
	if g.CollectionsSettled() {
		t.Error("the graph still vouches for its collections after a reorder")
	}
	g.Add(p, owned, c)
	g.ReorderObjects(p, SysML+"ownedRelationship", []Term{c, b, a})
	if got := g.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{c, b, a}) {
		t.Fatalf("Objects after adding and reordering = %v", got)
	}
	want := []Triple{{p, owned, c}, {q, owned, c}, {p, owned, b}, {p, owned, a}}
	if got := g.Triples(); !slices.Equal(got, want) {
		t.Errorf("triples = %v, want %v", got, want)
	}
	g.RewriteTriples(func(tr *Triple) bool { return tr.Subject != q })
	g.ReorderObjects(p, SysML+"ownedRelationship", []Term{a, c, b})
	want = []Triple{{p, owned, a}, {p, owned, c}, {p, owned, b}}
	if got := g.Triples(); !slices.Equal(got, want) {
		t.Errorf("triples after rewrite and reorder = %v, want %v", got, want)
	}
	if got := g.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{a, c, b}) {
		t.Errorf("Objects after rewrite and reorder = %v", got)
	}
}

// Reordering a subject whose index an overlay graph shares with its base
// detaches that entry: the base keeps its order and its index.
func TestReorderObjectsLeavesASharedBaseAlone(t *testing.T) {
	p, q := IRI(Element+"P"), IRI(Element+"Q")
	owned := SysMLTerm("ownedRelationship")
	a, b := IRI(Element+"P_a"), IRI(Element+"P_b")
	base := NewGraph()
	base.Add(p, owned, a)
	base.Add(p, owned, b)
	base.Add(q, owned, a)
	added := []Triple{{q, SysMLTerm("declaredName"), String("Q")}}
	triples := append(slices.Clone(base.Triples()), added...)
	graph := NewGraphOfWithIndexOverlay(triples, base.Prefixes, base, added)
	graph.ReorderObjects(p, SysML+"ownedRelationship", []Term{b, a})
	if got := graph.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{b, a}) {
		t.Fatalf("overlay Objects = %v", got)
	}
	if got := graph.Triples()[:2]; !slices.Equal(got, []Triple{{p, owned, b}, {p, owned, a}}) {
		t.Errorf("overlay triples = %v", got)
	}
	if got := base.Objects(p, SysML+"ownedRelationship"); !slices.Equal(got, []Term{a, b}) {
		t.Errorf("base Objects changed: %v", got)
	}
	if got := base.Triples()[:2]; !slices.Equal(got, []Triple{{p, owned, a}, {p, owned, b}}) {
		t.Errorf("base triples changed: %v", got)
	}
	if graph.index[p] == base.index[p] {
		t.Error("the overlay still shares the reordered subject's index with its base")
	}
}

// Adding to a graph made by NewGraphOf tells a repeat by the subject index, not
// by a set of its triples, and tells an IRI from a literal of the same text.
func TestNewGraphOfAddsWithoutASetOfItsTriples(t *testing.T) {
	a, b := IRI(Element+"A"), IRI(Element+"B")
	member := SysMLTerm("ownedMember")
	held := Triple{Subject: a, Predicate: member, Object: b}
	literal := Triple{Subject: a, Predicate: member, Object: String(b.Value)}
	other := Triple{Subject: b, Predicate: member, Object: b}
	g := NewGraphOf([]Triple{held}, nil)
	for _, triple := range []Triple{held, literal, other, literal, other, held} {
		g.AddTriple(triple)
	}
	if g.seen != nil {
		t.Error("adding built a set of the graph's triples")
	}
	if got := g.Triples(); !slices.Equal(got, []Triple{held, literal, other}) {
		t.Fatalf("triples = %v, want each of the three once in the order added", got)
	}
	if got := g.Subjects(); !slices.Equal(got, []Term{a, b}) {
		t.Errorf("subjects = %v", got)
	}
	if got := g.Objects(a, member.Value); !slices.Equal(got, []Term{b, String(b.Value)}) {
		t.Errorf("objects = %v", got)
	}
}

// Many adds under one subject and predicate build the set, so each later add is
// one lookup and not a scan of the objects before it.
func TestNewGraphOfBuildsTheSetOnceAddsScanMoreThanItHolds(t *testing.T) {
	a := IRI(Element + "A")
	note := SysMLTerm("ownedMember")
	object := func(i int) Term { return IRI(Element + "N" + strconv.Itoa(i)) }
	g := NewGraphOf([]Triple{{Subject: a, Predicate: note, Object: object(0)}}, nil)
	for range 2 {
		for i := range 50 {
			g.Add(a, note, object(i))
		}
	}
	if g.seen == nil {
		t.Error("fifty adds under one subject and predicate still scan its objects")
	}
	if got := g.Objects(a, note.Value); len(got) != 50 || got[0] != object(0) || got[49] != object(49) {
		t.Fatalf("objects = %v, want the fifty once each in the order added", got)
	}
}

// A rewrite that makes two triples equal keeps the first where it stood and
// every other triple in order around the ones it drops.
func TestRewriteTriplesKeepsTheFirstOfTriplesItMakesEqual(t *testing.T) {
	a, b, c := IRI(Element+"A"), IRI(Element+"B"), IRI(Element+"C")
	name := SysMLTerm("declaredName")
	triple := func(subject Term, text string) Triple {
		return Triple{Subject: subject, Predicate: name, Object: String(text)}
	}
	for _, made := range []func([]Triple) *Graph{
		func(triples []Triple) *Graph { return NewGraphOf(triples, nil) },
		func(triples []Triple) *Graph {
			g := NewGraph()
			for _, triple := range triples {
				g.AddTriple(triple)
			}
			return g
		},
	} {
		g := made([]Triple{triple(a, "x"), triple(b, "drop"), triple(a, "y"), triple(c, "z"), triple(a, "old"), triple(c, "old")})
		g.RewriteTriples(func(triple *Triple) bool {
			switch triple.Object.Value {
			case "drop":
				return false
			case "old":
				triple.Object = String("y")
			case "x":
				triple.Object = String("z")
			}
			return true
		})
		want := []Triple{triple(a, "z"), triple(a, "y"), triple(c, "z"), triple(c, "y")}
		if got := g.Triples(); !slices.Equal(got, want) {
			t.Fatalf("rewritten triples = %v, want %v", got, want)
		}
		if got := g.Objects(a, name.Value); !slices.Equal(got, []Term{String("z"), String("y")}) {
			t.Errorf("objects of a = %v", got)
		}
		g.AddTriple(triple(a, "y"))
		g.AddTriple(triple(b, "drop"))
		if got := g.Triples(); !slices.Equal(got, append(want, triple(b, "drop"))) {
			t.Errorf("adding after the rewrite = %v", got)
		}
	}
}
