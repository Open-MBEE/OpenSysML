package docplan

import (
	"testing"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
)

const diagramModel = `
	private import Views::*;
	private import StandardViewDefinitions::*;

	part def Camera;
	part def Recorder;
	connection def DataLink;

	part imagingChain {
		part camera : Camera;
		part recorder : Recorder;
		connection link : DataLink connect camera to recorder;
	}

	state def ObservatoryStates {
		entry; then idle;
		state idle;
		state observing;
		transition first idle then observing;
	}

	view interconnectView {
		expose imagingChain;
		render asInterconnectionDiagram;
	}

	view textualView {
		expose imagingChain;
		render asTextualNotation;
	}

	requirement def MatrixRequirement;
	requirement matrixRequirement : MatrixRequirement;
	part def MatrixSubject {
		satisfy matrixRequirement;
	}
	view def RelationshipMatrix :> GridView {
		filter @SysML::SatisfyRequirementUsage;
	}
	view relationshipMatrix : RelationshipMatrix {
		expose MatrixSubject;
	}
`

func diagramDocument(body string) string {
	return diagramModel + `
	part def Report :> Document {
		attribute redefines title = "Report";
` + body + `
	}
`
}

func TestCompileDiagramWithDeclaredView(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines caption = "Imaging chain";
			ref redefines source = interconnectView;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	content := plan.Content()
	if len(content) != 1 {
		t.Fatalf("content = %d nodes, want 1", len(content))
	}
	diagram := content[0]
	if diagram.Kind() != ContentDiagram || diagram.Name() != "imaging" {
		t.Fatalf("diagram = %s %q", diagram.Kind(), diagram.Name())
	}
	if diagram.Caption() != "Imaging chain" {
		t.Fatalf("caption = %q", diagram.Caption())
	}
	reference := diagram.Diagram()
	if reference == nil {
		t.Fatal("diagram reference is nil")
	}
	declared, ok := reference.View()
	if !ok || declared == nil {
		t.Fatal("reference names no view")
	}
	if reference.Kind() != view.KindInterconnection {
		t.Fatalf("kind = %q", reference.Kind())
	}
	if reference.Direction() != "" || reference.Palette() != "" {
		t.Fatalf("direction = %q, palette = %q", reference.Direction(), reference.Palette())
	}
	if !reference.Origin().Located() || reference.Origin().Doc != fixtureDoc {
		t.Fatalf("origin = %+v", reference.Origin())
	}
}

