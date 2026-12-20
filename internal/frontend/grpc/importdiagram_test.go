package grpc

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

const diagramPlant = `package Plant {
	part def Pump;
	part def Tank;
	part def Loop {
		part pump : Pump;
		part tank : Tank;
		connection supply connect pump to tank;
	}
}
`

const diagramPlantViews = `package PlantViews {
	private import Views::*;
	private import StandardViewDefinitions::*;

	view loopView : InterconnectionView {
		expose Plant::Loop;
	}
}
`

const diagramModel = diagramPlant + "\n" + diagramPlantViews

const diagramView = "PlantViews::loopView"

// exportDiagram renders the view as the draw.io file a user would open and edit.
func exportDiagram(t *testing.T, srv *Service, hash, view string) string {
	t.Helper()
	resp, err := srv.RenderView(context.Background(), &pb.RenderViewRequest{ModelHash: hash, View: view, Form: "drawio"})
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	return resp.Text
}

// moveDiagramCell shifts an element's cell down in a draw.io export, as dragging it would.
func moveDiagramCell(t *testing.T, document, fqn string) string {
	t.Helper()
	cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(fqn) + `"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
	m := cell.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("no cell of %s in the export:\n%s", fqn, document)
	}
	y, _ := strconv.ParseFloat(m[2], 64)
	return cell.ReplaceAllString(document, "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
}

// relabelDiagramCell retypes an element's label in a draw.io export.
func relabelDiagramCell(t *testing.T, document, fqn, from, to string) string {
	t.Helper()
	cell := regexp.MustCompile(`<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(fqn) + `"[^>]*>`)
	tag := cell.FindString(document)
	if tag == "" || !strings.Contains(tag, from) {
		t.Fatalf("no cell of %s labelled %q in the export:\n%s", fqn, from, document)
	}
	return strings.Replace(document, tag, strings.Replace(tag, from, to, 1), 1)
}

func importDiagram(t *testing.T, srv *Service, req *pb.ImportDiagramRequest) *pb.ImportDiagramResponse {
	t.Helper()
	resp, err := srv.ImportDiagram(context.Background(), req)
	if err != nil {
		t.Fatalf("ImportDiagram: %v", err)
	}
	return resp
}

func hasDiagramEdit(edits []*pb.DiagramEdit, kind, target string) bool {
	for _, e := range edits {
		if e.Kind == kind && e.Target == target && e.Cell != "" {
			return true
		}
	}
	return false
}

func TestImportDiagramOfAnUntouchedExportChangesNothing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	exported := exportDiagram(t, srv, hash, diagramView)
	for _, dryRun := range []bool{false, true} {
		resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: exported, DryRun: dryRun})
		if resp.View != diagramView || resp.Error != "" || len(resp.Edits)+len(resp.Documents)+len(resp.Notices)+len(resp.Unmatched)+len(resp.Unknown)+len(resp.Deleted) != 0 || resp.Content != "" {
			t.Fatalf("dry run %v: untouched export imports %v, want nothing", dryRun, resp)
		}
		want := hash
		if dryRun {
			want = ""
		}
		if resp.ModelHash != want {
			t.Errorf("dry run %v: model hash %q, want %q", dryRun, resp.ModelHash, want)
		}
	}
}

