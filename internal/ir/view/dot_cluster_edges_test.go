package view

import (
	"strings"
	"testing"
)

func TestDOTClusterEdgeEnds(t *testing.T) {
	box := func(x, y, width, height float64) *Geometry {
		return &Geometry{X: x, Y: y, Width: width, Height: height, HasSize: true}
	}
	for _, positioned := range []bool{true, false} {
		name := "unpositioned"
		if positioned {
			name = "positioned"
		}
		t.Run(name, func(t *testing.T) {
			rendering := &Rendering{
				Kind: KindAction,
				Roots: []*Node{
					{ID: "n0", Kind: "action", Name: "A", Geometry: box(0, 0, 160, 160), Children: []*Node{
						{ID: "n1", Kind: "action", Name: "a", Geometry: box(30, 30, 40, 36)},
					}},
					{ID: "n2", Kind: "action", Name: "B", Geometry: box(400, 0, 160, 160), Children: []*Node{
						{ID: "n3", Kind: "action", Name: "b", Geometry: box(430, 30, 40, 36)},
					}},
					{ID: "n4", Kind: "action", Name: "C", Geometry: box(50, 210, 60, 60)},
				},
				Edges: []Edge{
					{From: "n0", To: "n4", Kind: EdgeSuccession},
					{From: "n4", To: "n0", Kind: EdgeSuccession},
					{From: "n0", To: "n2", Kind: EdgeSuccession},
					{From: "n2", To: "n0", Kind: EdgeSuccession},
					{From: "n0", To: "n1", Kind: EdgeSuccession},
					{From: "n1", To: "n0", Kind: EdgeSuccession},
				},
				Notes: []Note{{Anchor: "n0", Text: "Note", X: 50, Y: -110, Width: 60, Height: 60, HasSize: true}},
			}
			if !positioned {
				for _, root := range rendering.Roots {
					root.Geometry = nil
					for _, child := range root.Children {
						child.Geometry = nil
					}
				}
			}
			dot, err := rendering.DOTWith(pilotNotation)
			if err != nil {
				t.Fatal(err)
			}
			checkDOTSyntax(t, dot)
			want := []string{
				`"n0" -> "n1" [style=dashed, arrowhead=vee];`,
				`"n1" -> "n0" [style=dashed, arrowhead=vee];`,
			}
			if positioned {
				for _, attr := range []string{"ltail=", "lhead=", "compound="} {
					if strings.Contains(dot, attr) {
						t.Errorf("unexpected %s in positioned DOT:\n%s", attr, dot)
					}
				}
				want = append(want,
					`layout=neato`,
					`"edge-border:0" [shape=point, style=invis, width=0, height=0, label="", pos="80,-160!", pin=true];`,
					`"edge-border:1" [shape=point, style=invis, width=0, height=0, label="", pos="160,-80!", pin=true];`,
					`"edge-border:2" [shape=point, style=invis, width=0, height=0, label="", pos="400,-80!", pin=true];`,
					`"edge-border:3" [shape=point, style=invis, width=0, height=0, label="", pos="80,-0!", pin=true];`,
					`"edge-border:0" -> "n4" [style=dashed, arrowhead=vee];`,
					`"n4" -> "edge-border:0" [style=dashed, arrowhead=vee];`,
					`"edge-border:1" -> "edge-border:2" [style=dashed, arrowhead=vee];`,
					`"edge-border:2" -> "edge-border:1" [style=dashed, arrowhead=vee];`,
					`"note:0" -> "edge-border:3" [style=dashed, arrowhead=none];`,
				)
			} else {
				want = append(want,
					`compound=true`,
					`"n0" -> "n4" [style=dashed, arrowhead=vee, ltail="cluster_n0"];`,
					`"n4" -> "n0" [style=dashed, arrowhead=vee, lhead="cluster_n0"];`,
					`"n0" -> "n2" [style=dashed, arrowhead=vee, ltail="cluster_n0", lhead="cluster_n2"];`,
					`"n2" -> "n0" [style=dashed, arrowhead=vee, ltail="cluster_n2", lhead="cluster_n0"];`,
					`"note:0" -> "n0" [style=dashed, arrowhead=none, lhead="cluster_n0"];`,
				)
			}
			for _, line := range want {
				if !strings.Contains(dot, line) {
					t.Errorf("missing %s in DOT:\n%s", line, dot)
				}
			}
		})
	}
}