func TestCompileDiagramWithMatrixView(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part relationships : Diagram {
			ref redefines source = relationshipMatrix;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	declared, ok := reference.View()
	if !ok || declared == nil {
		t.Fatal("diagram reference names no matrix view")
	}
	if reference.Kind() != view.KindMatrix {
		t.Fatalf("kind = %q, want matrix", reference.Kind())
	}
}

func TestCompileDiagramWithMatrixPseudoView(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part relationships : Diagram {
			attribute redefines kind = "matrix";
			ref redefines source = MatrixSubject;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	target, ok := reference.Target()
	if !ok || target == nil {
		t.Fatal("matrix pseudo-view has no target")
	}
	if reference.Kind() != view.KindMatrix {
		t.Fatalf("kind = %q, want matrix", reference.Kind())
	}
}

func TestCompileDiagramWithElementAndKind(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part states : Diagram {
			attribute redefines kind = "state";
			attribute redefines direction = "LR";
			ref redefines source = ObservatoryStates;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	target, ok := reference.Target()
	if !ok || target == nil {
		t.Fatal("reference names no target element")
	}
	if reference.Kind() != view.KindState {
		t.Fatalf("kind = %q", reference.Kind())
	}
	if reference.Direction() != view.DirectionLeftRight {
		t.Fatalf("direction = %q", reference.Direction())
	}
}

func TestCompileDiagramWithCaseAndMixedPseudoKinds(t *testing.T) {
	for _, kind := range []view.Kind{view.KindCase, view.KindMixed} {
		t.Run(string(kind), func(t *testing.T) {
			fixture := loadPlanningFixture(t, diagramDocument(`
				part selected : Diagram {
					attribute redefines kind = "`+string(kind)+`";
					ref redefines source = imagingChain;
				}
			`))
			plan := fixture.mustCompile(t, "Report")
			reference := plan.Content()[0].Diagram()
			target, ok := reference.Target()
			if !ok || target == nil {
				t.Fatal("reference names no target element")
			}
			if reference.Kind() != kind {
				t.Fatalf("kind = %q, want %q", reference.Kind(), kind)
			}
		})
	}
}

func TestCompileDiagramWithoutSource(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "tree";
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorMissingViewSource || planning.Content != "Observatory::Report::imaging" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramWithUnknownSource(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "tree";
			ref redefines source = NoSuchElement;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnknownViewSource || planning.Actual != "NoSuchElement" {
		t.Fatalf("error = %+v", planning)
	}
	if !planning.Origin.Located() || planning.Origin.Doc != fixtureDoc {
		t.Fatalf("origin = %+v", planning.Origin)
	}
}

func TestCompileDiagramRejectsKindOnAView(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "tree";
			ref redefines source = interconnectView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorConflictingKind || planning.Actual != "tree" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramRequiresKindForAnElement(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorMissingDiagramKind {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramRejectsUnsupportedKind(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "geometry";
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedKind || planning.Actual != "geometry" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramRejectsAViewOfUnsupportedKind(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			ref redefines source = textualView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedKind || planning.Err == nil {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramRejectsInvalidDirection(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines direction = "sideways";
			ref redefines source = interconnectView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorInvalidDirection || planning.Actual != "sideways" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramRejectsDirectionOnASequence(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "sequence";
			attribute redefines direction = "LR";
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedDirection || planning.Expected != "sequence" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramWithPalette(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines palette = "okabe-ito";
			ref redefines source = interconnectView;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	if reference.Palette() != view.PaletteOkabeIto {
		t.Fatalf("palette = %q", reference.Palette())
	}
	if reference.Direction() != "" {
		t.Fatalf("direction = %q", reference.Direction())
	}
}

func TestCompileDiagramRejectsInvalidPalette(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines palette = "rainbow";
			ref redefines source = interconnectView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorInvalidPalette || planning.Actual != "rainbow" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging palette must be one of okabe-ito, carbon, tableau, tol-bright, tol-muted, tol-light, brewer-set2, brewer-dark2, viridis, cividis, none, got "rainbow"`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func TestCompileDiagramRejectsPaletteOnATable(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "table";
			attribute redefines palette = "viridis";
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedPalette || planning.Expected != "table" || planning.Actual != "viridis" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging states palette "viridis", but a table rendering has no DOT, Mermaid, PlantUML or D2 form to fill`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func TestCompileDiagramAcceptsPaletteOnASequence(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "sequence";
			attribute redefines palette = "viridis";
			ref redefines source = imagingChain;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	if reference.Kind() != view.KindSequence || reference.Palette() != "viridis" {
		t.Fatalf("kind = %q, palette = %q", reference.Kind(), reference.Palette())
	}
}

func TestCompileDiagramCarriesThePortDisplay(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines ports = "full";
			ref redefines source = interconnectView;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	if reference.Ports() != view.PortsFull {
		t.Fatalf("ports = %q", reference.Ports())
	}
	if reference.Palette() != "" {
		t.Fatalf("palette = %q", reference.Palette())
	}
}

func TestCompileDiagramRejectsInvalidPorts(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines ports = "all";
			ref redefines source = interconnectView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorInvalidPorts || planning.Actual != "all" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging ports must be one of minimal, full, got "all"`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func TestCompileDiagramRejectsPortsOnATree(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "tree";
			attribute redefines ports = "full";
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedPorts || planning.Expected != "tree" || planning.Actual != "full" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging states ports "full", but a tree rendering draws no part's ports`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func overlayDocument(body string) string {
	return diagramModel + `
	requirement def Resolution;
	requirement resolution : Resolution;

	view requirementView : StandardViewDefinitions::GeneralView {
		filter @SysML::RequirementUsage;
		expose resolution;
	}

	part def Report :> Document {
		attribute redefines title = "Report";
` + body + `
	}
`
}

func TestCompileDiagramRejectsInvalidOverlay(t *testing.T) {
	fixture := loadPlanningFixture(t, overlayDocument(`
		part imaging : Diagram {
			attribute redefines overlay = "colours";
			ref redefines source = requirementView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorInvalidOverlay || planning.Actual != "colours" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging overlay must be one of verdicts, got "colours"`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func TestCompileDiagramRejectsVerdictsOnATree(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines kind = "tree";
			attribute redefines overlay = "verdicts";
			ref redefines source = imagingChain;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedOverlay || planning.Expected != "tree" || planning.Actual != "verdicts" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging states overlay "verdicts", but a tree rendering draws none; it is drawn on a requirement rendering`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

func TestCompileDiagramOfAGeneralViewCaseRoute(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramModel+`
	use case def Observe;
	use case observe : Observe;

	view useCaseView : StandardViewDefinitions::GeneralView {
		filter @SysML::UseCaseUsage;
		expose observe;
	}

	part def Report :> Document {
		attribute redefines title = "Report";
		part useCases : Diagram {
			ref redefines source = useCaseView;
		}
		part verdicts : Diagram {
			attribute redefines overlay = "verdicts";
			ref redefines source = useCaseView;
		}
	}
`)
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorUnsupportedOverlay || planning.Expected != "case" {
		t.Fatalf("error = %+v", planning)
	}
}

func TestCompileDiagramTakesVerdictsOnARequirementRendering(t *testing.T) {
	fixture := loadPlanningFixture(t, overlayDocument(`
		part imaging : Diagram {
			attribute redefines overlay = "verdicts";
			ref redefines source = requirementView;
		}
	`))
	plan, err := fixture.compile(t, "Report")
	if err != nil {
		t.Fatal(err)
	}
	reference := plan.Content()[0].Diagram()
	if reference.Kind() != view.KindRequirement || reference.Overlay() != view.OverlayVerdicts {
		t.Fatalf("kind %q overlay %q", reference.Kind(), reference.Overlay())
	}
}

func TestCompileDiagramCarriesTheNotationElementsShown(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines show = "edge-labels, typings";
			ref redefines source = interconnectView;
		}
	`))
	plan := fixture.mustCompile(t, "Report")
	reference := plan.Content()[0].Diagram()
	if shown := reference.Shown(); !shown.Has(view.ElementEdgeLabels) || !shown.Has(view.ElementTypings) || shown.Has(view.ElementKeywords) {
		t.Fatalf("shown = %v", shown)
	}
}

func TestCompileDiagramRejectsAnUnknownNotationElement(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines show = "boxes";
			ref redefines source = interconnectView;
		}
	`))
	_, err := fixture.compile(t, "Report")
	planning := planningError(t, err)
	if planning.Kind != ErrorInvalidShow || planning.Actual != "boxes" {
		t.Fatalf("error = %+v", planning)
	}
	want := `document Observatory::Report diagram Observatory::Report::imaging show must name the notation elements to draw, ` + view.ElementNames() + ` or all, got "boxes"`
	if planning.Error() != want {
		t.Fatalf("error = %q, want %q", planning.Error(), want)
	}
}

// The elements a reference hands out are the caller's: changing them leaves the plan as compiled.
func TestDiagramRefShownIsACopy(t *testing.T) {
	fixture := loadPlanningFixture(t, diagramDocument(`
		part imaging : Diagram {
			attribute redefines show = "edge-labels, typings";
			ref redefines source = interconnectView;
		}
	`))
	reference := fixture.mustCompile(t, "Report").Content()[0].Diagram()
	shown := reference.Shown()
	shown[view.ElementKeywords] = true
	delete(shown, view.ElementTypings)
	if again := reference.Shown(); again.Has(view.ElementKeywords) || !again.Has(view.ElementTypings) {
		t.Fatalf("shown = %v after the caller changed its copy", again)
	}
}

// A nil plan, query or diagram reference answers every accessor with its zero value.
func TestNilPlanAccessorsAnswerZero(t *testing.T) {
	var plan *Plan
	if plan.Compiled() || plan.Name() != "" || plan.Title() != "" || plan.Content() != nil || plan.Origin().Located() {
		t.Error("nil plan answered a non-zero value")
	}
	var query *QueryRef
	if query.Entry() != "" || query.Program() != nil || query.Bindings() != nil || query.Origin().Located() {
		t.Error("nil query reference answered a non-zero value")
	}
	var diagram *DiagramRef
	if _, ok := diagram.View(); ok {
		t.Error("nil diagram reference has a view")
	}
	if _, ok := diagram.Target(); ok {
		t.Error("nil diagram reference has a target")
	}
	if diagram.Kind() != "" || diagram.Stated() != "" || diagram.Direction() != "" || diagram.Palette() != "" ||
		diagram.Ports() != "" || diagram.Shown() != nil || diagram.Overlay() != "" || diagram.Origin().Located() {
		t.Error("nil diagram reference answered a non-zero value")
	}
}
