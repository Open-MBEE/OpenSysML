package view

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
)

func TestDOTOrthoFallbackGuardStaysInFrames(t *testing.T) {
	graphviz := installedDot(t)
	t.Setenv("OPENSYSML_DOT", graphviz)
	r := render(t, "state.sysml", "MachineViews::vehicleStates")
	for _, direction := range []Direction{DirectionLeftRight, DirectionRightLeft} {
		t.Run(string(direction), func(t *testing.T) {
			dot, err := r.DOTWith(Options{Lines: LinesOrtho, Direction: direction, Show: AllShown()})
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(graphviz, "-Kneato", "-n2", "-Tjson")
			cmd.Stdin = strings.NewReader(dot)
			data, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			var drawing struct {
				Objects []struct{ Name, Label, BB string }
				Edges   []struct {
					Label string
					Draw  []struct {
						Op    string
						Size  float64
						Width float64
						Point [2]float64 `json:"pt"`
					} `json:"_ldraw_"`
				}
			}
			if err := json.Unmarshal(data, &drawing); err != nil {
				t.Fatal(err)
			}
			var boxes []nodeBox
			for _, object := range drawing.Objects {
				if object.Name == "cluster_frame" || object.BB != "" && strings.Contains(object.Label, "<b>operating</b>") {
					boxes = append(boxes, graphvizBox(t, strings.Split(object.BB, ",")))
				}
			}
			if len(boxes) != 2 {
				t.Fatalf("expected the diagram and operating frames, got %v", boxes)
			}
			for _, edge := range drawing.Edges {
				if !strings.Contains(edge.Label, "[temperature > 0]") {
					continue
				}
				var size float64
				for _, op := range edge.Draw {
					switch op.Op {
					case "F":
						size = op.Size
					case "T":
						label := labelBox(Point{X: op.Point[0], Y: op.Point[1] + size/3}, op.Width, dotLineHeight(size))
						for _, box := range boxes {
							if !box.encloses(label) {
								t.Errorf("guard %v escapes frame %v", label, box)
							}
						}
						return
					}
				}
			}
			t.Fatal("guard missing from rendered edge labels")
		})
	}
}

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
	for _, want := range []string{"xlabel=" + dotQuote(widePin), "label=" + dotQuote(wideEdge), ", lp=", "tail_lp=", "head_lp="} {
		if !strings.Contains(dot, want) {
			t.Errorf("missing %s:\n%s", want, dot)
		}
	}
	if strings.Contains(dot, "xlabel="+dotQuote(wideEdge)) {
		t.Errorf("unplaceable edge label was left to Graphviz:\n%s", dot)
	}
}
