package view

import (
	"strings"
	"testing"
)

func TestDOTOrthoOversizedFallbackKeepsSizedFrame(t *testing.T) {
	label := strings.Repeat("W", 40)
	r := &Rendering{
		Kind:   KindInterconnection,
		Canvas: &Canvas{Width: 240, Height: 120, HasSize: true},
		Frame:  &Frame{},
		Roots: []*Node{
			{ID: "left", Name: "left", Kind: "part", Geometry: &Geometry{X: 10, Y: 40, Width: 50, Height: 40, HasSize: true}},
			{ID: "right", Name: "right", Kind: "part", Geometry: &Geometry{X: 180, Y: 40, Width: 50, Height: 40, HasSize: true}},
		},
		Edges: []Edge{{From: "left", To: "right", Kind: EdgeConnection, Label: label, Route: []Point{{60, 60}, {180, 60}}}},
	}
	dot, err := r.DOTWith(Options{Lines: LinesOrtho, Show: AllShown()})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(dot, "label="+dotQuote(label)) || !strings.Contains(dot, "lp=") {
		t.Fatal("oversized edge label is not positioned")
	}
	_, frame, ok := strings.Cut(dot, "  subgraph \"cluster_frame\" {\n")
	frame, _, _ = strings.Cut(frame, "\n  }")
	const want = `bb="0,0,240,120";`
	if !ok || !strings.Contains(frame, want) {
		t.Fatalf("expected sized frame %s, got:\n%s", want, frame)
	}
}