func TestImportDiagramDryRunReportsTheEditsAndCachesNothing(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::pump")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved, DryRun: true})
	if resp.Error != "" || !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::pump") {
		t.Fatalf("dry run = %v, want a Layout about Plant::Loop::pump", resp)
	}
	if resp.ModelHash != "" {
		t.Errorf("dry run answered model %q, want none", resp.ModelHash)
	}
	// The same import made on another service names the model a dry run must not cache.
	other := mustNewService(t, 10)
	made := importDiagram(t, other, &pb.ImportDiagramRequest{ModelHash: mustParse(t, other, diagramModel), Content: moved})
	if made.ModelHash == "" || made.Content != resp.Content {
		t.Fatalf("the import made answers model %q and content differing from the dry run's", made.ModelHash)
	}
	if _, ok := other.cache.Peek(made.ModelHash); !ok {
		t.Fatal("the import made did not cache its model")
	}
	if _, ok := srv.cache.Peek(made.ModelHash); ok {
		t.Error("the dry run cached the imported model")
	}
	if !strings.Contains(resp.Content, "metadata DiagramLayout::Layout about Plant::Loop::pump") {
		t.Errorf("dry run content has no Layout about the pump:\n%s", resp.Content)
	}
	if again := exportDiagram(t, srv, hash, diagramView); moveDiagramCell(t, again, "Plant::Loop::pump") != moved {
		t.Error("the dry run changed what the cached model renders")
	}
}

func TestImportDiagramWritesTheLayoutIntoTheModel(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::pump")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved})
	if resp.Error != "" || !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::pump") {
		t.Fatalf("import = %v, want a Layout about Plant::Loop::pump", resp)
	}
	if resp.ModelHash == "" || resp.ModelHash == hash {
		t.Fatalf("model hash %q, want the imported model's, not %q", resp.ModelHash, hash)
	}
	if len(resp.Documents) != 1 || resp.Documents[0].Content != resp.Content {
		t.Fatalf("documents %v, want the one edited document that content holds", resp.Documents)
	}
	body := resp.Content[strings.Index(resp.Content, "view loopView"):]
	if !strings.Contains(body, "metadata DiagramLayout::Layout about Plant::Loop::pump") {
		t.Errorf("the view's body has no Layout about the pump:\n%s", resp.Content)
	}
	// The imported model draws the file as edited: importing it again changes nothing.
	again := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: resp.ModelHash, Content: exportDiagram(t, srv, resp.ModelHash, diagramView)})
	if len(again.Edits) != 0 || again.ModelHash != resp.ModelHash {
		t.Errorf("re-importing the imported model's own export = %v, want nothing", again)
	}
}

func TestImportDiagramInlineWritesBesideTheElement(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::pump")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved, Inline: true, DryRun: true})
	if resp.Error != "" || len(resp.Edits) == 0 {
		t.Fatalf("inline import = %v, want edits", resp)
	}
	at := strings.Index(resp.Content, "DiagramLayout::Layout")
	if at < 0 || at > strings.Index(resp.Content, "package PlantViews") {
		t.Errorf("the inline Layout is not beside the pump in package Plant:\n%s", resp.Content)
	}
}

func TestImportDiagramRenamesARetypedElement(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	renamed := relabelDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::pump", "pump", "feedPump")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: renamed})
	if resp.Error != "" {
		t.Fatalf("rename refused: %s", resp.Error)
	}
	var rename *pb.DiagramEdit
	for _, e := range resp.Edits {
		if e.Kind == "Rename" {
			rename = e
		}
	}
	if rename == nil || rename.Target != "Plant::Loop::pump" || rename.NewName != "feedPump" {
		t.Fatalf("edits %v, want a Rename of Plant::Loop::pump to feedPump", resp.Edits)
	}
	if !strings.Contains(resp.Content, "part feedPump : Pump;") || !strings.Contains(resp.Content, "connect feedPump to tank") {
		t.Errorf("the model was not renamed with its references:\n%s", resp.Content)
	}
}

