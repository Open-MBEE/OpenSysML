package view

import (
	"strings"
	"testing"
)

func TestParseDirection(t *testing.T) {
	for _, name := range []string{"TB", "LR", "RL", "BT"} {
		direction, ok := ParseDirection(name)
		if !ok || string(direction) != name {
			t.Errorf("ParseDirection(%q) = %q, %v", name, direction, ok)
		}
	}
	for _, name := range []string{"", "tb", "TD", "sideways"} {
		if _, ok := ParseDirection(name); ok {
			t.Errorf("ParseDirection(%q) accepted", name)
		}
	}
}

func TestSupportsDirection(t *testing.T) {
	for _, kind := range []Kind{KindTree, KindInterconnection, KindState, KindAction, KindCase, KindMixed} {
		if !kind.SupportsDirection() {
			t.Errorf("%s should support direction", kind)
		}
	}
	for _, kind := range []Kind{KindSequence, KindTable, KindTextual, KindGeometry} {
		if kind.SupportsDirection() {
			t.Errorf("%s should not support direction", kind)
		}
	}
}

func TestMermaidWithDirection(t *testing.T) {
	rendering := &Rendering{Kind: KindTree, Roots: []*Node{{ID: "n0", Kind: "part", Name: "a"}}}
	if got := rendering.MermaidWith(Options{Direction: DirectionBottomTop}); !strings.Contains(got, "flowchart BT") {
		t.Errorf("tree BT:\n%s", got)
	}
	if got := rendering.Mermaid(); !strings.Contains(got, "flowchart TD") {
		t.Errorf("undirected tree:\n%s", got)
	}
	states := &Rendering{Kind: KindState, Roots: []*Node{{ID: "n0", Kind: "state", Name: "s"}}}
	if got := states.MermaidWith(Options{Direction: DirectionLeftRight}); !strings.Contains(got, "direction LR") {
		t.Errorf("state LR:\n%s", got)
	}
	if got := states.Mermaid(); strings.Contains(got, "direction") {
		t.Errorf("undirected state carries a direction:\n%s", got)
	}
}

// Every subgraph restates the flowchart's direction, nested ones included, since
// Mermaid does not apply the flowchart's direction inside a subgraph that states none.
func TestMermaidSubgraphsRestateDirection(t *testing.T) {
	rendering := &Rendering{Kind: KindAction, Roots: []*Node{{
		ID: "n0", Kind: "action def", Name: "Drive",
		Children: []*Node{
			{ID: "n1", Kind: "action", Name: "monitor", Children: []*Node{{ID: "n2", Kind: "action", Name: "record"}}},
			{ID: "n3", Kind: "action", Name: "park"},
		},
	}}}
	for _, tc := range []struct {
		options Options
		flow    string
	}{
		{Options{Show: AllShown()}, "TD"},
		{Options{Show: AllShown(), Direction: DirectionLeftRight}, "LR"},
		{Options{Show: AllShown(), Direction: DirectionBottomTop}, "BT"},
	} {
		got := rendering.MermaidWith(tc.options)
		if !strings.Contains(got, "flowchart "+tc.flow+"\n") {
			t.Errorf("%q: no flowchart %s:\n%s", tc.options.Direction, tc.flow, got)
		}
		for _, line := range []string{
			"  subgraph n0 [\"`*«action def»* **Drive**`\"]\n    direction " + tc.flow + "\n",
			"    subgraph n1 [\"`*«action»* **monitor**`\"]\n      direction " + tc.flow + "\n",
		} {
			if !strings.Contains(got, line) {
				t.Errorf("%q: subgraph lacks %q:\n%s", tc.options.Direction, line, got)
			}
		}
		if got, want := strings.Count(got, "direction "), 2; got != want {
			t.Errorf("%q: %d direction statements, want one per subgraph (%d)", tc.options.Direction, got, want)
		}
	}
	interconnection := &Rendering{Kind: KindInterconnection, Roots: rendering.Roots}
	if got := interconnection.MermaidWith(fullNotation); !strings.Contains(got, "flowchart LR\n  subgraph n0 [\"`*«action def»* **Drive**`\"]\n    direction LR\n") {
		t.Errorf("interconnection subgraph does not restate LR:\n%s", got)
	}
	tree := &Rendering{Kind: KindTree, Roots: rendering.Roots}
	if got := tree.MermaidWith(fullNotation); !strings.Contains(got, "flowchart TD\n") ||
		strings.Contains(got, "subgraph ") || strings.Contains(got, "direction ") {
		t.Errorf("tree containment uses subgraphs or nested directions:\n%s", got)
	}
}

