package edit

import (
	"slices"
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Session makes operations on the documents of one model one at a time, each on the notation
// the ones before it left, and judges the result once, at Finish. A layout operation is not made here.
type Session struct {
	first string
	// bases are the documents as they were read, each as the model its operations edit.
	bases map[string]Model
	// now are the documents the operations rewrote, as last parsed.
	now      map[string]sessionDocument
	models   map[string]Model
	idx      *symbols.Index
	edited   rewrites
	reported map[string]int
	owed     *owedRefs
	// open are the documents holding operations made and not yet parsed: each joined the
	// ones before it in one pass, being independent of them.
	open map[string]*editSegment
}

// sessionDocument is a rewritten document as the session last parsed it.
type sessionDocument struct {
	source *source.SourceFile
	root   *ast.RootNamespace
	parse  []parser.Diagnostic
}

// Begin opens a session on m's document and on every other document m may rewrite.
func Begin(m Model) (*Session, error) {
	if m.Source == nil || m.Root == nil || m.Index == nil {
		return nil, &Error{Failure: FailureResultInvalid, Message: "no parsed model to edit"}
	}
	m.reindex = newReindexer(m)
	m.deferred = new(deferredRefs)
	m.tokens = new(modelTokenCache)
	m.places = new(relocations)
	m.owed = nil
	first := m.Source.Name()
	return &Session{
		first: first, bases: map[string]Model{first: m}, now: map[string]sessionDocument{},
		models: map[string]Model{}, edited: rewrites{}, reported: map[string]int{},
		owed: new(owedRefs), open: map[string]*editSegment{},
	}, nil
}

// base is the document named doc as it was read, "" being the session's first; false for one the session may not rewrite.
func (s *Session) base(doc string) (Model, bool) {
	if doc == "" {
		doc = s.first
	}
	if base, ok := s.bases[doc]; ok {
		return base, true
	}
	first := s.bases[s.first]
	base, ok := first.inDocument(doc)
	if !ok {
		return Model{}, false
	}
	base.Other = func(name string) (Document, bool) {
		switch name {
		case doc:
			return Document{}, false
		case s.first:
			return Document{Source: first.Source, ParseDiags: first.ParseDiags, SemDiags: first.SemDiags}, true
		}
		return first.Other(name)
	}
	base.deferred = new(deferredRefs)
	base.places = first.places
	s.bases[doc] = base
	return base, true
}

// model is the document named doc as the operations so far left it.
func (s *Session) model(doc string) (Model, bool) {
	base, ok := s.base(doc)
	if !ok {
		return Model{}, false
	}
	doc = base.Source.Name()
	if m, ok := s.models[doc]; ok {
		return m, true
	}
	if s.idx == nil {
		base.owed = s.owed
		return base, true
	}
	m := Model{
		Source: base.Source, Root: base.Root, Index: s.idx, ParseDiags: base.ParseDiags,
		NewIndex: base.NewIndex, Indexed: base.Indexed, Analysis: base.Analysis, Documents: base.Documents,
		reindex: base.reindex, deferred: base.deferred, places: base.places, tokens: new(modelTokenCache), owed: s.owed,
		Other: func(name string) (Document, bool) {
			if d, ok := s.now[name]; ok && name != doc {
				return Document{Source: d.source, ParseDiags: d.parse}, true
			}
			return base.Other(name)
		},
	}
	if d, ok := s.now[doc]; ok {
		m.Source, m.Root, m.ParseDiags = d.source, d.root, d.parse
	}
	s.models[doc] = m
	return m, true
}

// reparse reads the documents named again, as the operations left them, into the session's index.
func (s *Session) reparse(names []string) {
	first := s.bases[s.first]
	if s.idx == nil && !slices.Contains(names, s.first) {
		s.idx = first.reindex.analyzedIn(first.Source, first.Root)
	}
	for _, name := range names {
		base, _ := s.base(name)
		sf := source.NewWithKind(name, s.edited[name].content, base.Source.Kind())
		p := parser.New(sf)
		root := p.ParseFile()
		s.idx = first.reindex.analyzedIn(sf, root)
		s.now[name] = sessionDocument{source: sf, root: root, parse: p.Diagnostics}
	}
	s.models = map[string]Model{}
}

// flush parses the documents holding operations made and not yet parsed.
func (s *Session) flush() error {
	if len(s.open) == 0 {
		return nil
	}
	names := make([]string, 0, len(s.open))
	for name := range s.open {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		content, err := s.open[name].content()
		if err != nil {
			return err
		}
		r := s.edited[name]
		if r == nil {
			r = &rewrite{}
			s.edited[name] = r
		}
		r.content = content
		r.applied = append(r.applied, s.open[name].applied...)
		s.reported[name] = len(r.applied)
	}
	s.open = map[string]*editSegment{}
	s.reparse(names)
	for _, name := range names {
		m, _ := s.model(name)
		m.deferred.locate(m)
	}
	return nil
}

// Index is the index of the model as the operations so far left it.
func (s *Session) Index() (*symbols.Index, error) {
	if err := s.flush(); err != nil {
		return nil, err
	}
	if s.idx != nil {
		return s.idx, nil
	}
	return s.bases[s.first].Index, nil
}

// before is where the byte at offset of doc, as the operations so far left it, was when doc
// was last parsed; false for a byte an operation since wrote.
func (s *Session) before(doc string, offset int) (int, bool) {
	segment := s.open[doc]
	if segment == nil {
		return offset, true
	}
	for j := len(segment.applied) - 1; j >= 0; j-- {
		a := segment.applied[j]
		switch {
		case offset < a.Span.Offset:
		case offset >= a.Span.Offset+len(a.NewText):
			offset += a.Span.Len - len(a.NewText)
		default:
			return 0, false
		}
	}
	return offset, true
}

// Unplaced is the at of an operation that edits no element found by place: it names what it edits.
const Unplaced = -1

// Apply makes op, numbered i in its reports, in the document named doc ("" is the session's first), and returns
// what it replaced in each document, that one first, at offsets into the notation op found. at is the byte
// the element op edits, or the owner it adds to, is declared from in that notation, or Unplaced.
// An operation that cannot affect the ones before it is made without the document being read again.
// A refusal ends the session.
func (s *Session) Apply(i int, doc string, at int, op Operation) ([]DocumentResult, error) {
	base, ok := s.base(doc)
	if !ok {
		return nil, &Error{Failure: FailureUnknownTarget, OperationIndex: i, Message: doc + " is no document this edit may rewrite"}
	}
	own := base.Source.Name()
	base.places.operation(i, op)
	if (op.Kind == OpSetValue || op.Kind == OpAddMember) && !op.OwnerAnywhere {
		joined, err := s.join(i, own, at, op)
		if err != nil || joined != nil {
			return joined, err
		}
	}
	if err := s.flush(); err != nil {
		return nil, err
	}
	current, _ := s.model(own)
	var err error
	if current, op, err = locate(current, i, at, op); err != nil {
		return nil, err
	}
	splices, err := current.splicesFor(i, op)
	if err != nil {
		return nil, err
	}
	if err := current.rewrite(s.edited, splices); err != nil {
		return nil, err
	}
	for j := range splices {
		splices[j].doc = splices[j].document(own)
	}
	for name, base := range s.bases {
		base.deferred.rebase(name, splices)
	}
	s.owed.rebase(splices)
	s.reparse(spliceDocuments(own, splices))
	current, _ = s.model(own)
	current.deferred.locate(current)
	var out []DocumentResult
	for _, name := range s.edited.names(own) {
		r := s.edited[name]
		if r == nil {
			continue
		}
		if seen := s.reported[name]; len(r.applied) > seen {
			out = append(out, DocumentResult{Name: name, Applied: r.applied[seen:len(r.applied):len(r.applied)]})
			s.reported[name] = len(r.applied)
		}
	}
	return out, nil
}

// locate has op edit the element m declares from at, whatever name it has by now.
func locate(m Model, i, at int, op Operation) (Model, Operation, error) {
	if at == Unplaced {
		return m, op, nil
	}
	own := m.Source.Name()
	sym := m.Index.DocumentRoot(own).DeclaredFrom(at)
	if sym == nil {
		return m, op, &Error{Failure: FailureUnknownTarget, OperationIndex: i,
			Message: "the element is no longer declared: an earlier operation rewrote it"}
	}
	label := notationName(sym)
	if !qualified(sym) {
		if d, ok := m.symbolDeletion(own, sym); ok {
			label = d.name
		}
	}
	if op.Kind == OpAddMember {
		op.Owner = label
	} else {
		op.Target = label
	}
	m.located = sym
	return m, op, nil
}

// join makes op in own's open pass when it cannot affect the operations made there since own
// was parsed, and returns nil when it must be made on its own.
func (s *Session) join(i int, own string, at int, op Operation) ([]DocumentResult, error) {
	segment := s.open[own]
	if at != Unplaced {
		var known bool
		if at, known = s.before(own, at); !known {
			return nil, nil
		}
	}
	var current Model
	if segment != nil {
		if segment.sealed {
			return nil, nil
		}
		current = segment.model
	} else {
		current, _ = s.model(own)
	}
	// A refusal is the operation's once the documents are parsed as the ones before it left them.
	located, op, err := locate(current, i, at, op)
	if err != nil {
		return nil, nil
	}
	candidate, err := located.segmentCandidate(i, op)
	if err != nil {
		return nil, nil
	}
	if alone(op, candidate) {
		return nil, nil
	}
	var chain *memberChain
	if segment == nil {
		segment = newEditSegment(current)
	} else if chain = segment.chains[candidate.addOwner()]; !segment.independent(candidate, chain) {
		return nil, nil
	}
	if err := segment.add(candidate, chain); err != nil {
		return nil, err
	}
	s.open[own] = segment
	made := segment.applied[len(segment.applied)-1]
	s.owed.rebase([]splice{{span: made.Span, text: made.NewText, doc: own}})
	return []DocumentResult{{Name: own, Applied: []Applied{made}}}, nil
}

// Finish judges the notation the operations left in every document together and returns the
// rewritten documents in name order; a session that made no operation is refused.
func (s *Session) Finish() ([]DocumentResult, error) {
	first := s.bases[s.first]
	if len(first.places.kinds) == 0 {
		return nil, &Error{Failure: FailureNoOperations, Message: "no edit operations requested"}
	}
	if err := s.flush(); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(s.edited))
	for name := range s.edited {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		final, _ := s.model(name)
		if err := final.deferred.settle(final); err != nil {
			return nil, err
		}
	}
	if err := s.owed.settle(s.first); err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, nil
	}
	own := names[0]
	if slices.Contains(names, s.first) {
		own = s.first
	}
	judge := s.bases[own]
	judge.deferred = nil
	if err := judge.validate(s.edited); err != nil {
		return nil, err
	}
	out := make([]DocumentResult, 0, len(names))
	for _, name := range names {
		out = append(out, DocumentResult{Name: name, Content: s.edited[name].content, Applied: s.edited[name].applied})
	}
	return out, nil
}

// Content is the document named doc ("" is the session's first) as the operations so far left it.
func (s *Session) Content(doc string) ([]byte, error) {
	if err := s.flush(); err != nil {
		return nil, err
	}
	m, ok := s.model(doc)
	if !ok {
		return nil, nil
	}
	return m.Source.Bytes(), nil
}
