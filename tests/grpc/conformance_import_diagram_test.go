package grpc_test

import (
	"context"
	"regexp"
	"slices"
	"strconv"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// runImportDiagramCase exports the case's view as draw.io, moves the cell the
// case names as a user dragging it would, and imports the file.
func runImportDiagramCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	exported, err := srv.RenderView(ctx, &pb.RenderViewRequest{ModelHash: modelHash, View: tc.View, Form: "drawio"})
	if err != nil {
		t.Fatalf("RenderView: %v", err)
	}
	file := exported.Text
	if tc.DiagramMove != "" {
		cell := regexp.MustCompile(`(?s)(<object id="[^"]*" [^>]*fqn="` + regexp.QuoteMeta(tc.DiagramMove) + `"[^>]*>.*?<mxGeometry x="[^"]*" y=")([^"]*)(")`)
		m := cell.FindStringSubmatch(file)
		if m == nil {
			t.Fatalf("no cell of %s in the export:\n%s", tc.DiagramMove, file)
		}
		y, err := strconv.ParseFloat(m[2], 64)
		if err != nil {
			t.Fatalf("the cell of %s is at y=%q", tc.DiagramMove, m[2])
		}
		file = cell.ReplaceAllString(file, "${1}"+strconv.FormatFloat(y+70, 'f', -1, 64)+"${3}")
	}
	resp, err := srv.ImportDiagram(ctx, &pb.ImportDiagramRequest{ModelHash: modelHash, Content: file, Inline: tc.DiagramInline, DryRun: tc.ImportDryRun})
	if err != nil {
		t.Fatalf("ImportDiagram: %v", err)
	}
	if resp.Error != "" {
		t.Fatalf("ImportDiagram refused: %s", resp.Error)
	}
	if resp.View != tc.View {
		t.Errorf("view = %q, want %q", resp.View, tc.View)
	}
	var edits []string
	for _, e := range resp.Edits {
		if e.Cell == "" {
			t.Errorf("edit %v names no cell", e)
		}
		edits = append(edits, e.Kind+" "+e.Target)
	}
	if !slices.Equal(edits, tc.ExpectedEdits) {
		t.Errorf("edits = %q, want %q", edits, tc.ExpectedEdits)
	}
	if resp.Content != tc.ExpectedContent {
		t.Errorf("content:\n%s\nwant:\n%s", resp.Content, tc.ExpectedContent)
	}
	switch {
	case tc.ImportDryRun:
		if resp.ModelHash != "" {
			t.Errorf("a dry run answered model %q; want none", resp.ModelHash)
		}
	case len(tc.ExpectedEdits) == 0:
		if resp.ModelHash != modelHash {
			t.Errorf("an import of nothing answered model %q, want the request's %q", resp.ModelHash, modelHash)
		}
	default:
		if resp.ModelHash == "" || resp.ModelHash == modelHash {
			t.Fatalf("the imported model's hash %q is not a new model", resp.ModelHash)
		}
		// The imported model draws what was imported: its own export imports nothing.
		again, err := srv.RenderView(ctx, &pb.RenderViewRequest{ModelHash: resp.ModelHash, View: tc.View, Form: "drawio"})
		if err != nil {
			t.Fatalf("RenderView of the imported model: %v", err)
		}
		settled, err := srv.ImportDiagram(ctx, &pb.ImportDiagramRequest{ModelHash: resp.ModelHash, Content: again.Text})
		if err != nil || len(settled.Edits) != 0 {
			t.Errorf("the imported model's own export imports %v (%v), want nothing", settled.GetEdits(), err)
		}
	}
}
