//go:build !sysml_lsp_core

package lsp

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"go.lsp.dev/protocol"
)

// movePump shifts the pump's cell down in a draw.io export, as a user dragging it would.
func movePump(t *testing.T, document string) string {
	t.Helper()
	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="Plant::Loop::pump"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("no pump cell in the export:\n%s", document)
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	return cell.ReplaceAllString(document, "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
}

func TestImportDiagramAnswersTheLayoutsAsAWorkspaceEdit(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "plant.sysml", plantModel)
	exported, err := s.Render(&RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "PlantViews::loopView", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	untouched, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, Content: exported.Artifact})
	if err != nil {
		t.Fatal(err)
	}
	if untouched.View != "PlantViews::loopView" || len(untouched.Edits) != 0 || untouched.Edit != nil || len(untouched.Notices)+len(untouched.Unmatched) != 0 {
		t.Fatalf("untouched export imports %+v, want nothing", untouched)
	}
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, Content: movePump(t, exported.Artifact), DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit == nil || out.Refused != nil || !out.DryRun {
		t.Fatalf("result = %+v, want a dry-run edit", out)
	}
	var pump bool
	for _, e := range out.Edits {
		pump = pump || e.Kind == "Layout" && e.Target == "Plant::Loop::pump"
	}
	if !pump {
		t.Errorf("edits %+v, want a Layout about Plant::Loop::pump", out.Edits)
	}
	applied := applyWorkspaceEdit(t, plantModel, out.Edit, docURI)
	if !strings.Contains(applied, "metadata DiagramLayout::Layout about Plant::Loop::pump") {
		t.Errorf("applied edit has no Layout about the pump:\n%s", applied)
	}
	if _, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}}); err == nil {
		t.Error("a request without a file was answered")
	}
}

const portsModel = `package PumpStation {
	private import Views::*;
	private import OpenSysMLRenderings::*;
	part def Tank { port outlet; }
	part def Pump { port inlet; }
	part station {
		part tank : Tank;
		part pump : Pump;
		connect tank.outlet to pump.inlet;
	}
	view stationView {
		expose station;
		render asInterconnectionDiagram;
	}
}
`

// The server's export names ports by their declaration like the CLI's, so an
// untouched export of a view with ports imports and reports nothing.
func TestRenderedPortsImportSilently(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "pumps.sysml", portsModel)
	exported, err := s.Render(&RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "PumpStation::stationView", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exported.Artifact, `fqn="PumpStation::Tank::outlet"`) || strings.Contains(exported.Artifact, `fqn="PumpStation::station::tank::outlet"`) {
		t.Errorf("export names ports by their usage path:\n%s", exported.Artifact)
	}
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, Content: exported.Artifact})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Edits)+len(out.Unmatched)+len(out.Unknown)+len(out.Deleted)+len(out.Notices) != 0 || out.Edit != nil {
		t.Errorf("untouched export imports %+v, want nothing", out)
	}
}

func TestImportDiagramAuthorsStructureOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "plant.sysml", plantModel)
	exported, err := s.Render(&RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "PlantViews::loopView", Form: "drawio"})
	if err != nil {
		t.Fatal(err)
	}
	loop := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="Plant::Loop"`).FindStringSubmatch(exported.Artifact)
	if loop == nil {
		t.Fatalf("no Loop cell in the export:\n%s", exported.Artifact)
	}
	drawn := strings.Replace(exported.Artifact, "</root>", `<mxCell id="u1" value="«part» valve" style="rounded=1;html=1;" vertex="1" parent="`+loop[1]+`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>`, 1)
	doc := protocol.TextDocumentIdentifier{URI: docURI}
	plain, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawn, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(plain.Edits) != 0 || plain.Edit != nil || len(plain.Unknown) != 1 || plain.Unknown[0] != "u1" {
		t.Fatalf("layout-only import = %+v, want the drawn cell reported and nothing planned", plain)
	}
	out, err := s.ImportDiagram(&ImportDiagramParams{TextDocument: doc, Content: drawn, DryRun: true, Structure: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Edit == nil || out.Refused != nil || len(out.Unknown) != 0 || len(out.Edits) == 0 ||
		out.Edits[0].Kind != "add" || out.Edits[0].Target != "add part valve to Plant::Loop" || out.Edits[0].Cell != "u1" {
		t.Fatalf("authoring import = %+v, want the valve added first", out)
	}
	// The valve is placed where the file drew it, and the view's other nodes with it.
	if !slices.ContainsFunc(out.Edits, func(e ImportDiagramEdit) bool {
		return e.Kind == "Layout" && e.Target == "Plant::Loop::valve" && e.Cell == "u1"
	}) {
		t.Errorf("edits = %+v, want a Layout of the valve", out.Edits)
	}
	applied := applyWorkspaceEdit(t, plantModel, out.Edit, docURI)
	if !strings.Contains(applied, "part valve;") || !strings.Contains(applied, "Layout about Plant::Loop::valve") {
		t.Errorf("applied edit declares or places no valve:\n%s", applied)
	}
}