// A name the model already uses is a notice, and holds back none of the other edits.
func TestImportDiagramReportsARefusedRenameAsANotice(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	exported := exportDiagram(t, srv, hash, diagramView)
	edited := moveDiagramCell(t, relabelDiagramCell(t, exported, "Plant::Loop::pump", "pump", "tank"), "Plant::Loop::tank")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: edited})
	if resp.Error != "" {
		t.Fatalf("import refused: %s", resp.Error)
	}
	if len(resp.Notices) != 1 || !strings.Contains(resp.Notices[0], `Plant::Loop::pump: not renamed to "tank"`) {
		t.Fatalf("notices %q, want the refused rename", resp.Notices)
	}
	if !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::tank") || hasDiagramEdit(resp.Edits, "Rename", "Plant::Loop::pump") {
		t.Errorf("edits %v, want the tank's Layout without the refused rename", resp.Edits)
	}
	if !strings.Contains(resp.Content, "part pump : Pump;") || !strings.Contains(resp.Content, "Layout about Plant::Loop::tank") {
		t.Errorf("content keeps the pump's name and places the tank:\n%s", resp.Content)
	}
}

func TestImportDiagramEditsTheDocumentDeclaringTheView(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{
		{Name: "plant.sysml", Source: &pb.SourceDocument_Content{Content: diagramPlant}},
		{Name: "views.sysml", Source: &pb.SourceDocument_Content{Content: diagramPlantViews}},
	}})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	hash := parsed.ModelHash
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::pump")
	_, err = srv.ImportDiagram(context.Background(), &pb.ImportDiagramRequest{ModelHash: hash, Content: moved})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), "accept_documents") {
		t.Fatalf("without accept_documents: %v, want a failed precondition naming it", err)
	}
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved, AcceptDocuments: true})
	if resp.Error != "" || resp.Content != "" {
		t.Fatalf("import = %v, want documents alone", resp)
	}
	if len(resp.Documents) != 1 || resp.Documents[0].Name != "views.sysml" || !strings.Contains(resp.Documents[0].Content, "Layout about Plant::Loop::pump") {
		t.Fatalf("documents %v, want views.sysml with the pump's Layout", resp.Documents)
	}
	inline := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved, AcceptDocuments: true, Inline: true})
	if len(inline.Documents) != 1 || inline.Documents[0].Name != "plant.sysml" {
		t.Fatalf("inline documents %v, want plant.sysml alone", inline.Documents)
	}

	without := mustNewServiceWithout(t, CapabilityEditDocuments)
	parsed, err = without.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: []*pb.SourceDocument{
		{Name: "plant.sysml", Source: &pb.SourceDocument_Content{Content: diagramPlant}},
		{Name: "views.sysml", Source: &pb.SourceDocument_Content{Content: diagramPlantViews}},
	}})
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	_, err = without.ImportDiagram(context.Background(), &pb.ImportDiagramRequest{ModelHash: parsed.ModelHash, Content: moved, AcceptDocuments: true})
	if connect.CodeOf(err) != connect.CodeFailedPrecondition || !strings.Contains(err.Error(), CapabilityEditDocuments) {
		t.Errorf("without %s: %v, want a failed precondition naming it", CapabilityEditDocuments, err)
	}
}

func TestImportDiagramReportsWhatItLeavesAlone(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	exported := exportDiagram(t, srv, hash, diagramView)
	stray := strings.Replace(exported, "</root>", `<mxCell id="stray-1" value="idea" style="rounded=1;" vertex="1" parent="1"><mxGeometry x="10" y="10" width="80" height="30" as="geometry"/></mxCell></root>`, 1)
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: stray, DryRun: true})
	if len(resp.Unknown) != 1 || resp.Unknown[0] != "stray-1" || len(resp.Edits) != 0 {
		t.Errorf("a drawn cell naming no element = %v, want it unknown and nothing made of it", resp)
	}
	foreign := strings.Replace(exported, `fqn="Plant::Loop::pump"`, `fqn="Plant::Loop::valve"`, 1)
	resp = importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: foreign, DryRun: true})
	// The cell renamed away takes its edge with it: neither end is the model's any longer.
	if got, want := strings.Join(resp.Unmatched, "; "), "Plant::Loop::valve; connection Plant::Loop::valve → Plant::Loop::tank"; got != want {
		t.Errorf("unmatched %q, want %q", got, want)
	}
	if got, want := strings.Join(resp.Deleted, "; "), "Plant::Loop::pump; Plant::Loop::supply"; got != want {
		t.Errorf("deleted %q, want %q", got, want)
	}
}

