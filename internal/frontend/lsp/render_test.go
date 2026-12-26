//go:build !sysml_lsp_core

package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.lsp.dev/jsonrpc2"
	"go.lsp.dev/protocol"
	"go.lsp.dev/uri"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/engine"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// renderModel declares one view per rendering kind this package produces, over a
// model that has parts to connect, a state machine and an action flow, so a
// rendering of each kind has something in it.
const renderModel = `package Kit {
	part def Widget {
		part cog : Cog;
		part gear : Cog;
		connect cog to gear;
	}
	part def Cog;
	part def Person;
	use case def Inspection {
		actor operator : Person;
	}

	state def WidgetStates {
		entry; then off;
		state off;
		state running;
		transition first off then running;
	}

	action def Assemble {
		action cut;
		action fit;
		first cut then fit;
	}
}

package KitViews {
	private import Views::*;
	private import StandardViewDefinitions::*;
	private import OpenSysMLRenderings::*;

	view widgetTree {
		expose Kit::Widget;
	}

	view widgetParts : InterconnectionView {
		expose Kit::Widget;
	}

	view widgetStates : StateTransitionView {
		expose Kit::WidgetStates;
	}

	view widgetActions : ActionFlowView {
		expose Kit::Assemble;
	}

	view widgetTable : GridView {
		expose Kit::Widget;
	}

	view def WidgetRelationshipMatrix :> GridView {
		filter @SysML::ConnectionUsage;
	}
	view widgetMatrix : WidgetRelationshipMatrix {
		expose Kit::Widget::**;
	}

	view widgetSequence : SequenceView {
		expose Kit::Widget;
	}

	view widgetCases {
		expose Kit::Inspection;
		render asCaseDiagram;
	}

	view widgetMixed {
		expose Kit;
		render asMixedDiagram;
	}

	view widgetGeometry : GeometryView {
		expose Kit::Widget;
	}
}
`

// recorder is a client that records diagnostics and custom notifications in the
// order they were sent, so their ordering is testable.
type recorder struct {
	baseClient
	mu   sync.Mutex
	sent []string
}

func (r *recorder) PublishDiagnostics(ctx context.Context, params *protocol.PublishDiagnosticsParams) error {
	r.record("publishDiagnostics")
	return nil
}

func (r *recorder) Notify(ctx context.Context, method string, params interface{}) error {
	r.record(method)
	return nil
}

func (r *recorder) record(what string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sent = append(r.sent, what)
}

func (r *recorder) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.sent...)
}

// renderServer is a server holding one open document, as a session of an
// editor speaking the cross-document diagram contract does.
func renderServer(t *testing.T, name, src string) (*Server, uri.URI) {
	t.Helper()
	s := initializedServer(t, map[string]any{CrossDocumentCapability: true})
	docURI := testDocURI(t, name)
	if err := s.DidOpen(context.Background(), &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{
			URI: docURI, LanguageID: "sysml", Version: 1, Text: src,
		},
	}); err != nil {
		t.Fatalf("DidOpen err = %v", err)
	}
	return s, docURI
}

// initializedServer is a server a client initialized with those experimental
// capabilities, none for a client predating them.
func initializedServer(t *testing.T, experimental map[string]any) *Server {
	t.Helper()
	s := NewServer(model.NewWorkspace())
	s.client = &recorder{}
	var caps protocol.ClientCapabilities
	if experimental != nil {
		caps.Experimental = mustLSPAny(t, experimental)
	}
	if _, err := s.Initialize(context.Background(), &protocol.InitializeParams{Capabilities: caps}); err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	return s
}

// call dispatches a custom request the way a served session does, through the
// handler chain, and returns the raw result the client would receive.
func call(t *testing.T, s *Server, method string, params any) (json.RawMessage, error) {
	t.Helper()
	d := newDispatcher(t, s.debugHandler(s.renderHandler(s.relatedHandler(s.importDiagramHandler(s.modelEditHandler(func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
		t.Errorf("%s was not handled: it fell through to the next handler", req.Method())
		return nil, jsonrpc2.ErrMethodNotFound
	}))))))
	return d.call(context.Background(), method, params)
}

// render is one opensysml/render request, decoded.
func render(t *testing.T, s *Server, docURI uri.URI, viewName string) *RenderResult {
	return renderWithLinkTemplate(t, s, docURI, viewName, "")
}

func renderWithLinkTemplate(t *testing.T, s *Server, docURI uri.URI, viewName, template string) *RenderResult {
	t.Helper()
	return renderShowing(t, s, docURI, viewName, template, nil)
}

// renderShowing renders with the optional notation elements show names drawn too.
func renderShowing(t *testing.T, s *Server, docURI uri.URI, viewName, template string, show []string) *RenderResult {
	t.Helper()
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         viewName,
		LinkTemplate: template,
		Show:         show,
	})
	if err != nil {
		t.Fatalf("render %q: %v", viewName, err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	return &out
}

func TestRenderWritesSourceLinks(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	template := "https://example.test/src/{file}#L{line}:{col}"
	params, err := json.Marshal(RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		LinkTemplate: template,
	})
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(params, &wire); err != nil {
		t.Fatal(err)
	}
	if wire["linkTemplate"] != template {
		t.Errorf("wire linkTemplate = %v, want %q", wire["linkTemplate"], template)
	}
	out := renderWithLinkTemplate(t, s, docURI, "KitViews::widgetTree", template)
	if !strings.Contains(out.Artifact, `click n0 href "https://example.test/src/`) ||
		!strings.Contains(out.Artifact, "#L") {
		t.Errorf("render artifact lacks source links:\n%s", out.Artifact)
	}
}

// Every rendering kind this package produces is served over the protocol, with
// the artifact a client draws and the nodes it is made of.
func TestRenderServesEverySupportedKind(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	cases := []struct {
		view string
		kind view.Kind
		form view.Form
	}{
		{"KitViews::widgetTree", view.KindTree, view.FormMermaid},
		{"KitViews::widgetParts", view.KindInterconnection, view.FormMermaid},
		{"KitViews::widgetStates", view.KindState, view.FormMermaid},
		{"KitViews::widgetActions", view.KindAction, view.FormMermaid},
		{"KitViews::widgetTable", view.KindTable, view.FormMarkdown},
		{"KitViews::widgetMatrix", view.KindMatrix, view.FormMarkdown},
		{"KitViews::widgetSequence", view.KindSequence, view.FormMermaid},
		{"KitViews::widgetCases", view.KindCase, view.FormMermaid},
		{"KitViews::widgetMixed", view.KindMixed, view.FormMermaid},
	}
	for _, tc := range cases {
		t.Run(string(tc.kind), func(t *testing.T) {
			out := render(t, s, docURI, tc.view)
			if out.View != tc.view {
				t.Errorf("view = %q, want %q", out.View, tc.view)
			}
			if out.Kind != string(tc.kind) {
				t.Errorf("kind = %q, want %q", out.Kind, tc.kind)
			}
			if out.Form != string(tc.form) {
				t.Errorf("form = %q, want %q", out.Form, tc.form)
			}
			if strings.TrimSpace(out.Artifact) == "" {
				t.Error("artifact is empty")
			}
			if out.Version != 1 {
				t.Errorf("version = %d, want the version the document was opened at", out.Version)
			}
			if tc.kind.Tabular() {
				if len(out.Rows) == 0 {
					t.Errorf("a %s rendering carries no rows", tc.kind)
				}
				return
			}
			if len(out.Nodes) == 0 {
				t.Fatalf("%s rendering carries no nodes", tc.kind)
			}
			located := 0
			for _, node := range out.Nodes {
				if node.Origin == nil {
					continue
				}
				located++
				if node.Origin.URI != docURI {
					t.Errorf("node %q is located in %q, want %q", node.ID, node.Origin.URI, docURI)
				}
			}
			if located == 0 {
				t.Errorf("no node of the %s rendering is located in the source", tc.kind)
			}
		})
	}
	for _, tc := range []struct {
		spec string
		kind view.Kind
	}{
		{"#case", view.KindCase},
		{"#mixed", view.KindMixed},
		{"#case:Kit::Inspection", view.KindCase},
		{"#mixed:Kit::WidgetStates", view.KindMixed},
	} {
		out := render(t, s, docURI, tc.spec)
		if out.Kind != string(tc.kind) || out.Form != string(view.FormMermaid) {
			t.Errorf("%s rendering = kind %q form %q", tc.spec, out.Kind, out.Form)
		}
		if strings.TrimSpace(out.Artifact) == "" || len(out.Nodes) == 0 {
			t.Errorf("%s rendering is empty: %+v", tc.spec, out)
		}
	}
}

