package runtime

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// TestCanonicalStateTellsUnreceivedStreamsApart: two performances whose late streamed
// values differ only in pin, queue position, source or count spell differently.
func TestCanonicalStateTellsUnreceivedStreamsApart(t *testing.T) {
	ctx, sym := loadAction(t, `package test {
	action def A {
		action target { in v : Integer; in w : Integer; }
		action srcA { out v : Integer; out w : Integer; }
		action srcB { out v : Integer; }
	}
}`, "A")
	exec := mustActionExecutor(t, ctx, sym)
	graph := exec.Graph()
	target, srcA, srcB := actionNodeNamed(t, exec, "target"), actionNodeNamed(t, exec, "srcA"), actionNodeNamed(t, exec, "srcB")
	frameWith := func(streams ...unreceivedStream) *actionFrame {
		return &actionFrame{graph: graph, unreceived: map[NodeRef][]unreceivedStream{refOf(graph, target): streams}}
	}
	mark := func(source ast.Node, pin string, at int) unreceivedStream {
		return unreceivedStream{flow: lower.ObjectFlow{SourcePin: pin, TargetID: refOf(graph, target).ID, TargetPin: pin}, source: nodeID(graph, source), pin: pin, at: at}
	}
	frames := []*actionFrame{
		frameWith(mark(srcA, "v", 0)),
		frameWith(mark(srcA, "w", 0)),
		frameWith(mark(srcA, "v", 1)),
		frameWith(mark(srcB, "v", 0)),
		frameWith(mark(srcA, "v", 0), mark(srcA, "v", 1)),
	}
	s := &stateSpeller{labels: make(map[*actionFrame]string)}
	seen := make(map[string]int)
	for i, perf := range frames {
		s.labels[perf] = "action"
		text := s.frame(perf)
		if want := "frame action: live=0 data{} unreceived{0:target.v[0] from srcA@85-134.v}"; i == 0 && text != want {
			t.Fatalf("frame 0 spells %q, want %q", text, want)
		}
		if j, dup := seen[text]; dup {
			t.Fatalf("frames %d and %d spell alike: %s", j, i, text)
		}
		seen[text] = i
	}
}
