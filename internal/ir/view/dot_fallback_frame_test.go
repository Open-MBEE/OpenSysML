package view

import (
	"math"
	"regexp"
	"strconv"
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
	dot, err := r.DOTWith(Options{Style: StylePilot, Lines: LinesOrtho, Show: AllShown()})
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

func TestDOTOrthoClampedFallbackClearsOwnRoute(t *testing.T) {
	label := "accept Signal [temperature > " + strings.Repeat("700", 10) + "]"
	const canvasHeight, routeY = 120, 43
	geometry := func(x, y, width, height float64) *Geometry {
		return &Geometry{X: x, Y: y, Width: width, Height: height, HasSize: true}
	}
	r := &Rendering{
		Kind:   KindState,
		Canvas: &Canvas{Width: 240, Height: canvasHeight, HasSize: true},
		Roots: []*Node{{ID: "operating", Name: "Operating", Kind: "state", Geometry: geometry(5, 35, 230, 80),
			Children: []*Node{
				{ID: "idle", Name: "Idle", Kind: "state", Geometry: geometry(10, routeY, 50, 3)},
				{ID: "active", Name: "Active", Kind: "state", Geometry: geometry(180, routeY, 50, 3)},
			},
		}},
		Edges: []Edge{{From: "idle", To: "active", Kind: EdgeTransition, Label: label, Route: []Point{{60, routeY}, {180, routeY}}}},
	}
	dot, err := r.DOTWith(Options{Style: StylePilot, Lines: LinesOrtho, Show: AllShown()})
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(dot, "\n") {
		if !strings.Contains(line, "label="+dotQuote(label)) {
			continue
		}
		lp := regexp.MustCompile(`[, ]lp="([^"]+)"`).FindStringSubmatch(line)
		if lp == nil {
			t.Fatalf("guard has no explicit position: %s", line)
		}
		_, height := dotTextExtent([]string{label}, dotEdgeFontPts)
		_, ordinate, _ := strings.Cut(lp[1], ",")
		y, err := strconv.ParseFloat(ordinate, 64)
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("guard y=%g; route y=%g", y, float64(canvasHeight-routeY))
		if math.Abs(y-(canvasHeight-routeY)) <= height/2 {
			t.Errorf("guard at y=%g crosses its route at y=%g: %s", y, float64(canvasHeight-routeY), line)
		}
		return
	}
	t.Fatalf("missing guard %q", label)
}

func TestDOTOrthoClampedFallbackDoesNotHideBehindObstacle(t *testing.T) {
	const label = "accept Signal [temperature > 0]"
	const routeX = 368
	geometry := func(x, y, width, height float64) *Geometry {
		return &Geometry{X: x, Y: y, Width: width, Height: height, HasSize: true}
	}
	r := &Rendering{
		View: "stateView", Kind: KindState,
		Canvas: &Canvas{Width: 500, Height: 240, HasSize: true},
		Roots: []*Node{
			{ID: "sub", Name: "sub", Kind: "state", Geometry: geometry(20, 20, 360, 200), Children: []*Node{
				{ID: "a", Name: "a", Kind: "state", Geometry: geometry(350, 30, 27, 30)},
				{ID: "b", Name: "b", Kind: "state", Geometry: geometry(350, 180, 27, 30)},
				{ID: "blocker", Name: "blocker", Kind: "state", Geometry: geometry(20, 60, 337, 120)},
			}},
		},
		Edges: []Edge{{From: "a", To: "b", Kind: EdgeTransition, Label: label, Route: []Point{{routeX, 60}, {routeX, 180}}}},
	}
	dot, err := r.DOTWith(Options{Style: StylePilot, Lines: LinesOrtho, Show: AllShown()})
	if err != nil {
		t.Fatal(err)
	}
	for line := range strings.SplitSeq(dot, "\n") {
		if !strings.Contains(line, "label="+dotQuote(label)) {
			continue
		}
		lp := regexp.MustCompile(`[, ]lp="([^"]+)"`).FindStringSubmatch(line)
		if lp == nil {
			t.Fatalf("guard has no explicit position: %s", line)
		}
		abscissa, _, _ := strings.Cut(lp[1], ",")
		x, err := strconv.ParseFloat(abscissa, 64)
		if err != nil {
			t.Fatal(err)
		}
		width, _ := dotTextExtent([]string{label}, dotEdgeFontPts)
		if x-width/2 <= routeX {
			t.Errorf("guard at lp=%s is not clear of the transition and its left-side obstacle: %s", lp[1], line)
		}
		return
	}
	t.Fatalf("missing guard %q", label)
}
