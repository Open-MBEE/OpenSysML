package runtimetools

import (
	"context"
	"fmt"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	pb "github.com/Open-MBEE/OpenSysML/api/proto"
	"github.com/Open-MBEE/OpenSysML/internal/frontend/mcp/toolkit"
)

// QueryInput is a SysML v2 API & Services Query, or OSLC query text.
type QueryInput struct {
	ModelInput
	Query     map[string]any `json:"query,omitempty" jsonschema:"the standard's Query as protojson writes it: {\"scope\":[qualified names],\"select\":[properties],\"where\":{\"primitive\":{\"property\":\"@type\",\"operator\":\"PRIMITIVE_OPERATOR_EQUAL\",\"value\":[\"PartUsage\"]}},\"orderBy\":[properties]} or a composite {\"composite\":{\"operator\":\"COMPOSITE_OPERATOR_AND\",\"constraint\":[at least two]}}; operators are PRIMITIVE_OPERATOR_EQUAL, _LESS, _LESS_EQUAL, _GREATER, _GREATER_EQUAL, _IN (value is a list) and _INSTANCE_OF (on @type, value names metaclasses); orderBy sorts ascending by each property in turn; empty considers the whole model"`
	OSLCQuery string         `json:"oslcQuery,omitempty" jsonschema:"OSLC Query 3.0 parameter text, instead of query"`
	AsView    bool           `json:"asView,omitempty" jsonschema:"also write the answer as a QVTSView::QueryResult view, in resultView; needs the query_result_view capability"`
}

// RunDocumentQueryInput runs a named document query, or a query expression.
type RunDocumentQueryInput struct {
	ModelInput
	QueryID     string           `json:"queryId,omitempty" jsonschema:"qualified name of the document query, a calc def specializing DocumentQueries::Query; one of queryId and inlineQuery"`
	InlineQuery string           `json:"inlineQuery,omitempty" jsonschema:"a query expression run in place of a named query — the body of such a calc def, e.g. Project(WhereType(Descendants(Named(\"Vehicles\")), \"PartUsage\"), (\"name\", \"mass\")) — with the DocumentQueries library in scope and the model's names reachable; a fault in it is reported at its line and column; needs the inline_document_query capability"`
	Bindings    []map[string]any `json:"bindings,omitempty" jsonschema:"entry-parameter bindings, each a protojson DocumentQueryBinding {\"parameter\":name,\"values\":[DocumentValue]} where a DocumentValue is {\"elementId\":qualified name}, {\"stringValue\":..}, {\"intValue\":\"..\"}, {\"realValue\":..}, {\"boolValue\":..} or {\"object\":{\"path\":\"Garage::car\"}}"`
	AsView      bool             `json:"asView,omitempty" jsonschema:"also write the answer as a QVTSView::QueryResult view, in resultView; needs the query_result_view capability"`
}

// RenderDocumentInput renders a named document.
type RenderDocumentInput struct {
	ModelInput
	DocumentID string `json:"documentId" jsonschema:"qualified name of the document, a part def specializing DocumentQueries::Document"`
	Form       string `json:"form,omitempty" jsonschema:"markdown (the default), html or asciidoc"`
}

