// Package rdf provides the minimal RDF graph model, Turtle writer and Turtle
// reader that the SysML v2 ↔ RDF conversion in internal/translate/export is built
// on.
//
// The model is deliberately small: an ordered list of triples over IRIs and
// literals. Blank nodes, RDF collections and named graphs are not represented
// at all, so a Turtle document that uses them is rejected with a diagnostic
// rather than silently losing data — a converted model that quietly dropped
// statements would be worse than one that refused to convert.
package rdf

import (
	"fmt"
	"hash/maphash"
	"maps"
	"slices"
	"strings"
	"sync"
	"unique"
)

// TermKind discriminates the two node kinds this model represents.
type TermKind int

const (
	// TermIRI is an absolute IRI reference.
	TermIRI TermKind = iota
	// TermLiteral is a lexical value with an optional datatype IRI or
	// language tag (never both, per RDF 1.1).
	TermLiteral
)

// Term is one RDF node: an IRI or a literal. It is three words: a graph holds three per
// statement and each object again in its index, so a literal's form is one shared handle.
type Term struct {
	// Value is the IRI for TermIRI, or the lexical form for TermLiteral.
	Value string
	// form is the literal's datatype and language tag. The zero handle is an IRI.
	form unique.Handle[literalForm]
}

// literalForm is what distinguishes literals of one lexical form: the datatype
// IRI, or the language tag, never both (RDF 1.1).
type literalForm struct {
	datatype string
	lang     string
}

// plainForm holds the form of a literal with neither datatype nor language tag.
var plainForm struct {
	once   sync.Once
	handle unique.Handle[literalForm]
}

// plainLiteral makes that form on first use: made at package initialization, it
// would link the interning tables into every binary importing this package.
func plainLiteral() unique.Handle[literalForm] {
	plainForm.once.Do(func() { plainForm.handle = unique.Make(literalForm{}) })
	return plainForm.handle
}

// Kind is the node kind of t.
func (t Term) Kind() TermKind {
	if t.form == (unique.Handle[literalForm]{}) {
		return TermIRI
	}
	return TermLiteral
}

// Datatype is the datatype IRI of a literal. Empty means xsd:string for a
// plain literal, and is always empty for an IRI and when Lang is set.
func (t Term) Datatype() string {
	if t.IsIRI() {
		return ""
	}
	return t.form.Value().datatype
}

// Lang is the BCP 47 language tag of a literal, empty when untagged.
func (t Term) Lang() string {
	if t.IsIRI() {
		return ""
	}
	return t.form.Value().lang
}

// IRI returns an IRI term.
func IRI(iri string) Term { return Term{Value: iri} }

// IRIForbidden returns the first character of s that an IRI reference cannot hold
// unescaped (RDF 1.1 Turtle § 6.5, IRIREF): a control, a space or one of <>"{}|^`\.
func IRIForbidden(s string) (rune, bool) {
	for _, r := range s {
		if r <= 0x20 || strings.ContainsRune("<>\"{}|^`\\", r) {
			return r, true
		}
	}
	return 0, false
}

// String returns a plain string literal.
func String(value string) Term { return Term{Value: value, form: plainLiteral()} }

// TypedLiteral returns a literal with an explicit datatype IRI.
func TypedLiteral(value, datatype string) Term {
	if datatype == "" {
		return String(value)
	}
	return Term{Value: value, form: unique.Make(literalForm{datatype: datatype})}
}

// LangString returns a literal carrying a language tag, or the plain literal when
// lang is empty. It refuses a tag that is not a Turtle LANGTAG (see ValidLangTag).
func LangString(value, lang string) (Term, error) {
	if lang == "" {
		return String(value), nil
	}
	if !ValidLangTag(lang) {
		return Term{}, fmt.Errorf("malformed language tag %q", lang)
	}
	return Term{Value: value, form: unique.Make(literalForm{lang: lang})}, nil
}

