package runtime

import "testing"

// The unit starting a state's body whose start is guarded names that state, so what it may
// touch is what entering the state touches and not everything; a region's start names none.
func TestGuardedStartOfAStateNamesTheState(t *testing.T) {
	t.Parallel()
	src := `
		state def Machine {
			attribute go : ScalarValues::Boolean = true;
			entry; then outer;
			state outer {
				entry action boot;
				transition boot if go then first;
				transition boot then second;
				state first;
				state second;
			}
		}
	`
	idx, _, ctx := buildRuntimeWithLibraries(t, "start.sysml", parseAndBuild(t, src))
	exec, err := newStateExecutor(ctx, resolveSymbol(t, idx.DocumentRoot("start.sysml"), "Machine"), nil)
	if err != nil {
		t.Fatalf("newStateExecutor: %v", err)
	}
	outer := exec.stateID(stateNamed(t, exec, "outer"))
	if starts := exec.startOf(stateBody(outer)); len(starts) == 0 || starts[0].Guard == nil {
		t.Fatalf("outer's first start is not guarded: %+v", starts)
	}
	head := exec.startHead(stateBody(outer), outer)
	if head.at != outer {
		t.Fatalf("the start of outer's body names state %d, want outer (%d)", head.at, outer)
	}
	if exec.headFootprint(head).Dynamic {
		t.Errorf("the start of outer's body may touch anything, want what entering outer touches")
	}
	if region := regionBody(1); exec.startHead(region, outer).at != 0 {
		t.Errorf("the start of a region's body names a state")
	}
}
