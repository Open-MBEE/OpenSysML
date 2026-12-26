package grpc

import (
	"context"
	"errors"
	"fmt"

	"connectrpc.com/connect"
	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// RenderView renders a declared view or targeted pseudo-view as diagram data.
func (s *Service) RenderView(ctx context.Context, req *pb.RenderViewRequest) (*pb.RenderViewResponse, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := s.requireCapability(CapabilityRenderView); err != nil {
		return nil, err
	}
	stated := renderViewRequest(req)
	if stated.Written() {
		if err := s.requireCapability(CapabilityRenderViewForm); err != nil {
			return nil, err
		}
	}
	if req.Roles != "" && req.Roles != string(view.RolesSeparate) {
		if err := s.requireCapability(CapabilityRenderViewRoles); err != nil {
			return nil, err
		}
	}
	cached, ok := s.cache.Get(req.ModelHash)
	if !ok {
		return nil, statusErrorf(connect.CodeNotFound, msgModelNotFound, req.ModelHash)
	}
	if req.View == "" {
		return nil, statusError(connect.CodeInvalidArgument, "view is required")
	}
	if req.Depth < 0 {
		return nil, statusError(connect.CodeInvalidArgument, (&view.DepthError{Value: fmt.Sprint(req.Depth)}).Error())
	}
	document, documentAsked := queryResultDocumentForm(req.Form)
	if documentAsked {
		stated.Form = ""
	}
	form, options, err := stated.Options()
	if err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}

	worker, release := cached.worker()
	defer release()
	renderer := view.NewRenderer(worker.Model.Semantics(), worker.Model.Resolver(), cachedSourceText(cached))
	renderer.SetDepth(int(req.Depth))
	renderer.SetPictureGuard(pictureGuardOf(ctx))
	if ids := cached.renderElementIDs(); ids != nil {
		renderer.SetElementIDs(ids)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rendering, err := view.RenderNamed(renderer, req.View, cached.LookupDeclared)
	// A caller gone during the rendering gets no answer, and nothing is written for it.
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		var selectionErr *view.SelectionError
		if errors.As(err, &selectionErr) && selectionErr.Kind == view.SelectionNotFound {
			return nil, statusError(connect.CodeNotFound, err.Error())
		}
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	response := renderViewData(cached, rendering.DataWith(options))
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if !s.capabilities.has(CapabilityQueryResultView) {
		response.Header = nil
	}
	if !s.capabilities.has(CapabilityRenderNodeShape) {
		for _, node := range response.Nodes {
			node.Shape = ""
		}
	}
	if documentAsked && len(rendering.Header) > 0 {
		if err := s.requireCapability(CapabilityQueryResultView); err != nil {
			return nil, err
		}
		response.Text, err = queryResultDocument(rendering, document)
		if gone := ctx.Err(); gone != nil {
			return nil, gone
		}
		if err != nil {
			return nil, documentStatus(err)
		}
		return response, nil
	}
	if documentAsked {
		// Another view takes the name as a view form, which html and asciidoc are not.
		if form, err = view.ParseViewForm(req.Form); err != nil {
			return nil, statusError(connect.CodeInvalidArgument, err.Error())
		}
	}
	if form == "" {
		return response, nil
	}
	if options.NeedsSites(form) {
		locate := view.FileLocator(worker.Model.Semantics(), func(doc string) *source.LineIndex {
			if sf := cached.document(doc); sf != nil {
				return sf.Lines()
			}
			return nil
		})
		if form == view.FormDrawio {
			// ImportDiagram reads the file against this export, so both name a declaration the same way.
			locate = documentLocator(cached, worker.Model.Semantics())
		}
		options.Links.Sites = renderer.Sites(locate)
	}
	written, err := rendering.WriteViewWith(ctx, form, options)
	if gone := ctx.Err(); gone != nil {
		return nil, gone
	}
	if err != nil {
		return nil, statusError(connect.CodeInvalidArgument, err.Error())
	}
	response.Text = view.Artifact(written)
	return response, nil
}

// renderViewRequest is the form and the options req states by name.
func renderViewRequest(req *pb.RenderViewRequest) view.Request {
	return view.Request{
		Form: req.Form, Palette: req.Palette, Style: req.Style, Lines: req.Lines,
		Direction: req.Direction, Link: req.Link, Unplaced: req.Unplaced,
		Ports: req.Ports, Compartments: req.Compartments, Roles: req.Roles, Show: req.Show,
	}
}

type renderViewOrigins struct {
	model   *CachedModel
	sources map[string]*source.SourceFile
}

func (o *renderViewOrigins) span(origin view.Origin) *pb.Span {
	if !origin.Located() {
		return nil
	}
	sf := o.sources[origin.Doc]
	if sf == nil {
		if o.model.Library != nil {
			if content, err := o.model.Library.Read(origin.Doc); err == nil {
				sf = source.New(origin.Doc, content)
				o.sources[origin.Doc] = sf
			}
		}
	}
	if sf == nil {
		return &pb.Span{File: origin.Doc}
	}
	return sourceSpanToProto(sf, origin.Span)
}

func renderViewData(model *CachedModel, data view.Data) *pb.RenderViewResponse {
	origins := &renderViewOrigins{
		model:   model,
		sources: make(map[string]*source.SourceFile, len(model.Documents)),
	}
	for _, document := range model.Documents {
		if document.Source != nil {
			origins.sources[document.Source.Name()] = document.Source
		}
	}
	response := &pb.RenderViewResponse{
		View:    data.View,
		Kind:    string(data.Kind),
		Stated:  data.Stated,
		Columns: data.Columns,
		Notices: data.Notices,
		Shown:   data.Shown,
		Nodes:   make([]*pb.RenderNode, 0, len(data.Nodes)),
		Edges:   make([]*pb.RenderEdge, 0, len(data.Edges)),
		Rows:    make([]*pb.RenderRow, 0, len(data.Rows)),
		Notes:   make([]*pb.RenderNote, 0, len(data.Notes)),
	}
	for _, field := range data.Header {
		response.Header = append(response.Header, &pb.RenderHeaderField{Name: field.Name, Value: field.Value})
	}
	if data.Canvas != nil {
		response.Canvas = &pb.RenderCanvas{
			Unit: data.Canvas.Unit, Width: data.Canvas.Width, Height: data.Canvas.Height, HasSize: data.Canvas.HasSize,
		}
	}
	for _, node := range data.Nodes {
		item := &pb.RenderNode{
			Id: node.ID, ElementId: node.ElementID, Kind: node.Kind, Name: node.Name, NameSynthesized: node.NameSynthesized,
			Type: node.Type, Detail: node.Detail, Text: node.Text, StandIn: node.StandIn,
			Parent: node.Parent, Compartment: node.Compartment, Origin: origins.span(node.Origin), Inherited: node.Inherited,
			Arrow: node.Arrow, Parallel: node.Parallel, Shape: string(node.Shape),
		}
		for _, port := range node.Ports {
			item.Ports = append(item.Ports, &pb.RenderPort{
				Id: port.ID, ElementId: port.ElementID, Name: port.Name, Type: port.Type, Direction: port.Direction.String(), Inherited: port.Inherited,
			})
		}
		if node.Geometry != nil {
			item.Geometry = &pb.RenderGeometry{
				X: node.Geometry.X, Y: node.Geometry.Y, Width: node.Geometry.Width, Height: node.Geometry.Height,
				HasSize: node.Geometry.HasSize, Collapsed: node.Geometry.Collapsed, Unplaced: node.Geometry.Unplaced,
				KeywordHidden: node.Geometry.Hidden.Keyword,
			}
		}
		if node.Style != nil {
			item.Style = renderStyleData(node.Style)
		}
		response.Nodes = append(response.Nodes, item)
	}
	for _, edge := range data.Edges {
		item := &pb.RenderEdge{
			From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort,
			Label: edge.Text(), Name: edge.Name, Kind: edge.Kind.String(), Origin: origins.span(edge.Origin), ElementId: edge.ElementID,
		}
		for _, point := range edge.Route {
			item.Route = append(item.Route, &pb.RenderPoint{X: point.X, Y: point.Y})
		}
		if edge.Style != nil {
			item.Style = renderStyleData(edge.Style)
		}
		response.Edges = append(response.Edges, item)
	}
	for _, row := range data.Rows {
		response.Rows = append(response.Rows, &pb.RenderRow{Cells: row.Cells, Origin: origins.span(row.Origin)})
	}
	for _, note := range data.Notes {
		response.Notes = append(response.Notes, &pb.RenderNote{
			Text: note.Text, Anchor: note.Anchor, EdgeFrom: note.EdgeFrom, EdgeTo: note.EdgeTo,
			X: note.X, Y: note.Y, Width: note.Width, Height: note.Height, HasSize: note.HasSize,
			Origin: origins.span(note.Origin),
		})
	}
	if data.Frame != nil {
		response.Frame = &pb.RenderFrame{Name: data.Frame.Name, Type: data.Frame.Type,
			Exposes: data.Frame.Exposes, Filters: data.Frame.Filters, Annotations: data.Frame.Annotations}
	}
	if response.Notices == nil {
		response.Notices = []string{}
	}
	return response
}

func renderStyleData(style *view.Style) *pb.RenderStyle {
	if style == nil {
		return nil
	}
	return &pb.RenderStyle{
		Fill: style.Fill, Line: style.Line, LineWidth: style.LineWidth, Text: style.Text, Font: style.Font, FontSize: style.FontSize,
		Bold: style.Bold, Italic: style.Italic,
	}
}