func TestDOTOrthogonalClusterEdgeEndsKeepClear(t *testing.T) {
	rendering := &Rendering{
		Kind: KindAction,
		Roots: []*Node{
			{ID: "n0", Kind: "action", Name: "A", Geometry: &Geometry{Width: 100, Height: 100, HasSize: true}, Children: []*Node{
				{ID: "n1", Kind: "action", Name: "a", Geometry: &Geometry{X: 10, Y: 10, Width: 30, Height: 30, HasSize: true}},
			}},
			{ID: "n2", Kind: "action", Name: "B", Geometry: &Geometry{X: 220, Y: 30, Width: 60, Height: 40, HasSize: true}},
			{ID: "n3", Kind: "action", Name: "C", Geometry: &Geometry{X: 420, Y: 34, Width: 60, Height: 40, HasSize: true}},
		},
		Edges: []Edge{
			{From: "n0", To: "n2", Kind: EdgeSuccession},
			{From: "n0", To: "n3", Kind: EdgeSuccession},
		},
	}
	options := pilotNotation
	options.Lines = LinesOrtho
	dot, err := rendering.DOTWith(options)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"edge-border:0" [shape=point, style=invis, width=0, height=0, label="", pos="100,-50!", pin=true];`,
		`"edge-border:1" [shape=point, style=invis, width=0, height=0, label="", pos="100,-54!", pin=true];`,
		`"edge-border:0" -> "n2" [style=dashed, arrowhead=vee];`,
		`"edge-border:1" -> "n3" [style=dashed, arrowhead=vee];`,
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("missing %s in orthogonal DOT:\n%s", want, dot)
		}
	}
}

func TestDOTTouchingContainersDoNotDrawSelfLoop(t *testing.T) {
	rendering := &Rendering{
		Kind: KindAction,
		Roots: []*Node{
			{ID: "n0", Kind: "action", Name: "A", Geometry: &Geometry{Width: 100, Height: 100, HasSize: true}, Children: []*Node{
				{ID: "n1", Kind: "action", Name: "a", Geometry: &Geometry{X: 10, Y: 10, Width: 30, Height: 30, HasSize: true}},
			}},
			{ID: "n2", Kind: "action", Name: "B", Geometry: &Geometry{X: 100, Width: 100, Height: 100, HasSize: true}, Children: []*Node{
				{ID: "n3", Kind: "action", Name: "b", Geometry: &Geometry{X: 110, Y: 10, Width: 30, Height: 30, HasSize: true}},
			}},
		},
		Edges: []Edge{{From: "n0", To: "n2", Kind: EdgeSuccession}},
	}
	for _, lines := range []Lines{LinesSplines, LinesOrtho} {
		options := pilotNotation
		options.Lines = lines
		source, err := rendering.DOTWith(options)
		if err != nil {
			t.Fatal(err)
		}
		checkDOTSyntax(t, source)
		if !strings.Contains(source, `"n0" -> "n2" [style=dashed, arrowhead=vee];`) {
			t.Errorf("touching containers did not use distinct anchors:\n%s", source)
		}
		if lines == LinesOrtho {
			checkAnchorsClear(t, "touching containers", source)
			if dot, err := locateHostDot(t); err == nil {
				drawWithGraphviz(t, dot, "touching-containers", "-n", source)
			}
		}
	}
}

func TestDOTOrthogonalBlockedContainerBorder(t *testing.T) {
	for _, tc := range []struct {
		name string
		all  bool
		want string
	}{
		{name: "facing side", want: `"edge-border:0" -> "n2"`},
		{name: "every side", all: true, want: `"n0" -> "n2"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action := func(id string, x, y, w, h float64) *Node {
				return &Node{ID: id, Kind: "action", Name: id, Geometry: &Geometry{X: x, Y: y, Width: w, Height: h, HasSize: true}}
			}
			container := action("n0", 0, 0, 100, 100)
			container.Children = []*Node{action("n1", 10, 10, 30, 30)}
			roots := []*Node{container, action("n2", 180, 30, 60, 40), action("n3", 98, -20, 30, 140)}
			if tc.all {
				roots = append(roots, action("n4", -28, -20, 30, 140),
					action("n5", 5, -28, 90, 30), action("n6", 5, 98, 90, 30))
			}
			rendering := &Rendering{Kind: KindAction, Roots: roots, Edges: []Edge{{From: "n0", To: "n2", Kind: EdgeSuccession}}}
			options := fullNotation
			options.Lines = LinesOrtho
			source, err := rendering.DOTWith(options)
			if err != nil {
				t.Fatal(err)
			}
			checkDOTSyntax(t, source)
			if !strings.Contains(source, tc.want) || tc.all && strings.Contains(source, "edge-border:") {
				t.Fatalf("wrong edge for blocked border:\n%s", source)
			}
			checkAnchorsClear(t, tc.name, source)
			if dot, err := locateHostDot(t); err == nil {
				drawWithGraphviz(t, dot, "blocked-border", "-n", source)
			}
		})
	}
}
