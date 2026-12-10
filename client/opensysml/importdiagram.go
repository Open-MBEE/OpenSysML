package opensysml

import (
	"context"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
)

// ImportDiagramOption shapes an ImportDiagram call.
type ImportDiagramOption func(*pb.ImportDiagramRequest)

// ImportDiagramView names the view imported when the file has several pages.
func ImportDiagramView(view string) ImportDiagramOption {
	return func(r *pb.ImportDiagramRequest) { r.View = view }
}

// ImportDiagramInline writes the annotations beside the elements rather than in the view's body.
func ImportDiagramInline() ImportDiagramOption {
	return func(r *pb.ImportDiagramRequest) { r.Inline = true }
}

// ImportDiagramDryRun reports the edits the import would make and the notation
// they amount to, changing nothing.
func ImportDiagramDryRun() ImportDiagramOption {
	return func(r *pb.ImportDiagramRequest) { r.DryRun = true }
}

// ImportDiagramStructure lets the file author the model, as `sysml -import-structure` does: a shape or line
// drawn in draw.io is declared and an element whose cells were deleted is deleted. Needs CapabilityImportDiagramStructure.
func ImportDiagramStructure() ImportDiagramOption {
	return func(r *pb.ImportDiagramRequest) { r.Structure = true }
}

// ImportDiagramAcceptDocuments accepts every edited document of a model of several.
func ImportDiagramAcceptDocuments() ImportDiagramOption {
	return func(r *pb.ImportDiagramRequest) { r.AcceptDocuments = true }
}

// DiagramImportResult is what ImportDiagram answers: the edits the file makes,
// what it shows that no edit carries, and the model the edits made.
type DiagramImportResult struct {
	// View is the view the file draws, by qualified name.
	View  string
	Edits []DiagramEdit
	// Unmatched are elements the file names that the view does not draw, Unknown the ids
	// of cells naming no element, Deleted elements whose cells the file lost; none is edited.
	Unmatched, Unknown, Deleted []string
	// Notices are changes no edit carries, a refused rename among them.
	Notices []string
	// Content is the edited content of a one-document model; Documents every
	// edited document. Both are empty when the file differs in nothing.
	Content   string
	Documents []EditedDocument
	// ModelHash is the imported model's, parsed and cached; "" on a dry run.
	ModelHash string
}

// DiagramEdit is one edit a diagram import makes, from one cell of the file.
type DiagramEdit struct {
	// Kind is the annotation written (Layout, Route, Style, Canvas, Note or Picture), Rename,
	// or with ImportDiagramStructure what the file authors: add, connect or delete.
	Kind string
	// Target is the element's qualified name, an edge's ends, "" for the page, or what an authoring edit does.
	Target string
	// NewName is the name a rename gives the element.
	NewName string
	// Label is the cell's label, Cell its id in the file.
	Label, Cell string
}

// ImportDiagram imports a draw.io file RenderView wrote in the drawio form and
// a user edited, as `sysml -import-diagram` does (import_diagram capability).
func (c *client) ImportDiagram(ctx context.Context, model *Model, drawio string, opts ...ImportDiagramOption) (*DiagramImportResult, error) {
	hash, done, err := c.call(model)
	if err != nil {
		return nil, err
	}
	defer done()
	if err := c.requireCapabilities(ctx, CapabilityImportDiagram); err != nil {
		return nil, err
	}
	req := &pb.ImportDiagramRequest{}
	for _, opt := range opts {
		opt(req)
	}
	req.ModelHash, req.Content = hash, drawio
	if req.Structure {
		// A service without the capability would import the layout alone, so the option is refused here.
		if err := c.requireCapabilities(ctx, CapabilityImportDiagramStructure); err != nil {
			return nil, err
		}
	}
	resp, err := c.caller.importDiagram(ctx, req)
	if err != nil {
		return nil, err
	}
	if resp.Error != "" {
		return nil, &FailureError{Op: "ImportDiagram", Message: resp.Error, Diagnostics: diagnosticsFromProto(resp.Diagnostics)}
	}
	out := &DiagramImportResult{
		View: resp.View, Unmatched: resp.Unmatched, Unknown: resp.Unknown, Deleted: resp.Deleted,
		Notices: resp.Notices, Content: resp.Content, ModelHash: resp.ModelHash,
	}
	for _, e := range resp.Edits {
		out.Edits = append(out.Edits, DiagramEdit{Kind: e.Kind, Target: e.Target, NewName: e.NewName, Label: e.Label, Cell: e.Cell})
	}
	for _, d := range resp.Documents {
		out.Documents = append(out.Documents, EditedDocument{Name: d.Name, Content: d.Content})
	}
	return out, nil
}