// ValidLangTag reports whether tag has the shape of a Turtle LANGTAG (RDF 1.1 Turtle
// § 6.5): ASCII letters, then '-'-separated runs of ASCII letters and digits.
func ValidLangTag(tag string) bool {
	for i, subtag := range strings.Split(tag, "-") {
		if subtag == "" {
			return false
		}
		for _, r := range subtag {
			letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
			if !letter && (i == 0 || r < '0' || r > '9') {
				return false
			}
		}
	}
	return true
}

// Bool returns an xsd:boolean literal.
func Bool(value bool) Term {
	return TypedLiteral(fmt.Sprintf("%t", value), XSD+"boolean")
}

// Int returns an xsd:integer literal.
func Int(value int) Term {
	return TypedLiteral(fmt.Sprintf("%d", value), XSD+"integer")
}

// IsIRI reports whether t is an IRI term.
func (t Term) IsIRI() bool { return t.Kind() == TermIRI }

// IsLiteral reports whether t is a literal term.
func (t Term) IsLiteral() bool { return t.Kind() == TermLiteral }

// Equal reports whether two terms are identical, including datatype and tag.
func (t Term) Equal(other Term) bool { return t == other }

// String renders the term in Turtle-ish form for diagnostics and tests.
func (t Term) String() string {
	if t.IsIRI() {
		return "<" + t.Value + ">"
	}
	out := quoteLiteral(t.Value)
	switch {
	case t.Lang() != "":
		return out + "@" + t.Lang()
	case t.Datatype() != "":
		return out + "^^<" + t.Datatype() + ">"
	}
	return out
}

// Triple is one subject-predicate-object statement. Subjects and predicates
// are always IRIs in this model.
type Triple struct {
	Subject   Term
	Predicate Term
	Object    Term
}

// Graph is an ordered set of triples. Insertion order is preserved so that a
// serialized document is stable, and duplicates are dropped so that repeated
// conversion of the same model is idempotent.
type Graph struct {
	triples []Triple
	// seen is the set of triples, for dropping duplicates. Nil on a graph made by
	// NewGraphOf, whose triples are distinct and whose subject index tells a repeat.
	seen map[Triple]bool
	// compared counts the objects AddTriple has compared while seen is nil.
	compared int
	// Prefixes maps prefix label to namespace IRI for serialization. It never
	// affects the meaning of the graph.
	Prefixes map[string]string

	// index groups statements by subject. It is built on the first lookup and
	// kept current as triples are added.
	index       map[Term]*subjectIndex
	sharedIndex map[Term]bool
	// subjectOrder caches distinct subjects in insertion order once requested.
	subjectOrder  []Term
	subjectSet    map[string]struct{}
	subjectsReady bool
	// positions locates the statements of a predicate in triples, per subject,
	// for the predicates ReorderObjects has been asked about.
	positions map[string]map[Term][]int

	// settled vouches that every collection the graph annotates is stated by
	// its typed triples, in the annotation's order: what ReconcileCollections
	// would check. The encoder's own graph is settled when it is written; a
	// triple added afterwards withdraws the claim (see MarkCollectionsSettled).
	settled bool
}

// GraphBuilder collects triples without building the graph's lookup indexes.
type GraphBuilder struct {
	triples  []Triple
	prefixes map[string]string
}

// subjectIndex holds one subject's statements: its predicates in insertion order, so
// serialization stays stable, and beside each its objects; a scan finds one of the few.
type subjectIndex struct {
	predicates []string
	objects    [][]Term
}

// of is the objects the subject states for predicate, in insertion order.
func (si *subjectIndex) of(predicate string) []Term {
	if si == nil {
		return nil
	}
	for i, stated := range si.predicates {
		if stated == predicate {
			return si.objects[i]
		}
	}
	return nil
}

// NewGraph returns an empty graph carrying the SysML prefix bindings.
func NewGraph() *Graph {
	return NewGraphWithCapacity(0)
}

// NewGraphWithCapacity returns an empty graph with space for capacity triples.
func NewGraphWithCapacity(capacity int) *Graph {
	g := &Graph{
		triples:  make([]Triple, 0, capacity),
		seen:     make(map[Triple]bool, capacity),
		Prefixes: make(map[string]string),
	}
	for prefix, ns := range DefaultPrefixes {
		g.Prefixes[prefix] = ns
	}
	return g
}