// RenderViewInput renders a view.
type RenderViewInput struct {
	ModelInput
	View         string   `json:"view" jsonschema:"a qualified view name, or a #<kind>:<qualified name> pseudo-view targeting an element (#interconnection:Demo::Vehicle, #tree:Demo, #state:Demo::Lamp, #action:Demo::Descend, #sequence:..., #case:..., #requirement:..., #mixed:...)"`
	Ports        string   `json:"ports,omitempty" jsonschema:"minimal (the default) or full: how many of a part's ports are drawn"`
	Show         []string `json:"show,omitempty" jsonschema:"optional notation elements to draw besides those the view's rendering shows, as sysml -render-show takes them: parameter-symbols, port-symbols, compartments, edge-labels, keywords, multiplicities, typings, qualifiers, or all"`
	Compartments string   `json:"compartments,omitempty" jsonschema:"how a tree rendering folds a node's owned members into compartment rows of its parent: positioned (the default), most or ports, as sysml -render-compartments takes them"`
	Roles        string   `json:"roles,omitempty" jsonschema:"how the actors and subjects of cases are drawn: separate (the default, a node for each role of each case) or shared (those with the same name and type in several cases as one node), as sysml -render-roles takes them"`
	Depth        int32    `json:"depth,omitempty" jsonschema:"how many levels of nested elements to draw below each exposed element, overriding the view's own depth; 0 or absent draws every level"`
	Form         string   `json:"form,omitempty" jsonschema:"form to write the rendering in besides its data, as sysml -render-form takes them: text, mermaid, markdown, dot, plantuml, d2, drawio, csv or tsv, and for a QVTSView::QueryResult view markdown, html or asciidoc write it as a document (needs the query_result_view capability); absent writes none"`
	Palette      string   `json:"palette,omitempty" jsonschema:"palette as in sysml -render-palette; Blueprint and Editorial DOT default to okabe-ito, and none disables palette colour"`
	Style        string   `json:"style,omitempty" jsonschema:"drawing style: blueprint (DOT default), editorial (DOT), pilot (Mermaid default and legacy DOT) or cameo (DOT and Mermaid)"`
	Lines        string   `json:"lines,omitempty" jsonschema:"edge routing of the dot or plantuml form, as sysml -render-lines takes them: splines (the default), ortho or polyline"`
	Direction    string   `json:"direction,omitempty" jsonschema:"flow direction of a graph-shaped form: TB, LR, RL or BT; absent leaves each kind's default"`
	Link         string   `json:"link,omitempty" jsonschema:"source link template each node and edge of the written form carries, as sysml -render-link takes it, with placeholders {file}, {line}, {col}, {qname} and {id}"`
	Unplaced     string   `json:"unplaced,omitempty" jsonschema:"where a graph form of a positioned view puts the nodes no layout places, as sysml -render-unplaced takes them: omit (the default) or strip"`
}

// ExportGraphsInput names a behavior to export.
type ExportGraphsInput struct {
	ModelInput
	Subject string `json:"subject" jsonschema:"qualified name of an action or state machine, definition or usage"`
}

