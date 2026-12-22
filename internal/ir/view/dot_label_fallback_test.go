package view

import (
	"strings"
	"testing"
)

func TestDOTOrthoFallsBackForUnplaceableLabels(t *testing.T) {
	widePin := strings.Repeat("W", 40)
	wideEdge := strings.Repeat("M", 40)
	r := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 240, Height: 120, HasSize: true},
		Roots: []*Node{
			{
				ID: "left", Name: "left", Kind: "part",
				Geometry: &Geometry{X: 10, Y: 40, Width: 50, Height: 40, HasSize: true},
				Ports:    []Port{{ID: "left.0", Name: widePin, Direction: PortIn, Exposed: true}},
			},
			{ID: "right", Name: "right", Kind: "part", Geometry: &Geometry{X: 180, Y: 40, Width: 50, Height: 40, HasSize: true}},
		},
		Edges: []Edge{{
			From: "left", To: "right", Kind: EdgeConnection, Label: wideEdge,
			FromLabel: "from", ToLabel: "to", Route: []Point{{60, 60}, {180, 60}},
		}},
	}
	dot, err := r.DOTWith(Options{Lines: LinesOrtho, Show: AllShown()})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"xlabel=" + dotQuote(widePin), "xlabel=" + dotQuote(wideEdge), "tail_lp=", "head_lp="} {
		if !strings.Contains(dot, want) {
			t.Errorf("missing %s:\n%s", want, dot)
		}
	}
	if strings.Contains(dot, ", lp=") {
		t.Errorf("unplaceable middle label was given an explicit position:\n%s", dot)
	}
}