// NewGraphBuilder returns a bulk graph builder with space for capacity triples.
func NewGraphBuilder(capacity int) *GraphBuilder {
	prefixes := make(map[string]string, len(DefaultPrefixes))
	for prefix, ns := range DefaultPrefixes {
		prefixes[prefix] = ns
	}
	return &GraphBuilder{triples: make([]Triple, 0, capacity), prefixes: prefixes}
}

// SetPrefix sets a namespace binding on the graph being built.
func (b *GraphBuilder) SetPrefix(prefix, namespace string) {
	b.prefixes[prefix] = namespace
}

// Add appends a triple to the builder.
func (b *GraphBuilder) Add(subject, predicate, object Term) {
	b.AddTriple(Triple{Subject: subject, Predicate: predicate, Object: object})
}

// AddTriple appends a triple to the builder.
func (b *GraphBuilder) AddTriple(triple Triple) {
	b.triples = append(b.triples, triple)
}

// Build returns a graph with duplicate triples removed in insertion order.
func (b *GraphBuilder) Build() *Graph {
	triples := distinctTriples(b.triples)
	b.triples = nil
	return NewGraphOf(triples, b.prefixes)
}

// distinctTriples removes the duplicates of triples in place, keeping the first of
// each in order; it compares by hash, holding a word per triple and no copy of any.
func distinctTriples(all []Triple) []Triple {
	seed := maphash.MakeSeed()
	seen := make(map[uint64]int, len(all))
	var collisions map[uint64][]int
	triples := all[:0]
	for _, triple := range all {
		hash := tripleHash(triple, seed)
		if first, exists := seen[hash]; exists {
			duplicate := triples[first] == triple
			if !duplicate {
				for _, index := range collisions[hash] {
					if triples[index] == triple {
						duplicate = true
						break
					}
				}
			}
			if duplicate {
				continue
			}
			if collisions == nil {
				collisions = make(map[uint64][]int)
			}
			collisions[hash] = append(collisions[hash], len(triples))
		} else {
			seen[hash] = len(triples)
		}
		triples = append(triples, triple)
	}
	return triples
}

func tripleHash(triple Triple, seed maphash.Seed) uint64 {
	var hash maphash.Hash
	hash.SetSeed(seed)
	write := func(term Term) {
		_ = hash.WriteByte(byte(term.Kind())) // #nosec G115 -- a small enumeration
		_, _ = hash.WriteString(term.Value)
		_ = hash.WriteByte(0)
		_, _ = hash.WriteString(term.Datatype())
		_ = hash.WriteByte(0)
		_, _ = hash.WriteString(term.Lang())
		_ = hash.WriteByte(0xff)
	}
	write(triple.Subject)
	write(triple.Predicate)
	write(triple.Object)
	return hash.Sum64()
}

// NewGraphOf returns a graph holding triples, in order, with prefixes. The
// triples must be distinct: the set that drops duplicates is built only when a
// triple is added or looked up, so a graph assembled from a known-distinct list
// and then only read never builds it.
// MarkCollectionsSettled records that every annotated collection of the graph is
// stated by its typed triples in the annotation's order, so ReconcileCollections
// has nothing to check or rewrite. Only a writer that produced the annotations
// from the triples may say so; adding a triple afterwards withdraws it.
func (g *Graph) MarkCollectionsSettled() { g.settled = true }

// CollectionsSettled reports whether MarkCollectionsSettled holds for the graph.
func (g *Graph) CollectionsSettled() bool { return g.settled }

func NewGraphOf(triples []Triple, prefixes map[string]string) *Graph {
	g := &Graph{triples: triples, Prefixes: make(map[string]string, len(prefixes))}
	for prefix, ns := range prefixes {
		g.Prefixes[prefix] = ns
	}
	return g
}

// Insertion states Triple before the graph's triple at index Before, or last.
type Insertion struct {
	Before int
	Triple Triple
}

