package grpc_test

import (
	"context"
	"slices"
	"testing"

	"google.golang.org/protobuf/encoding/protojson"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/grpc"
)

// runEditElementsCase checks or commits the case's transaction of element
// changes, and holds a check and a refusal to changing nothing.
func runEditElementsCase(t *testing.T, srv *grpc.Service, ctx context.Context, modelHash string, tc conformanceCase) {
	t.Helper()
	req := &pb.EditElementsRequest{ModelHash: modelHash, Check: tc.Check}
	for i, raw := range tc.Changes {
		change := &pb.ElementChange{}
		if err := protojson.Unmarshal(raw, change); err != nil {
			t.Fatalf("changes[%d]: %v", i, err)
		}
		req.Changes = append(req.Changes, change)
	}
	resp, err := srv.EditElements(ctx, req)
	if err != nil {
		t.Fatalf("EditElements: %v", err)
	}
	if checkExpectedError(t, tc, resp.Error) {
		if resp.ChangeIndex != tc.ExpectedChangeIndex {
			t.Errorf("change_index = %d, want %d", resp.ChangeIndex, tc.ExpectedChangeIndex)
		}
		if len(resp.TextEdits) != 0 || len(resp.Created) != 0 || resp.ModelHash != "" || resp.Content != "" {
			t.Errorf("a refused transaction answered %d text edits, %d created, model %q, content %q; want nothing changed",
				len(resp.TextEdits), len(resp.Created), resp.ModelHash, resp.Content)
		}
		return
	}
	var created []string
	for _, c := range resp.Created {
		if c.ElementId == "" {
			t.Errorf("created %q has no element id", c.QualifiedName)
		}
		created = append(created, c.QualifiedName)
	}
	if !slices.Equal(created, tc.ExpectedCreated) {
		t.Errorf("created = %q, want %q", created, tc.ExpectedCreated)
	}
	if len(resp.TextEdits) == 0 {
		t.Error("the transaction reports no text edits")
	}
	if tc.Check {
		if resp.ModelHash != "" || resp.Content != "" || len(resp.Documents) != 0 {
			t.Errorf("a check answered model %q, content %q, documents %d; want the model untouched", resp.ModelHash, resp.Content, len(resp.Documents))
		}
		return
	}
	if resp.ModelHash == "" || resp.ModelHash == modelHash {
		t.Fatalf("the committed model's hash %q is not a new model", resp.ModelHash)
	}
	if resp.Content != tc.ExpectedContent {
		t.Errorf("content:\n%s\nwant:\n%s", resp.Content, tc.ExpectedContent)
	}
	for _, name := range created {
		if sym, err := srv.GetSymbol(ctx, &pb.GetSymbolRequest{ModelHash: resp.ModelHash, SymbolId: name}); err != nil || sym.Error != "" {
			t.Errorf("the committed model does not answer GetSymbol for %s: %v %s", name, err, sym.GetError())
		}
	}
}
