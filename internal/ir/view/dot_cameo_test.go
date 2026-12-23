package view

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The drawing styles and their typed error for an unknown name.
func TestDrawingStyles(t *testing.T) {
	if got := DrawingStyleNames(); got != "blueprint, editorial, pilot, cameo" {
		t.Errorf("DrawingStyleNames() = %q", got)
	}
	for _, name := range []string{"", "blueprint", "editorial", "pilot", "cameo"} {
		want := DrawingStyle(name)
		if name == "" {
			want = StylePilot
		}
		if got, ok := ParseDrawingStyle(name); !ok || got != want {
			t.Errorf("ParseDrawingStyle(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	if got, ok := ParseDrawingStyle("Cameo"); ok || got != "" {
		t.Errorf("ParseDrawingStyle(\"Cameo\") = %q, %v; want none", got, ok)
	}
	_, err := render(t, "state.sysml", "MachineViews::vehicleStates").DOTWith(Options{Style: "magicdraw"})
	var unknown *UnknownDrawingStyleError
	if !errors.As(err, &unknown) || unknown.Name != "magicdraw" || !errors.Is(err, ErrUnknownDrawingStyle) {
		t.Fatalf("DOTWith(magicdraw) error = %v; want an UnknownDrawingStyleError", err)
	}
	if want := `unknown drawing style "magicdraw"; the styles are blueprint, editorial, pilot, cameo`; err.Error() != want {
		t.Errorf("error = %q, want %q", err, want)
	}
	for _, form := range Forms() {
		if got := form.TakesStyle(); got != (form == FormDot || form == FormMermaid) {
			t.Errorf("%s.TakesStyle() = %v", form, got)
		}
	}
}

func TestDOTDefaultIsBlueprintAndPilotIsOptIn(t *testing.T) {
	for _, tc := range []struct{ file, view string }{
		{"tree.sysml", "VehicleViews::vehicleView"},
		{"interconnection.sysml", "PlantViews::loopView"},
		{"state.sysml", "MachineViews::vehicleStates"},
		{"action.sysml", "FlowViews::driveView"},
		{"layout.sysml", "PlantViews::placedView"},
		{"case.sysml", "CaseExamples::caseDiagram"},
		{"mixed.sysml", "MixedExamples::mixedDiagram"},
	} {
		rendering := render(t, tc.file, tc.view)
		plain, err := rendering.DOT()
		if err != nil {
			t.Fatalf("%s: DOT: %v", tc.view, err)
		}
		blueprint, err := rendering.DOTWith(Options{Style: StyleBlueprint, Palette: PaletteOkabeIto})
		if err != nil || blueprint != plain {
			t.Fatalf("%s: default differs from explicit Blueprint/Okabe–Ito: %v", tc.view, err)
		}
		pilot, err := rendering.DOTWith(Options{Style: StylePilot, Palette: PaletteNone})
		if err != nil {
			t.Fatalf("%s: DOTWith(pilot): %v", tc.view, err)
		}
		pilotImplicit, err := rendering.DOTWith(Options{Style: StylePilot})
		if err != nil || pilot != pilotImplicit {
			t.Errorf("%s: Pilot differs with explicit and implicit no palette: %v", tc.view, err)
		}
		if strings.Contains(plain, cameoFrameColor) || strings.Contains(plain, cameoBlockFill) {
			t.Errorf("%s: the default DOT carries the Cameo look:\n%s", tc.view, plain)
		}
		if tc.file == "interconnection.sysml" {
			want, err := os.ReadFile(filepath.Join("testdata", "interconnection.pilot.dot.golden"))
			if err != nil || pilot != string(want) {
				t.Fatalf("explicit Pilot/none differs from the previous default: %v", err)
			}
		}
	}
}

// The Cameo goldens, one per kind the DOT form draws: each is well-formed DOT,
// framed, in Arial, with Cameo's gradient fills and thin dark borders, and
// keeps the default `dot` engine of an unplaced rendering.
func TestGoldenDOTCameo(t *testing.T) {
	cases := []struct {
		name, file, view, header, fill, frame string
	}{
		{"tree", "tree.sysml", "VehicleViews::vehicleView", "<b>bdd</b> [Block] Vehicle [ vehicleView ]", cameoBlockFill, ""},
		{"interconnection", "interconnection.sysml", "PlantViews::loopView", "<b>ibd</b> [Block] Loop [ loopView ]", cameoBlockFill, ""},
		{"state", "state.sysml", "MachineViews::vehicleStates", "<b>stm</b> [State Machine] VehicleStates [ vehicleStates ]", cameoStateFill, ""},
		{"action", "action.sysml", "FlowViews::driveView", "<b>act</b> [Activity] Drive [ driveView ]", cameoActionFill, ""},
		{"case", "case.sysml", "CaseExamples::caseDiagram", "", cameoBlockFill, "uc"},
		{"mixed", "mixed.sysml", "MixedExamples::mixedDiagram", "", cameoBlockFill, "mixed"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := render(t, tc.file, tc.view)
			dot, err := rendering.WriteWith(FormDot, Options{Style: StyleCameo})
			if err != nil {
				t.Fatalf("write dot: %v", err)
			}
			checkGolden(t, filepath.Join("testdata", tc.name+".cameo.dot.golden"), dot)
			checkDOTSyntax(t, dot)
			for _, want := range []string{
				"// layout: dot\n",
				`subgraph "cluster_frame" {`,
				`node [shape=box, style=filled, fillcolor="` + cameoBlockFill + `", gradientangle=0, color="` + cameoBlockLine + `", fontname="Arial", fontsize=11, fontcolor="` + cameoTextColor + `", penwidth=1];`,
				`edge [color="` + cameoEdgeColor + `", fontname="Arial", fontsize=9, fontcolor="` + cameoTextColor + `", penwidth=1, arrowhead=open];`,
				`fillcolor="` + tc.fill + `"`,
			} {
				if !strings.Contains(dot, want) {
					t.Errorf("cameo DOT lacks %q:\n%s", want, dot)
				}
			}
			if tc.header != "" && !strings.Contains(dot, "label=<"+tc.header+">;") {
				t.Errorf("cameo DOT frame header lacks %q:\n%s", tc.header, dot)
			}
			if tc.frame != "" && !strings.Contains(dot, "label=<b>"+tc.frame+"</b>") {
				if !strings.Contains(dot, "label=<<b>"+tc.frame+"</b>") {
					t.Errorf("cameo DOT frame kind lacks %q:\n%s", tc.frame, dot)
				}
			}
			if strings.Contains(dot, "Helvetica") || strings.Contains(dot, "#181818") {
				t.Errorf("cameo DOT keeps the Pilot look:\n%s", dot)
			}
		})
	}
}

// The root the Cameo frame's header names is not titled again in its cluster,
// but keeps what the header does not show: its type and its detail lines.
func TestDOTCameoFramedRootKeepsTypeAndDetail(t *testing.T) {
	for _, tc := range []struct {
		name string
		root *Node
		want string
	}{
		{"name only", &Node{ID: "n0", Kind: "state def", Name: "M"}, `label="";`},
		{"typed", &Node{ID: "n0", Kind: "state", Name: "m", Type: "Machines::M"}, `label=<: M>;`},
		{"detailed", &Node{ID: "n0", Kind: "state def", Name: "M", Detail: "already shown"}, `label=<already shown>;`},
		{"typed and detailed", &Node{ID: "n0", Kind: "state", Name: "m", Type: "M", Detail: "already shown"},
			`label=<: M<br/>already shown>;`},
	} {
		tc.root.Children = []*Node{{ID: "n1", Kind: "state", Name: "off"}}
		rendering := &Rendering{View: "V", Kind: KindState, Roots: []*Node{tc.root}}
		source, err := rendering.DOTWith(Options{Show: AllShown(), Style: StyleCameo})
		if err != nil {
			t.Fatalf("%s: DOTWith: %v", tc.name, err)
		}
		cluster := source[strings.Index(source, `subgraph "cluster_n0"`):]
		label := strings.TrimSpace(strings.SplitN(cluster, "\n", 3)[1])
		if label != tc.want {
			t.Errorf("%s: root cluster label = %s, want %s", tc.name, label, tc.want)
		}
	}
}

// The Cameo state and action looks: a state's `do` compartment under a rule, a
// composite state as a rounded gradient container, the initial dot, the final
// bullseye, fork and join bars, the decision diamond, and open arrowheads.
func TestDOTCameoPseudonodes(t *testing.T) {
	state, err := render(t, "state.sysml", "MachineViews::vehicleStates").DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	for _, want := range []string{
		`"n5" [shape=circle, fillcolor=black, width=0.2, height=0.2, fixedsize=true, label=""];`,
		`label=<<b>off</b>>];`,
		"style=\"rounded,filled\";\n      fillcolor=\"" + cameoStateFill + "\";",
	} {
		if !strings.Contains(state, want) {
			t.Errorf("cameo state DOT lacks %q:\n%s", want, state)
		}
	}
	action, err := render(t, "action.sysml", "FlowViews::driveView").DOTWith(Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	for _, want := range []string{"shape=doublecircle", "shape=diamond", `fillcolor="` + cameoActionFill + `"`} {
		if !strings.Contains(action, want) {
			t.Errorf("cameo action DOT lacks %q:\n%s", want, action)
		}
	}
}

// A state's compartment names each behaviour, `do / initialize`, by the
// behaviour's own name or else its type's, and by its kind alone when it has
// neither, in both styles; the Cameo compartment sets each behaviour on its
// own line and leaves the initial marker to the dot, in 11pt Arial; the
// Pilot's 14pt Helvetica and keyword line are untouched.
func TestDOTStateBehaviourNames(t *testing.T) {
	rendering := render(t, "state-do.sysml", "InstrumentViews::peas")
	cameo, err := rendering.DOTWith(Options{Show: AllShown(), Style: StyleCameo})
	if err != nil {
		t.Fatalf("cameo DOT: %v", err)
	}
	pilot, err := rendering.DOTWith(pilotNotation)
	if err != nil {
		t.Fatalf("pilot DOT: %v", err)
	}
	// The Pilot look draws the notation's `entry`, `do` and `exit` compartments,
	// each behavior a row as declared.
	for _, want := range []string{
		`<b>Init</b><br/>initial</td></tr><hr/><tr><td><font point-size="10">do</font></td></tr><tr><td align="left">action initialize : InitializePEAS</td></tr>`,
		`<tr><td><font point-size="10">entry</font></td></tr><tr><td align="left">action : Warm</td></tr><hr/><tr><td><font point-size="10">do</font></td></tr><tr><td align="left">action</td></tr><hr/><tr><td><font point-size="10">exit</font></td></tr><tr><td align="left">action cool : Cool</td></tr>`,
		`<tr><td><font point-size="10">do</font></td></tr><tr><td align="left">action</td></tr><hr/><tr><td><font point-size="10">exit</font></td></tr><tr><td align="left">action wrap</td></tr>`,
		`<tr><td><font point-size="10">do</font></td></tr><tr><td align="left">action : InitializePEAS</td></tr>`,
	} {
		if !strings.Contains(pilot, want) {
			t.Errorf("pilot DOT lacks %q:\n%s", want, pilot)
		}
	}
	for _, want := range []string{
		`fontname="Arial", fontsize=11,`,
		`<tr><td><b>Init</b></td></tr><hr/><tr><td align="left">do / initialize</td></tr>`,
		`<hr/><tr><td align="left">entry / Warm<br/>do<br/>exit / cool</td></tr>`,
		`<hr/><tr><td align="left">do<br/>exit / wrap</td></tr>`,
		`<tr><td><b>Booting</b></td></tr><hr/><tr><td align="left">do / InitializePEAS</td></tr>`,
	} {
		if !strings.Contains(cameo, want) {
			t.Errorf("cameo DOT lacks %q:\n%s", want, cameo)
		}
	}
	for _, unwanted := range []string{"Helvetica", "«state»", "fontsize=14"} {
		if strings.Contains(cameo, unwanted) {
			t.Errorf("cameo DOT has %q:\n%s", unwanted, cameo)
		}
	}
	if !strings.Contains(pilot, `fontname="Helvetica", fontsize=14,`) ||
		!strings.Contains(pilot, `<font point-size="10"><i>«state»</i></font><br/><b>Init</b><br/>initial</td>`) {
		t.Errorf("pilot DOT lost its type:\n%s", pilot)
	}
}

// A Style annotation wins over the style's defaults, in Cameo as in Pilot; a
// palette recolours a Cameo drawing the way it does a Pilot one, and the two
// options are independent.
func TestDOTCameoHonoursStylesAndPalettes(t *testing.T) {
	rendering := render(t, "layout.sysml", "PlantViews::placedView")
	cameo, err := rendering.DOTWith(Options{Show: AllShown(), Style: StyleCameo})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, cameo)
	for _, want := range []string{
		"// layout: neato -n2\n",
		`fillcolor="#FFE8BD", color="#333333", fontname="Arial", fontsize=11, pos=`,
		`color="#0000FF", pos="400,730 400,730 450,680 450,680 450,680 500,730 500,730"`,
		`"note:1" [shape=note, fillcolor="` + cameoNoteFill + `", color="` + cameoLineColor + `", margin=0, label=<<font point-size="9">«comment»</font><br/>anchored>, pos="700,745!", pin=true, width=1.3888888888888888, height=0.4166666666666667, fixedsize=true];`,
		`"note:1" -> "n2" [style=dashed, arrowhead=none];`,
	} {
		if !strings.Contains(cameo, want) {
			t.Errorf("cameo DOT lacks %q:\n%s", want, cameo)
		}
	}
	both, err := rendering.DOTWith(Options{Show: AllShown(), Style: StyleCameo, Palette: PaletteOkabeIto})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	checkDOTSyntax(t, both)
	fills := familyFills{palette: PaletteOkabeIto}
	fills.collect(rendering.Roots[0])
	tank := rendering.Roots[0].Children[1]
	if want := `fillcolor="` + fills.fill(tank) + `"`; !strings.Contains(both, want) {
		t.Errorf("cameo DOT under okabe-ito lacks the palette fill %q:\n%s", want, both)
	}
	if !strings.Contains(both, `subgraph "cluster_frame"`) || !strings.Contains(both, `fontname="Arial"`) {
		t.Errorf("a palette undoes the Cameo look:\n%s", both)
	}
	// A Style's colours are the node's own, and stay over a palette's family fill.
	if !strings.Contains(both, `fillcolor="#FFE8BD", color="#333333", label=`) {
		t.Errorf("a palette overrides a Style's fill:\n%s", both)
	}
	puml, err := rendering.PlantUMLWith(Options{Show: AllShown(), Palette: PaletteOkabeIto})
	if err != nil {
		t.Fatalf("PlantUML: %v", err)
	}
	if !strings.Contains(puml, "#FFE8BD;line:333333") {
		t.Errorf("a palette overrides a Style's fill in PlantUML:\n%s", puml)
	}
}

// Notes are drawn in the Pilot style too, and the forms that draw none say so.
func TestNotesAcrossForms(t *testing.T) {
	rendering := render(t, "layout.sysml", "PlantViews::placedView")
	dot, err := rendering.DOTWith(Options{Style: StylePilot})
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	for _, want := range []string{
		`"note:0" [shape=note, label="always", pos="43.5,692!", pin=true, width=0.9305555555555556, height=0.5];`,
		`"note:3" [shape=note, label="free", pos="27,82!", pin=true, width=0.75, height=0.5];`,
		`"note:0" -> "n1" [style=dashed, arrowhead=none];`,
	} {
		if !strings.Contains(dot, want) {
			t.Errorf("DOT lacks %q:\n%s", want, dot)
		}
	}
	notice := "not represented: 4 note(s); the dot form draws notes"
	mermaid, plantuml := rendering.Mermaid(), rendering.Text()
	if !strings.Contains(mermaid, "note0[") || !strings.Contains(mermaid, "]@{ shape: notch-rect }") || strings.Contains(mermaid, "not represented: 4 note(s)") {
		t.Errorf("Mermaid does not draw the notes faithfully:\n%s", mermaid)
	}
	if puml, _ := rendering.PlantUML(); !strings.Contains(puml, "' "+notice) {
		t.Errorf("PlantUML drops the notes silently:\n%s", puml)
	}
	if !strings.Contains(plantuml, "notes:\n  \"always\" on pump at (10, 90)\n  \"anchored\" on tank at (650, 40) size 100×30\n  \"check pressure\" on pump -> tank at (420, 140)\n  \"free\" at (0, 700)\n") {
		t.Errorf("text lacks the notes:\n%s", plantuml)
	}
	mermaid, err = rendering.WriteWith(FormMermaid, Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("mermaid: %v", err)
	}
	if strings.Contains(mermaid, "not represented: style cameo") {
		t.Errorf("Mermaid does not draw Cameo style:\n%s", mermaid)
	}
	puml, err := rendering.WriteWith(FormPlantUML, Options{Style: StyleCameo})
	if err != nil {
		t.Fatalf("plantuml: %v", err)
	}
	if !strings.Contains(puml, "not represented: style cameo; only the DOT and Mermaid forms draw a diagram in a style") {
		t.Errorf("PlantUML does not note the unsupported style:\n%s", puml)
	}
}

// A view exposing nothing but carrying a free note draws the note, in either
// style, rather than the placeholder an empty rendering gets.
func TestDOTNotesOnly(t *testing.T) {
	rendering := &Rendering{View: "Remarks", Kind: KindInterconnection,
		Notes: []Note{{Text: "Draft, not reviewed", X: 20, Y: 30, Width: 120, Height: 40, HasSize: true}}}
	for _, style := range []DrawingStyle{StylePilot, StyleCameo} {
		dot, err := rendering.DOTWith(Options{Style: style})
		if err != nil {
			t.Fatalf("%s: DOTWith: %v", style, err)
		}
		if !strings.Contains(dot, "Draft, not reviewed") || !strings.Contains(dot, "shape=note") {
			t.Errorf("%s: the note is not drawn:\n%s", style, dot)
		}
		if strings.Contains(dot, `"empty"`) {
			t.Errorf("%s: a notes-only view is drawn as empty:\n%s", style, dot)
		}
	}
}

// Markup in the model's own text is drawn as characters: HTML-like labels
// escape it, quoted labels carry it literally, and Graphviz's SVG (checked
// when `dot` is on the PATH) has no element or attribute that could run it.
func TestDOTEscapesMarkup(t *testing.T) {
	markup := `<script>alert(1)</script>`
	rendering := &Rendering{View: markup, Kind: KindState,
		Roots: []*Node{{ID: "s", Kind: "state", Name: markup, Geometry: &Geometry{X: 10, Y: 10, Width: 80, Height: 40, HasSize: true}}},
		Edges: []Edge{{From: "s", To: "s", Label: markup, Kind: EdgeTransition}},
		Notes: []Note{{Text: markup, Anchor: "s", X: 100, Y: 100, Width: 60, Height: 30, HasSize: true}}}
	dot, dotErr := exec.LookPath("dot")
	for _, style := range []DrawingStyle{StylePilot, StyleCameo} {
		source, err := rendering.DOTWith(Options{Style: style})
		if err != nil {
			t.Fatalf("%s: DOTWith: %v", style, err)
		}
		for _, line := range strings.Split(source, "\n") {
			if strings.Contains(line, "label=<") && strings.Contains(line, "<script") {
				t.Errorf("%s: markup reaches an HTML-like label unescaped: %s", style, line)
			}
		}
		if dotErr != nil {
			continue
		}
		cmd := exec.Command(dot, "-Kneato", "-n", "-Tsvg")
		cmd.Stdin = strings.NewReader(source)
		svg, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s: dot: %v", style, err)
		}
		for _, bad := range []string{"<script", "<a ", " href=", " onload="} {
			if strings.Contains(string(svg), bad) {
				t.Errorf("%s: SVG carries %q:\n%s", style, bad, svg)
			}
		}
		if !strings.Contains(string(svg), "&lt;script&gt;") {
			t.Errorf("%s: SVG lost the text:\n%s", style, svg)
		}
	}
}