// Inserting returns g with the insertions (ordered by Before, none held by g or
// repeated) stated in place and room for more; it takes over g's storage, ending g's use.
func (g *Graph) Inserting(insertions []Insertion, more int) *Graph {
	held := len(g.triples)
	triples := g.triples
	if need := held + len(insertions) + more; cap(triples) < need {
		// Sized to the need: growing as append does would hold a quarter more.
		triples = make([]Triple, held, need)
		copy(triples, g.triples)
	}
	triples = triples[:held+len(insertions)]
	write, read := len(triples)-1, held-1
	for i := len(insertions) - 1; i >= 0; i-- {
		for ; read >= insertions[i].Before; read-- {
			triples[write] = triples[read]
			write--
		}
		triples[write] = insertions[i].Triple
		write--
	}
	g.triples = nil
	return NewGraphOf(triples, g.Prefixes)
}

// NewGraphOfWithIndexOverlay returns a graph over triples and prefixes, using
// base's subject index for unchanged subjects and overlaying additions.
func NewGraphOfWithIndexOverlay(triples []Triple, prefixes map[string]string, base *Graph, additions []Triple) *Graph {
	graph := NewGraphOf(triples, prefixes)
	if base == nil {
		return graph
	}
	baseIndex := base.subjects()
	graph.index = maps.Clone(baseIndex)
	graph.sharedIndex = make(map[Term]bool, len(baseIndex))
	for subject := range baseIndex {
		graph.sharedIndex[subject] = true
	}
	affectedSubjects := make(map[Term]bool, len(additions))
	for _, triple := range additions {
		affectedSubjects[triple.Subject] = true
	}
	for subject := range affectedSubjects {
		delete(graph.index, subject)
		delete(graph.sharedIndex, subject)
	}
	for _, triple := range triples {
		if affectedSubjects[triple.Subject] {
			graph.index[triple.Subject] = indexTriple(graph.index[triple.Subject], triple)
		}
	}
	if len(graph.sharedIndex) == 0 {
		graph.sharedIndex = nil
	}
	return graph
}

// Add appends a triple unless the graph already contains it.
func (g *Graph) Add(subject, predicate, object Term) {
	g.AddTriple(Triple{Subject: subject, Predicate: predicate, Object: object})
}

// AddTriple appends t unless the graph already contains it.
func (g *Graph) AddTriple(t Triple) {
	g.settled = false
	if g.seen != nil {
		if g.seen[t] {
			return
		}
		g.seen[t] = true
	} else {
		// A graph made by NewGraphOf tells a repeat by its subject index, and builds
		// the set only once the objects it compared outnumber the triples it holds.
		if si := g.subjects()[t.Subject]; si != nil {
			objects := si.of(t.Predicate.Value)
			if slices.Contains(objects, t.Object) {
				return
			}
			g.compared += len(objects)
		}
		if g.compared > len(g.triples) {
			g.seen = make(map[Triple]bool, len(g.triples)+1)
			for _, held := range g.triples {
				g.seen[held] = true
			}
			g.seen[t] = true
		}
	}
	g.triples = append(g.triples, t)
	if bySubject := g.positions[t.Predicate.Value]; bySubject != nil {
		bySubject[t.Subject] = append(bySubject[t.Subject], len(g.triples)-1)
	}
	if g.subjectsReady {
		if _, exists := g.subjectSet[t.Subject.Value]; !exists {
			g.subjectSet[t.Subject.Value] = struct{}{}
			g.subjectOrder = append(g.subjectOrder, t.Subject)
		}
	}
	if g.index != nil {
		if g.sharedIndex[t.Subject] {
			g.index[t.Subject] = cloneSubjectIndex(g.index[t.Subject])
			delete(g.sharedIndex, t.Subject)
			if len(g.sharedIndex) == 0 {
				g.sharedIndex = nil
			}
		}
		g.index[t.Subject] = indexTriple(g.index[t.Subject], t)
	}
}

