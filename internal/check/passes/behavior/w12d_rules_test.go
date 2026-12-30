package behavior_test

import (
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/behavior"
)

// `then b;` after a state is a TargetTransitionUsage, not a succession (SysML v2
// §8.2.2.18.1), so a parallel state admits none between its substates (§8.3.18.5).
func TestW12DParallelStateTargetTransition(t *testing.T) {
	got := transitionDiags(t, `package test {
	state def S1 parallel {
		state a;
		then b;
		state b;
	}
}`)
	if len(got) != 1 || got[0].Code != behavior.CodeParallelStateTransition {
		t.Fatalf("got %+v, want one %s", got, behavior.CodeParallelStateTransition)
	}
	if got[0].Message != behavior.MsgParallelStateTransition {
		t.Errorf("message = %q, want %q", got[0].Message, behavior.MsgParallelStateTransition)
	}
}

// The same rule holds for a state written as a usage, and for the standard
// `transition first … then …` spelling.
func TestW12DParallelStateUsageTransition(t *testing.T) {
	got := transitionDiags(t, `package test {
	state s1 parallel {
		state a;
		state b;
		transition first a then b;
	}
}`)
	if len(got) != 1 || got[0].Code != behavior.CodeParallelStateTransition {
		t.Fatalf("got %+v, want one %s", got, behavior.CodeParallelStateTransition)
	}
}

// The constraint names transitions only (§8.3.18.5, §8.3.18.6), so a succession between
// the substates is accepted in each of its notations, and a transition is not in any.
func TestW12DParallelStateAdmitsSuccessions(t *testing.T) {
	for _, tt := range []struct {
		body string
		want int
	}{
		{"state a; state b; first a then b;", 0},
		{"state a; state b; succession s first a then b;", 0},
		{"state a; then state b;", 0},
		{"entry; then a; state a; state b;", 0},
		{"entry action init; succession first init then a; state a; state b;", 0},
		{"entry; if true then a; state a; state b;", 1},
		{"state a; if true then b; state b;", 1},
		{"state a; accept after 1 [SI::s] then b; state b;", 1},
		{"state a; state b; transition t first a if true then b;", 1},
		{"state a; state b; succession s first a if true then b;", 1},
	} {
		for _, owner := range []string{"state def S parallel", "state s parallel"} {
			src := "package test { " + owner + " { " + tt.body + " } }"
			got := transitionDiags(t, src)
			if len(got) != tt.want || tt.want == 1 && got[0].Code != behavior.CodeParallelStateTransition {
				t.Errorf("%s: got %+v, want %d %s", src, got, tt.want, behavior.CodeParallelStateTransition)
			}
		}
	}
}

// Orthogonality is a property of each state, so the rule reaches a parallel
// state nested in a machine and leaves its non-parallel siblings alone.
func TestW12DNestedParallelState(t *testing.T) {
	got := transitionDiags(t, `package test {
	state def M {
		state outer {
			state s parallel {
				state a;
				state b;
				transition first a then b;
			}
			state 'ordered' {
				state c;
				state d;
				transition first c then d;
			}
		}
	}
}`)
	if len(got) != 1 || got[0].Code != behavior.CodeParallelStateTransition {
		t.Fatalf("got %+v, want one %s", got, behavior.CodeParallelStateTransition)
	}
}

// An accepter waits while its source is performed, so a triggered transition
// out of an action names the accepter rule at the trigger.
func TestW12DAccepterSourceMustBeAState(t *testing.T) {
	src := `package test {
	state def S2 {
		entry action init;
		transition init accept A then S2_1;
		state S2_1;
	}
}`
	got := transitionDiags(t, src)
	if len(got) != 1 || got[0].Code != behavior.CodeAccepterSourceNotState {
		t.Fatalf("got %+v, want one %s", got, behavior.CodeAccepterSourceNotState)
	}
	if got[0].Message != behavior.MsgAccepterSourceNotState {
		t.Errorf("message = %q, want %q", got[0].Message, behavior.MsgAccepterSourceNotState)
	}
	at := src[got[0].Span.Offset : got[0].Span.Offset+got[0].Span.Len]
	if !strings.Contains(at, "A") || strings.Contains(at, "then") {
		t.Errorf("reported at %q, want the trigger", at)
	}
}

// A triggered transition out of a state is legal, whichever spelling declares
// the source.
func TestW12DAccepterSourceStateIsLegal(t *testing.T) {
	wantClean(t, `package test {
	state def S2 {
		state S2_0;
		state S2_1;
		transition S2_0 accept A then S2_1;
	}
}`)
}
