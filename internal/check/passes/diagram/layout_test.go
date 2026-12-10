package diagram_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
)

// layoutModel wraps decls in a package importing the DiagramLayout and Views
// libraries, so decls start on line 4.
func layoutModel(decls string) string {
	return "package P {\n\tprivate import DiagramLayout::*;\n\tprivate import Views::*;\n" + decls + "}\n"
}

// layoutDiags analyses a model and returns the DiagramLayout diagnostics only.
func layoutDiags(t *testing.T, src string) []diag.Diagnostic {
	t.Helper()
	var out []diag.Diagnostic
	for _, d := range w8dDiags(t, src) {
		if strings.HasPrefix(d.Code, "diagram-layout-") {
			out = append(out, d)
		}
	}
	return out
}

// wantLayoutDiag checks one diagnostic's severity, code, source, message and line.
func wantLayoutDiag(t *testing.T, src string, d diag.Diagnostic, severity diag.Severity, code string, line int, message ...string) {
	t.Helper()
	if d.Severity != severity || d.Code != code || d.Source != "constraint" {
		t.Fatalf("got severity %v, code %q, source %q; want %v, %q, constraint: %s",
			d.Severity, d.Code, d.Source, severity, code, d.Message)
	}
	if got := w8dLine(src, d.Span); got != line {
		t.Fatalf("diagnostic on line %d, want %d: %s", got, line, d.Message)
	}
	for _, want := range message {
		if !strings.Contains(d.Message, want) {
			t.Fatalf("message %q lacks %q", d.Message, want)
		}
	}
}

func TestDiagramLayoutWellFormedAnnotationsPass(t *testing.T) {
	src := layoutModel(`	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump { @Layout { x = 10; y = 20; } }
		part tank : Tank;
		part valve : Pump { @Layout { collapsed = true; } }
		connection supply connect pump to tank { @Route { points = (100, 20, 150, 60); } }
	}
	state def Machine {
		state off { @Layout { x = 0; y = 0; width = 80; height = 40; collapsed = true; } }
		state on;
		transition off_on first off then on { @Route { points = (40, 40, 80, 80); } }
	}
	view def Diagram;
	view wiring : Diagram {
		render asInterconnectionDiagram;
		expose Loop::*;
		@Canvas { unit = "px"; width = 800; height = 600; }
		metadata Layout about Loop::tank { x = 300; y = 20; }
		metadata Route about Loop::supply { points = (110, 30, 300, 30); }
	}
`)
	for _, d := range w8dDiags(t, src) {
		if d.Severity == diag.SeverityError || strings.HasPrefix(d.Code, "diagram-layout-") {
			t.Fatalf("well-formed annotations drew %v", d)
		}
	}
}