func cloneSubjectIndex(index *subjectIndex) *subjectIndex {
	if index == nil {
		return nil
	}
	clone := &subjectIndex{
		predicates: slices.Clone(index.predicates),
		objects:    make([][]Term, len(index.objects)),
	}
	for i, objects := range index.objects {
		clone.objects[i] = slices.Clone(objects)
	}
	return clone
}

// indexTriple records t under its subject's index entry, creating the entry
// when si is nil.
func indexTriple(si *subjectIndex, t Triple) *subjectIndex {
	if si == nil {
		si = &subjectIndex{}
	}
	for i, stated := range si.predicates {
		if stated == t.Predicate.Value {
			si.objects[i] = append(si.objects[i], t.Object)
			return si
		}
	}
	si.predicates = append(si.predicates, t.Predicate.Value)
	// A predicate's object storage outlives a reset of the entry, so restating reuses it.
	if n := len(si.objects); n < cap(si.objects) {
		si.objects = si.objects[:n+1]
		si.objects[n] = append(si.objects[n][:0], t.Object)
	} else {
		si.objects = append(si.objects, []Term{t.Object})
	}
	return si
}

// subjects returns the per-subject index, building it if needed. Without it a
// property read scans every triple, making a decode quadratic in model size;
// rebuilding it after every addition would make an encode quadratic too.
func (g *Graph) subjects() map[Term]*subjectIndex {
	if g.index != nil {
		return g.index
	}
	g.index = make(map[Term]*subjectIndex)
	for _, t := range g.triples {
		g.index[t.Subject] = indexTriple(g.index[t.Subject], t)
	}
	return g.index
}

// Triples returns the triples in insertion order. The result aliases the
// graph's storage and must not be mutated.
func (g *Graph) Triples() []Triple { return g.triples }

// Has reports whether the graph contains t.
func (g *Graph) Has(t Triple) bool {
	if g.seen != nil {
		return g.seen[t]
	}
	if g.index != nil {
		si := g.index[t.Subject]
		if si == nil {
			return false
		}
		for _, object := range si.of(t.Predicate.Value) {
			if object == t.Object {
				return true
			}
		}
		return false
	}
	si := g.subjects()[t.Subject]
	if si == nil {
		return false
	}
	for _, object := range si.of(t.Predicate.Value) {
		if object == t.Object {
			return true
		}
	}
	return false
}

// Compact releases duplicate detection and excess triple storage.
func (g *Graph) Compact() {
	g.seen = nil
	if cap(g.triples)-len(g.triples) > len(g.triples)/2 {
		g.triples = append([]Triple(nil), g.triples...)
	}
}

// RewriteTriples rewrites the graph in order, removing triples the callback
// declines. Graph lookups during the rewrite see the original statements.
func (g *Graph) RewriteTriples(rewrite func(*Triple) bool) {
	// A rewrite may change or drop a collection's triples, so the graph no
	// longer vouches for them (see MarkCollectionsSettled).
	g.settled = false
	g.detachSharedIndexes()
	if g.index == nil {
		g.subjects()
	}
	triples := g.triples
	keep := make([]bool, len(triples))
	type update struct {
		index  int
		triple Triple
	}
	var updates []update
	removed := false
	changed := false
	for i := range triples {
		triple := triples[i]
		if !rewrite(&triple) {
			removed = true
			continue
		}
		keep[i] = true
		if triple != triples[i] {
			changed = true
			updates = append(updates, update{index: i, triple: triple})
		}
	}
	if !removed && !changed {
		return
	}
	retained := triples[:0]
	nextUpdate := 0
	for i, triple := range triples {
		if !keep[i] {
			continue
		}
		if nextUpdate < len(updates) && updates[nextUpdate].index == i {
			triple = updates[nextUpdate].triple
			nextUpdate++
		}
		retained = append(retained, triple)
	}
	g.restate(retained, changed)
}