func TestRenderMatrixPseudoView(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "#matrix:Kit::Widget",
	})
	if err != nil {
		t.Fatalf("render matrix pseudo-view: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if out.Kind != string(view.KindMatrix) || out.Form != string(view.FormMarkdown) ||
		!strings.Contains(out.Artifact, "| Source / Target |") {
		t.Errorf("matrix pseudo-view = kind %q, form %q, artifact:\n%s", out.Kind, out.Form, out.Artifact)
	}
}

// A node's origin is the range of the declaration it was built from, so clicking
// it lands on that declaration.
func TestRenderOriginsLocateTheDeclaration(t *testing.T) {
	t.Parallel()
	src := "package Kit {\n\tpart def Widget {\n\t\tpart cog : Cog;\n\t}\n\tpart def Cog;\n}\n"
	s, docURI := renderServer(t, "kit.sysml", src)
	out := render(t, s, docURI, "#tree")
	for _, node := range out.Nodes {
		if node.Name != "cog" {
			continue
		}
		if node.Origin == nil {
			t.Fatal("the node for cog carries no origin")
		}
		// `part cog : Cog;` is the third line, indented by one tab.
		if node.Origin.Range.Start.Line != 2 || node.Origin.Range.Start.Character != 2 {
			t.Fatalf("origin starts at %+v, want line 2 character 2", node.Origin.Range.Start)
		}
		// The selection range is `cog` alone, so clicking selects the name
		// rather than the whole declaration.
		sel := node.Origin.SelectionRange
		if sel == nil {
			t.Fatal("the node for cog carries no selection range")
		}
		if sel.Start.Line != 2 || sel.Start.Character != 7 || sel.End.Character != 10 {
			t.Fatalf("selection range = %+v, want `cog` on line 2", *sel)
		}
		return
	}
	t.Fatalf("the #tree rendering has no node for cog: %+v", out.Nodes)
}

// A tree carries the relationship edges between its nodes — a specialization
// and a composition here — each joining node IDs of the same response. The
// composition stands for the part usage, so it is identified by that usage's
// FQN and a Route about the usage steers it; the specialization is a clause of
// the specializing definition, no member of its own, so it carries neither an
// FQN nor a declaration range, and the client routes it itself.
func TestRenderTreeCarriesRelationshipEdges(t *testing.T) {
	t.Parallel()
	src := "package Kit {\n\tpart def Widget {\n\t\tpart cogs[2] : Cog;\n\t}\n\tpart def Cog;\n\tpart def Gear :> Cog;\n}\n"
	s, docURI := renderServer(t, "kit.sysml", src)
	out := renderShowing(t, s, docURI, "#tree", "", []string{"typings", "multiplicities"})
	ids := map[string]string{}
	for _, node := range out.Nodes {
		ids[node.ID] = node.Name
	}
	type edge struct{ from, to, kind, label, fqn string }
	var got []edge
	for _, e := range out.Edges {
		if _, ok := ids[e.From]; !ok {
			t.Errorf("edge %s->%s leaves a node the response lacks", e.From, e.To)
		}
		if _, ok := ids[e.To]; !ok {
			t.Errorf("edge %s->%s reaches a node the response lacks", e.From, e.To)
		}
		got = append(got, edge{ids[e.From], ids[e.To], e.Kind, e.Label, e.FQN})
		if e.Origin == nil || e.Origin.Range.Start.Line == 0 {
			t.Errorf("edge %s->%s carries no origin to navigate to: %+v", e.From, e.To, e.Origin)
		}
		if e.Kind == "specialization" && e.Declaration != nil {
			t.Errorf("the specialization carries a declaration range %+v; it is no member a route can target", *e.Declaration)
		}
		if len(e.Route) != 0 {
			t.Errorf("edge %s->%s is routed %v with no Route annotation", e.From, e.To, e.Route)
		}
	}
	want := []edge{
		{"Kit::Widget", "cogs", "composition", "[2]", "Kit::Widget::cogs"},
		{"cogs", "Kit::Cog", "typing", "", ""},
		{"Kit::Gear", "Kit::Cog", "specialization", "", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("edges = %+v, want %+v", got, want)
	}
}

// A node carries its declared type as a field of its own, so a client never
// parses the detail — which holds only the notes — to recover it.
func TestRenderNodesCarryTheTypeApartFromTheDetail(t *testing.T) {
	t.Parallel()
	src := "package Kit {\n\tpart def Widget {\n\t\tpart cog : Cog;\n\t\tpart gear;\n\t}\n\tpart def Cog;\n}\n"
	s, docURI := renderServer(t, "kit.sysml", src)
	out := renderShowing(t, s, docURI, "#tree", "", []string{"typings", "multiplicities"})
	want := map[string]RenderNode{
		"Kit::Widget": {Kind: "part def"},
		"cog":         {Kind: "part", Type: "Cog"},
		"gear":        {Kind: "part"},
	}
	for _, node := range out.Nodes {
		expected, ok := want[node.Name]
		if !ok {
			continue
		}
		delete(want, node.Name)
		if node.Kind != expected.Kind || node.Type != expected.Type || node.Detail != "" {
			t.Errorf("node %s = kind %q type %q detail %q, want kind %q type %q and no detail",
				node.Name, node.Kind, node.Type, node.Detail, expected.Kind, expected.Type)
		}
	}
	for name := range want {
		t.Errorf("the #tree rendering has no node named %s: %+v", name, out.Nodes)
	}
	wire, err := json.Marshal(out.Nodes)
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{`"type":"Cog"`, `"type":""`, `"detail":""`} {
		if !strings.Contains(string(wire), field) {
			t.Errorf("the wire form lacks %s:\n%s", field, wire)
		}
	}
}

// TestRenderNodesCarryTheAbstractKeyword pins the diagram payload's kind as the
// notation writes it: `abstract part def`, `abstract part`, `variation part def`.
func TestRenderNodesCarryTheAbstractKeyword(t *testing.T) {
	t.Parallel()
	src := "package Kit {\n\tabstract part def Widget {\n\t\tabstract part cog : Cog;\n\t\tpart gear;\n\t}\n\tpart def Cog;\n\tvariation part def Cogs :> Cog;\n}\n"
	s, docURI := renderServer(t, "kit.sysml", src)
	out := renderShowing(t, s, docURI, "#tree", "", []string{"typings"})
	want := map[string]string{
		"Kit::Widget": "abstract part def",
		"cog":         "abstract part",
		"gear":        "part",
		"Kit::Cog":    "part def",
		"Kit::Cogs":   "variation part def",
	}
	for _, node := range out.Nodes {
		kind, ok := want[node.Name]
		if !ok {
			continue
		}
		delete(want, node.Name)
		if node.Kind != kind || node.Notation != kind {
			t.Errorf("node %s = kind %q notation %q, want %q", node.Name, node.Kind, node.Notation, kind)
		}
	}
	for name := range want {
		t.Errorf("the #tree rendering has no node named %s: %+v", name, out.Nodes)
	}
}

// A behavior rendering serves the type of a typed action or state usage the same
// way, apart from the notes the detail holds.
func TestRenderBehaviorNodesCarryTheTypeApartFromTheDetail(t *testing.T) {
	t.Parallel()
	src := "package Ops {\n" +
		"\taction def Warm;\n" +
		"\taction run {\n\t\tfirst start;\n\t\taction warm : Warm;\n\t\tsuccession first start then warm;\n\t}\n" +
		"\tstate def Heating;\n" +
		"\tstate def Boiler {\n\t\tentry; then idle;\n\t\tstate idle;\n\t\tstate heating : Heating;\n" +
		"\t\ttransition first idle then heating;\n\t}\n" +
		"}\n"
	s, docURI := renderServer(t, "ops.sysml", src)
	want := map[string]RenderNode{
		"warm":    {Kind: "action", Type: "Warm"},
		"start":   {Kind: "initial"},
		"heating": {Kind: "state", Type: "Heating"},
		"idle":    {Kind: "state", Detail: "initial"},
	}
	for view, field := range map[string]string{"#action:Ops::run": `"type":"Warm"`, "#state:Ops::Boiler": `"type":"Heating"`} {
		out := renderShowing(t, s, docURI, view, "", []string{"typings", "multiplicities"})
		for _, node := range out.Nodes {
			expected, ok := want[node.Name]
			if !ok {
				continue
			}
			delete(want, node.Name)
			if node.Kind != expected.Kind || node.Type != expected.Type || node.Detail != expected.Detail {
				t.Errorf("%s: node %s = kind %q type %q detail %q, want kind %q type %q detail %q", view,
					node.Name, node.Kind, node.Type, node.Detail, expected.Kind, expected.Type, expected.Detail)
			}
		}
		wire, err := json.Marshal(out.Nodes)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(wire), field) || !strings.Contains(string(wire), `"type":""`) {
			t.Errorf("%s: the wire form lacks %s beside an empty type:\n%s", view, field, wire)
		}
	}
	for name := range want {
		t.Errorf("no behavior rendering has a node named %s", name)
	}
}

// A pseudo-view renders a document that declares no view, and says so.
// A model begun from its diagram is a package declaring nothing yet: the tree draws
// it, so that the first member can be added to its node.
func TestRenderPseudoViewDrawsAPackageDeclaringNothing(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "begun.sysml", "package Vehicle;\npackage Parts {\n\tpart def Car;\n}\n")
	out := render(t, s, docURI, "#tree")
	var drawn []string
	for _, node := range out.Nodes {
		drawn = append(drawn, node.FQN)
		if !node.DeclaredHere {
			t.Errorf("%s is not marked declared here, so no edit reaches it", node.FQN)
		}
	}
	if want := []string{"Vehicle", "Parts::Car"}; !slices.Equal(drawn, want) {
		t.Errorf("drawn = %v, want %v: an empty package stands for itself, any other for its members", drawn, want)
	}
}