func (g *group) registerQueries(s *mcp.Server) {
	toolkit.AddTool(s, &mcp.Tool{
		Name: "query",
		Description: "Select elements of a parsed model with a SysML v2 API & Services Query — scope, select, where, orderBy — or OSLC query " +
			"text (the Query RPC), run as a document-query plan over the model's elements, or over the objects instantiate created " +
			"when @type names an element (rdf:type=elmt:<id>). Each matched element answers its qualified name, metamodel type and " +
			"the properties select asked for; an object answers its path too. A query the service cannot evaluate fails with " +
			"INVALID_ARGUMENT and a QueryOutcome detail rather than answering empty. asView also writes the answer as a QVTSView::QueryResult view, in resultView, and a failed query's error carries its view after resultView:. The result is the QueryResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Query model"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in QueryInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		req := &pb.QueryRequest{}
		if err := unmarshal(in, m.hash, req); err != nil {
			return nil, nil, err
		}
		if req.GetOslcQuery() == "" && req.GetQuery() == nil {
			req.Query = &pb.Query{}
		}
		resp, err := g.svc.Query(g.underRoot(ctx), req)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, queryText(resp))
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "run_document_query",
		Description: "Run a named document query, or a query expression written in inlineQuery in place of a name, with parameter " +
			"bindings and answer its typed rows (the RunDocumentQuery RPC, the REPL's %run-query); asView also writes the answer as a QVTSView::QueryResult view, in resultView, and a failed query's error carries its view after resultView:. The query runs over the model and " +
			"over the objects instantiate created for the same modelHash, which a binding may name. The result is the " +
			"RunDocumentQueryResponse as protojson writes it; the text is the table.",
		Annotations: toolkit.ReadOnly("Run document query"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RunDocumentQueryInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		req := &pb.RunDocumentQueryRequest{}
		if err := unmarshal(in, m.hash, req); err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.RunDocumentQuery(g.underRoot(ctx), req)
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, documentQueryText(resp))
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "render_model_document",
		Description: "Render a named document of a model given by modelHash, paths or sources (the workspace group's render_document renders by name over the root) — a part def specializing DocumentQueries::Document — to Markdown, HTML or AsciiDoc (the " +
			"RenderDocument RPC, the CLI's -render-document), byte for byte what the CLI writes. The text is the rendered document; " +
			"the result is the RenderDocumentResponse as protojson writes it.",
		Annotations: toolkit.ReadOnly("Render document"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RenderDocumentInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.RenderDocument(g.underRoot(ctx), &pb.RenderDocumentRequest{ModelHash: m.hash, DocumentId: in.DocumentID, Form: in.Form})
		if err != nil {
			return nil, nil, toolError(err)
		}
		text := resp.GetMarkdown()
		if text == "" {
			text = resp.GetHtml()
		}
		if text == "" {
			text = resp.GetAsciidoc()
		}
		return answer(resp, m, text)
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "render_model_view",
		Description: "Render a declared view or a targeted pseudo-view of a model given by modelHash, paths or sources as diagram data (the RenderView RPC; the workspace group's render_view renders by name over the root): nodes flattened " +
			"parents first, edges with their ports, table columns and rows, canvas, notes and notices. With `form` the rendering is " +
			"also written as text, Mermaid, Markdown, Graphviz dot, PlantUML, D2, draw.io, CSV or TSV, exactly as `sysml -render` " +
			"writes it; a QVTSView::QueryResult view is written as a document of its header and rows in Markdown, HTML or AsciiDoc. The result is the RenderViewResponse as protojson writes it; the text is the written form, or lists the " +
			"nodes and edges when none is asked for.",
		Annotations: toolkit.ReadOnly("Render view"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in RenderViewInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.RenderView(g.underRoot(ctx), &pb.RenderViewRequest{
			ModelHash: m.hash, View: in.View, Ports: in.Ports, Show: in.Show, Depth: in.Depth, Compartments: in.Compartments, Roles: in.Roles,
			Form: in.Form, Palette: in.Palette, Style: in.Style, Lines: in.Lines,
			Direction: in.Direction, Link: in.Link, Unplaced: in.Unplaced,
		})
		if err != nil {
			return nil, nil, toolError(err)
		}
		if in.Form != "" {
			return answer(resp, m, resp.GetText())
		}
		return answer(resp, m, viewText(resp))
	})

	toolkit.AddTool(s, &mcp.Tool{
		Name: "export_graphs",
		Description: "Export the lowered graph of an action or state machine — the subject's and every behavior it performs — as " +
			"the canonical graphs:<version> JSON external analysis engines read (the ExportGraphs RPC). The result is the " +
			"ExportGraphsResponse as protojson writes it, the JSON in `content`; the text names the subject and version on its first " +
			"line and carries the JSON after it.",
		Annotations: toolkit.ReadOnly("Export graphs"),
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ExportGraphsInput) (*mcp.CallToolResult, Result, error) {
		m, err := g.resolve(ctx, in.ModelInput)
		if err != nil {
			return nil, nil, err
		}
		resp, err := g.svc.ExportGraphs(ctx, &pb.ExportGraphsRequest{ModelHash: m.hash, Subject: in.Subject})
		if err != nil {
			return nil, nil, toolError(err)
		}
		return answer(resp, m, fmt.Sprintf("graphs:%d of %s\n%s", resp.GetVersion(), resp.GetSubject(), resp.GetContent()))
	})
}

// queryText lists the elements a query matched, each with the properties selected.
func queryText(resp *pb.QueryResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d elements\n", len(resp.GetElements()))
	for _, e := range resp.GetElements() {
		if e.GetPath() != "" {
			fmt.Fprintf(&b, "%s ", e.GetPath())
		}
		fmt.Fprintf(&b, "%s (%s)", e.GetId(), e.GetType())
		names := make([]string, 0, len(e.GetProperties()))
		for name := range e.GetProperties() {
			names = append(names, name)
		}
		sortStrings(names)
		for _, name := range names {
			fmt.Fprintf(&b, " %s=%s", name, e.GetProperties()[name])
		}
		b.WriteByte('\n')
	}
	return b.String()
}

// documentQueryText tables the rows a document query answered.
func documentQueryText(resp *pb.RunDocumentQueryResponse) string {
	var b strings.Builder
	columns := make([]string, 0, len(resp.GetColumns()))
	for _, c := range resp.GetColumns() {
		columns = append(columns, c.GetName())
	}
	fmt.Fprintf(&b, "%d rows; columns: element | %s\n", len(resp.GetRows()), strings.Join(columns, " | "))
	for _, row := range resp.GetRows() {
		cells := []string{documentValueText(row.GetElement())}
		for _, cell := range row.GetCells() {
			values := make([]string, 0, len(cell.GetValues()))
			for _, v := range cell.GetValues() {
				values = append(values, documentValueText(v))
			}
			cells = append(cells, strings.Join(values, ", "))
		}
		b.WriteString(strings.Join(cells, " | ") + "\n")
	}
	return b.String()
}

// viewText lists the nodes, edges, rows and notices of a rendered view.
func viewText(resp *pb.RenderViewResponse) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s view %s: %d nodes, %d edges", resp.GetKind(), resp.GetView(), len(resp.GetNodes()), len(resp.GetEdges()))
	if len(resp.GetRows()) > 0 {
		fmt.Fprintf(&b, ", %d rows", len(resp.GetRows()))
	}
	b.WriteByte('\n')
	for _, n := range resp.GetNodes() {
		fmt.Fprintf(&b, "node %s: %s %s", n.GetId(), n.GetKind(), n.GetName())
		if n.GetType() != "" {
			fmt.Fprintf(&b, " : %s", n.GetType())
		}
		if n.GetParent() != "" {
			fmt.Fprintf(&b, " in %s", n.GetParent())
		}
		b.WriteByte('\n')
	}
	for _, e := range resp.GetEdges() {
		fmt.Fprintf(&b, "edge %s -> %s", e.GetFrom(), e.GetTo())
		if e.GetKind() != "" {
			fmt.Fprintf(&b, " (%s)", e.GetKind())
		}
		if e.GetLabel() != "" {
			fmt.Fprintf(&b, " %q", e.GetLabel())
		}
		b.WriteByte('\n')
	}
	if len(resp.GetColumns()) > 0 {
		b.WriteString(strings.Join(resp.GetColumns(), " | ") + "\n")
	}
	for _, r := range resp.GetRows() {
		b.WriteString(strings.Join(r.GetCells(), " | ") + "\n")
	}
	for _, n := range resp.GetNotices() {
		b.WriteString("notice: " + n + "\n")
	}
	return b.String()
}