// RewriteTriplesUnread is RewriteTriples for a callback that does not read the
// graph: each triple is rewritten where it stands, so no changed triple is held apart.
func (g *Graph) RewriteTriplesUnread(rewrite func(*Triple) bool) {
	g.settled = false
	g.detachSharedIndexes()
	if g.index == nil {
		g.subjects()
	}
	retained := g.triples[:0]
	changed := false
	// One triple is handed to every call, so the callback's pointer costs no
	// allocation per triple.
	var triple Triple
	for _, stated := range g.triples {
		triple = stated
		if !rewrite(&triple) {
			continue
		}
		changed = changed || triple != stated
		retained = append(retained, triple)
	}
	if !changed && len(retained) == len(g.triples) {
		return
	}
	g.restate(retained, changed)
}

// restate makes retained, the graph's triples rewritten in order, its statements.
func (g *Graph) restate(retained []Triple, changed bool) {
	unique := retained
	if changed {
		// A graph holds no triple twice, so dropping some leaves none repeated;
		// a changed triple may now repeat another.
		unique = distinctTriples(retained)
	}
	g.triples = unique
	g.seen = nil
	g.positions = nil
	for _, index := range g.index {
		index.predicates = index.predicates[:0]
		index.objects = index.objects[:0]
	}
	for _, triple := range unique {
		g.index[triple.Subject] = indexTriple(g.index[triple.Subject], triple)
	}
	for subject, index := range g.index {
		if len(index.predicates) == 0 {
			delete(g.index, subject)
		}
	}
	g.subjectOrder = g.subjectOrder[:0]
	if g.subjectSet == nil {
		g.subjectSet = make(map[string]struct{}, len(unique))
	} else {
		clear(g.subjectSet)
	}
	for _, triple := range unique {
		if _, exists := g.subjectSet[triple.Subject.Value]; exists {
			continue
		}
		g.subjectSet[triple.Subject.Value] = struct{}{}
		g.subjectOrder = append(g.subjectOrder, triple.Subject)
	}
	g.subjectsReady = true
}

func (g *Graph) detachSharedIndexes() {
	for subject := range g.sharedIndex {
		g.index[subject] = cloneSubjectIndex(g.index[subject])
	}
	g.sharedIndex = nil
}

// ReorderObjects restates (subject, predicate)'s objects in the order given, each
// triple keeping its place; anything but a permutation leaves the graph as it was.
func (g *Graph) ReorderObjects(subject Term, predicate string, objects []Term) {
	si := g.subjects()[subject]
	if si == nil || len(si.of(predicate)) != len(objects) {
		return
	}
	found := si.of(predicate)
	current := make(map[Term]int, len(found))
	for _, object := range found {
		current[object]++
	}
	for _, object := range objects {
		if current[object] == 0 {
			return
		}
		current[object]--
	}
	positions := g.statementPositions(predicate)[subject]
	g.settled = false
	if g.sharedIndex[subject] {
		si = cloneSubjectIndex(si)
		g.index[subject] = si
		delete(g.sharedIndex, subject)
		if len(g.sharedIndex) == 0 {
			g.sharedIndex = nil
		}
	}
	for i, position := range positions {
		g.triples[position].Object = objects[i]
	}
	copy(si.of(predicate), objects)
}

// statementPositions locates predicate's statements in triples, per subject, in
// order; built on first use, appended to by AddTriple, reset by RewriteTriples.
func (g *Graph) statementPositions(predicate string) map[Term][]int {
	if g.positions == nil {
		g.positions = make(map[string]map[Term][]int)
	}
	bySubject := g.positions[predicate]
	if bySubject == nil {
		bySubject = make(map[Term][]int)
		for i, t := range g.triples {
			if t.Predicate.Value == predicate {
				bySubject[t.Subject] = append(bySubject[t.Subject], i)
			}
		}
		g.positions[predicate] = bySubject
	}
	return bySubject
}

// Len returns the number of triples.
func (g *Graph) Len() int { return len(g.triples) }

// Subjects returns every distinct subject IRI in insertion order.
func (g *Graph) Subjects() []Term {
	subjects := g.SubjectsView()
	out := make([]Term, len(subjects))
	copy(out, subjects)
	return out
}