func TestRenderPseudoViewOfADocumentWithNoViews(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "plain.sysml", "package Kit {\n\tpart def Widget {\n\t\tpart cog : Cog;\n\t}\n\tpart def Cog;\n}\n")
	out := render(t, s, docURI, "#tree")
	if out.Kind != string(view.KindTree) {
		t.Errorf("kind = %q, want %q", out.Kind, view.KindTree)
	}
	if out.View != "" {
		t.Errorf("view = %q, want empty: no view was declared", out.View)
	}
	if !strings.Contains(out.Stated, "no view declared") {
		t.Errorf("stated = %q, want it to say no view was declared", out.Stated)
	}

	// The same document without a view named is refused, pointing at pseudo-views.
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
	}); err == nil || !strings.Contains(err.Error(), "#tree") {
		t.Errorf("err = %v, want it to point at a pseudo-view", err)
	}
}

// A view name no longer in the document is refused with a message naming it,
// which is what a panel holding a stale pick receives.
func TestRenderRefusesAStaleViewName(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::goneView",
	}); err == nil || !strings.Contains(err.Error(), "no view named KitViews::goneView") {
		t.Errorf("err = %v, want it to say there is no such view", err)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri.File("gone.sysml")},
	}); err == nil || !strings.Contains(err.Error(), "no such document") {
		t.Errorf("err = %v, want it to say there is no such document", err)
	}
}

// An unsupported rendering kind is refused with the reason, and the view stays
// in the listing so a panel can say why it cannot be drawn.
func TestRenderAndViewsReportAnUnsupportedKind(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	_, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetGeometry",
	})
	if err == nil || !strings.Contains(err.Error(), "geometry rendering") {
		t.Fatalf("err = %v, want it to say a geometry rendering is not supported", err)
	}

	raw, err := call(t, s, MethodViews, &ViewsParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
	})
	if err != nil {
		t.Fatalf("views: %v", err)
	}
	var listing ViewsResult
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatalf("decode views result: %v", err)
	}
	if !slices.Equal(listing.PseudoViews, view.PseudoViewSpecs()) {
		t.Errorf("pseudoViews = %v, want %v", listing.PseudoViews, view.PseudoViewSpecs())
	}
	if !slices.Contains(listing.PseudoViews, "#sequence") {
		t.Errorf("pseudoViews = %v, want it to contain #sequence", listing.PseudoViews)
	}
	if !slices.Contains(listing.PseudoViews, "#matrix") {
		t.Errorf("pseudoViews = %v, want it to contain #matrix", listing.PseudoViews)
	}
	if len(listing.Views) != 11 {
		t.Fatalf("listed %d views, want 11: %+v", len(listing.Views), listing.Views)
	}
	kinds := map[string]ViewInfo{}
	for _, info := range listing.Views {
		kinds[info.Name] = info
	}
	for name, kind := range map[string]view.Kind{
		"KitViews::WidgetRelationshipMatrix": view.KindMatrix,
		"KitViews::widgetTree":               view.KindTree,
		"KitViews::widgetParts":              view.KindInterconnection,
		"KitViews::widgetStates":             view.KindState,
		"KitViews::widgetActions":            view.KindAction,
		"KitViews::widgetTable":              view.KindTable,
		"KitViews::widgetMatrix":             view.KindMatrix,
		"KitViews::widgetSequence":           view.KindSequence,
	} {
		info, ok := kinds[name]
		if !ok {
			t.Fatalf("%s is not listed", name)
		}
		if info.Kind != string(kind) || !info.Supported {
			t.Errorf("%s: kind = %q supported = %v, want %q supported", name, info.Kind, info.Supported, kind)
		}
	}
	geometry := kinds["KitViews::widgetGeometry"]
	if geometry.Supported {
		t.Error("the geometry view is listed as supported")
	}
	if !strings.Contains(geometry.Reason, "geometry rendering") {
		t.Errorf("reason = %q, want it to say a geometry rendering is not supported", geometry.Reason)
	}
}

// Each listed view carries the range of its declaration and of its name in the
// document, in LSP positions, so a client can tell which view the cursor is in.
func TestViewsLocateEachDeclaration(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodViews, &ViewsParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
	})
	if err != nil {
		t.Fatalf("views: %v", err)
	}
	var listing ViewsResult
	if err := json.Unmarshal(raw, &listing); err != nil {
		t.Fatalf("decode views result: %v", err)
	}
	lines := strings.Split(renderModel, "\n")
	text := func(r protocol.Range) string {
		if r.Start.Line != r.End.Line {
			return strings.Join(append([]string{lines[r.Start.Line][r.Start.Character:]}, lines[r.Start.Line+1:r.End.Line]...), "\n") +
				"\n" + lines[r.End.Line][:r.End.Character]
		}
		return lines[r.Start.Line][r.Start.Character:r.End.Character]
	}
	for _, info := range listing.Views {
		if info.Range == nil || info.SelectionRange == nil {
			t.Fatalf("%s: range = %v selectionRange = %v, want both", info.Name, info.Range, info.SelectionRange)
		}
		short := strings.TrimPrefix(info.Name, "KitViews::")
		if got := text(*info.SelectionRange); got != short {
			t.Errorf("%s: selectionRange covers %q, want %q", info.Name, got, short)
		}
		decl := text(*info.Range)
		if !(strings.HasPrefix(decl, "view "+short) || strings.HasPrefix(decl, "view def "+short)) || !strings.HasSuffix(decl, "}") {
			t.Errorf("%s: range covers %q, want the whole view declaration", info.Name, decl)
		}
	}
	// Two declarations never overlap, so a cursor is in at most one of them.
	before := func(a, b protocol.Position) bool {
		return a.Line < b.Line || (a.Line == b.Line && a.Character <= b.Character)
	}
	for i, a := range listing.Views {
		for _, b := range listing.Views[i+1:] {
			if !before(a.Range.End, b.Range.Start) && !before(b.Range.End, a.Range.Start) {
				t.Errorf("%s and %s overlap: %v and %v", a.Name, b.Name, *a.Range, *b.Range)
			}
		}
	}
}

// A form the writer does not know is refused rather than silently replaced, and
// a known one is honored.
func TestRenderHonorsTheFormAsked(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormText),
	})
	if err != nil {
		t.Fatalf("render as text: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if out.Form != string(view.FormText) {
		t.Errorf("form = %q, want %q", out.Form, view.FormText)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         "png",
	}); err == nil || !strings.Contains(err.Error(), "no rendering form") || !strings.Contains(err.Error(), `"dot"`) || !strings.Contains(err.Error(), `"plantuml"`) || !strings.Contains(err.Error(), `"d2"`) {
		t.Errorf("err = %v, want it to refuse the form and offer dot, plantuml and d2", err)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetMatrix",
		Form:         string(view.FormD2),
	}); err == nil || !strings.Contains(err.Error(), "matrix rendering is not written as d2") {
		t.Errorf("D2 of a matrix = %v, want a matrix wrong-form error", err)
	}
}

// Every form the server advertises in initialize is answered in that form when
// asked for by a view that has it, and the advertised list is the writer's own.
func TestRenderAnswersEveryAdvertisedForm(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	experimental := experimentalCaps(t, res)
	advertised, ok := experimental[RenderFormsCapability].([]string)
	if !ok {
		t.Fatalf("%s = %#v, want a list of forms", RenderFormsCapability, experimental[RenderFormsCapability])
	}
	if want := []string{"text", "mermaid", "markdown", "dot", "plantuml", "d2", "drawio", "csv", "tsv"}; !slices.Equal(advertised, want) {
		t.Fatalf("%s = %v, want %v", RenderFormsCapability, advertised, want)
	}
	// A table is the one kind written in Markdown, CSV and TSV; the tree view has every other form.
	viewFor := map[string]string{"markdown": "KitViews::widgetTable", "csv": "KitViews::widgetTable", "tsv": "KitViews::widgetTable"}
	for _, form := range advertised {
		name := viewFor[form]
		if name == "" {
			name = "KitViews::widgetTree"
		}
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         name,
			Form:         form,
		})
		if err != nil {
			t.Errorf("render %s as %s: %v", name, form, err)
			continue
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode %s render result: %v", form, err)
		}
		if out.Form != form {
			t.Errorf("%s: form = %q, want %q", name, out.Form, form)
		}
		if out.Artifact == "" {
			t.Errorf("%s as %s: empty artifact", name, form)
		}
	}
}