// documentValueText spells a document-query value as %run-query prints one.
func documentValueText(v *pb.DocumentValue) string {
	if v == nil {
		return ""
	}
	switch k := v.GetKind().(type) {
	case *pb.DocumentValue_ElementId:
		return k.ElementId
	case *pb.DocumentValue_StringValue:
		return fmt.Sprintf("%q", k.StringValue)
	case *pb.DocumentValue_IntValue:
		return fmt.Sprint(k.IntValue)
	case *pb.DocumentValue_RealValue:
		return fmt.Sprint(k.RealValue)
	case *pb.DocumentValue_BoolValue:
		return fmt.Sprint(k.BoolValue)
	case *pb.DocumentValue_Infinity:
		return "*"
	case *pb.DocumentValue_Quantity:
		return quantityText(k.Quantity)
	case *pb.DocumentValue_BigIntValue:
		return k.BigIntValue
	case *pb.DocumentValue_RationalValue:
		return k.RationalValue.GetNumerator() + "/" + k.RationalValue.GetDenominator()
	case *pb.DocumentValue_Verdict:
		return fmt.Sprintf("%s %s on %s: %s", k.Verdict.GetKind(), k.Verdict.GetText(), k.Verdict.GetPath(), k.Verdict.GetVerdict())
	case *pb.DocumentValue_Object:
		if k.Object.GetPath() != "" {
			return k.Object.GetPath()
		}
		return fmt.Sprintf("#%d", k.Object.GetInstanceId())
	case *pb.DocumentValue_State:
		return k.State.GetMachine() + " in " + k.State.GetStatePath()
	case *pb.DocumentValue_Event:
		return k.Event.GetText()
	}
	return ""
}