// SubjectsView returns every distinct subject IRI in insertion order.
// The returned slice is read-only and remains valid until the graph is changed.
func (g *Graph) SubjectsView() []Term {
	if !g.subjectsReady {
		g.subjectOrder = make([]Term, 0)
		g.subjectSet = make(map[string]struct{})
		for _, t := range g.triples {
			if _, exists := g.subjectSet[t.Subject.Value]; exists {
				continue
			}
			g.subjectSet[t.Subject.Value] = struct{}{}
			g.subjectOrder = append(g.subjectOrder, t.Subject)
		}
		g.subjectsReady = true
	}
	return g.subjectOrder
}

// Predicates returns every predicate subject states, in insertion order.
func (g *Graph) Predicates(subject Term) []string {
	si := g.subjects()[subject]
	if si == nil {
		return nil
	}
	out := make([]string, len(si.predicates))
	copy(out, si.predicates)
	return out
}

// PredicatesView returns every predicate subject states, in insertion order.
// The returned slice is read-only and remains valid until the graph is changed.
func (g *Graph) PredicatesView(subject Term) []string {
	si := g.subjects()[subject]
	if si == nil {
		return nil
	}
	return si.predicates
}

// Objects returns the objects of every (subject, predicate) statement, in
// insertion order.
func (g *Graph) Objects(subject Term, predicate string) []Term {
	si := g.subjects()[subject]
	if si == nil {
		return nil
	}
	found := si.of(predicate)
	if len(found) == 0 {
		return nil
	}
	// Copied so a caller appending to the result cannot reach into the index.
	out := append([]Term(nil), found...)
	return out
}

// ObjectsView returns the objects of every (subject, predicate) statement.
// The returned slice is read-only and remains valid until the graph is changed.
func (g *Graph) ObjectsView(subject Term, predicate string) []Term {
	si := g.subjects()[subject]
	if si == nil {
		return nil
	}
	return si.of(predicate)
}

// Object returns the first object of (subject, predicate) and whether one
// exists. A property the mapping treats as single-valued is read with this.
func (g *Graph) Object(subject Term, predicate string) (Term, bool) {
	si := g.subjects()[subject]
	if si == nil {
		return Term{}, false
	}
	if found := si.of(predicate); len(found) > 0 {
		return found[0], true
	}
	return Term{}, false
}

// HasProperty reports whether the subject states the predicate at all.
func (g *Graph) HasProperty(subject Term, predicate string) bool {
	_, ok := g.Object(subject, predicate)
	return ok
}

// Lexical returns the lexical form of the first object of (subject,
// predicate), for a property whose value is read as text regardless of whether
// it was written as an IRI or a literal.
func (g *Graph) Lexical(subject Term, predicate string) (string, bool) {
	obj, ok := g.Object(subject, predicate)
	if !ok {
		return "", false
	}
	return obj.Value, true
}

// BoolValue returns the boolean value of (subject, predicate), defaulting to
// false when absent. Any lexical form other than "true" or "1" is false, which
// matches the way the exporter only ever writes true.
func (g *Graph) BoolValue(subject Term, predicate string) bool {
	value, ok := g.Lexical(subject, predicate)
	if !ok {
		return false
	}
	return value == "true" || value == "1"
}

// Type returns the first rdf:type of subject, or "" when it has none.
func (g *Graph) Type(subject Term) string {
	obj, ok := g.Object(subject, RDFType)
	if !ok {
		return ""
	}
	return obj.Value
}

// quoteLiteral renders a lexical form as a Turtle quoted string. Newlines are
// escaped rather than written in a long literal, so every triple stays on one
// line and a line-oriented tool can drop a property whole.
func quoteLiteral(value string) string {
	return `"` + escapeShort(value) + `"`
}

// escapeShort uses Turtle's ECHAR forms and writes any other control as \uXXXX.
func escapeShort(value string) string {
	var b strings.Builder
	for _, r := range value {
		switch r {
		case '\\':
			b.WriteString(`\\`)
		case '"':
			b.WriteString(`\"`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	return b.String()
}
