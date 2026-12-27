package runtrace

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// Records of one instant apply in the order recorded: a state entered after the lane's
// termination stays active. No exported recorder call terminates, so records are built here.
func TestTimelineLaneAppliesTerminationAndEntryOfOneInstantInOrder(t *testing.T) {
	newLane := func() *timelineLane {
		return &timelineLane{
			regions: make(map[string]int), states: make(map[stateKey]activeState), first: make(map[stateKey]int),
		}
	}
	entry := func(state string) runtime.TraceRecord {
		return runtime.TraceRecord{Kind: runtime.TraceEntry, State: state, Path: state}
	}
	terminate := runtime.TraceRecord{Kind: runtime.TraceTerminate}
	active := func(lane *timelineLane) []string {
		var names []string
		for _, leaf := range lane.leaves() {
			names = append(names, leaf.record.State)
		}
		return names
	}

	lane := newLane()
	lane.apply([]runtime.TraceRecord{entry("first")})
	if _, changed := lane.apply([]runtime.TraceRecord{terminate, entry("second")}); !changed {
		t.Error("a termination and an entry changed nothing")
	}
	if got := active(lane); len(got) != 1 || got[0] != "second" {
		t.Errorf("active after terminate then entry = %v, want [second]", got)
	}

	lane = newLane()
	lane.apply([]runtime.TraceRecord{entry("first")})
	lane.apply([]runtime.TraceRecord{entry("second"), terminate})
	if got := active(lane); len(got) != 0 {
		t.Errorf("active after entry then terminate = %v, want none", got)
	}
	if len(lane.regions) != 1 {
		t.Errorf("regions = %v, want the termination to name none", lane.regions)
	}
}
