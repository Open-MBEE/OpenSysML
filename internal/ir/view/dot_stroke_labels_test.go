package view

import "testing"

func TestDOTOrthoLabelClearsThickStroke(t *testing.T) {
	const stroke = 12
	r := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 400, Height: 240, HasSize: true},
		Roots: []*Node{
			{ID: "left", Name: "left", Kind: "part", Geometry: &Geometry{X: 25, Y: 100, Width: 80, Height: 40, HasSize: true}},
			{ID: "right", Name: "right", Kind: "part", Geometry: &Geometry{X: 295, Y: 100, Width: 80, Height: 40, HasSize: true}},
		},
		Edges: []Edge{{From: "left", To: "right", Kind: EdgeConnection, Label: "reading", Style: &Style{LineWidth: stroke}, Route: []Point{{105, 120}, {295, 120}}}},
	}
	w := newDOTWriter(r, orthoOptions, false)
	edges := w.settleEdges(r, orthoOptions.Unplaced)
	if blocked := w.prepareOrthoLabels(edges); len(blocked) != 0 {
		t.Fatalf("no clear label spot beside thick stroke: %q", blocked.texts())
	}
	at, ok := w.orthoLabels[0]
	route := w.pinnedRoute(edges[0])
	pts := w.edgePts(edges[0])
	box := labelBox(at[labelMid], dotTextWidth(edges[0].Label, pts, false)+stroke, dotLineHeight(pts)+stroke)
	if !ok || box.crossing(route[0], route[1]) > 0 {
		t.Errorf("expected the positioned label clear of the %d-point stroke, got %v (placed: %t)", stroke, at[labelMid], ok)
	}
}
