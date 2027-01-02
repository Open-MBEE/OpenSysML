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

// EditElementsInput is the input of edit_elements: the EditElementsRequest under proto JSON names.
type EditElementsInput struct {
	ModelInput
	Changes         []map[string]any `json:"changes" jsonschema:"the transaction's changes in order, made all or none, each a protojson ElementChange with one arm: {\"set\":{\"element\":ref,\"property\":\"declaredName\" | \"value\" | \"documentation\",\"value\":text}}, {\"create\":{\"handle\":name later changes refer to it by,\"owner\":ref,\"member\":{\"kind\":\"part\",\"name\":..,\"type\":..,...}}} (\"document\" in place of \"owner\" for a root element, beside it to choose among the documents declaring a package), {\"remove\":{\"element\":ref}}; a ref is {\"qualifiedName\":..}, {\"elementId\":..} or {\"created\":handle}, and an element of the model is named as the model parsed names it throughout; what refers to a removed element is removed or rewritten in the same transaction, in any order, an unnamed element is named by its elementId, and the model is validated once, after the last change"`
	Check           bool             `json:"check,omitempty" jsonschema:"report what committing the changes would do and change nothing: no content, documents or modelHash are answered"`
	AcceptDocuments bool             `json:"acceptDocuments,omitempty" jsonschema:"read the edited documents from the documents field, which a model of several documents needs; without it such a model is refused"`
}

func (g *group) registerEditElements(s *mcp.Server) {
	toolkit.AddTool(s, &mcp.Tool{
		Name: "edit_elements",
		Description: "Make a transaction of element changes on a parsed model (the EditElements RPC): set an element's declaredName " +
			"(every reference follows), value or documentation, create an element in an owner, and remove one with what it owns. " +
			"The changes are made in order, all or none: one the model refuses (an unknown element, a removal that leaves a " +
			"reference dangling, a result with new errors) answers `error`, `failure` and the `changeIndex` refused, and nothing " +
			"is changed. With check the report is answered and nothing is kept; without it the edited model is held under " +
			"`modelHash` and its text comes back as `content` (one document) or `documents` for the agent to write, nothing is " +
			"written to disk. `textEdits` say what each change replaced, `created` the id and qualified name of each new element, " +
			"`removed` the ids removed and `findings` the edited model's diagnostics. The result is the EditElementsResponse as " +
			"protojson writes it.",
		Annotations: toolkit.ReadOnly("Edit elements"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in EditElementsInput) (*mcp.CallToolResult, Result, error) {
		req := &pb.EditElementsRequest{}
		var resp *pb.EditElementsResponse
		return g.verify(ctx, in, in.ModelInput, req, func() (proto.Message, error) {
			var err error
			resp, err = g.svc.EditElements(ctx, req)
			return resp, err
		}, func() string { return editElementsText(resp) })
	})
}

// editElementsText reports a transaction: its refusal, or what it changed.
func editElementsText(resp *pb.EditElementsResponse) string {
	var b strings.Builder
	if resp.GetError() != "" {
		fmt.Fprintf(&b, "error: %s (%s", resp.GetError(), resp.GetFailure().String())
		if resp.GetChangeIndex() >= 0 {
			fmt.Fprintf(&b, ", change %d", resp.GetChangeIndex())
		}
		b.WriteString(")\n")
		for _, r := range resp.GetReferrers() {
			fmt.Fprintf(&b, "referrer %s in %s\n", r.GetName(), r.GetDocument())
		}
		b.WriteString(diagnosticsText(resp.GetDiagnostics()))
		return b.String()
	}
	for _, a := range resp.GetTextEdits() {
		fmt.Fprintf(&b, "change %d on %s", a.GetOperationIndex(), a.GetTarget())
		if a.GetDocument() != "" {
			fmt.Fprintf(&b, " in %s", a.GetDocument())
		}
		fmt.Fprintf(&b, ": %q -> %q\n", a.GetOldText(), a.GetNewText())
	}
	for _, c := range resp.GetCreated() {
		fmt.Fprintf(&b, "created %s (%s)\n", c.GetQualifiedName(), c.GetElementId())
	}
	for _, id := range resp.GetRemoved() {
		fmt.Fprintf(&b, "removed %s\n", id)
	}
	b.WriteString(diagnosticsText(resp.GetFindings()))
	if resp.GetModelHash() != "" {
		fmt.Fprintf(&b, "model hash %s\n", resp.GetModelHash())
	}
	for _, d := range resp.GetDocuments() {
		fmt.Fprintf(&b, "--- %s\n%s", d.GetName(), d.GetContent())
		if !strings.HasSuffix(d.GetContent(), "\n") {
			b.WriteByte('\n')
		}
	}
	return b.String()
}
