package grpc

import (
	"context"
	"fmt"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// RunDocumentQuery walks ownership through an unnamed control node (queryexec ownedRows): the
// node is a row under its own metaclass, and what its body declares is reached through it.
func TestRunDocumentQueryReachesUnnamedControlNodes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		form, statement, metaclass string
	}{
		{"if", "if n > 0 { action inner; }", "IfActionUsage"},
		{"for", "for i in (1, 2) { action inner; }", "ForLoopActionUsage"},
		{"while", "while n < 3 { action inner; }", "WhileLoopActionUsage"},
		{"loop", "loop { action inner; } until n > 5;", "WhileLoopActionUsage"},
	} {
		t.Run(tc.form, func(t *testing.T) {
			srv := mustNewService(t, 10)
			parsed, err := srv.ParseFile(context.Background(), &pb.ParseFileRequest{
				Source: &pb.ParseFileRequest_Content{Content: fmt.Sprintf(`package M {
	action def Control {
		attribute n : ScalarValues::Integer = 0;
		%s
	}
}`, tc.statement)},
			})
			if err != nil {
				t.Fatalf("ParseFile failed: %v", err)
			}
			run := func(query string) []*pb.DocumentQueryRow {
				t.Helper()
				resp, err := srv.RunDocumentQuery(context.Background(), &pb.RunDocumentQueryRequest{ModelHash: parsed.ModelHash, InlineQuery: query})
				if err != nil {
					t.Fatalf("RunDocumentQuery(%s) failed: %v", query, err)
				}
				return resp.Rows
			}
			nodes := run(fmt.Sprintf(`Project(WhereType(Descendants(M::Control), %q, true), ("@type"))`, tc.metaclass))
			if len(nodes) != 1 {
				t.Fatalf("%s rows = %d, want 1", tc.metaclass, len(nodes))
			}
			if got := nodes[0].Element.GetElementType(); got != tc.metaclass {
				t.Errorf("row element type = %q, want %s", got, tc.metaclass)
			}
			if got := nodes[0].Cells[0].Values[0].GetStringValue(); got != tc.metaclass {
				t.Errorf("@type = %q, want %s", got, tc.metaclass)
			}
			if inner := run(`Project(WhereName(Descendants(M::Control), "=", "inner"), ("name"))`); len(inner) != 1 {
				t.Errorf("rows named inner = %d, want 1", len(inner))
			}
		})
	}
}