func TestRenderRefusesD2ForCaseAndMixed(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	for _, tc := range []struct {
		name, kind string
	}{
		{"KitViews::widgetCases", "case"},
		{"KitViews::widgetMixed", "mixed"},
	} {
		_, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         tc.name,
			Form:         string(view.FormD2),
		})
		if err == nil || !strings.Contains(err.Error(), tc.kind+" rendering is not written as d2; ask for text, mermaid, dot, plantuml or drawio") {
			t.Errorf("%s as d2: err = %v, want the form refused", tc.name, err)
		}
	}
}

// The DOT form is honored for a graph-shaped view, is the same rendering as a
// digraph, and is refused for a kind that has none with the forms it has.
func TestRenderWritesDotWhenAskedFor(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	for _, name := range []string{"KitViews::widgetTree", "KitViews::widgetParts", "KitViews::widgetStates", "KitViews::widgetActions"} {
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         name,
			Form:         string(view.FormDot),
		})
		if err != nil {
			t.Fatalf("%s as dot: %v", name, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		if out.Form != string(view.FormDot) {
			t.Errorf("%s: form = %q, want %q", name, out.Form, view.FormDot)
		}
		for _, want := range []string{"// view: " + name, "// layout: dot", "digraph \"" + name + "\" {"} {
			if !strings.Contains(out.Artifact, want) {
				t.Errorf("%s: artifact is missing %q:\n%s", name, want, out.Artifact)
			}
		}
		if len(out.Nodes) == 0 {
			t.Errorf("%s: the DOT result carries no nodes", name)
		}
	}
	for _, name := range []string{"KitViews::widgetTable", "KitViews::widgetMatrix", "KitViews::widgetSequence"} {
		_, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         name,
			Form:         string(view.FormDot),
		})
		if err == nil || !strings.Contains(err.Error(), "not written as dot") {
			t.Errorf("%s as dot: err = %v, want the form refused", name, err)
		}
	}
}

func TestRenderDOTRequestUsesCallerContext(t *testing.T) {
	source, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", "action-swimlanes.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	s, uri := renderServer(t, "lanes.sysml", string(source))
	params := RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		View:         "SwimLanes::actionView",
		Form:         string(view.FormDot),
	}
	handler := s.renderHandler(jsonrpc2.MethodNotFoundHandler)
	for _, deadline := range []bool{false, true} {
		d := newDispatcher(t, func(ctx context.Context, req *jsonrpc2.Request) (any, error) {
			// As inOrder does in the served chain: a context derived from the request's
			// watches it from a goroutine, and one not detached is recycled on return.
			jsonrpc2.Async(ctx)
			if deadline {
				ctx, cancel := context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
				return handler(ctx, req)
			}
			ctx, cancel := context.WithCancel(ctx)
			cancel()
			return handler(ctx, req)
		})
		if _, err := d.call(t.Context(), MethodRender, params); err != protocol.ErrRequestCancelled {
			t.Fatalf("render handler returned %v (deadline=%t), want request cancelled", err, deadline)
		}
	}
}

func TestCancelSplineDOTRenderStopsGraphviz(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the Graphviz stand-in uses a shell script")
	}
	source, err := os.ReadFile(filepath.Join("..", "..", "ir", "view", "testdata", "action-swimlanes.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	s, uri := renderServer(t, "lanes.sysml", string(source))
	dir := t.TempDir()
	fake := filepath.Join(dir, "dot")
	pidFile, finished := filepath.Join(dir, "pid"), filepath.Join(dir, "finished")
	t.Setenv(layout.EnvVar, fake)
	t.Setenv("TEST_DOT_PID", pidFile)
	t.Setenv("TEST_DOT_FINISHED", finished)
	if err := os.WriteFile(fake, []byte(`#!/bin/sh
test "$1" = "-Tjson0" || exit 1
printf '%s\n' "$$" > "$TEST_DOT_PID"
sleep 4
touch "$TEST_DOT_FINISHED"
printf '{}'
`), 0o755); err != nil {
		t.Fatal(err)
	}
	params, err := json.Marshal(RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: uri},
		View:         "SwimLanes::performedView",
		Form:         string(view.FormDot),
		Lines:        string(view.LinesSplines),
		Style:        string(view.StyleBlueprint),
	})
	if err != nil {
		t.Fatal(err)
	}
	o := newOrderedSessionWith(t, func(jsonrpc2.Handler) jsonrpc2.Handler { return runHandler(s) })
	o.send(1, MethodRender, string(params))
	startup := time.NewTimer(10 * time.Second)
	defer startup.Stop()
	poll := time.NewTicker(10 * time.Millisecond)
	defer poll.Stop()
	var pid int
	for pid == 0 {
		select {
		case <-startup.C:
			t.Fatal("spline request did not start Graphviz")
		case <-poll.C:
			if data, err := os.ReadFile(pidFile); err == nil {
				pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
			} else if !errors.Is(err, os.ErrNotExist) {
				t.Fatal(err)
			}
		}
	}
	process, err := os.FindProcess(pid)
	if err != nil {
		t.Fatal(err)
	}
	defer process.Release()
	o.send(0, protocol.MethodCancelRequest, `{"id":1}`)
	reply := readMessage(t, o.r)
	failure, _ := reply["error"].(map[string]any)
	if code, _ := failure["code"].(float64); int64(code) != int64(protocol.ErrRequestCancelled.Code) {
		t.Errorf("render replied %v, want request cancelled", reply)
	}
	if _, err := os.Stat(finished); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Graphviz was not interrupted before completion (completion marker stat: %v)", err)
	}
	if err := process.Signal(syscall.Signal(0)); !errors.Is(err, os.ErrProcessDone) {
		t.Errorf("Graphviz process was not stopped when render replied (signal zero: %v)", err)
	}
}

// The PlantUML form is honored for every graph-shaped view, the sequence
// included, and is refused for a table with the forms it has.
func TestRenderWritesPlantUMLWhenAskedFor(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	for _, name := range []string{"KitViews::widgetTree", "KitViews::widgetParts", "KitViews::widgetStates", "KitViews::widgetActions", "KitViews::widgetSequence"} {
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         name,
			Form:         string(view.FormPlantUML),
		})
		if err != nil {
			t.Fatalf("%s as plantuml: %v", name, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		if out.Form != string(view.FormPlantUML) {
			t.Errorf("%s: form = %q, want %q", name, out.Form, view.FormPlantUML)
		}
		for _, want := range []string{"@startuml\n' " + name + " — ", "<style>\n", "</style>\n", "\n@enduml\n"} {
			if !strings.Contains(out.Artifact, want) {
				t.Errorf("%s: artifact is missing %q:\n%s", name, want, out.Artifact)
			}
		}
		if len(out.Nodes) == 0 {
			t.Errorf("%s: the PlantUML result carries no nodes", name)
		}
	}
	_, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTable",
		Form:         string(view.FormPlantUML),
	})
	if err == nil || !strings.Contains(err.Error(), "not written as plantuml") {
		t.Errorf("table as plantuml: err = %v, want the form refused", err)
	}
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormPlantUML),
		Palette:      string(view.PaletteOkabeIto),
	})
	if err != nil {
		t.Fatalf("render plantuml with a palette: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if !strings.Contains(out.Artifact, ">> #") {
		t.Errorf("the PlantUML artifact is not filled from the palette:\n%s", out.Artifact)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormPlantUML),
		Palette:      "rainbow",
	}); err == nil || !strings.Contains(err.Error(), `unknown palette "rainbow"`) {
		t.Errorf("err = %v, want it to refuse the palette by name", err)
	}
}