func TestRenderingClone(t *testing.T) {
	original := &Rendering{
		Kind:    KindTree,
		Roots:   []*Node{{ID: "n0", Name: "a", Children: []*Node{{ID: "n1", Name: "b"}}}},
		Edges:   []Edge{{From: "n0", To: "n1"}},
		Columns: []string{"name"},
		Rows:    [][]string{{"a"}},
		Notices: []string{"note"},
	}
	clone := original.Clone()
	clone.Roots[0].Name = "mutated"
	clone.Roots[0].Children[0].Name = "mutated"
	clone.Edges[0].To = "n9"
	clone.Columns[0] = "mutated"
	clone.Rows[0][0] = "mutated"
	clone.Notices[0] = "mutated"
	if original.Roots[0].Name != "a" || original.Roots[0].Children[0].Name != "b" {
		t.Error("roots shared with clone")
	}
	if original.Edges[0].To != "n1" || original.Columns[0] != "name" {
		t.Error("edges or columns shared with clone")
	}
	if original.Rows[0][0] != "a" || original.Notices[0] != "note" {
		t.Error("rows or notices shared with clone")
	}
	var nothing *Rendering
	if nothing.Clone() != nil {
		t.Error("nil rendering clones to a value")
	}
}

// A clone shares no slice or map with its original, whichever field holds it.
func TestRenderingCloneCopiesEveryMutableField(t *testing.T) {
	original := &Rendering{
		Roots: []*Node{{
			ID:            "n0",
			Typings:       []string{"T"},
			InheritedFrom: []Origin{{Doc: "base"}},
			Ports: []Port{{
				Name: "p",
				Membership: &PortEdge{
					Edge:  EdgeData{Label: "owns", Route: []Point{{X: 1}}, Style: &Style{}},
					After: &EdgeData{Label: "before", Route: []Point{{X: 2}}, Style: &Style{}},
				},
				Relationships: []*PortEdge{{Edge: EdgeData{Label: "typed", Route: []Point{{X: 3}}}}},
			}},
		}},
		Shown: Shown{ElementTypings: true},
		Lanes: []Lane{{
			Name:        "lane",
			Spans:       []Span{{State: "s", Triggers: []string{"go"}, Through: []string{"j"}}},
			Transitions: []LaneTransition{{Event: "go"}},
			Marks:       []Mark{{Text: "mark"}},
		}},
		Included:            []Origin{{Doc: "included"}},
		IncludedPastFilters: []Origin{{Doc: "past"}},
	}
	clone := original.Clone()
	clone.Roots[0].Typings[0] = "mutated"
	clone.Roots[0].InheritedFrom[0].Doc = "mutated"
	clonedPort := clone.Roots[0].Ports[0]
	clonedPort.Membership.Edge.Label, clonedPort.Membership.Edge.Route[0].X = "mutated", 9
	clonedPort.Membership.After.Label, clonedPort.Membership.After.Route[0].X = "mutated", 9
	clonedPort.Relationships[0].Edge.Label, clonedPort.Relationships[0].Edge.Route[0].X = "mutated", 9
	clone.Roots[0].Ports[0].Relationships[0] = nil
	clone.Shown[ElementEdgeLabels] = true
	clone.Lanes[0].Name = "mutated"
	clone.Lanes[0].Spans[0].State = "mutated"
	clone.Lanes[0].Spans[0].Triggers[0] = "mutated"
	clone.Lanes[0].Spans[0].Through[0] = "mutated"
	clone.Lanes[0].Transitions[0].Event = "mutated"
	clone.Lanes[0].Marks[0].Text = "mutated"
	clone.Included[0].Doc = "mutated"
	clone.IncludedPastFilters[0].Doc = "mutated"

	root, lane := original.Roots[0], original.Lanes[0]
	if root.Typings[0] != "T" || root.InheritedFrom[0].Doc != "base" {
		t.Errorf("node typings %v or inherited-from %v shared with clone", root.Typings, root.InheritedFrom)
	}
	port := root.Ports[0]
	if edge := port.Membership.Edge; edge.Label != "owns" || edge.Route[0].X != 1 || edge.Style == clonedPort.Membership.Edge.Style {
		t.Errorf("port membership edge %+v shared with clone", edge)
	}
	if after := port.Membership.After; after.Label != "before" || after.Route[0].X != 2 || after.Style == clonedPort.Membership.After.Style {
		t.Errorf("port membership predecessor %+v shared with clone", after)
	}
	if rel := port.Relationships[0]; rel == nil || rel.Edge.Label != "typed" || rel.Edge.Route[0].X != 3 {
		t.Errorf("port relationship %+v shared with clone", rel)
	}
	if original.Shown.Has(ElementEdgeLabels) {
		t.Error("shown elements shared with clone")
	}
	if lane.Name != "lane" || lane.Transitions[0].Event != "go" || lane.Marks[0].Text != "mark" {
		t.Errorf("lane %+v shared with clone", lane)
	}
	if span := lane.Spans[0]; span.State != "s" || span.Triggers[0] != "go" || span.Through[0] != "j" {
		t.Errorf("lane span %+v shared with clone", span)
	}
	if original.Included[0].Doc != "included" || original.IncludedPastFilters[0].Doc != "past" {
		t.Error("included origins shared with clone")
	}
}
