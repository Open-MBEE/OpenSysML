package runtimetools

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"google.golang.org/protobuf/proto"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
)

// ImportModelDiagramInput is the input of import_model_diagram: the ImportDiagramRequest under proto JSON names.
type ImportModelDiagramInput struct {
	ModelInput
	Content         string `json:"content" jsonschema:"the draw.io file's text: a file render_model_view wrote with form drawio and a user edited in draw.io"`
	View            string `json:"view,omitempty" jsonschema:"the view whose page is imported when the file has several (the CLI's -view); the one page's view by default"`
	Inline          bool   `json:"inline,omitempty" jsonschema:"write each placement on its element, where it holds in every view, rather than in the view's body"`
	DryRun          bool   `json:"dryRun,omitempty" jsonschema:"report the edits the file would make, changing nothing (the CLI's -dry-run)"`
	AcceptDocuments bool   `json:"acceptDocuments,omitempty" jsonschema:"accept every edited document in documents when the model has several"`
}

func (g *group) registerImportDiagram(s *mcp.Server) {
	mcp.AddTool(s, &mcp.Tool{
		Name: "import_model_diagram",
		Description: "Import a draw.io file into a model given by modelHash, paths or sources (the ImportDiagram RPC, the CLI's " +
			"-import-diagram with -view and -dry-run; the workspace group's import_diagram imports into the documents under the " +
			"root): the view the page names is rendered again and what differs is applied as one edit, a moved, resized, restyled " +
			"or rerouted cell as DiagramLayout metadata and a retyped label as a rename. `edits` list what was applied, " +
			"`unmatched`, `unknown` and `deleted` the cells left alone, and `notices` why, a refused rename among them; any other " +
			"refusal answers `error` and changes nothing. The edited text comes back as `content` (one document) or `documents` " +
			"with the `modelHash` of the imported model, nothing is written to disk. A dry run answers the edits and the text they amount to, and imports no model. The result " +
			"is the ImportDiagramResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Import a diagram into a model"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ImportModelDiagramInput) (*mcp.CallToolResult, Result, error) {
		req := &pb.ImportDiagramRequest{}
		var resp *pb.ImportDiagramResponse
		res, out, err := g.verify(ctx, in, in.ModelInput, req, func() (proto.Message, error) {
			var err error
			// A replaced picture is read under the workspace root alone, whatever a document is named.
			resp, err = g.svc.ImportDiagramGuarded(ctx, req, func(path string) error {
				_, err := g.root.Resolve(path)
				return err
			})
			return resp, err
		}, func() string {
			var b strings.Builder
			b.WriteString(errorText(resp.GetError()))
			fmt.Fprintf(&b, "%s: %d edit(s)\n", resp.GetView(), len(resp.GetEdits()))
			for _, e := range resp.GetEdits() {
				target := e.GetTarget()
				if target == "" {
					target = "the page"
				}
				if e.GetNewName() != "" {
					fmt.Fprintf(&b, "  %s %s to %s\n", e.GetKind(), target, e.GetNewName())
					continue
				}
				fmt.Fprintf(&b, "  %s about %s\n", e.GetKind(), target)
			}
			for _, name := range resp.GetUnmatched() {
				fmt.Fprintf(&b, "  %s is not in the rendering; its cell is not imported\n", name)
			}
			for _, cell := range resp.GetUnknown() {
				fmt.Fprintf(&b, "  cell %s names no element; it is not imported\n", cell)
			}
			for _, name := range resp.GetDeleted() {
				fmt.Fprintf(&b, "  %s was deleted from the file; the element stays in the model\n", name)
			}
			for _, notice := range resp.GetNotices() {
				fmt.Fprintf(&b, "  %s\n", notice)
			}
			if resp.GetModelHash() != "" {
				fmt.Fprintf(&b, "model hash %s\n", resp.GetModelHash())
			}
			b.WriteString(diagnosticsText(resp.GetDiagnostics()))
			for _, d := range resp.GetDocuments() {
				fmt.Fprintf(&b, "--- %s\n%s", d.GetName(), d.GetContent())
				if !strings.HasSuffix(d.GetContent(), "\n") {
					b.WriteByte('\n')
				}
			}
			return b.String()
		})
		// The imported model's hash stands over the one of a model parsed on the way.
		if hash := resp.GetModelHash(); err == nil && hash != "" {
			out["modelHash"] = hash
		}
		return res, out, err
	})
}