// A palette in the request fills the DOT artifact's nodes, is noted as not
// represented in a Mermaid artifact, and an unknown one is refused by name
// with the palettes there are.
func TestRenderFillsFromThePaletteAsked(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormDot),
		Palette:      string(view.PaletteOkabeIto),
	})
	if err != nil {
		t.Fatalf("render with a palette: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if !strings.Contains(out.Artifact, `sides="L" color="#0072B2" bgcolor="#D1E6F1"`) {
		t.Errorf("the DOT artifact is not filled from the palette:\n%s", out.Artifact)
	}
	for _, n := range out.Nodes {
		if n.Fill != "" || n.Border != "" {
			t.Errorf("Blueprint title accents must not be reported as box colors: %+v", n)
		}
	}
	raw, err = call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormMermaid),
		Palette:      string(view.PaletteViridis),
	})
	if err != nil {
		t.Fatalf("render Mermaid with a palette: %v", err)
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if !strings.Contains(out.Artifact, "classDef palette0 fill:#") || strings.Contains(out.Artifact, "not represented: palette") {
		t.Errorf("Mermaid does not draw the palette:\n%s", out.Artifact)
	}
	_, err = call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree",
		Form:         string(view.FormDot),
		Palette:      "rainbow",
	})
	want := `unknown palette "rainbow"; the palettes are okabe-ito, carbon, tableau, tol-bright, tol-muted, tol-light, brewer-set2, brewer-dark2, viridis, cividis, none`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to refuse the palette by name", err)
	}
}

// Palette colours match the Pilot DOT artifact; control nodes stay uncoloured,
// as do all nodes when no palette is requested.
func TestRenderNodesCarryThePaletteFills(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	fillLine := regexp.MustCompile(`^\s*"([^"]+)" \[.*fillcolor="(#[0-9A-F]{6})", color="(#[0-9A-F]{6})"`)
	for _, form := range []view.Form{view.FormDot, view.FormMermaid} {
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "KitViews::widgetStates",
			Form:         string(form),
			Style:        string(view.StylePilot),
			Palette:      string(view.PaletteTolBright),
		})
		if err != nil {
			t.Fatalf("render %s with a palette: %v", form, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		got := map[string][2]string{}
		for _, n := range out.Nodes {
			if n.Fill != "" || n.Border != "" {
				got[n.ID] = [2]string{n.Fill, n.Border}
			}
			if n.Kind == "initial" && (n.Fill != "" || n.Border != "") {
				t.Errorf("%s: the initial pseudostate %s is coloured %s/%s", form, n.ID, n.Fill, n.Border)
			}
		}
		if len(got) < 2 {
			t.Errorf("%s: only %d nodes coloured: %+v", form, len(got), out.Nodes)
		}
		if form == view.FormDot {
			want := map[string][2]string{}
			for _, line := range strings.Split(out.Artifact, "\n") {
				if m := fillLine.FindStringSubmatch(line); m != nil {
					want[m[1]] = [2]string{m[2], m[3]}
				}
			}
			if fmt.Sprint(got) != fmt.Sprint(want) {
				t.Errorf("nodes coloured %v, the DOT artifact %v", got, want)
			}
		}
	}
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetStates",
	})
	if err != nil {
		t.Fatalf("render without a palette: %v", err)
	}
	if strings.Contains(string(raw), `"fill"`) || strings.Contains(string(raw), `"border"`) {
		t.Errorf("a rendering without a palette carries colours:\n%s", raw)
	}
}