func TestDiagramLayoutOddRoutePointsIsAnError(t *testing.T) {
	src := layoutModel(`	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank {
			@Route { points = (100, 20, 150); }
		}
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-value", 10,
		"connection P::Loop::supply: Route binds 3 values", "x, y pairs")
}

// An unnamed transition is an anonymous member of its state, so the Route in
// its body is checked like a named one's and named by the state it belongs to.
func TestDiagramLayoutOddRoutePointsOnAnUnnamedTransitionIsAnError(t *testing.T) {
	src := layoutModel(`	state def Machine {
		state off;
		state on;
		transition first off then on { @Route { points = (0, 0, 10, 10); } }
		transition first on then off { @Route { points = (0, 0, 10); } }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-value", 8,
		"an unnamed transition of state def P::Machine: Route binds 3 values", "x, y pairs")
}

// An unevaluable binding is the metadata check's report, a mistyped one the type checker's;
// a constant of the right type that is still no geometry (null, an odd pair) is reported here.
func TestDiagramLayoutNonConstantValueIsAnError(t *testing.T) {
	unevaluable := layoutModel(`	part def Pump {
		attribute offset : ScalarValues::Real;
		@Layout { x = offset; y = 20; }
	}
`)
	if got := w8dLines(t, unevaluable, "metadata-value-not-evaluable"); len(got) != 1 || got[0] != 6 {
		t.Fatalf("unevaluable binding reported on lines %v, want [6]", got)
	}
	mistyped := layoutModel(`	part def Tank {
		@Layout { x = 3; y = 20; collapsed = 1; }
	}
	part def Loop {
		part tank : Tank;
		connection supply connect tank to tank {
			@Route { points = (0, 0, "a", 1); }
		}
	}
`)
	typed := w8dDiags(t, mistyped)
	if len(typed) != 2 || typed[0].Source != "type" || typed[1].Source != "type" ||
		!strings.Contains(typed[0].Message, "cannot bind Natural value to a feature typed by Boolean") ||
		!strings.Contains(typed[1].Message, "cannot bind String value to a feature typed by Real") {
		t.Fatalf("mistyped bindings reported as %v, want two type diagnostics", typed)
	}
	src := layoutModel(`	part def Pump {
		@Layout { x = 3; y = (1, 2); }
	}
	part def Tank {
		@Layout { x = null; y = 20; collapsed = null; }
	}
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank {
			@Route { points = (0, 0, null, 1); }
		}
	}
	view def Diagram;
	view diagram : Diagram {
		@Canvas { unit = "px"; width = 640; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 5 {
		t.Fatalf("got %d diagnostics, want 5: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-value", 5,
		"part def P::Pump: y of Layout is not a constant number")
	wantLayoutDiag(t, src, diags[1], diag.SeverityError, "diagram-layout-value", 8,
		"part def P::Tank: x of Layout is not a constant number")
	wantLayoutDiag(t, src, diags[2], diag.SeverityError, "diagram-layout-value", 8,
		"part def P::Tank: collapsed of Layout is not a constant boolean")
	wantLayoutDiag(t, src, diags[3], diag.SeverityError, "diagram-layout-value", 14,
		"connection P::Loop::supply: points of Route is not a constant number")
	wantLayoutDiag(t, src, diags[4], diag.SeverityError, "diagram-layout-value", 19,
		"view P::diagram: Canvas binds one of width and height; an extent needs both")
}

func TestDiagramLayoutCanvasOutsideAViewIsAnError(t *testing.T) {
	src := layoutModel(`	part def Pump {
		@Canvas { unit = "px"; }
	}
	view def Diagram;
	view diagram : Diagram {
		@Canvas { width = 400; height = 300; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-canvas", 5,
		"Canvas annotates part def P::Pump", "no view")
}

// A Canvas about a view sizes it only from inside its body: one stated in the
// enclosing package, or in the body of another view, is an error.
func TestDiagramLayoutCanvasAboutAViewFromOutsideItsBodyIsAnError(t *testing.T) {
	src := layoutModel(`	view def Diagram;
	view diagram : Diagram {
		metadata Canvas about diagram { width = 400; height = 300; }
	}
	metadata Canvas about diagram { width = 800; height = 600; }
	view other : Diagram {
		metadata Canvas about diagram { width = 1200; height = 900; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-canvas", 8,
		"Canvas about view P::diagram is stated outside its body")
	wantLayoutDiag(t, src, diags[1], diag.SeverityError, "diagram-layout-canvas", 10,
		"Canvas about view P::diagram is stated outside its body")
}

// An annotation applying in every view is judged against every rendering kind:
// a tree draws a package, so a Layout on one is placed; nothing draws a
// dependency, and nothing draws a part def as an edge.
func TestDiagramLayoutUnplaceableInlineAnnotationsWarn(t *testing.T) {
	src := layoutModel(`	package Parts {
		@Layout { x = 0; y = 0; }
	}
	part def Pump {
		@Route { points = (0, 0, 10, 10); }
	}
	part def Tank {
		@Layout { x = 1; y = 1; }
	}
	dependency feeds from Pump to Tank;
	metadata Layout about feeds { x = 2; y = 2; }
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 8,
		"Route steers part def P::Pump", "no rendering draws as an edge")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-unplaced", 14,
		"Layout positions dependency P::feeds", "no rendering draws as a node")
}

// A Style colours a node or an edge, a Note is drawn beside a node, beside an
// edge or free in a view; each is judged like a Layout, and two Notes about one
// element are both drawn rather than duplicates.
func TestDiagramLayoutStyleAndNoteAnnotations(t *testing.T) {
	src := layoutModel(`	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump { @Style { fill = "#FFE8BD"; bold = true; } }
		part tank : Tank;
		connection supply connect pump to tank { @Style { line = "#336699"; } }
	}
	dependency feeds from Pump to Tank { @Style { fill = "#FFFFFF"; } }
	view def Diagram;
	view wiring : Diagram {
		render asInterconnectionDiagram;
		expose Loop::*;
		@Note { text = "free note"; x = 0; y = 0; }
		metadata Note about Loop::pump { text = "first"; x = 10; y = 10; }
		metadata Note about Loop::pump { text = "second"; x = 20; y = 20; }
		metadata Note about Loop::supply { text = "on an edge"; x = 30; y = 30; }
		metadata Note about Pump { text = "on nothing drawn"; x = 40; y = 40; }
		metadata Style about Loop::tank { fill = "orange"; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 3 {
		t.Fatalf("got %d diagnostics, want 3: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 11,
		"Style colours dependency P::feeds", "no rendering draws as a node or an edge")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-unplaced", 20,
		"Note annotates part def P::Pump", "does not draw as a node or an edge")
	wantLayoutDiag(t, src, diags[2], diag.SeverityError, "diagram-layout-value", 21,
		`fill of Style is "orange", not a colour written #RRGGBB`)
}

// Several Pictures on one view are all drawn; one on anything but a view draws
// nothing, and one missing its bounds or naming a URL is a value error.
func TestDiagramLayoutPictureAnnotations(t *testing.T) {
	src := layoutModel(`	part def Pump {
		@Picture { location = "images/pump.png"; x = 0; y = 0; width = 10; height = 10; }
	}
	view def Diagram;
	view wiring : Diagram {
		render asInterconnectionDiagram;
		expose Pump;
		@Picture { location = "images/bench.png"; x = 0; y = 0; width = 823; height = 577; }
		@Picture { location = "images/logo.png"; x = 700; y = 20; width = 80; height = 40; above = true; }
		@Picture { location = "images/torn.png"; x = 1; y = 1; }
		@Picture { location = "https://example.org/logo.png"; x = 1; y = 1; width = 80; height = 40; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 3 {
		t.Fatalf("got %d diagnostics, want 3: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-canvas", 5,
		"Picture annotates part def P::Pump, which is no view")
	wantLayoutDiag(t, src, diags[1], diag.SeverityError, "diagram-layout-value", 13,
		"Picture binds no width and height to size the picture to")
	wantLayoutDiag(t, src, diags[2], diag.SeverityError, "diagram-layout-value", 14,
		"location of Picture is a URL, not the path of a file the drawing tools can read")
}

func TestDiagramLayoutViewLocalAnnotationsJudgedByTheViewsRendering(t *testing.T) {
	src := layoutModel(`	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank;
	}
	view def Diagram;
	view wiring : Diagram {
		render asInterconnectionDiagram;
		expose Loop::*;
		metadata Layout about Loop::supply { x = 0; y = 0; }
		metadata Route about Loop::pump { points = (0, 0, 1, 1); }
		metadata Layout about Loop::pump { x = 5; y = 5; }
	}
	view outline : Diagram {
		render asTreeDiagram;
		expose Loop::*;
		metadata Layout about Loop::supply { x = 0; y = 0; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 15,
		"Layout positions connection P::Loop::supply", "interconnection rendering of view P::wiring does not draw as a node")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-unplaced", 16,
		"Route steers part P::Loop::pump", "interconnection rendering of view P::wiring does not draw as an edge")
}

// A view-local annotation is judged by what the view's rendering draws, not by
// what its kind could draw: a part and a connection nested in an exposed part
// are drawn; a part the view does not expose, and a connection declared beside
// the exposed parts rather than in or among them, are not.
func TestDiagramLayoutViewLocalAnnotationsJudgedByWhatTheViewExposes(t *testing.T) {
	src := layoutModel(`	part def Loop {
		part pump {
			part impeller;
			connection shaft connect impeller to impeller;
		}
		part tank;
		connection supply connect pump to tank;
	}
	part def Spare { part valve; }
	view def Diagram;
	view wiring : Diagram {
		render asInterconnectionDiagram;
		expose Loop::pump;
		expose Loop::tank;
		metadata Layout about Loop::pump::impeller { x = 1; y = 1; }
		metadata Route about Loop::pump::shaft { points = (0, 0, 1, 1); }
		metadata Route about Loop::supply { points = (0, 0, 1, 1); }
		metadata Layout about Spare::valve { x = 2; y = 2; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 20,
		"Route steers connection P::Loop::supply", "interconnection rendering of view P::wiring does not draw as an edge")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-unplaced", 21,
		"Layout positions part P::Spare::valve", "interconnection rendering of view P::wiring does not draw as a node")
}

// The states and transitions of an exposed state usage are drawn from its
// definition, so annotations about them are placed.
func TestDiagramLayoutViewLocalAnnotationsFollowInheritedBehavior(t *testing.T) {
	src := layoutModel(`	state def Machine {
		entry; then off;
		state off;
		state on;
		transition off_on first off then on;
	}
	state machine : Machine;
	view def Diagram;
	view lifecycle : Diagram {
		render asStateDiagram;
		expose machine;
		metadata Layout about Machine::off { x = 1; y = 1; }
		metadata Route about Machine::off_on { points = (0, 0, 1, 1); }
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

func TestDiagramLayoutParallelRegionIsDrawn(t *testing.T) {
	src := layoutModel(`	state def Machine {
		entry; then Active;
		state Active parallel {
			state r1 {
				entry; then inside;
				state inside;
			}
		}
	}
	view lifecycle : StandardViewDefinitions::StateTransitionView {
		expose Machine;
		metadata Layout about Machine::Active::r1 { x = 10; y = 20; width = 300; height = 100; }
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

// Every action body inherits one start from the library; a Layout naming it as
// one body's positions that body's start alone, so the checker judges it by
// whether the view draws that body, not by whether it draws any start.
func TestDiagramLayoutInheritedMemberJudgedByItsOwner(t *testing.T) {
	src := layoutModel(`	action def Acquire {
		first start then measure;
		action measure;
	}
	action def Track {
		first start then follow;
		action follow;
	}
	view flow : StandardViewDefinitions::ActionFlowView {
		expose Track;
		metadata Layout about Track::start { x = 1; y = 1; }
		metadata Layout about Acquire::start { x = 2; y = 2; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 15,
		"Layout positions", "start", "action rendering of view P::flow does not draw as a node")
}

// One action node inherited by several bodies is drawn once per body, so a
// Layout naming it as each drawn body's is no duplicate of another's, one
// naming it as the declaring body's is placed by any body drawing it, and one
// naming it as an undrawn body's is unplaced.
func TestDiagramLayoutInheritedNodesJudgedPerBody(t *testing.T) {
	src := layoutModel(`	action def Base { action s; first start then s; }
	action def A :> Base { action a; first s then a; }
	action def B :> Base { action b; first s then b; }
	action def C :> Base { action c; first s then c; }
	view flow : StandardViewDefinitions::ActionFlowView {
		expose A; expose B;
		metadata Layout about A::s { x = 10; y = 10; }
		metadata Layout about B::s { x = 20; y = 20; }
		metadata Layout about Base::s { x = 1; y = 1; }
		metadata Layout about C::s { x = 30; y = 30; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 13,
		"Layout positions", "P::Base::s", "action rendering of view P::flow does not draw as a node")
}

// A start no succession leaves still exists in the body, so a view's Layout
// about it places it: the renderer draws it as that body's initial node. One
// naming the start of a body the view does not draw stays unplaced.
func TestDiagramLayoutUnconnectedStartIsDrawn(t *testing.T) {
	src := layoutModel(`	action def A { action a; }
	action def B { action b; }
	view flow : StandardViewDefinitions::ActionFlowView {
		expose A;
		metadata Layout about A::start { x = 1; y = 1; }
		metadata Layout about B::start { x = 2; y = 2; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 9,
		"Layout positions", "start", "action rendering of view P::flow does not draw as a node")
}

// A body declaring `action start` of its own draws it, so a view's Layout
// about it is placed by that node like any declared member's.
func TestDiagramLayoutDeclaredStartIsDrawn(t *testing.T) {
	src := layoutModel(`	action def D { action start; action d; first start then d; }
	view flow : StandardViewDefinitions::ActionFlowView {
		expose D;
		metadata Layout about D::start { x = 1; y = 1; }
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

func TestDiagramLayoutDuplicateViewLocalAnnotationWarnsOnTheSecond(t *testing.T) {
	src := layoutModel(`	part def Pump;
	part def Loop {
		part pump : Pump;
	}
	view def Diagram;
	view a : Diagram {
		render asInterconnectionDiagram;
		expose Loop::*;
		metadata Layout about Loop::pump { x = 1; y = 1; }
		metadata Layout about Loop::pump { x = 2; y = 2; }
	}
	view b : Diagram {
		render asInterconnectionDiagram;
		expose Loop::*;
		metadata Layout about Loop::pump { x = 3; y = 3; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-duplicate", 13,
		"Layout about part P::Loop::pump is already stated in view P::a", "first stated applies")
}

func TestDiagramLayoutReportsOnlyTheStatingDocument(t *testing.T) {
	srcA := `package PA {
	private import DiagramLayout::*;
	part def Pump;
	part def Loop {
		part pump : Pump;
	}
}
`
	srcB := `package PB {
	private import DiagramLayout::*;
	private import Views::*;
	view def Diagram;
	view a : Diagram {
		render asInterconnectionDiagram;
		expose PA::Loop::*;
		metadata Route about PA::Loop::pump { points = (0, 0, 1); }
	}
}
`
	diagsA, diagsB := identityDiagsAcross(t, srcA, srcB)
	if n := len(only(diagsA, "diagram-layout-value")) + len(only(diagsA, "diagram-layout-unplaced")); n != 0 {
		t.Fatalf("document A states no annotation yet drew %d diagnostics: %v", n, diagsA)
	}
	if got := len(only(diagsB, "diagram-layout-value")); got != 1 {
		t.Fatalf("got %d value diagnostics in document B, want 1: %v", got, diagsB)
	}
	if got := len(only(diagsB, "diagram-layout-unplaced")); got != 1 {
		t.Fatalf("got %d placement diagnostics in document B, want 1: %v", got, diagsB)
	}
}

// A view's depth bound to anything but a non-negative integer literal is an
// error naming the attribute, at the value; a well-formed one is silent.
func TestViewDepthValueMustBeANonNegativeIntegerLiteral(t *testing.T) {
	src := layoutModel(`	part def Pump;
	view bounded { expose Pump; attribute depth = 2; render asTreeDiagram; }
	view negative { expose Pump; attribute depth = -1; render asTreeDiagram; }
	view real { expose Pump; attribute depth = 2.5; render asTreeDiagram; }
`)
	var got []diag.Diagnostic
	for _, d := range w8dDiags(t, src) {
		if d.Code == "view-depth-value" {
			got = append(got, d)
		}
	}
	if len(got) != 2 {
		t.Fatalf("got %d view-depth-value diagnostics, want one each for negative and real: %v", len(got), got)
	}
	wantLayoutDiag(t, src, got[0], diag.SeverityError, "view-depth-value", 6, "view P::negative", "depth")
	wantLayoutDiag(t, src, got[1], diag.SeverityError, "view-depth-value", 7, "view P::real", "depth")
}

// A Layout naming a role as an inheriting case's places the node of a case specializing
// that one, so it is placed where only such a case is drawn, not where only others are.
func TestDiagramLayoutInheritedRoleJudgedThroughTheCasesGenerals(t *testing.T) {
	src := layoutModel(`	use case def Base { subject s; actor driver; }
	use case def Trip :> Base;
	use case def Commute :> Base;
	use case def Leaf :> Trip;
	view leaf : OpenSysMLRenderings::CaseView {
		expose Leaf;
		metadata Layout about Trip::driver { x = 10; y = 10; }
	}
	view others : OpenSysMLRenderings::CaseView {
		expose Base; expose Commute;
		metadata Layout about Trip::driver { x = 10; y = 10; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-unplaced", 14,
		"Layout positions", "P::Base::driver", "case rendering of view P::others does not draw as a node")
}

// A Route naming a role as an inheriting case's steers that case's edge beside the declaring
// case's, so the two are no duplicate; it steers nothing where no such case is drawn.
func TestDiagramRouteOfAnInheritedRoleJudgedPerCase(t *testing.T) {
	src := layoutModel(`	use case def Base { subject s; actor driver; }
	use case def Trip :> Base;
	use case def Commute :> Base;
	view trips : OpenSysMLRenderings::CaseView {
		expose Base; expose Trip;
		metadata Route about Base::driver { points = (1, 1, 2, 2); }
		metadata Route about Trip::driver { points = (3, 3, 4, 4); }
		metadata Route about Trip::driver { points = (5, 5, 6, 6); }
	}
	view others : OpenSysMLRenderings::CaseView {
		expose Base; expose Commute;
		metadata Route about Trip::driver { points = (3, 3, 4, 4); }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-duplicate", 11, "Route about", "P::Base::driver", "already stated")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-unplaced", 15,
		"Route steers", "P::Base::driver", "case rendering of view P::others does not draw as an edge")
}

// A Style naming a role as an inheriting case's colours that case's node and edge beside
// the declaring case's, so the two are no duplicate; a second naming it as the same case's is.
func TestDiagramStyleOfAnInheritedRoleJudgedPerCase(t *testing.T) {
	src := layoutModel(`	use case def Base { subject s; actor driver; }
	use case def Trip :> Base;
	view trips : OpenSysMLRenderings::CaseView {
		expose Base; expose Trip;
		metadata Style about Base::driver { line = "#111111"; }
		metadata Style about Trip::driver { line = "#222222"; }
		metadata Style about Trip::driver { line = "#333333"; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-duplicate", 10, "Style about", "P::Base::driver", "already stated")
}

// A Style naming a role as a general's of the only case drawn colours that case's role,
// so it is placed.
func TestDiagramStyleOfAGeneralsRolePlacedByAnInheritingCase(t *testing.T) {
	src := layoutModel(`	use case def Base { subject s; actor driver; }
	use case def Mid :> Base;
	use case def Leaf :> Mid;
	view declaring : OpenSysMLRenderings::CaseView {
		expose Leaf;
		metadata Style about Base::driver { line = "#111111"; }
	}
	view between : OpenSysMLRenderings::CaseView {
		expose Leaf;
		metadata Style about Mid::driver { line = "#111111"; }
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

// A state diagram draws an inherited transition once, styled by its declaration, so a
// Style naming it through an inheriting machine restates the declaring machine's.
func TestDiagramStyleOfAnInheritedTransitionJudgedByDeclaration(t *testing.T) {
	src := layoutModel(`	state def Base { state a; state b; transition t first a then b; }
	state def Derived :> Base;
	view v : StandardViewDefinitions::StateTransitionView {
		expose Base; expose Derived;
		metadata Style about Base::t { line = "#111111"; }
		metadata Style about Derived::t { line = "#222222"; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-duplicate", 9, "Style about", "P::Base::t", "already stated")
}

// An empty Style naming a role as an inheriting case's stands in for the general's, leaving
// that case's role uncolored: it is placed and no duplicate of the general's.
func TestDiagramEmptyStyleOfAnInheritedRoleIsPlaced(t *testing.T) {
	src := layoutModel(`	use case def Base { subject s; actor driver; }
	use case def Trip :> Base;
	use case def Leaf :> Trip;
	view all : OpenSysMLRenderings::CaseView {
		expose Base; expose Trip; expose Leaf;
		metadata Style about Base::driver { line = "#111111"; }
		metadata Style about Trip::driver { }
	}
	view descendant : OpenSysMLRenderings::CaseView {
		expose Leaf;
		metadata Style about Base::driver { line = "#111111"; }
		metadata Style about Trip::driver { }
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

// rankModel wraps decls after a metadata definition with a numeric attribute
// and a part, so decls start on line 6.
func rankModel(decls string) string {
	return layoutModel("\tmetadata def Tier { attribute position : ScalarValues::Integer; }\n\tpart def Pump { attribute mass : ScalarValues::Real; }\n" + decls)
}

// An Arrangement in the body of its view and a Rank there about the attribute
// of a metadata definition are well formed.
func TestDiagramLayoutArrangementAndRankInAViewPass(t *testing.T) {
	src := rankModel(`	part pump : Pump { @Tier { position = 1; } }
	view diagram {
		expose pump;
		render asInterconnectionDiagram;
		@Arrangement { direction = Direction::TB; }
		@Rank about Tier::position;
	}
`)
	if diags := layoutDiags(t, src); len(diags) != 0 {
		t.Fatalf("got %d diagnostics, want none: %v", len(diags), diags)
	}
}

// An Arrangement arranges the view whose body states it and nothing else.
func TestDiagramLayoutArrangementOutsideAViewIsAnError(t *testing.T) {
	src := rankModel(`	part pump : Pump {
		@Arrangement { direction = Direction::LR; }
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 1 {
		t.Fatalf("got %d diagnostics, want 1: %v", len(diags), diags)
	}
	wantLayoutDiag(t, src, diags[0], diag.SeverityError, "diagram-layout-value", 7,
		"part P::pump", "Arrangement belongs in the body of the view it arranges")
}

// A Rank stated outside a view's body, about anything but an attribute of a
// metadata definition, or about nothing is an error.
func TestDiagramLayoutRankNamesAMetadataAttributeInAView(t *testing.T) {
	src := rankModel(`	@Rank about Tier::position;
	view diagram {
		@Rank about Pump::mass;
		@Rank about Tier;
		@Rank;
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 4 {
		t.Fatalf("got %d diagnostics, want 4: %v", len(diags), diags)
	}
	lines := map[int]string{
		6:  "Rank belongs in the body of the view whose elements it orders",
		8:  "Rank names, with `about`, the attribute of a metadata definition to rank by",
		9:  "Rank names, with `about`, the attribute of a metadata definition to rank by",
		10: "Rank names, with `about`, the attribute of a metadata definition to rank by",
	}
	for _, d := range diags {
		line := w8dLine(src, d.Span)
		want, ok := lines[line]
		if !ok {
			t.Fatalf("unexpected diagnostic on line %d: %s", line, d.Message)
		}
		wantLayoutDiag(t, src, d, diag.SeverityError, "diagram-layout-value", line, want)
		delete(lines, line)
	}
}

// The first Arrangement of a view and the first Rank about one attribute apply;
// a second of either is a duplicate.
func TestDiagramLayoutRestatedArrangementAndRankWarn(t *testing.T) {
	src := rankModel(`	view diagram {
		@Arrangement { direction = Direction::TB; }
		@Arrangement { direction = Direction::LR; }
		@Rank about Tier::position;
		@Rank about Tier::position;
	}
`)
	diags := layoutDiags(t, src)
	if len(diags) != 2 {
		t.Fatalf("got %d diagnostics, want 2: %v", len(diags), diags)
	}
	slices.SortFunc(diags, func(a, b diag.Diagnostic) int { return w8dLine(src, a.Span) - w8dLine(src, b.Span) })
	wantLayoutDiag(t, src, diags[0], diag.SeverityWarning, "diagram-layout-duplicate", 8,
		"Arrangement of view P::diagram is already stated; the first stated applies")
	wantLayoutDiag(t, src, diags[1], diag.SeverityWarning, "diagram-layout-duplicate", 10,
		"Rank about attribute P::Tier::position is already stated in view P::diagram; the first stated applies")
}
