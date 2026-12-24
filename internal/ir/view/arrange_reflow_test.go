package view

import (
	"context"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

func TestDOTLaneReflowRespectsSizedNoteLayers(t *testing.T) {
	t.Setenv(layout.EnvVar, installedDot(t))
	for _, tc := range []struct {
		name  string
		note  Note
		under bool
	}{
		{"enclosing", Note{X: 510, Y: 327, Width: 86, Height: 55}, true},
		{"partially covering", Note{X: 550, Y: 340, Width: 40, Height: 25}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := render(t, "action-swimlane-layout-stacked.sysml", "LaneStacked::closeView")
			post := findNode(t, r.Roots, "post")
			note := tc.note
			note.Text, note.Anchor, note.HasSize = "Group", post.ID, true
			r.Notes = []Note{note}
			dot, err := r.DOTWith(Options{Style: StylePilot, Lines: LinesOrtho})
			if err != nil {
				t.Fatal(err)
			}
			noteAt := strings.Index(dot, `"note:0" [shape=note`)
			postAt := strings.Index(dot, `"`+post.ID+`" [`)
			if noteAt < 0 || postAt < 0 {
				t.Fatalf("missing note or post declaration in DOT:\n%s", dot)
			}
			postBox, ok := pinnedBoxes(t, dot)[post.ID]
			if !ok {
				t.Fatal("post was not pinned")
			}
			noteBox := nodeBox{low: Point{X: note.X, Y: note.Y}, high: Point{X: note.X + note.Width, Y: note.Y + note.Height}}
			if !tc.under {
				if noteAt < postAt || postBox.overlaps(noteBox) {
					t.Errorf("foreground note %v covers post %v", noteBox, postBox)
				}
				return
			}
			if noteAt > postAt || !noteBox.encloses(postBox) {
				t.Errorf("note %v does not enclose and render behind post %v", noteBox, postBox)
			}
			clusters := clusterBoxes(t, dot)
			first, okA := clusters[r.Roots[0].ID]
			second, okB := clusters[r.Roots[1].ID]
			if !okA || !okB || first.overlaps(second) {
				t.Errorf("flow frames are missing or overlap: %v and %v", first, second)
			}
		})
	}
}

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
