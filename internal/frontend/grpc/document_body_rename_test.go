package grpc

import (
	"context"
	"strings"
	"testing"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// A rename follows the names a document's prose body links: an element, a
// feature of a chain, and the document a heading of another report is in.
func TestApplyEditsRenameFollowsProseLinks(t *testing.T) {
	const parts = `package Demo {
	private import DocumentQueries::*;
	part def Telescope { part mount; }
	part telescope : Telescope;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /*
		 * # Budget
		 *
		 * The mount is at [](sysml:telescope.mount), of [](sysml:Demo::Telescope).
		 */
	}
}
`
	const summary = `package Overview {
	private import DocumentQueries::*;
	private import Demo::*;
	part def Summary :> Document {
		:>> title = "Summary";
		rep language "markdown" /* See [](sysml:MassReport::budget) and [](sysml:Demo::telescope.mount). */
	}
}
`
	for name, tc := range map[string]struct {
		target, newName string
		want            []string
	}{
		"feature":  {"Demo::telescope", "scope", []string{"[](sysml:scope.mount)", "[](sysml:Demo::scope.mount)"}},
		"chained":  {"Demo::Telescope::mount", "base", []string{"[](sysml:telescope.base)", "[](sysml:Demo::telescope.base)"}},
		"type":     {"Demo::Telescope", "Scope", []string{"[](sysml:Demo::Scope)"}},
		"document": {"Demo::MassReport", "Budgets", []string{"[](sysml:Budgets::budget)"}},
		"package":  {"Demo", "Site", []string{"[](sysml:Site::Telescope)", "[](sysml:Site::telescope.mount)"}},
	} {
		t.Run(name, func(t *testing.T) {
			srv := mustNewService(t, 10)
			defer srv.Close()
			parsed, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{
				Documents: inlineDocuments("parts.sysml", parts, "summary.sysml", summary),
			})
			if err != nil || len(parsed.Diagnostics) != 0 {
				t.Fatalf("ParseSources: %v, diagnostics %v", err, parsed.GetDiagnostics())
			}
			resp, err := srv.ApplyEdits(context.Background(), &pb.ApplyEditsRequest{
				ModelHash: parsed.ModelHash, Document: "parts.sysml", AcceptDocuments: true,
				Operations: []*pb.EditOperation{{Operation: &pb.EditOperation_Rename{
					Rename: &pb.RenameEdit{Target: tc.target, NewName: tc.newName},
				}}},
			})
			if err != nil {
				t.Fatalf("ApplyEdits: %v", err)
			}
			if resp.Error != "" {
				t.Fatalf("rename refused: %s", resp.Error)
			}
			rewritten := map[string]string{"parts.sysml": parts, "summary.sysml": summary}
			var all strings.Builder
			for _, doc := range resp.Documents {
				rewritten[doc.Name] = doc.Content
				all.WriteString(doc.Content)
			}
			for _, want := range tc.want {
				if !strings.Contains(all.String(), want) {
					t.Errorf("the rewritten documents lack %s:\n%s", want, all.String())
				}
			}
			documents := inlineDocuments("parts.sysml", rewritten["parts.sysml"], "summary.sysml", rewritten["summary.sysml"])
			again, err := srv.ParseSources(context.Background(), &pb.ParseSourcesRequest{Documents: documents})
			if err != nil || len(again.Diagnostics) != 0 {
				t.Errorf("the renamed model parses with %v, diagnostics %v", err, again.GetDiagnostics())
			}
		})
	}
}

// An edit that would leave a prose link of a document it does not rewrite naming
// nothing is refused, as one breaking a link of the edited document is.
func TestApplyEditsRefusesBreakingAProseLinkInAnotherDocument(t *testing.T) {
	srv := mustNewService(t, 10)
	defer srv.Close()
	hash := mustParsedSources(t, srv,
		"parts.sysml", "package Demo {\n\tpart def Telescope { part mount; part tube; }\n\tpart telescope : Telescope;\n}\n",
		"report.sysml", `package Overview {
	private import DocumentQueries::*;
	part def MassReport :> Document {
		:>> title = "Telescope Mass Report";
		rep language "markdown" /* The mount is at [](sysml:Demo::telescope.mount). */
	}
}
`)
	del := func(target string) *pb.ApplyEditsResponse {
		t.Helper()
		resp, err := srv.ApplyEdits(context.Background(), &pb.ApplyEditsRequest{
			ModelHash: hash, Document: "parts.sysml", AcceptDocuments: true,
			Operations: []*pb.EditOperation{{Operation: &pb.EditOperation_Delete{Delete: &pb.DeleteEdit{Target: target}}}},
		})
		if err != nil {
			t.Fatalf("ApplyEdits: %v", err)
		}
		return resp
	}
	if resp := del("Demo::Telescope::mount"); resp.Failure != pb.EditFailure_EDIT_FAILURE_RESULT_INVALID || !strings.Contains(resp.Error, "report.sysml") {
		t.Errorf("deleting a linked feature answered %s %q, want the report's link refused", resp.Failure, resp.Error)
	}
	if resp := del("Demo::Telescope::tube"); resp.Error != "" {
		t.Errorf("deleting a feature no link names is refused: %s", resp.Error)
	}
}

// renamedProse renames target in a one-document model holding body as a
// report's Markdown and returns the rewritten notation, which must parse clean.
func renamedProse(t *testing.T, srv *Service, body, target, newName string) string {
	t.Helper()
	model := "package Demo {\n\tprivate import DocumentQueries::*;\n\tpart def Telescope { part mount; }\n\tpart telescope : Telescope;\n\tpart overview;\n" +
		"\tpart def MassReport :> Document {\n\t\t:>> title = \"Report\";\n\t\trep language \"markdown\" /*\n" + body + "\t\t */\n\t}\n}\n"
	resp := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", model), renameOp(target, newName))
	content := resp.Documents[0].Content
	mustParsedSources(t, srv, "report.sysml", content)
	return content
}

// A rename writes each prose link so that it is still the link it was: a name with a
// space between angle brackets, a heading path left alone.
func TestApplyEditsRenameKeepsProseLinksLinks(t *testing.T) {
	srv := mustNewService(t, 10)
	defer srv.Close()
	t.Run("a name with a space", func(t *testing.T) {
		content := renamedProse(t, srv, "\t\t * See [Mount](sysml:telescope.mount).\n", "Demo::Telescope::mount", "'mount base'")
		if want := "[Mount](<sysml:telescope.'mount base'>)"; !strings.Contains(content, want) {
			t.Fatalf("the link is not written %s:\n%s", want, content)
		}
		// Still a link: the next rename finds it.
		again := mustApplied(t, srv, mustParsedSources(t, srv, "report.sysml", content), renameOp("Demo::Telescope::'mount base'", "plate"))
		if want := "[Mount](<sysml:telescope.plate>)"; !strings.Contains(again.Documents[0].Content, want) {
			t.Errorf("the delimited link is not followed to %s:\n%s", want, again.Documents[0].Content)
		}
	})
	t.Run("a heading path named like an element", func(t *testing.T) {
		content := renamedProse(t, srv, "\t\t * # Overview\n\t\t *\n\t\t * ## Mass budget\n\t\t *\n\t\t * See [](sysml:overview.mass_budget).\n", "Demo::overview", "summaryPart")
		if want := "[](sysml:overview.mass_budget)"; !strings.Contains(content, want) {
			t.Errorf("the heading path is not left as %s:\n%s", want, content)
		}
	})
}
