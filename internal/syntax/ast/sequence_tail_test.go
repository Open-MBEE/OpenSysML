package ast

import "testing"

func TestSequenceTailIsTheRestMemoizedPerSequence(t *testing.T) {
	lit := func() Node { return &LiteralInteger{} }
	two := &SequenceExpr{Elements: []Node{lit(), lit()}}
	if SequenceTail(two) != nil || SequenceTail(nil) != nil {
		t.Error("a sequence of two elements or fewer has a tail")
	}
	four := &SequenceExpr{Elements: []Node{lit(), lit(), lit(), lit()}}
	tail := SequenceTail(four)
	if tail == nil || len(tail.Elements) != 3 || tail.Elements[0] != four.Elements[1] {
		t.Fatalf("the tail of four elements is %v, want its last three", tail)
	}
	if SequenceTail(four) != tail {
		t.Error("the tail of one sequence is a different node on a second read")
	}
	if rest := SequenceTail(tail); rest == nil || len(rest.Elements) != 2 || SequenceTail(rest) != nil {
		t.Errorf("the tail's own tail is %v, want its last two and no further tail", rest)
	}
}