// A sequence participant carries the fill alone, as PlantUML colours no
// participant border; the border key is absent from the wire, not empty.
func TestRenderSequenceParticipantsFillWithoutBorder(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetSequence",
		Form:         string(view.FormPlantUML),
		Palette:      string(view.PaletteOkabeIto),
	})
	if err != nil {
		t.Fatalf("render the sequence with a palette: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	filled := 0
	for _, n := range out.Nodes {
		if n.Fill != "" {
			filled++
		}
		if n.Border != "" {
			t.Errorf("participant %s has border %s, want none", n.ID, n.Border)
		}
	}
	if filled == 0 {
		t.Errorf("no participant filled: %+v", out.Nodes)
	}
	if strings.Contains(string(raw), `"border"`) {
		t.Errorf("a sequence rendering carries a border key:\n%s", raw)
	}
	if strings.Contains(out.Artifact, ";line:") {
		t.Errorf("the PlantUML artifact colours a participant border:\n%s", out.Artifact)
	}
}

func TestRenderMermaidSequenceReturnsParticipantFills(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "kit.sysml", renderModel)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetSequence",
		Form:         string(view.FormMermaid),
		Palette:      string(view.PaletteOkabeIto),
	})
	if err != nil {
		t.Fatalf("render the Mermaid sequence with a palette: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	filled := 0
	for _, n := range out.Nodes {
		if n.Fill != "" {
			filled++
		}
		if n.Border != "" {
			t.Errorf("participant %s has border %s, want none", n.ID, n.Border)
		}
	}
	if filled == 0 {
		t.Errorf("no participant filled: %+v", out.Nodes)
	}
	if strings.Contains(string(raw), `"border"`) {
		t.Errorf("a Mermaid sequence rendering carries a border key:\n%s", raw)
	}
	if !strings.Contains(out.Artifact, "palette okabe-ito; Mermaid's sequence diagram cannot fill individual participants") {
		t.Errorf("Mermaid sequence palette notice changed:\n%s", out.Artifact)
	}
}

// A view's layout annotations reach the client as geometry on nodes and edges
// and a canvas on the result; a rendering without any carries none of the fields.
func TestRenderCarriesLayoutGeometry(t *testing.T) {
	t.Parallel()
	const src = `package Kit {
	private import DiagramLayout::*;
	part def Widget {
		part cog : Cog;
		part gear : Cog { @Layout { x = 5; y = 6; } }
		connection mesh : Mesh connect cog to gear;
	}
	part def Cog;
	connection def Mesh;
}

package KitViews {
	private import Views::*;
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;

	view placed : InterconnectionView {
		expose Kit::Widget;
		@Canvas { unit = "px"; width = 640; height = 0; }
		metadata Layout about Kit::Widget::cog { x = 10; y = 20; width = 90; height = 40; collapsed = true; }
		metadata Route about Kit::Widget::mesh { points = (1, 2, 3, 4); }
	}
}
`
	s, docURI := renderServer(t, "kit.sysml", src)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::placed",
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var out struct {
		Nodes  []map[string]json.RawMessage `json:"nodes"`
		Edges  []map[string]json.RawMessage `json:"edges"`
		Canvas map[string]json.RawMessage   `json:"canvas"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode render result: %v", err)
	}
	if got := fmt.Sprintf("%s|%s|%s", out.Canvas["unit"], out.Canvas["width"], out.Canvas["height"]); got != `"px"|640|0` {
		t.Errorf("canvas = %s, want unit px, width 640 and the explicit height 0", got)
	}
	nodeBy := func(name string) map[string]json.RawMessage {
		for _, n := range out.Nodes {
			if string(n["name"]) == fmt.Sprintf("%q", name) {
				return n
			}
		}
		t.Fatalf("no node named %s in %v", name, out.Nodes)
		return nil
	}
	cog := nodeBy("cog")
	if got := fmt.Sprintf("%s %s %s %s %s", cog["x"], cog["y"], cog["width"], cog["height"], cog["collapsed"]); got != "10 20 90 40 true" {
		t.Errorf("cog geometry = %q, want the view-local Layout", got)
	}
	gear := nodeBy("gear")
	if got := fmt.Sprintf("%s %s", gear["x"], gear["y"]); got != "5 6" {
		t.Errorf("gear position = %q, want the inline Layout's x and y", got)
	}
	for _, field := range []string{"width", "height", "collapsed"} {
		if raw, ok := gear[field]; ok {
			t.Errorf("gear %s = %s, want the field absent: the inline Layout gives no size and no collapsed", field, raw)
		}
	}
	for _, n := range out.Nodes {
		if name := string(n["name"]); name == `"cog"` || name == `"gear"` {
			continue
		}
		for _, field := range []string{"x", "y", "width", "height", "collapsed"} {
			if _, ok := n[field]; ok {
				t.Errorf("unplaced node %s carries %q", n["name"], field)
			}
		}
	}
	if len(out.Edges) != 1 {
		t.Fatalf("edges = %v, want the one connection", out.Edges)
	}
	if got := string(out.Edges[0]["route"]); got != `[{"x":1,"y":2},{"x":3,"y":4}]` {
		t.Errorf("route = %s, want the connector's Route waypoints", got)
	}

	s, docURI = renderServer(t, "plain.sysml", renderModel)
	plain := render(t, s, docURI, "KitViews::widgetParts")
	if plain.Canvas != nil {
		t.Errorf("a view without a Canvas carries %+v", plain.Canvas)
	}
	for _, n := range plain.Nodes {
		if n.X != nil || n.Y != nil || n.Width != nil || n.Height != nil || n.Collapsed {
			t.Errorf("unannotated node %+v carries geometry", n)
		}
	}
	for _, e := range plain.Edges {
		if e.Route != nil {
			t.Errorf("unannotated edge %+v carries a route", e)
		}
	}
}

// An edit is followed by the notification that the renderings went stale, after
// the diagnostics of the same analysis, at the version the edit produced.
func TestDidChangeNotifiesRenderChangedAfterDiagnostics(t *testing.T) {
	s := NewServer(model.NewWorkspace())
	rec := &recorder{}
	s.client = rec
	s.notifier = rec
	ctx := context.Background()
	docURI := tempDocURI(t, "kit.sysml")
	if err := s.DidOpen(ctx, &protocol.DidOpenTextDocumentParams{
		TextDocument: protocol.TextDocumentItem{
			URI: docURI, LanguageID: "sysml", Version: 1, Text: "package Kit {\n\tpart def Widget;\n}\n",
		},
	}); err != nil {
		t.Fatalf("DidOpen err = %v", err)
	}
	// A burst of edits, as typing is.
	for version := 2; version <= 6; version++ {
		applyFullChange(ctx, s, uriToName(docURI), fmt.Sprintf("package Kit {\n\tpart def Widget;\n\tpart def Cog%d;\n}\n", version), version)
	}

	// The notification arrives once the burst settles rather than per keystroke.
	deadline := time.Now().Add(5 * time.Second)
	var sent []string
	for time.Now().Before(deadline) {
		sent = rec.all()
		if len(sent) > 0 && sent[len(sent)-1] == MethodRenderChanged {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(sent) == 0 || sent[len(sent)-1] != MethodRenderChanged {
		t.Fatalf("sent %v, want it to end with %s", sent, MethodRenderChanged)
	}
	firstRender := -1
	for i, what := range sent {
		if what == MethodRenderChanged {
			firstRender = i
			break
		}
	}
	if firstRender <= 0 || sent[firstRender-1] != "publishDiagnostics" {
		t.Fatalf("sent %v, want the diagnostics of an analysis before its %s", sent, MethodRenderChanged)
	}
	if renders, publishes := countOf(sent, MethodRenderChanged), countOf(sent, "publishDiagnostics"); renders >= publishes {
		t.Errorf("sent %d %s notifications for %d publications, want fewer: the burst is debounced", renders, MethodRenderChanged, publishes)
	}

	// The notification reports the version the rendering would be made from.
	out := render(t, s, docURI, "#tree")
	if out.Version != 6 {
		t.Errorf("version = %d, want the version the edit produced", out.Version)
	}
}

// countOf is how many times what was sent.
func countOf(sent []string, what string) int {
	n := 0
	for _, s := range sent {
		if s == what {
			n++
		}
	}
	return n
}

// The server tells a client it speaks the render methods, so an old server and a
// new client degrade instead of erroring.
func TestInitializeAdvertisesTheRenderCapability(t *testing.T) {
	t.Parallel()
	s := NewServer(model.NewWorkspace())
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	experimental := experimentalCaps(t, res)
	if experimental["openSysmlRender"] != true {
		t.Errorf("openSysmlRender = %#v, want true", experimental["openSysmlRender"])
	}
	if experimental[CrossDocumentCapability] != true {
		t.Errorf("%s = %#v, want true", CrossDocumentCapability, experimental[CrossDocumentCapability])
	}
	if experimental[RenderPaletteCapability] != true {
		t.Errorf("%s = %#v, want true", RenderPaletteCapability, experimental[RenderPaletteCapability])
	}
}

// A rendering's version, node names, FQNs and ranges all describe one document
// snapshot, however the document changes while renders are in flight: a node
// built from one revision is never named through the scope of another.
func TestRenderSnapshotsOneDocumentRevision(t *testing.T) {
	t.Parallel()
	// Both names are five letters, so the declarations share a span across
	// revisions and a scope of the wrong revision would still find a symbol.
	revisions := []string{"package P {\n    part def Alpha;\n}\n", "package P {\n    part def Bravo;\n}\n"}
	s, docURI := renderServer(t, "flip.sysml", revisions[0])
	name := docURI.FsPath()

	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		for version := 2; ; version++ {
			select {
			case <-stop:
				return
			default:
			}
			s.ws.Update(name, []byte(revisions[(version-1)%2]), version)
		}
	}()
	defer func() { close(stop); <-done }()

	params := &RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "#tree"}
	for i := 0; i < 300; i++ {
		out, err := s.Render(params)
		if err != nil {
			t.Fatalf("render: %v", err)
		}
		declared := []string{"Alpha", "Bravo"}[(out.Version-1)%2]
		other := []string{"Bravo", "Alpha"}[(out.Version-1)%2]
		for _, n := range out.Nodes {
			if strings.Contains(n.Name, other) || strings.Contains(n.FQN, other) {
				t.Fatalf("version %d declares %s, rendering has node %q with fqn %q", out.Version, declared, n.Name, n.FQN)
			}
			if strings.Contains(n.Name, declared) && n.FQN != "P::"+declared {
				t.Fatalf("version %d node %q has fqn %q, want %q", out.Version, n.Name, n.FQN, "P::"+declared)
			}
		}
	}
}

// A drawing style in the request draws the DOT artifact in it and is named in
// the result, the default pilot when none is asked; the styles are advertised
// in initialize; Mermaid draws the style too; a style there is
// none of is refused by name. A node's own Style annotation reaches the client
// and wins over the palette's fill and border.
func TestRenderDrawsInTheStyleAsked(t *testing.T) {
	t.Parallel()
	const styled = renderModel + `
package StyledViews {
	private import Views::*;
	private import StandardViewDefinitions::*;
	private import DiagramLayout::*;

	view styledTree {
		expose Kit::Widget;
		metadata Style about Kit::Widget::cog { fill = "#FFE8BD"; line = "#333333"; bold = true; }
	}
}
`
	s, docURI := renderServer(t, "kit.sysml", styled)
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	experimental := experimentalCaps(t, res)
	if advertised, _ := experimental[RenderStylesCapability].([]string); !slices.Equal(advertised, []string{"blueprint", "editorial", "pilot", "cameo"}) {
		t.Fatalf("%s = %#v, want blueprint, editorial, pilot, cameo", RenderStylesCapability, experimental[RenderStylesCapability])
	}
	render := func(t *testing.T, view, form, style, palette string) RenderResult {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         view, Form: form, Style: style, Palette: palette,
		})
		if err != nil {
			t.Fatalf("render %s in %q: %v", form, style, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		return out
	}
	cameo := render(t, "KitViews::widgetTree", "dot", "cameo", "")
	if cameo.Style != "cameo" || !strings.Contains(cameo.Artifact, `subgraph "cluster_frame"`) || !strings.Contains(cameo.Artifact, `fontname="Arial"`) {
		t.Errorf("cameo result style %q, artifact:\n%s", cameo.Style, cameo.Artifact)
	}
	plain := render(t, "KitViews::widgetTree", "dot", "", "")
	explicit := render(t, "KitViews::widgetTree", "dot", "blueprint", "okabe-ito")
	pilot := render(t, "KitViews::widgetTree", "dot", "pilot", "none")
	if plain.Style != "blueprint" || explicit.Artifact != plain.Artifact || !strings.Contains(pilot.Artifact, `fontname="Helvetica"`) {
		t.Errorf("default style %q; default must match explicit Blueprint, and Pilot must remain available:\n%s", plain.Style, plain.Artifact)
	}
	editorial := render(t, "KitViews::widgetTree", "dot", "editorial", "carbon")
	if !strings.Contains(editorial.Artifact, `sides="L" color="#4589FF"`) {
		t.Errorf("Editorial DOT lacks the Carbon title accent:\n%s", editorial.Artifact)
	}
	for _, n := range editorial.Nodes {
		if n.Fill != "" || n.Border != "" {
			t.Errorf("Editorial title accents must not be reported as box colors: %s: %s/%s", n.ID, n.Fill, n.Border)
		}
	}
	mermaid := render(t, "KitViews::widgetTree", "mermaid", "cameo", "")
	if !strings.Contains(mermaid.Artifact, "fontFamily: \"Arial, Helvetica, sans-serif\"") ||
		strings.Contains(mermaid.Artifact, "not represented: style cameo") {
		t.Errorf("Mermaid does not draw the style:\n%s", mermaid.Artifact)
	}
	_, err = call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "KitViews::widgetTree", Form: "dot", Style: "magicdraw",
	})
	if err == nil || !strings.Contains(err.Error(), `unknown drawing style "magicdraw"; the styles are blueprint, editorial, pilot, cameo`) {
		t.Errorf("err = %v, want it to refuse the style by name", err)
	}

	out := render(t, "StyledViews::styledTree", "dot", "", string(view.PaletteOkabeIto))
	var cog *RenderNode
	for i := range out.Nodes {
		if out.Nodes[i].Name == "cog" {
			cog = &out.Nodes[i]
		}
	}
	if cog == nil || cog.Style == nil || cog.Style.Fill != "#FFE8BD" || !cog.Style.Bold {
		t.Fatalf("cog carries no Style: %+v", cog)
	}
	if cog.Fill != "#FFE8BD" || cog.Border != "#333333" {
		t.Errorf("cog fill %q border %q: the Style does not win over the palette", cog.Fill, cog.Border)
	}
	if !strings.Contains(out.Artifact, `fillcolor="#FFE8BD"`) {
		t.Errorf("the DOT artifact does not draw the Style:\n%s", out.Artifact)
	}
}

// A request's `show` names the optional notation elements the rendering draws
// besides its own; the capability lists the names, the result the elements
// drawn, and a name none has is refused with the names there are.
func TestRenderShowsOptionalNotationElements(t *testing.T) {
	t.Parallel()
	const ported = `package Demo {
    port def Signal;
    part def Sender { port out1 : Signal; }
    part def Receiver { port in1 : ~Signal; }
    part def Link {
        part sender : Sender;
        part receiver : Receiver;
        interface wire connect sender.out1 to receiver.in1;
    }
    view link { expose Demo::Link::*; render Views::asInterconnectionDiagram; }
}
`
	s, docURI := renderServer(t, "ported.sysml", ported)
	res, err := s.Initialize(context.Background(), &protocol.InitializeParams{})
	if err != nil {
		t.Fatalf("Initialize err = %v", err)
	}
	experimental := experimentalCaps(t, res)
	wantNames := []string{"parameter-symbols", "port-symbols", "compartments", "edge-labels", "keywords", "multiplicities", "typings", "qualifiers", "annotations", "all"}
	if advertised, _ := experimental[RenderElementsCapability].([]string); !slices.Equal(advertised, wantNames) {
		t.Fatalf("%s = %#v, want %v", RenderElementsCapability, experimental[RenderElementsCapability], wantNames)
	}
	render := func(t *testing.T, show []string) (*RenderResult, error) {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "Demo::link", Form: string(view.FormDot), Show: show,
		})
		if err != nil {
			return nil, err
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		return &out, nil
	}
	plain, err := render(t, nil)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if !slices.Equal(plain.Shown, []string{"port-symbols", "compartments", "keywords", "annotations"}) {
		t.Errorf("shown = %v, want the default, port-symbols, compartments, keywords then annotations", plain.Shown)
	}
	if strings.Contains(plain.Artifact, `label="wire"`) {
		t.Errorf("the default drew an edge label:\n%s", plain.Artifact)
	}
	shown, err := render(t, []string{"edge-labels"})
	if err != nil {
		t.Fatalf("render show=edge-labels: %v", err)
	}
	if !slices.Equal(shown.Shown, []string{"port-symbols", "compartments", "edge-labels", "keywords", "annotations"}) {
		t.Errorf("shown = %v, want the default and edge-labels", shown.Shown)
	}
	if !strings.Contains(shown.Artifact, `label="wire"`) {
		t.Errorf("show=edge-labels drew no edge label:\n%s", shown.Artifact)
	}
	if _, err := render(t, []string{"edge-labels", "boxes"}); err == nil || !strings.Contains(err.Error(), `unknown notation element "boxes"; the elements are parameter-symbols, port-symbols, compartments, edge-labels, keywords, multiplicities, typings, qualifiers, annotations, all`) {
		t.Errorf("an unknown element err = %v", err)
	}
}

// A GeneralView filtered on a case metaclass is answered as a case rendering.
func TestRenderGeneralViewCaseRoute(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "general-views-demo", "use-cases.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	s, docURI := renderServer(t, "use-cases.sysml", string(src))
	got := render(t, s, docURI, "UseCaseViews::useCaseView")
	if got.Kind != string(view.KindCase) {
		t.Fatalf("kind = %q, want %q", got.Kind, view.KindCase)
	}
	names := map[string]bool{}
	for _, node := range got.Nodes {
		names[node.Name] = true
	}
	for _, want := range []string{"VehicleUseCases::'Provide Transportation'", "addFuel", "driver"} {
		if !names[want] {
			t.Errorf("no node %q among %v", want, got.Nodes)
		}
	}
	if _, err := call(t, s, MethodRender, &RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "UseCaseViews::useCaseView", Overlay: "verdicts"}); err == nil || !strings.Contains(err.Error(), "a case rendering draws no verdicts overlay") {
		t.Errorf("verdicts over a case rendering: err = %v", err)
	}
}

// A render request's `overlay` draws a requirement rendering's verdicts, each
// node carrying its worst; it is refused when unknown or on another kind.
func TestRenderDrawsVerdictsWhenAsked(t *testing.T) {
	t.Parallel()
	src, err := os.ReadFile(filepath.Join("..", "..", "..", "examples", "general-views-demo", "vehicle.sysml"))
	if err != nil {
		t.Fatal(err)
	}
	s, docURI := renderServer(t, "vehicle.sysml", string(src))
	if plain := render(t, s, docURI, "GeneralViews::requirementView"); plain.Kind != string(view.KindRequirement) {
		t.Fatalf("kind = %q, want %q", plain.Kind, view.KindRequirement)
	} else {
		for _, node := range plain.Nodes {
			if node.Verdict != "" {
				t.Errorf("%s has verdict %q with no overlay asked for", node.Name, node.Verdict)
			}
		}
	}
	raw, err := call(t, s, MethodRender, &RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "GeneralViews::requirementView", Overlay: "verdicts"})
	if err != nil {
		t.Fatal(err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	verdicts := map[string]string{}
	for _, node := range out.Nodes {
		if node.Verdict != "" {
			verdicts[node.Name] = node.Verdict
		}
	}
	want := map[string]string{"VehicleRequirements::vehicleMass": "fail", "VehicleRequirements::emergencyStop": "inconclusive"}
	if !reflect.DeepEqual(verdicts, want) {
		t.Errorf("verdicts = %v, want %v", verdicts, want)
	}
	raw, err = call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "GeneralViews::requirementView",
		Overlay:      "verdicts",
		LinkTemplate: "https://example.test/src/{file}#L{line}",
	})
	if err != nil {
		t.Fatal(err)
	}
	var linked RenderResult
	if err := json.Unmarshal(raw, &linked); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(linked.Artifact, "https://example.test/src/") || !strings.Contains(linked.Artifact, "fail") {
		t.Errorf("a linked verdict rendering has no source link or verdict:\n%s", linked.Artifact)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "GeneralViews::definitionView", Overlay: "verdicts"}); err == nil || !strings.Contains(err.Error(), "draws no verdicts overlay") {
		t.Errorf("verdicts over a definition rendering = %v", err)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{TextDocument: protocol.TextDocumentIdentifier{URI: docURI}, View: "GeneralViews::requirementView", Overlay: "colours"}); err == nil || !strings.Contains(err.Error(), `unknown overlay "colours"`) {
		t.Errorf("an unknown overlay = %v", err)
	}
}

// assertEngineRenderMatchesLSP holds the engine to the LSP rendering less its element ids, which
// the engine, linking no converter, reports none of.
func assertEngineRenderMatchesLSP(t *testing.T, src string, lspResult *RenderResult, ports string, show []string) {
	t.Helper()
	eng, err := engine.New()
	if err != nil {
		t.Fatalf("engine.New: %v", err)
	}
	body, err := json.Marshal(map[string]any{"documents": []map[string]string{
		{"content": src, "name": "ported.sysml"},
	}})
	if err != nil {
		t.Fatalf("marshal ParseSources request: %v", err)
	}
	parsedBody, err := eng.Call(context.Background(), "ParseSources", body)
	if err != nil {
		t.Fatalf("ParseSources: %v", err)
	}
	var parsed engine.JParseSourcesResponse
	if err := json.Unmarshal(parsedBody, &parsed); err != nil {
		t.Fatalf("decode ParseSources: %v", err)
	}
	renderBody, err := json.Marshal(map[string]any{
		"modelHash": parsed.ModelHash, "view": "Demo::link", "ports": ports, "show": show,
	})
	if err != nil {
		t.Fatalf("marshal RenderView request: %v", err)
	}
	raw, err := eng.Call(context.Background(), "RenderView", renderBody)
	if err != nil {
		t.Fatalf("RenderView ports=%q: %v", ports, err)
	}
	var rendered engine.JRenderViewResponse
	if err := json.Unmarshal(raw, &rendered); err != nil {
		t.Fatalf("decode RenderView: %v", err)
	}
	nodes := make([]engine.JRenderNode, 0, len(lspResult.Nodes))
	for _, node := range lspResult.Nodes {
		converted := engine.JRenderNode{
			ID: node.ID, Kind: node.Kind, Name: node.Name, NameSynthesized: node.NameSynthesized,
			Type: node.Type, Detail: node.Detail, Parent: node.Parent, Inherited: node.Inherited,
			Shape: node.Shape,
		}
		if node.X != nil && node.Y != nil {
			converted.Geometry = &engine.JRenderGeometry{X: *node.X, Y: *node.Y, Collapsed: node.Collapsed, KeywordHidden: node.KeywordHidden}
			if node.Width != nil && node.Height != nil {
				converted.Geometry.Width, converted.Geometry.Height, converted.Geometry.HasSize = *node.Width, *node.Height, true
			}
		}
		if node.Style != nil {
			converted.Style = &engine.JRenderStyle{
				Fill: node.Style.Fill, Line: node.Style.Line, Text: node.Style.Text, Font: node.Style.Font,
				FontSize: node.Style.FontSize, Bold: node.Style.Bold, Italic: node.Style.Italic,
				LineWidth: node.Style.LineWidth,
			}
		}
		for _, port := range node.Ports {
			converted.Ports = append(converted.Ports, engine.JRenderPort{
				ID: port.ID, Name: port.Name, Type: port.Type, Direction: port.Direction, Inherited: port.Inherited,
			})
		}
		nodes = append(nodes, converted)
	}
	for i := range rendered.Nodes {
		rendered.Nodes[i].Origin, rendered.Nodes[i].Text, rendered.Nodes[i].StandIn = nil, "", false
	}
	if !reflect.DeepEqual(rendered.Nodes, nodes) {
		t.Errorf("engine nodes for ports=%q differ from LSP:\nengine: %+v\nLSP: %+v", ports, rendered.Nodes, nodes)
	}
	edges := make([]engine.JRenderEdge, 0, len(lspResult.Edges))
	for _, edge := range lspResult.Edges {
		converted := engine.JRenderEdge{
			From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort,
			Label: edge.Label, Kind: edge.Kind,
		}
		if edge.Style != nil {
			converted.Style = &engine.JRenderStyle{
				Fill: edge.Style.Fill, Line: edge.Style.Line, Text: edge.Style.Text, Font: edge.Style.Font,
				FontSize: edge.Style.FontSize, Bold: edge.Style.Bold, Italic: edge.Style.Italic,
				LineWidth: edge.Style.LineWidth,
			}
		}
		for _, point := range edge.Route {
			converted.Route = append(converted.Route, engine.JRenderPoint{X: point.X, Y: point.Y})
		}
		edges = append(edges, converted)
	}
	for i := range rendered.Edges {
		rendered.Edges[i].Origin, rendered.Edges[i].Name = nil, ""
	}
	if !reflect.DeepEqual(rendered.Edges, edges) {
		t.Errorf("engine edges for ports=%q differ from LSP:\nengine: %+v\nLSP: %+v", ports, rendered.Edges, edges)
	}
}

func TestRenderKeepsActionPinsForEveryPortDisplay(t *testing.T) {
	t.Parallel()
	const src = `package Pins {
	item def Bread;
	item def Toast;

	action def Heat {
		in b : Bread;
		out t : Toast;
	}

	action def ToastBread {
		in bread : Bread;
		out toast : Toast;
		action heat : Heat { in b = bread; }
		first start; then heat; then done;
	}
}
`
	s, docURI := renderServer(t, "action-pins.sysml", src)
	renderWithPorts := func(ports string) *RenderResult {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "#action:Pins::ToastBread",
			Ports:        ports,
			Show:         []string{"parameter-symbols"},
		})
		if err != nil {
			t.Fatalf("render action ports=%q: %v", ports, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode action rendering: %v", err)
		}
		return &out
	}
	minimal, full := renderWithPorts(""), renderWithPorts("full")
	var minimalRoot, fullRoot *RenderNode
	for i := range minimal.Nodes {
		if minimal.Nodes[i].Name == "Pins::ToastBread" {
			minimalRoot = &minimal.Nodes[i]
		}
	}
	for i := range full.Nodes {
		if full.Nodes[i].Name == "Pins::ToastBread" {
			fullRoot = &full.Nodes[i]
		}
	}
	if minimalRoot == nil || fullRoot == nil {
		t.Fatalf("action frame nodes: minimal=%+v full=%+v", minimal.Nodes, full.Nodes)
	}
	if !reflect.DeepEqual(minimalRoot.Ports, fullRoot.Ports) {
		t.Errorf("action frame ports differ by display: default=%+v full=%+v", minimalRoot.Ports, fullRoot.Ports)
	}
	directions := map[string]string{}
	for _, port := range minimalRoot.Ports {
		directions[port.Name] = port.Direction
	}
	if !reflect.DeepEqual(directions, map[string]string{"bread": "in", "toast": "out"}) {
		t.Errorf("action frame ports = %+v, want input and output pins", minimalRoot.Ports)
	}
	countPorts := func(nodes []RenderNode) (count int) {
		for _, node := range nodes {
			count += len(node.Ports)
		}
		return count
	}
	if countPorts(minimal.Nodes) != countPorts(full.Nodes) {
		t.Errorf("action ports count differs by display: default=%d full=%d",
			countPorts(minimal.Nodes), countPorts(full.Nodes))
	}
}

// A render request's `lines` routes the DOT or PlantUML form's edges — ortho
// or polyline, splines or nothing for the engine's default — and a routing
// there is none of is refused by name with the three there are.
func TestRenderLines(t *testing.T) {
	const ported = `package Demo {
    port def Signal;
    part def Sender { port out1 : Signal; }
    part def Receiver { port in1 : ~Signal; }
    package Link {
        part sender : Sender;
        part receiver : Receiver;
        interface wire connect sender.out1 to receiver.in1;
    }
    view link { expose Demo::Link::*; render Views::asInterconnectionDiagram; }
}
`
	s, docURI := renderServer(t, "ported.sysml", ported)
	render := func(t *testing.T, form view.Form, lines string) string {
		t.Helper()
		raw, err := call(t, s, MethodRender, &RenderParams{
			TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
			View:         "Demo::link", Form: string(form), Lines: lines,
		})
		if err != nil {
			t.Fatalf("render lines=%q: %v", lines, err)
		}
		var out RenderResult
		if err := json.Unmarshal(raw, &out); err != nil {
			t.Fatalf("decode render result: %v", err)
		}
		return out.Artifact
	}
	if got := render(t, view.FormDot, ""); strings.Contains(got, "splines=") {
		t.Errorf("the default states a routing:\n%s", got)
	}
	if got := render(t, view.FormDot, "splines"); strings.Contains(got, "splines=") {
		t.Errorf("splines states a routing:\n%s", got)
	}
	t.Setenv("OPENSYSML_DOT", "no-such-dot")
	if got := render(t, view.FormDot, "ortho"); !strings.Contains(got, "// layout: neato -n2\n") || !strings.Contains(got, `"n0.0" -> "n1.0" [arrowhead=none, penwidth=3, color="#0C5855", pos="`) || !strings.Contains(got, "lines ortho laid out on a grid, not layered: no Graphviz dot at OPENSYSML_DOT=no-such-dot") {
		t.Errorf("ortho is not laid out and routed by the writer, every edge ending on its port:\n%s", got)
	}
	for _, c := range []struct {
		form        view.Form
		lines, want string
	}{
		{view.FormDot, "ortho", "splines=ortho"},
		{view.FormDot, "polyline", "splines=polyline"},
		{view.FormPlantUML, "ortho", "skinparam linetype ortho\n"},
		{view.FormPlantUML, "polyline", "skinparam linetype polyline\n"},
	} {
		if got := render(t, c.form, c.lines); !strings.Contains(got, c.want) {
			t.Errorf("%s with lines %s is missing %q:\n%s", c.form, c.lines, c.want, got)
		}
	}
	_, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "Demo::link", Form: string(view.FormDot), Lines: "curved",
	})
	want := `unknown line routing "curved"; the routings are splines, ortho, polyline`
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("err = %v, want it to refuse the routing by name", err)
	}
}

// A request's depth bounds how many levels are drawn below each exposed
// element; a negative one is refused.
func TestRenderDepthParam(t *testing.T) {
	t.Parallel()
	s, docURI := renderServer(t, "deep.sysml", `package Deep {
    private import Views::*;
    part vehicle {
        part wheel { part hub { part bearing; } }
        part engine { part piston; }
    }
    view structure { expose vehicle; render asTreeDiagram; }
}
`)
	raw, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "Deep::structure",
		Form:         string(view.FormText),
		Depth:        1,
	})
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	var out RenderResult
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Artifact, "part wheel (nested deeper than 1 level; not shown)") || strings.Contains(out.Artifact, "hub") {
		t.Errorf("artifact with depth 1:\n%s", out.Artifact)
	}
	if _, err := call(t, s, MethodRender, &RenderParams{
		TextDocument: protocol.TextDocumentIdentifier{URI: docURI},
		View:         "Deep::structure",
		Depth:        -1,
	}); err == nil || !strings.Contains(err.Error(), "no non-negative integer") {
		t.Errorf("depth -1: err = %v, want it refused", err)
	}
}
