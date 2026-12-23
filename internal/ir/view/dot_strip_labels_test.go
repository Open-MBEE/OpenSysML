package view

import "testing"

func TestDOTOrthoPortLabelInUnplacedStrip(t *testing.T) {
	r := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 400, Height: 240, HasSize: true},
		Roots: []*Node{{
			ID: "group", Name: "group", Kind: "part def",
			Geometry: &Geometry{X: 50, Y: 30, Width: 180, Height: 120, HasSize: true},
			Children: []*Node{
				{ID: "placed", Name: "placed", Kind: "part", Geometry: &Geometry{X: 80, Y: 50, Width: 80, Height: 60, HasSize: true}},
				{ID: "unplaced", Name: "unplaced", Kind: "part", Ports: []Port{{ID: "unplaced.0", Name: "reading", Direction: PortOut, Exposed: true}}},
			},
		}},
	}
	options := orthoOptions
	options.Unplaced = UnplacedStrip
	w := newDOTWriter(r, options, false)
	if blocked := w.prepareOrthoLabels(w.settleEdges(r, options.Unplaced)); len(blocked) != 0 {
		t.Fatalf("no clear label spot in strip: %q", blocked.texts())
	}
	at, ok := w.pinLabels["unplaced.0"]
	if !ok || at.Y-dotLineHeight(dotPinPts)/2 <= r.Canvas.Height {
		t.Errorf("expected the positioned label below the sized canvas, got %v (placed: %t)", at, ok)
	}
}
