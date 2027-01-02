package edit

import "github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"

// Session makes operations on one document one at a time, each on the notation
// the ones before it left, and judges the notation they leave once, at Finish.
// Between operations a caller reads Index to find an element under the name it
// has by then. It makes the operations that name their element; a layout
// operation, which Apply checks against the rest of its batch, is not made here.
type Session struct {
	base, current Model
	edited        rewrites
	reported      map[string]int
}

// Begin opens a session on m.
func Begin(m Model) (*Session, error) {
	if m.Source == nil || m.Root == nil || m.Index == nil {
		return nil, &Error{Failure: FailureResultInvalid, Message: "no parsed model to edit"}
	}
	m.reindex = newReindexer(m)
	m.deferred = new(deferredRefs)
	m.tokens = new(modelTokenCache)
	m.places = new(relocations)
	return &Session{base: m, current: m, edited: unedited(m), reported: map[string]int{}}, nil
}

// Index is the index the next operation finds its element in: the model's own
// until an operation is made, then one of the notation as the operations left it.
func (s *Session) Index() *symbols.Index { return s.current.Index }

// Apply makes op, numbered i in what it reports and refuses, and returns what it
// replaced in each document, the edited one first. Spans are offsets into the
// notation op found. A refused operation leaves the session unusable.
func (s *Session) Apply(i int, op Operation) ([]DocumentResult, error) {
	s.base.places.operation(i, op)
	splices, err := s.current.splicesFor(i, op)
	if err != nil {
		return nil, err
	}
	if err := s.current.rewrite(s.edited, splices); err != nil {
		return nil, err
	}
	own := s.base.Source.Name()
	s.base.deferred.rebase(own, splices)
	s.current = reparseModel(s.base, s.edited)
	s.base.deferred.locate(s.current)
	var out []DocumentResult
	for _, name := range s.edited.names(own) {
		applied := s.edited[name].applied
		if seen := s.reported[name]; len(applied) > seen {
			out = append(out, DocumentResult{Name: name, Applied: applied[seen:len(applied):len(applied)]})
			s.reported[name] = len(applied)
		}
	}
	return out, nil
}

// Finish judges the notation the operations left and returns it, as Apply
// returns a batch's; a session that made no operation is refused.
func (s *Session) Finish() (*Result, error) {
	if len(s.base.places.kinds) == 0 {
		return nil, &Error{Failure: FailureNoOperations, Message: "no edit operations requested"}
	}
	if err := s.base.validate(s.edited); err != nil {
		return nil, err
	}
	return s.edited.result(s.base.Source.Name()), nil
}

// Content is the session's document as the operations so far left it.
func (s *Session) Content() []byte { return s.edited[s.base.Source.Name()].content }
