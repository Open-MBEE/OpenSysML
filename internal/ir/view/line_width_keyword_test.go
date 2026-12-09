package view

import (
	"reflect"
	"strings"
	"testing"
)

const styledBoxes = `package Plant {
	private import Views::*;
	private import DiagramLayout::*;
	part def Pump { @Style { line = "#336699"; lineWidth = 2.5; } }
	part def Tank;
	part def Site {
		part pump : Pump;
		part tank : Tank;
		connection feed connect pump to tank { @Style { lineWidth = 5; } }
	}
	view bare {
		expose Plant::Pump;
		expose Plant::Tank;
		metadata Layout about Pump { showKeyword = false; }
		render asTreeDiagram;
	}
	view wired {
		expose Plant::Site::*;
		render asInterconnectionDiagram;
	}
}
`

// A Style's lineWidth reaches the node and the edge it annotates.
func TestLineWidthReachesTheRendering(t *testing.T) {
	rendering := renderSource(t, "Plant::bare", styledBoxes)
	if pump, want := findNode(t, rendering.Roots, "Plant::Pump"), (&Style{Line: "#336699", LineWidth: 2.5}); !reflect.DeepEqual(pump.Style, want) {
		t.Errorf("Pump style = %+v, want %+v", pump.Style, want)
	}
	wired := renderSource(t, "Plant::wired", styledBoxes)
	if len(wired.Edges) != 1 || !reflect.DeepEqual(wired.Edges[0].Style, &Style{LineWidth: 5}) {
		t.Errorf("edges = %+v, want one of line width 5", wired.Edges)
	}
	if clone := wired.Clone(); !reflect.DeepEqual(clone.Edges[0].Style, wired.Edges[0].Style) {
		t.Errorf("the clone's edge style = %+v", clone.Edges[0].Style)
	}
}

// Each form that draws a Style writes the line width in its own terms, over
// the width the notation gives the node or edge.
func TestLineWidthIsWrittenByEveryStyledForm(t *testing.T) {
	style := &Style{Line: "#336699", LineWidth: 2.5}
	if got, want := dotStyleAttributes(style, false), []string{`color="#336699"`, "penwidth=2.5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("dot attributes = %q, want %q", got, want)
	}
	if got, want := dotStyleAttributes(style, true), []string{"penwidth=2.5"}; !reflect.DeepEqual(got, want) {
		t.Errorf("dot attributes over a palette = %q, want %q", got, want)
	}
	if got, want := mermaidStyleCSS(style), "stroke:#336699,stroke-width:2.5px"; got != want {
		t.Errorf("mermaid CSS = %q, want %q", got, want)
	}
	if got, want := drawioStyleOf(style, ""), "strokeColor=#336699;strokeWidth=2.5;"; got != want {
		t.Errorf("draw.io style = %q, want %q", got, want)
	}
	if got, want := d2Colors(style, true), []string{`stroke: "#336699"`, "stroke-width: 3"}; !reflect.DeepEqual(got, want) {
		t.Errorf("D2 attributes = %q, want %q", got, want)
	}
	if got, want := d2Colors(&Style{LineWidth: 40}, false), []string{"stroke-width: 15"}; !reflect.DeepEqual(got, want) {
		t.Errorf("D2 attributes of a width past its range = %q, want %q", got, want)
	}
	if got, want := d2Colors(&Style{LineWidth: 0.2}, false), []string{"stroke-width: 1"}; !reflect.DeepEqual(got, want) {
		t.Errorf("D2 attributes of a hairline = %q, want %q", got, want)
	}

	wired := renderSource(t, "Plant::wired", styledBoxes)
	dot, err := wired.DOT()
	if err != nil {
		t.Fatalf("DOT: %v", err)
	}
	if !strings.Contains(dot, "penwidth=5") || strings.Contains(dot, "penwidth=3") {
		t.Errorf("the connection keeps the notation's pen beside the stated one:\n%s", dot)
	}
	mermaid := wired.Mermaid()
	if !strings.Contains(mermaid, "linkStyle 0 stroke-width:5px\n") {
		t.Errorf("the Mermaid connection is not 5px wide alone:\n%s", mermaid)
	}
	drawio, err := wired.Write(FormDrawio)
	if err != nil {
		t.Fatalf("draw.io: %v", err)
	}
	if !strings.Contains(drawio, "endArrow=none;strokeWidth=5;") || strings.Contains(drawio, "strokeWidth=3") {
		t.Errorf("the draw.io connection keeps the notation's width:\n%s", drawio)
	}
	d2, err := wired.D2()
	if err != nil {
		t.Fatalf("D2: %v", err)
	}
	if !strings.Contains(d2, "{ class: connection; style: { stroke-width: 5 } }") {
		t.Errorf("the D2 connection is not 5 wide:\n%s", d2)
	}
	checkD2Syntax(t, d2)
}

