//go:build !sysml_lsp_core

package lsp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func layOut(t *testing.T, s *Server, params *LayoutParams) (*LayoutResult, error) {
	t.Helper()
	raw, err := call(t, s, MethodLayout, params)
	if err != nil {
		return nil, err
	}
	var out LayoutResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return &out, nil
}

var layoutRequest = LayoutParams{
	Direction: "TB",
	Gap:       40,
	Pad:       16,
	Nodes: []LayoutNode{
		{ID: "car", Width: 100, Height: 30},
		{ID: "engine", Parent: "car", Width: 80, Height: 40},
		{ID: "wheel", Parent: "car", Width: 80, Height: 40},
	},
	Edges: []LayoutEdge{{From: "engine", To: "wheel"}},
}

// The server advertises the method, and with a Graphviz on the host answers
// every node's box: the leaves at the sizes sent, ranked down the direction.
func TestLayoutPlacesTheClientsBoxesWithGraphviz(t *testing.T) {
	s := initializedServer(t, nil)
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatal(err)
	}
	if advertised, _ := experimentalCaps(t, res)[LayoutCapability].(bool); !advertised {
		t.Errorf("%s is not advertised", LayoutCapability)
	}
	if _, err := layout.Locate(); err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	out, err := layOut(t, s, &layoutRequest)
	if err != nil {
		t.Fatal(err)
	}
	if out.Unavailable != "" || len(out.Boxes) != 3 {
		t.Fatalf("result = %+v, want three boxes", out)
	}
	engine, wheel, car := out.Boxes["engine"], out.Boxes["wheel"], out.Boxes["car"]
	if engine.Width != 80 || engine.Height != 40 || wheel.Width != 80 || wheel.Height != 40 {
		t.Errorf("engine %+v and wheel %+v are not the sizes sent", engine, wheel)
	}
	if engine.Y+engine.Height+40 > wheel.Y {
		t.Errorf("wheel %+v is not a gap below engine %+v", wheel, engine)
	}
	if engine.Y < car.Y+30 || wheel.Y+wheel.Height > car.Y+car.Height {
		t.Errorf("car %+v does not hold engine %+v and wheel %+v under its header", car, engine, wheel)
	}
}

// A host without Graphviz answers why, for the client to lay out itself; a
// drawing that is no graph is an error.
func TestLayoutWithoutGraphvizSaysSoAndABadDrawingFails(t *testing.T) {
	s := initializedServer(t, nil)
	bad := layoutRequest
	bad.Nodes = append([]LayoutNode{{ID: "car", Width: 1, Height: 1}}, bad.Nodes...)
	if _, err := layOut(t, s, &bad); err == nil || !strings.Contains(err.Error(), `opensysml/layout: layout node "car" is given twice`) {
		t.Errorf("err = %v, want the node given twice named", err)
	}
	t.Setenv(layout.EnvVar, "no-such-dot")
	if _, err := layOut(t, s, &bad); err == nil || !strings.Contains(err.Error(), "is given twice") {
		t.Errorf("without Graphviz err = %v, want the node given twice refused all the same", err)
	}
	out, err := layOut(t, s, &layoutRequest)
	if err != nil {
		t.Fatal(err)
	}
	if out.Boxes != nil || out.Unavailable != "no Graphviz dot at OPENSYSML_DOT=no-such-dot" {
		t.Errorf("result = %+v, want no boxes and the missing dot named", out)
	}
}
