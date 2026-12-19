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
	t.Parallel()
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

// A box keeps what it asks for `beside` it clear on each side, over the gap, from the boxes of its
// rank, whether it is a leaf or a container, and is still answered at the size sent.
func TestLayoutKeepsRoomBesideABoxInItsRank(t *testing.T) {
	t.Parallel()
	if _, err := layout.Locate(); err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	s := initializedServer(t, nil)
	var request LayoutParams
	sent := `{"direction": "TB", "gap": 48, "pad": 16, "nodes": [
	  {"id": "count", "width": 100, "height": 50},
	  {"id": "antenna", "width": 100, "height": 50, "beside": 78},
	  {"id": "tank", "width": 100, "height": 50, "beside": 78},
	  {"id": "fuel", "parent": "tank", "width": 100, "height": 50},
	  {"id": "chute", "width": 100, "height": 50}]}`
	if err := json.Unmarshal([]byte(sent), &request); err != nil {
		t.Fatal(err)
	}
	out, err := layOut(t, s, &request)
	if err != nil {
		t.Fatal(err)
	}
	if antenna := out.Boxes["antenna"]; antenna.Width != 100 || antenna.Height != 50 {
		t.Errorf("antenna %+v is not the size sent", antenna)
	}
	for _, id := range []string{"antenna", "tank"} {
		box, beside := out.Boxes[id], 0
		for other, at := range out.Boxes {
			if other == id || other == "fuel" || at.Y+at.Height <= box.Y || at.Y >= box.Y+box.Height {
				continue
			}
			beside++
			if at.X+at.Width+48+78 > box.X && box.X+box.Width+48+78 > at.X {
				t.Errorf("%s %+v is less than the gap and the room from %s %+v", other, at, id, box)
			}
		}
		if beside == 0 {
			t.Errorf("no box is ranked beside %s: %+v", id, out.Boxes)
		}
	}
}

// A container alone in another keeps what it asks for `beside` it clear of that one's border.
func TestLayoutKeepsRoomBesideAnOnlyChildContainer(t *testing.T) {
	t.Parallel()
	if _, err := layout.Locate(); err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	s := initializedServer(t, nil)
	out, err := layOut(t, s, &LayoutParams{Direction: "TB", Gap: 48, Pad: 16, Nodes: []LayoutNode{
		{ID: "site", Width: 100, Height: 30},
		{ID: "tank", Parent: "site", Width: 100, Height: 30, Beside: 78},
		{ID: "fuel", Parent: "tank", Width: 100, Height: 50},
	}})
	if err != nil {
		t.Fatal(err)
	}
	site, tank := out.Boxes["site"], out.Boxes["tank"]
	if tank.X-site.X < 78 || site.X+site.Width-tank.X-tank.Width < 78 {
		t.Errorf("tank %+v is less than its room from the border of site %+v", tank, site)
	}
}

// A box keeps its `beside` to its left and right where the ranks run rightward too: from the border of
// the container it is alone in, and from the box of the next rank.
func TestLayoutKeepsRoomBesideABoxRunningRightward(t *testing.T) {
	t.Parallel()
	if _, err := layout.Locate(); err != nil {
		t.Skipf("%v; the placement is unchecked", err)
	}
	s := initializedServer(t, nil)
	for _, direction := range []string{"LR", "RL"} {
		out, err := layOut(t, s, &LayoutParams{Direction: direction, Gap: 48, Pad: 16,
			Nodes: []LayoutNode{
				{ID: "site", Width: 100, Height: 30},
				{ID: "valve", Parent: "site", Width: 100, Height: 50, Beside: 78},
				{ID: "pump", Width: 100, Height: 50, Beside: 78},
				{ID: "drain", Width: 100, Height: 50},
			},
			Edges: []LayoutEdge{{From: "pump", To: "drain"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		site, valve, pump, drain := out.Boxes["site"], out.Boxes["valve"], out.Boxes["pump"], out.Boxes["drain"]
		if valve.Width != 100 || valve.X-site.X < 78 || site.X+site.Width-valve.X-valve.Width < 78 {
			t.Errorf("running %s, valve %+v is less than its room from the border of site %+v", direction, valve, site)
		}
		if drain.X+drain.Width+48+78 > pump.X && pump.X+pump.Width+48+78 > drain.X {
			t.Errorf("running %s, drain %+v is less than the gap and the room from pump %+v", direction, drain, pump)
		}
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