// The forms that draw no line width say so rather than drop it.
func TestLineWidthIsNoticedWhereItIsNotDrawn(t *testing.T) {
	rendering := renderSource(t, "Plant::bare", styledBoxes)
	plantuml, err := rendering.Write(FormPlantUML)
	if err != nil {
		t.Fatalf("PlantUML: %v", err)
	}
	if !strings.Contains(plantuml, "1 styled node(s) and 0 styled edge(s); a node's font and line width and an edge's Style are not drawn") {
		t.Errorf("PlantUML does not notice the line width:\n%s", plantuml)
	}
	if text := rendering.Text(); !strings.Contains(text, "colours, line widths and fonts are not written") {
		t.Errorf("the text form does not notice the line width:\n%s", text)
	}
	sequence := &Rendering{Kind: KindSequence, Roots: []*Node{
		{ID: "a", Kind: "part", Name: "a", Style: &Style{LineWidth: 2}}, {ID: "b", Kind: "part", Name: "b"},
	}, Edges: []Edge{{From: "a", To: "b", Kind: EdgeMessage, Style: &Style{LineWidth: 3}}}}
	if source := sequence.Mermaid(); !strings.Contains(source, "2 style field(s) not represented") {
		t.Errorf("the sequence diagram does not notice the two line widths:\n%s", source)
	}
}

// showKeyword = false leaves a node's name to head its box in every form,
// and only on the node the Layout is about.
func TestShowKeywordFalseHidesTheKeywordLine(t *testing.T) {
	rendering := renderSource(t, "Plant::bare", styledBoxes)
	pump, tank := findNode(t, rendering.Roots, "Plant::Pump"), findNode(t, rendering.Roots, "Plant::Tank")
	if pump.Geometry == nil || !pump.Geometry.Hidden.Keyword || !pump.Geometry.Unplaced {
		t.Fatalf("Pump geometry = %+v, want an unplaced one hiding the keyword", pump.Geometry)
	}
	if tank.Geometry != nil {
		t.Errorf("Tank geometry = %+v, want none", tank.Geometry)
	}
	for _, form := range []Form{FormDot, FormMermaid, FormPlantUML, FormD2, FormDrawio} {
		out, err := rendering.Write(form)
		if err != nil {
			t.Fatalf("%s: %v", form, err)
		}
		if got := strings.Count(out, "«part def»"); got != 1 {
			t.Errorf("%s names the kind %d time(s), want once, on Tank:\n%s", form, got, out)
		}
	}
	if text := rendering.Text(); !strings.Contains(text, "part def Pump keyword hidden\n") {
		t.Errorf("the text form does not say Pump's keyword is hidden:\n%s", text)
	}
}

// A draw.io strokeWidth that is no positive finite number states no width.
func TestDrawioLineWidthReadsOnlyAPositiveFiniteNumber(t *testing.T) {
	for value, want := range map[string]float64{"2.5": 2.5, "0": 0, "-2": 0, "NaN": 0, "Inf": 0, "wide": 0, "": 0} {
		if got := drawioLineWidth(value); got != want {
			t.Errorf("drawioLineWidth(%q) = %v, want %v", value, got, want)
		}
	}
}

// A wide line is written in plain digits, which CSS reads; an exponent it does not.
func TestMermaidStrokeWidthIsWrittenWithoutAnExponent(t *testing.T) {
	if got, want := mermaidStrokeWidth(2500000), "stroke-width:2500000px"; got != want {
		t.Errorf("mermaidStrokeWidth = %q, want %q", got, want)
	}
}

// A palette colours a D2 node and its Style still sets the outline's width, as
// the DOT form does.
func TestD2KeepsALineWidthOverAPaletteFill(t *testing.T) {
	bare := renderSource(t, "Plant::bare", styledBoxes)
	d2, err := bare.D2With(Options{Palette: PaletteOkabeIto})
	if err != nil {
		t.Fatalf("D2: %v", err)
	}
	if got := strings.Count(d2, "stroke-width: 3"); got != 1 {
		t.Errorf("the palette-filled D2 states the Pump's line width %d times, want once:\n%s", got, d2)
	}
	fills := familyFills{palette: PaletteOkabeIto}
	fills.collect(bare.Roots[0])
	if want := "fill: " + d2Color(fills.fill(bare.Roots[0])); !strings.Contains(d2, want) {
		t.Errorf("the D2 lacks the palette fill %q:\n%s", want, d2)
	}
}
