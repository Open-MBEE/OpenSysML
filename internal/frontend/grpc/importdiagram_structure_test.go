package grpc

import (
	"context"
	"regexp"
	"slices"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// drawDiagramShape draws a shape in the cell of the element owner, as draw.io saves one added there.
func drawDiagramShape(t *testing.T, document, owner, id, label string) string {
	t.Helper()
	cell := regexp.MustCompile(`<object id="([^"]*)" [^>]*fqn="` + regexp.QuoteMeta(owner) + `"`).FindStringSubmatch(document)
	if cell == nil {
		t.Fatalf("no cell of %s in the export:\n%s", owner, document)
	}
	return strings.Replace(document, "</root>", `<mxCell id="`+id+`" value="`+label+`" style="rounded=1;html=1;" vertex="1" parent="`+cell[1]+
		`"><mxGeometry x="300" y="90" width="80" height="40" as="geometry"/></mxCell></root>`, 1)
}

// deleteDiagramCell removes the cell carrying the attribute from a draw.io export, as deleting its shape or line would.
func deleteDiagramCell(t *testing.T, document, attribute string) string {
	t.Helper()
	cell := regexp.MustCompile(`(?s)<object id="[^"]*" [^>]*` + regexp.QuoteMeta(attribute) + `[^>]*>.*?</object>`)
	if !cell.MatchString(document) {
		t.Fatalf("no cell with %s in the export:\n%s", attribute, document)
	}
	return cell.ReplaceAllString(document, "")
}

func TestImportDiagramAuthorsTheModelOnlyWithStructure(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	drawn := drawDiagramShape(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop", "u1", "«part» valve")
	plain := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: drawn})
	if plain.Error != "" || len(plain.Edits) != 0 || len(plain.Unknown) != 1 || plain.Unknown[0] != "u1" || plain.ModelHash != hash {
		t.Fatalf("layout-only import = %v, want the drawn cell reported and the model as it was", plain)
	}
	planned := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: drawn, Structure: true, DryRun: true})
	if planned.Error != "" || len(planned.Unknown) != 0 || len(planned.Edits) == 0 ||
		planned.Edits[0].Kind != "add" || planned.Edits[0].Target != "add part valve to Plant::Loop" || planned.Edits[0].Cell != "u1" {
		t.Fatalf("dry run with structure = %v, want the valve added first", planned)
	}
	if !hasDiagramEdit(planned.Edits, "Layout", "Plant::Loop::valve") {
		t.Errorf("edits = %v, want a Layout placing the valve", planned.Edits)
	}
	if planned.ModelHash != "" || !strings.Contains(planned.Content, "part valve;") {
		t.Fatalf("dry run answered model %q and content:\n%s", planned.ModelHash, planned.Content)
	}
	made := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: drawn, Structure: true})
	if made.Error != "" || made.ModelHash == "" || made.ModelHash == hash || made.Content != planned.Content {
		t.Fatalf("import with structure = %v, want the dry run's content in a new model", made)
	}
	if again := exportDiagram(t, srv, made.ModelHash, diagramView); !strings.Contains(again, `fqn="Plant::Loop::valve"`) {
		t.Errorf("the imported model's view draws no valve:\n%s", again)
	}
}

func TestImportDiagramWithStructureDeletesWhatTheFileDeleted(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	lost := deleteDiagramCell(t, exportDiagram(t, srv, hash, diagramView), `kind="connection"`)
	plain := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: lost, DryRun: true})
	if len(plain.Edits) != 0 || len(plain.Deleted) != 1 {
		t.Fatalf("layout-only import = %v, want the connection reported as deleted and kept", plain)
	}
	made := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: lost, Structure: true})
	if made.Error != "" || len(made.Deleted) != 0 || len(made.Edits) == 0 || made.Edits[0].Kind != "delete" {
		t.Fatalf("import with structure = %v, want the connection deleted", made)
	}
	if strings.Contains(made.Content, "connection supply") || !strings.Contains(made.Content, "part pump : Pump;") {
		t.Errorf("content keeps the connection or lost a part:\n%s", made.Content)
	}
}

// A part deleted from the file takes the line that joined it, and a shape the model refuses to declare is a notice.
func TestImportDiagramWithStructureDeletesALineWithItsEndAndNoticesARefusedShape(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	lost := deleteDiagramCell(t, exportDiagram(t, srv, hash, diagramView), `fqn="Plant::Loop::pump"`)
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: drawDiagramShape(t, lost, "Plant::Loop", "u1", "the valve here"), Structure: true})
	if resp.Error != "" || len(resp.Edits) != 2 || resp.Edits[0].Target != "delete Plant::Loop::supply" || resp.Edits[1].Target != "delete Plant::Loop::pump" {
		t.Fatalf("import = %v, want the connection deleted and then the pump", resp)
	}
	if len(resp.Notices) != 1 || !strings.Contains(resp.Notices[0], "not imported: add the valve here to Plant::Loop") {
		t.Errorf("notices = %q, want one refusing the shape", resp.Notices)
	}
	if _, ok := srv.cache.Peek(resp.ModelHash); !ok {
		t.Fatalf("the answered model %q is not cached", resp.ModelHash)
	}
	if strings.Contains(resp.Content, "pump :") || !strings.Contains(resp.Content, "part tank : Tank;") {
		t.Errorf("the content keeps the pump or lost the tank:\n%s", resp.Content)
	}
}

// A build without import_diagram_structure refuses the field and still imports the layout.
func TestImportDiagramStructureRefusedWithoutCapability(t *testing.T) {
	t.Parallel()
	srv := mustNewServiceWithout(t, CapabilityImportDiagramStructure)
	hash := mustParse(t, srv, diagramModel)
	drawn := drawDiagramShape(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop", "u1", "«part» valve")
	_, err := srv.ImportDiagram(context.Background(), &pb.ImportDiagramRequest{ModelHash: hash, Content: drawn, Structure: true})
	if connect.CodeOf(err) != connect.CodeUnimplemented || !strings.Contains(err.Error(), CapabilityImportDiagramStructure) {
		t.Fatalf("ImportDiagram with structure = %v, want UNIMPLEMENTED naming the capability", err)
	}
	if slices.Contains(srv.capabilities.names(), CapabilityImportDiagramStructure) {
		t.Error("the build still advertises import_diagram_structure")
	}
	if resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: drawn}); len(resp.Unknown) != 1 || len(resp.Edits) != 0 {
		t.Errorf("layout-only import = %v, want the drawn cell reported", resp)
	}
}

const inheritedDiagramModel = `package Plant {
	part def Pump;
	part def Base { part pump : Pump; }
	part def Loop :> Base { part tank; }
}
package PlantViews {
	private import Views::*;
	private import StandardViewDefinitions::*;
	view loopView : InterconnectionView { expose Plant::Loop; }
}
`

// A model parsed from content has no file, and its export names an inherited member as the import reads it.
func TestImportDiagramPlacesAnInheritedMemberOfAModelWithoutAFile(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, inheritedDiagramModel)
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Base::pump")
	for _, structure := range []bool{false, true} {
		resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved, Structure: structure, DryRun: true})
		if resp.Error != "" || len(resp.Unmatched) != 0 || len(resp.Notices) != 0 || !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::pump") {
			t.Errorf("structure %v: import = %v, want the inherited pump placed in Plant::Loop", structure, resp)
		}
	}
}
