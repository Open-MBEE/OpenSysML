package view

import "testing"

func TestDOTOrthoPinLabelFallbackKeepsSideTogether(t *testing.T) {
	pin := func(name, owner string, side boundarySide, x float64, fits bool) orthoLabel {
		at := Point{X: x}
		label := orthoLabel{
			orthoLabelID: orthoLabelID{pin: name},
			pinSide:      pinLabelSide{owner, side},
			pinRoom:      labelBox(at, 40, 20),
		}
		if fits {
			box := labelBox(at, 10, 10)
			label.spots = []orthoLabelSpot{{at, box, box}}
		}
		return label
	}
	labels := []orthoLabel{
		pin("blocked", "owner", rightSide, 0, false),
		pin("sibling", "owner", rightSide, 80, true),
		pin("neighbor", "adjacent", leftSide, 100, true),
		pin("distant", "owner", leftSide, 160, true),
	}
	for i, spot := range fitOrthoLabelSides(labels) {
		if (spot != nil) != (labels[i].pin == "distant") {
			t.Errorf("unexpected placement for pin %s: %v", labels[i].pin, spot)
		}
	}
}

func TestDOTOrthoLabelCanSitAboveSidePin(t *testing.T) {
	r := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 250, Height: 200, HasSize: true},
		Roots: []*Node{
			{
				ID: "owner", Name: "owner", Kind: "part",
				Geometry: &Geometry{X: 80, Y: 120, Width: 80, Height: 75, HasSize: true},
				Ports: []Port{{
					ID: "owner.0", Name: "reading", Direction: PortOut, Exposed: true,
					Geometry: &Geometry{X: 161, Y: 179, Width: 2, Height: 2, HasSize: true},
				}},
			},
			{ID: "block", Name: "block", Kind: "part", Geometry: &Geometry{X: 172, Y: 174, Width: 75, Height: 26, HasSize: true}},
		},
	}
	w := newDOTWriter(r, orthoOptions, false)
	if w.pinNodeSide(r.Roots[0], r.Roots[0].Ports[0]) != rightSide {
		t.Fatal("fixture did not put the pin on the right side")
	}
	if blocked := w.prepareOrthoLabels(w.settleEdges(r, orthoOptions.Unplaced)); len(blocked) != 0 {
		t.Fatalf("no clear label spot above side pin: %q", blocked.texts())
	}
	at, ok := w.pinLabels["owner.0"]
	if !ok || at.Y+dotLineHeight(dotPinPts)/2 > w.pins["owner.0"].low.Y {
		t.Errorf("expected the positioned label above the side pin, got %v (placed: %t)", at, ok)
	}
}