func TestGRPCRobustnessImportDiagram(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	exported := exportDiagram(t, srv, hash, diagramView)
	other := strings.Replace(exported, diagramView, "PlantViews::missing", -1)
	cases := []struct {
		name string
		req  *pb.ImportDiagramRequest
		code connect.Code
		want string
	}{
		{"no model hash", &pb.ImportDiagramRequest{Content: exported}, connect.CodeInvalidArgument, "model_hash is required"},
		{"no content", &pb.ImportDiagramRequest{ModelHash: hash}, connect.CodeInvalidArgument, "content is required"},
		{"uncached model", &pb.ImportDiagramRequest{ModelHash: "absent", Content: exported}, connect.CodeNotFound, "no longer cached"},
		{"not a draw.io file", &pb.ImportDiagramRequest{ModelHash: hash, Content: "package P;"}, connect.CodeInvalidArgument, ""},
		{"truncated file", &pb.ImportDiagramRequest{ModelHash: hash, Content: exported[:len(exported)/2]}, connect.CodeInvalidArgument, ""},
		{"a page the file lacks", &pb.ImportDiagramRequest{ModelHash: hash, Content: exported, View: "PlantViews::other"}, connect.CodeInvalidArgument, "PlantViews::other"},
		{"a view the model lacks", &pb.ImportDiagramRequest{ModelHash: hash, Content: other}, connect.CodeFailedPrecondition, "PlantViews::missing"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resp, err := srv.ImportDiagram(context.Background(), tc.req)
			if err == nil {
				t.Fatalf("answered %v, want %v", resp, tc.code)
			}
			if connect.CodeOf(err) != tc.code || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v, want %v naming %q", err, tc.code, tc.want)
			}
		})
	}
	t.Run("capability withheld", func(t *testing.T) {
		without := mustNewServiceWithout(t, CapabilityImportDiagram)
		_, err := without.ImportDiagram(context.Background(), &pb.ImportDiagramRequest{ModelHash: hash, Content: exported})
		if connect.CodeOf(err) != connect.CodeUnimplemented {
			t.Errorf("error %v, want unimplemented", err)
		}
	})
	t.Run("caller gone", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		moved := moveDiagramCell(t, exported, "Plant::Loop::pump")
		if resp, err := srv.ImportDiagram(ctx, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved}); err == nil {
			t.Errorf("a cancelled import answered %v", resp)
		}
	})
}

// A moved file imported a second time finds its move made: the bend the router now gives an
// edge no Route steers is not the file's to clear.
func TestImportDiagramOfTheSameMovedFileTwiceChangesNothingMore(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	hash := mustParse(t, srv, diagramModel)
	moved := moveDiagramCell(t, exportDiagram(t, srv, hash, diagramView), "Plant::Loop::tank")
	first := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moved})
	if first.Error != "" || !hasDiagramEdit(first.Edits, "Layout", "Plant::Loop::tank") {
		t.Fatalf("import = %v, want a Layout about Plant::Loop::tank", first)
	}
	if !strings.Contains(exportDiagram(t, srv, first.ModelHash, diagramView), `<Array as="points">`) {
		t.Fatal("the imported model's edge is drawn with no bend, so the case tests nothing")
	}
	again := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: first.ModelHash, Content: moved})
	if again.Error != "" || len(again.Edits) != 0 || len(again.Notices) != 0 {
		t.Errorf("the second import = %v, want no edit, notice or error", again)
	}
}

