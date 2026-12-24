package view

import (
	"context"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestOrthoReflowDoesNotOverlapFixedLaneMembers(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	r := render(t, "action-swimlane-layout-stacked.sysml", "LaneStacked::closeView")
	load := findNode(t, r.Roots, "load")
	weld := findNode(t, r.Roots, "weld")
	grind := findNode(t, r.Roots, "grind")
	paint := findNode(t, r.Roots, "paint")
	robot := laneOf(t, r, "load")
	packer := laneOf(t, r, "pack")
	robot.Children = []*Node{load, weld}
	r.Roots[0].Children = []*Node{grind, paint, robot}
	robot.Geometry = &Geometry{X: 11, Y: 174, Width: 180, Height: 110, HasSize: true}
	packer.Geometry = &Geometry{X: 11, Y: 334, Width: 160, Height: 242, HasSize: true}
	a, notices := r.orthoLayout(context.Background(), Options{Style: StylePilot}, DirectionTopBottom, nil)
	if len(notices) != 0 {
		t.Fatal(notices)
	}
	loadBox, weldBox := a.boxes[load.ID], a.boxes[weld.ID]
	if loadBox.overlaps(weldBox) {
		t.Errorf("load %v overlaps weld %v in the fixed robot lane", loadBox, weldBox)
	}
}

func TestOrthoReflowKeepsReverseOrderedStepsApart(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	r := render(t, "action-swimlane-fixed-reflow.sysml", "FixedLaneReflow::closeView")
	stepA := findNode(t, r.Roots, "stepA")
	stepB := findNode(t, r.Roots, "stepB")
	a, notices := r.orthoLayout(context.Background(), Options{Style: StylePilot}, DirectionTopBottom, nil)
	if len(notices) != 0 {
		t.Fatal(notices)
	}
	first, second := a.boxes[stepA.ID], a.boxes[stepB.ID]
	if first.overlaps(second) {
		t.Errorf("stepA %v overlaps stepB %v in the fixed robot lane", first, second)
	}
}
