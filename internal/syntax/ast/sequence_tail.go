package ast

import (
	"runtime"
	"sync"
	"weak"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// sequenceTails is the side table of SequenceTail, keyed weakly by the sequence so an entry
// goes with its tree.
var sequenceTails sync.Map

// SequenceTail is the `b, c` that the binary `,` of `a, b, c` applies to (KerML 8.2.5.8.2), nil
// for two elements or fewer. It is derived and memoized per sequence, no node of the tree.
func SequenceTail(s *SequenceExpr) *SequenceExpr {
	if s == nil || len(s.Elements) <= 2 {
		return nil
	}
	key := weak.Make(s)
	if tail, ok := sequenceTails.Load(key); ok {
		return tail.(*SequenceExpr)
	}
	rest := s.Elements[1:]
	first, last := rest[0], rest[len(rest)-1]
	if first == nil || last == nil {
		return nil
	}
	tail := &SequenceExpr{Elements: rest}
	tail.NodeSpan = source.Span{Offset: first.Span().Offset, Len: last.Span().End() - first.Span().Offset}
	stored, loaded := sequenceTails.LoadOrStore(key, tail)
	if !loaded {
		runtime.AddCleanup(s, func(key weak.Pointer[SequenceExpr]) { sequenceTails.Delete(key) }, key)
	}
	return stored.(*SequenceExpr)
}
