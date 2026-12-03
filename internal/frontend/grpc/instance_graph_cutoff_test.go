package grpc

import (
	"fmt"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// cutoffWarnings are the response's graph cutoff warnings, by code.
func cutoffWarnings(t *testing.T, resp *pb.InstantiateResponse) map[string]string {
	t.Helper()
	out := make(map[string]string)
	for _, d := range resp.Diagnostics {
		if !strings.HasPrefix(d.Code, "graph-") {
			continue
		}
		if d.Severity != "warning" {
			t.Errorf("%s has severity %q, want warning", d.Code, d.Severity)
		}
		if _, dup := out[d.Code]; dup {
			t.Errorf("%s reported twice", d.Code)
		}
		out[d.Code] = d.Message
	}
	return out
}

// danglingIDs are the instance ids the response's feature values name that
// `instances` does not hold.
func danglingIDs(resp *pb.InstantiateResponse) map[int64]bool {
	held := make(map[int64]bool)
	for _, inst := range resp.Instances {
		held[inst.Id] = true
	}
	out := make(map[int64]bool)
	var visit func(v *pb.Value)
	visit = func(v *pb.Value) {
		if id := v.GetInstanceId(); id != 0 && !held[id] {
			out[id] = true
		}
		for _, item := range v.GetSequence().GetElements() {
			visit(item)
		}
	}
	for _, inst := range resp.Instances {
		for _, fv := range inst.FeatureValues {
			visit(fv.Value)
			for _, v := range fv.Values {
				visit(v)
			}
		}
	}
	return out
}

// A whole graph carries no cutoff warning and names no id it does not hold.
func TestInstantiate_WholeGraphHasNoCutoffWarning(t *testing.T) {
	resp := instantiate(t, `package Demo {
  part def Leaf { attribute v = 1; }
  part def Top { part a : Leaf; part b : Leaf; }
}`, "graph-whole", "Demo::Top")
	if got := cutoffWarnings(t, resp); len(got) != 0 {
		t.Errorf("cutoff warnings = %v, want none", got)
	}
	if got := danglingIDs(resp); len(got) != 0 {
		t.Errorf("dangling ids = %v, want none", got)
	}
}

// A recursive type stops the graph where the type recurs: the feature value
// keeps the child's id, and a warning names the reference and the reason.
func TestInstantiate_RecursiveTypeStopIsReported(t *testing.T) {
	resp := instantiate(t, `package Demo {
  part def Node {
    attribute v = 1;
    part next : Node;
  }
}`, "graph-cutoff-recursive", "Demo::Node")
	child := resp.Instance.FeatureValues["next"].Value.GetInstanceId()
	if child == 0 || !danglingIDs(resp)[child] {
		t.Fatalf("expected `next` to name an id outside instances, got %d", child)
	}
	got := cutoffWarnings(t, resp)
	want := fmt.Sprintf("graph stops at a recursive type: 1 object not expanded: next -> #%d (a Node within a Node)", child)
	if len(got) != 1 || got[runtime.CodeGraphRecursiveType] != want {
		t.Errorf("cutoff warnings = %v, want only %q", got, want)
	}
}

// The depth bound leaves what the deepest expanded objects hold unexpanded,
// and a warning names those references.
func TestInstantiate_DepthBoundIsReported(t *testing.T) {
	var b strings.Builder
	b.WriteString("package Demo {\n  part def L10 { attribute v = 1; }\n")
	for i := 9; i >= 0; i-- {
		fmt.Fprintf(&b, "  part def L%d { part down : L%d; }\n", i, i+1)
	}
	b.WriteString("}\n")
	resp := instantiate(t, b.String(), "graph-cutoff-depth", "Demo::L0")
	if len(resp.Instances) != 9 {
		t.Fatalf("instances = %d, want the root and eight levels below it", len(resp.Instances))
	}
	dangling := danglingIDs(resp)
	if len(dangling) != 1 {
		t.Fatalf("dangling ids = %v, want the one object below the depth bound", dangling)
	}
	var id int64
	for id = range dangling {
	}
	got := cutoffWarnings(t, resp)
	want := fmt.Sprintf("graph cut at depth 8: 1 object not expanded: %s -> #%d", strings.TrimSuffix(strings.Repeat("down.", 9), "."), id)
	if len(got) != 1 || got[runtime.CodeGraphDepthBound] != want {
		t.Errorf("cutoff warnings = %v, want only %q", got, want)
	}
}

// The object bound cuts a large graph short, and a warning names the bound,
// how many held objects were left out and the first references to them.
func TestInstantiate_ObjectBoundIsReported(t *testing.T) {
	resp := instantiate(t, `package Demo {
  part def Leaf { attribute v = 1.0; }
  part def Mid { part leaves : Leaf[40]; }
  part def Top { part mids : Mid[40]; }
}`, "graph-cutoff-objects", "Demo::Top")
	if len(resp.Instances) != 1000 {
		t.Fatalf("instances = %d, want the object bound of 1000", len(resp.Instances))
	}
	dangling := danglingIDs(resp)
	got := cutoffWarnings(t, resp)
	msg := got[runtime.CodeGraphObjectBound]
	// 1 + 24*41 = 985 objects close mids[24]; mids[25] and 14 of its leaves fill the bound.
	prefix := fmt.Sprintf("graph truncated at 1000 objects: %d objects not expanded: mids[25].leaves[15] -> #", len(dangling))
	if len(got) != 1 || !strings.HasPrefix(msg, prefix) ||
		!strings.HasSuffix(msg, fmt.Sprintf(", and %d more", len(dangling)-8)) {
		t.Errorf("cutoff warnings = %v, want only one starting %q and counting the rest", got, prefix)
	}
	if len(dangling) != 26+15 {
		t.Errorf("dangling ids = %d, want mids[25]'s 26 unread leaves and the 15 mids after it", len(dangling))
	}
}
