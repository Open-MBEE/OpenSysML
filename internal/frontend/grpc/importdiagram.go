package grpc

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/check/edit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ImportDiagram imports a draw.io file the drawio form wrote and a user edited, as
// `sysml -import-diagram` does; a file the model refuses leaves the model as it was.
func (s *Service) ImportDiagram(ctx context.Context, req *pb.ImportDiagramRequest) (*pb.ImportDiagramResponse, error) {
	return s.ImportDiagramGuarded(ctx, req, nil)
}

// ImportDiagramGuarded is ImportDiagram for a caller in this process that confines file reads:
// guard refuses a replaced picture's file before the import opens it, and nil refuses none.
func (s *Service) ImportDiagramGuarded(ctx context.Context, req *pb.ImportDiagramRequest, guard func(path string) error) (*pb.ImportDiagramResponse, error) {
	if err := s.requireCapability(CapabilityImportDiagram); err != nil {
		return nil, err
	}
	if req.ModelHash == "" {
		return nil, statusError(connect.CodeInvalidArgument, "model_hash is required")
	}
	if req.Content == "" {
		return nil, statusError(connect.CodeInvalidArgument, "content is required: the draw.io file's text")
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound,
			"model %s is no longer cached: parse it again before importing into it", req.ModelHash)
	}
	documents := s.capabilities.has(CapabilityEditDocuments)
	if !documents && len(cached.Documents) != 1 {
		return nil, statusErrorf(connect.CodeFailedPrecondition,
			"the model has %d documents, and this service edits one alone: it lacks the %s capability",
			len(cached.Documents), CapabilityEditDocuments)
	}
	if err := acceptsDocuments(cached, req.AcceptDocuments); err != nil {
		return nil, err
	}
	file, err := view.ReadDrawio([]byte(req.Content), req.View)
	if err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	imp, err := importedDiagram(ctx, cached, file, guard)
	if err != nil {
		return nil, err
	}
	target, err := editedDocument(cached, diagramImportDocument(imp))
	if err != nil {
		return nil, err
	}
	result, err := edit.ImportDrawio(imp, req.Inline, func(ops []edit.Operation) (*edit.Result, error) {
		return edit.Apply(s.editModel(ctx, cached, target), ops)
	})
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	resp := &pb.ImportDiagramResponse{View: imp.View, Edits: diagramEdits(imp), Unmatched: imp.Unmatched, Deleted: imp.Deleted, Notices: imp.Notices}
	for _, cell := range imp.Unknown {
		resp.Unknown = append(resp.Unknown, cell.ID)
	}
	if err != nil {
		var refusal *edit.Error
		if !errors.As(err, &refusal) {
			return nil, statusErrorf(connect.CodeInternal, "import diagram: %v", err)
		}
		resp.Error = diagramRefusal(imp, refusal)
		diagnosed := refusal.Diagnosed
		if diagnosed == nil {
			diagnosed = target.Source
		}
		for _, d := range refusal.Diagnostics {
			resp.Diagnostics = append(resp.Diagnostics, DiagnosticToProto(d, diagnosed))
		}
		s.filterDiagnosticCapabilities(resp.Diagnostics)
		return resp, nil
	}
	if len(imp.Edits) == 0 {
		if !req.DryRun {
			resp.ModelHash = req.ModelHash
		}
		return resp, nil
	}
	inputs, byName := modelInputs(cached)
	replaceEdited(inputs, byName, target.Source.Name(), result)
	for i, doc := range cached.Documents {
		if inputs[i].content != string(doc.Source.Bytes()) {
			resp.Documents = append(resp.Documents, &pb.EditedDocument{Name: inputs[i].name, Content: inputs[i].content})
		}
	}
	if len(cached.Documents) == 1 && len(resp.Documents) == 1 {
		resp.Content = resp.Documents[0].Content
	}
	if !documents {
		resp.Documents = nil
	}
	if req.DryRun {
		return resp, nil
	}
	hash, model, err := s.parseModelKeeping(ctx, inputs, cached.Mode, true, false)
	if gone := callerGone(ctx, err); gone != nil {
		return nil, gone
	}
	if err != nil {
		return nil, err
	}
	s.cache.Add(hash, model)
	resp.ModelHash = hash
	return resp, nil
}

// importedDiagram renders the view the file draws as the export rendered it and
// reads what the file changed against that rendering.
func importedDiagram(ctx context.Context, cached *CachedModel, file *view.DrawioFile, guard func(path string) error) (*view.DrawioImport, error) {
	worker, release := cached.worker()
	defer release()
	renderer := view.NewRenderer(worker.Model.Semantics(), worker.Model.Resolver(), cachedSourceText(cached))
	if ids := cached.renderElementIDs(); ids != nil {
		renderer.SetElementIDs(ids)
	}
	rendering, err := view.RenderNamed(renderer, file.View, cached.LookupDeclared)
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		var selectionErr *view.SelectionError
		if errors.As(err, &selectionErr) && selectionErr.Kind == view.SelectionNotFound {
			// Not NOT_FOUND, which is the model gone from the cache: the model is held and lacks the file's view.
			return nil, statusError(connect.CodeFailedPrecondition, err.Error())
		}
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	sites := renderer.Sites(view.FileLocator(worker.Model.Semantics(), func(doc string) *source.LineIndex {
		if sf := cached.document(doc); sf != nil {
			return sf.Lines()
		}
		return nil
	}))
	imp, err := rendering.ImportDrawio(file, view.Options{Links: view.Links{Sites: sites}, PictureGuard: guard})
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	return imp, nil
}

// diagramImportDocument names the document the edits are applied through: the one
// declaring the first edited element, else "" for the model's first.
func diagramImportDocument(imp *view.DrawioImport) string {
	for _, e := range imp.Edits {
		if e.Origin.Located() {
			return e.Origin.Doc
		}
	}
	return ""
}

// diagramEdits reports each edit of the import by its kind, target and cell.
func diagramEdits(imp *view.DrawioImport) []*pb.DiagramEdit {
	edits := make([]*pb.DiagramEdit, 0, len(imp.Edits))
	for _, e := range imp.Edits {
		edits = append(edits, &pb.DiagramEdit{Kind: e.Kind.String(), Target: diagramEditTarget(e), NewName: e.NewName, Label: e.Label, Cell: e.Cell})
	}
	return edits
}

// diagramEditTarget names what an edit is about: the element, the edge's ends, or "" for the page.
func diagramEditTarget(e view.DrawioEdit) string {
	switch {
	case e.Kind == view.DrawioEditCanvas:
		return ""
	case e.Edge != nil:
		return e.Edge.String()
	}
	return e.FQN
}

// diagramRefusal words a refused import by the edit the model refused, when it names one.
func diagramRefusal(imp *view.DrawioImport, refusal *edit.Error) string {
	if i := refusal.OperationIndex; i >= 0 && i < len(imp.Edits) {
		e := imp.Edits[i]
		target := diagramEditTarget(e)
		switch {
		case e.Kind == view.DrawioEditCanvas:
			target = "the page"
		case target == "":
			target = strings.ReplaceAll(e.Label, "\n", " ")
		}
		return fmt.Sprintf("%s is not imported: %s", target, refusal.Message)
	}
	return "not imported: " + refusal.Message
}