// A view holding the negative height the v1 migrator writes exports and imports again: the cell
// keeps its extent and an edit to another element gets in.
func TestImportDiagramOfAMigratedNegativeHeightTakesAnotherEdit(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	migrated := strings.Replace(diagramModel, "expose Plant::Loop;", "expose Plant::Loop;\n\t\tmetadata DiagramLayout::Layout about Plant::Loop::pump { x = 40; y = 120; width = 80; height = -40; }\n\t\tmetadata DiagramLayout::Layout about Plant::Loop::tank { x = 240; y = 80; width = 80; height = 40; }", 1)
	hash := mustParse(t, srv, migrated)
	exported := exportDiagram(t, srv, hash, diagramView)
	if !strings.Contains(exported, `height="-40"`) {
		t.Fatalf("the export states no negative height, so the case tests nothing:\n%s", exported)
	}
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moveDiagramCell(t, exported, "Plant::Loop::tank")})
	if resp.Error != "" || !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::tank") || len(resp.Diagnostics) != 0 {
		t.Fatalf("import = %v, want a Layout about Plant::Loop::tank and no error", resp)
	}
	if !strings.Contains(resp.Content, "width = 80; height = -40; }") {
		t.Errorf("the pump lost the height the model states:\n%s", resp.Content)
	}
}

// diagramCellBox is the x, y, width and height an export states for an element's cell.
func diagramCellBox(t *testing.T, document, fqn string) [4]float64 {
	t.Helper()
	cell := regexp.MustCompile(`(?s)<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(fqn) + `"[^>]*>.*?<mxGeometry x="([^"]*)" y="([^"]*)" width="([^"]*)" height="([^"]*)"`)
	m := cell.FindStringSubmatch(document)
	if m == nil {
		t.Fatalf("no cell of %s in the export:\n%s", fqn, document)
	}
	var box [4]float64
	for i := range box {
		box[i], _ = strconv.ParseFloat(m[i+1], 64)
	}
	return box
}

// Moving one node of a container the model does not place pins the container and the sibling
// where the export drew them, so the sibling keeps the place the user saw.
func TestImportDiagramPinsASiblingWhereTheExportDrewIt(t *testing.T) {
	t.Parallel()
	srv := mustNewService(t, 10)
	placed := strings.Replace(diagramModel, "expose Plant::Loop;", "expose Plant::Loop;\n\t\tmetadata DiagramLayout::Layout about Plant::Loop::pump { x = 40; y = 120; width = 80; height = 40; }\n\t\tmetadata DiagramLayout::Layout about Plant::Loop::tank { x = 240; y = 80; width = 80; height = 40; }", 1)
	hash := mustParse(t, srv, placed)
	exported := exportDiagram(t, srv, hash, diagramView)
	loop, pump := diagramCellBox(t, exported, "Plant::Loop"), diagramCellBox(t, exported, "Plant::Loop::pump")
	resp := importDiagram(t, srv, &pb.ImportDiagramRequest{ModelHash: hash, Content: moveDiagramCell(t, exported, "Plant::Loop::tank")})
	if resp.Error != "" || !hasDiagramEdit(resp.Edits, "Layout", "Plant::Loop::tank") {
		t.Fatalf("import = %v, want a Layout about Plant::Loop::tank", resp)
	}
	// The sibling's Layout is the page position of its cell: the container's corner and its own.
	want := fmt.Sprintf("Layout about Plant::Loop::pump { x = %v; y = %v; width = 80; height = 40; }", loop[0]+pump[0], loop[1]+pump[1])
	if !strings.Contains(resp.Content, want) {
		t.Errorf("the model lacks %q:\n%s", want, resp.Content)
	}
	again := exportDiagram(t, srv, resp.ModelHash, diagramView)
	if got := diagramCellBox(t, again, "Plant::Loop::pump"); got != pump {
		t.Errorf("the pump is drawn at %v after the import, want %v as before", got, pump)
	}
	if got := diagramCellBox(t, again, "Plant::Loop"); got[0] != loop[0] || got[1] != loop[1] {
		t.Errorf("the container is drawn at %v after the import, want the corner %v as before", got, loop)
	}
}
