package grpc

import (
	"context"
	"fmt"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/exec/runtime"
)

// depthModel nests ten levels of `down` below L0, two more than one graph reads.
func depthModel() string {
	var b strings.Builder
	b.WriteString("package Demo {\n  part def L10 { attribute v = 1; }\n")
	for i := 9; i >= 0; i-- {
		fmt.Fprintf(&b, "  part def L%d { part down : L%d; }\n", i, i+1)
	}
	b.WriteString("}\n")
	return b.String()
}

// fetched is GetInstance's answer for an id, in the shape the graph helpers read.
func fetched(t *testing.T, srv *Service, hash string, id int64) *pb.InstantiateResponse {
	t.Helper()
	got, err := srv.GetInstance(context.Background(), &pb.GetInstanceRequest{ModelHash: hash, Object: &pb.DocumentObject{InstanceId: id}})
	if err != nil || got.Error != "" {
		t.Fatalf("GetInstance(%d): %v %s", id, err, got.GetError())
	}
	return &pb.InstantiateResponse{Instance: got.Instance, Instances: got.Instances, Diagnostics: got.Diagnostics}
}

// Fetching a root cut at the object bound warns as Instantiate did, word for word.
func TestGetInstance_ObjectBoundIsReported(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, getInstanceModel, "graphRoot")
	want := cutoffWarnings(t, resp)
	if len(want) != 1 || !strings.HasPrefix(want[runtime.CodeGraphObjectBound], "graph truncated at 1000 objects: ") {
		t.Fatalf("Instantiate cutoff warnings = %v, want the object bound", want)
	}
	got := fetched(t, srv, hash, resp.Instance.Id)
	if len(got.Instances) != 1000 || len(danglingIDs(got)) == 0 {
		t.Fatalf("fetched %d instances, %d dangling", len(got.Instances), len(danglingIDs(got)))
	}
	if warnings := cutoffWarnings(t, got); len(warnings) != 1 || warnings[runtime.CodeGraphObjectBound] != want[runtime.CodeGraphObjectBound] {
		t.Errorf("GetInstance cutoff warnings = %v, want %v", warnings, want)
	}
	ids, _ := omittedLeaves(t, resp)
	if warnings := cutoffWarnings(t, fetched(t, srv, hash, ids[0])); len(warnings) != 0 {
		t.Errorf("a whole fetched graph warns: %v", warnings)
	}
}

// The object the depth bound leaves out is fetched whole, and each fetch that
// is itself cut names what it leaves out, by a path from the fetched object.
func TestGetInstance_DepthBoundIsReportedAndReadOn(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash, resp := parseAndInstantiate(t, srv, depthModel(), "Demo::L0")
	dangling := danglingIDs(resp)
	if len(dangling) != 1 {
		t.Fatalf("dangling ids = %v, want the one object below the depth bound", dangling)
	}
	var below int64
	for below = range dangling {
	}
	root := fetched(t, srv, hash, resp.Instance.Id)
	want := fmt.Sprintf("graph cut at depth 8: 1 object not expanded: %s -> #%d", strings.TrimSuffix(strings.Repeat("down.", 9), "."), below)
	if got := cutoffWarnings(t, root); len(got) != 1 || got[runtime.CodeGraphDepthBound] != want {
		t.Errorf("root cutoff warnings = %v, want only %q", got, want)
	}
	rest := fetched(t, srv, hash, below)
	if rest.Instance.TypeSymbolId != "Demo::L9" || len(rest.Instances) != 2 || rest.Instances[1].TypeSymbolId != "Demo::L10" {
		t.Fatalf("below the bound: %v with %d instances", rest.Instance, len(rest.Instances))
	}
	if v := rest.Instances[1].FeatureValues["v"].GetValue().GetIntValue(); v != 1 {
		t.Errorf("L10.v = %d, want 1", v)
	}
	if got := cutoffWarnings(t, rest); len(got) != 0 || len(danglingIDs(rest)) != 0 {
		t.Errorf("below the bound: warnings %v, dangling %v, want a whole graph", got, danglingIDs(rest))
	}
}

// A service without the capability says nothing of a cut fetched graph either.
func TestGetInstance_CutoffWarningsFollowTheirCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityGraphCutoffWarnings)
	hash, resp := parseAndInstantiate(t, srv, depthModel(), "Demo::L0")
	got := fetched(t, srv, hash, resp.Instance.Id)
	if warnings := cutoffWarnings(t, got); len(warnings) != 0 || len(danglingIDs(got)) != 1 {
		t.Errorf("warnings %v, dangling %v: want no warning and the one object left out", warnings, danglingIDs(got))
	}
}
