package view

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// connectionContextModel is the model of issue 2357 with a second interface
// of another type to a part of another type, so that the limits have
// something to leave out. members is the body of the view.
const connectionContextModel = `package Model {
	private import OpenSysMLRenderings::*;
	port def Plug;
	interface def Power {
		end supplier : Plug;
		end consumer : Plug;
	}
	interface def Data {
		end sender : Plug;
		end receiver : Plug;
	}
	part def Battery {
		port p : Plug;
	}
	part def Radio {
		port p : Plug;
	}
	part common {
		part a {
			port p : Plug;
			port q : Plug;
		}
		part bb {
			part b : Battery;
		}
		part r : Radio;
		part c;
		interface i : Power connect a.p to bb.b.p;
		interface j : Data connect a.q to r.p;
	}
	view def InterfaceView :> StandardViewDefinitions::InterconnectionView;
	view interfaceV : InterfaceView {
		%s
	}
}`

func renderConnectionContext(t *testing.T, members string) *Rendering {
	t.Helper()
	return renderSource(t, "Model::interfaceV", fmt.Sprintf(connectionContextModel, members))
}

// drawnNames are the names of every node of a rendering and, as `part.port`, of every
// port pinned on one, sorted: a part usage's port is a pin of its node, not a node.
func drawnNames(rendering *Rendering) []string {
	var names []string
	for _, node := range everyNode(rendering.Roots) {
		names = append(names, node.Name)
		for _, port := range node.Ports {
			names = append(names, node.Name+"."+port.Name)
		}
	}
	slices.Sort(names)
	return names
}

// sortedEdgeLabels are the labels of the edges of a rendering, sorted.
func sortedEdgeLabels(rendering *Rendering) []string {
	var labels []string
	for _, edge := range rendering.Edges {
		labels = append(labels, edge.Label)
	}
	slices.Sort(labels)
	return labels
}

// A view stating no ConnectionContext draws what it exposes and nothing else:
// an exposed connection whose ends are not exposed is reported, as before.
func TestConnectionContextIsOptIn(t *testing.T) {
	rendering := renderConnectionContext(t, "expose common::i;")
	if got := drawnNames(rendering); len(got) != 0 {
		t.Errorf("nodes = %v, want none without the metadata", got)
	}
	if len(rendering.Edges) != 0 {
		t.Errorf("edges = %+v, want none without the metadata", rendering.Edges)
	}
	if !slices.ContainsFunc(rendering.Notices, func(n string) bool { return strings.Contains(n, "which the view does not expose") }) {
		t.Errorf("notices = %q, want the unexposed end reported", rendering.Notices)
	}
}

// The view of issue 2357: exposing an interface under ConnectionContext draws
// its ends, the elements containing them up to the interface's owner, and the
// interface, and leaves the owner's other members out.
func TestConnectionContextDrawsAnExposedConnection(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext;\n\t\texpose common::i;")
	if got, want := drawnNames(rendering), []string{"Model::common", "a", "a.p", "b", "b.p", "bb"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if got, want := sortedEdgeLabels(rendering), []string{"i"}; !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v", got, want)
	}
	for _, notice := range rendering.Notices {
		if strings.Contains(notice, "does not expose") || strings.Contains(notice, "renders empty") {
			t.Errorf("notice %q, want none about the connection", notice)
		}
	}
}

// Exposing an element under ConnectionContext draws the element whole, each
// connection with an end at it or in it, and what those connections reach.
func TestConnectionContextFollowsAnExposedElement(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext;\n\t\texpose common::a;")
	if got, want := drawnNames(rendering), []string{"Model::common", "a", "a.p", "a.q", "b", "b.p", "bb", "r", "r.p"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if got, want := sortedEdgeLabels(rendering), []string{"i", "j"}; !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v", got, want)
	}
}

// An element nested in the exposed one is followed from too: the connections
// leaving the exposed owner are drawn with their far ends.
func TestConnectionContextFollowsNestedElements(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext;\n\t\texpose common::bb;")
	if got, want := drawnNames(rendering), []string{"Model::common", "a", "a.p", "b", "b.p", "bb"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if got, want := sortedEdgeLabels(rendering), []string{"i"}; !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v", got, want)
	}
}

// connectionType keeps the connections of that type; endType keeps those
// whose far ends are, or are features of, an element of that type.
func TestConnectionContextLimits(t *testing.T) {
	cases := []struct {
		name, limit  string
		nodes, edges []string
	}{
		{"connection type", "ref :>> connectionType : Data;", []string{"Model::common", "a", "a.p", "a.q", "r", "r.p"}, []string{"j"}},
		{"end type", "ref :>> endType : Battery;", []string{"Model::common", "a", "a.p", "a.q", "b", "b.p", "bb"}, []string{"i"}},
		{"both, disagreeing", "ref :>> connectionType : Data; ref :>> endType : Battery;", []string{"Model::common::a", "Model::common::a.p", "Model::common::a.q"}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderConnectionContext(t, "@ConnectionContext { "+tc.limit+" }\n\t\texpose common::a;")
			if got := drawnNames(rendering); !slices.Equal(got, tc.nodes) {
				t.Errorf("nodes = %v, want %v", got, tc.nodes)
			}
			if got := sortedEdgeLabels(rendering); !slices.Equal(got, tc.edges) {
				t.Errorf("edges = %v, want %v", got, tc.edges)
			}
		})
	}
}

// An exposed element the context's holder contains is drawn in the holder,
// whole, beside the members that hold the connection's ends.
func TestConnectionContextNestsExposedElementsInHolders(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext;\n\t\texpose common::i;\n\t\texpose common::c;")
	if got, want := drawnNames(rendering), []string{"Model::common", "a", "a.p", "b", "b.p", "bb", "c"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if len(rendering.Roots) != 1 {
		t.Errorf("roots = %d, want the one holder", len(rendering.Roots))
	}
}

// The view's filter conditions still decide what is drawn: an end they
// exclude is reported, not drawn for the connection.
func TestConnectionContextKeepsFilters(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext;\n\t\texpose common::a;\n\t\tfilter not @SysML::PortUsage;")
	if slices.ContainsFunc(drawnNames(rendering), func(name string) bool { return strings.HasSuffix(name, ".p") }) {
		t.Errorf("nodes = %v, want no port the filter excludes", drawnNames(rendering))
	}
	if len(rendering.Edges) != 0 {
		t.Errorf("edges = %+v, want none to excluded ends", rendering.Edges)
	}
}

// A limit naming no element follows nothing, and says so.
func TestConnectionContextUnresolvedLimit(t *testing.T) {
	rendering := renderConnectionContext(t, "@ConnectionContext { ref :>> endType : Missing; }\n\t\texpose common::a;")
	if got, want := drawnNames(rendering), []string{"Model::common::a", "Model::common::a.p", "Model::common::a.q"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if !slices.ContainsFunc(rendering.Notices, func(n string) bool {
		return strings.Contains(n, "endType Missing") && strings.Contains(n, "draws only what it exposes")
	}) {
		t.Errorf("notices = %q, want the unresolved limit reported", rendering.Notices)
	}
}

// Connections declared in a package, and flows, are followed from an exposed
// element: each end's outermost feature is drawn beside it, without its
// other members, and the flow as the node it is on its connection.
func TestConnectionContextFollowsPackageConnectionsAndFlows(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	part pump {
		out port outlet;
		part motor;
	}
	part tank {
		in port inlet;
		part gauge;
	}
	part spare;
	connection pipe connect pump.outlet to tank.inlet;
	flow fill from pump.outlet to tank.inlet;
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose pump;
	}
}`)
	if got, want := drawnNames(rendering), []string{"Model::pump", "Model::pump.outlet", "Model::tank", "Model::tank.inlet", "fill", "motor"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if len(rendering.Edges) == 0 {
		t.Errorf("edges = none, want the connection and the flow on it")
	}
	for _, notice := range rendering.Notices {
		if strings.Contains(notice, "does not expose") {
			t.Errorf("notice %q, want none", notice)
		}
	}
}

// An end naming a feature the connection's owner inherits is held by the
// owner, as an end naming one it declares is.
func TestConnectionContextHoldsInheritedEnds(t *testing.T) {
	for _, base := range []string{
		"part base { part a { port p; } part z; }\n\tpart x :> base {",
		"part def Base { part a { port p; } part z; }\n\tpart x : Base {",
	} {
		rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	`+base+`
		part y { port q; }
		part c;
		interface i connect a.p to y.q;
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose x::i;
	}
}`)
		if got, want := drawnNames(rendering), []string{"Model::x", "a", "a.p", "y", "y.q"}; !slices.Equal(got, want) {
			t.Errorf("nodes = %v, want %v", got, want)
		}
		if len(rendering.Edges) != 1 || len(rendering.Notices) != 0 {
			t.Errorf("edges = %+v, notices = %q, want the one interface and no notice", rendering.Edges, rendering.Notices)
		}
	}
}

// An end outside the element declaring the connection is drawn where it is,
// beside that element in what contains both.
func TestConnectionContextHoldsEndsOutsideTheOwner(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	part sys {
		part outer { port p; }
		part other;
		part x {
			part y { port q; }
			part c;
			connection k connect outer.p to y.q;
		}
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose sys::x::k;
	}
}`)
	if got, want := drawnNames(rendering), []string{"Model::sys", "outer", "outer.p", "x", "y", "y.q"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if len(rendering.Roots) != 1 || len(rendering.Edges) != 1 {
		t.Errorf("roots = %d, edges = %+v, want one root and the one connection", len(rendering.Roots), rendering.Edges)
	}
}

// The view's filters govern what the context adds: a connection, a far end
// and a holder a filter excludes are not drawn.
func TestConnectionContextFiltersWhatItAdds(t *testing.T) {
	for _, tc := range []struct {
		name, model, filter string
		nodes               []string
	}{
		{"connection", `part common {
		part a { port p; }
		part d { port p; }
		interface i connect a.p to d.p;
	}`, "expose common::a;\n\t\tfilter not @SysML::InterfaceUsage;", []string{"Model::common::a", "Model::common::a.p"}},
		{"far end", `part a { port p; }
	item d { port p; }
	connection k connect a.p to d.p;`, "expose a;\n\t\tfilter @SysML::PartUsage or @SysML::PortUsage;", []string{"Model::a", "Model::a.p"}},
		{"holder", `item common {
		part a { port p; }
		part d { port p; }
		connection k connect a.p to d.p;
	}`, "expose common::a;\n\t\tfilter @SysML::PartUsage or @SysML::PortUsage;", []string{"Model::common::a", "Model::common::a.p"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	`+tc.model+`
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		`+tc.filter+`
	}
}`)
			if got := drawnNames(rendering); !slices.Equal(got, tc.nodes) {
				t.Errorf("nodes = %v, want %v", got, tc.nodes)
			}
			if len(rendering.Edges) != 0 {
				t.Errorf("edges = %+v, want none", rendering.Edges)
			}
		})
	}
}

// An exposed connection that redefines one without writing ends is drawn
// with the ends it inherits.
func TestConnectionContextDrawsARedefinedConnection(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	part def Base {
		part a { port p; }
		part d { port p; }
		part z;
		interface i connect a.p to d.p;
	}
	part x : Base {
		interface :>> i;
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose x::i;
	}
}`)
	if got, want := drawnNames(rendering), []string{"Model::Base", "a", "a.p", "d", "d.p"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if len(rendering.Edges) != 1 || len(rendering.Notices) != 0 {
		t.Errorf("edges = %+v, notices = %q, want the one interface and no notice", rendering.Edges, rendering.Notices)
	}
}

// A connection with an end a filter excludes is not followed: it is not drawn
// to another part's pin for the same port, and the others keep their edges.
func TestConnectionContextDoesNotFollowToAFilteredEnd(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	metadata def Hidden;
	part def D { port p; }
	part common {
		part a { port q; }
		part hidden : D { @Hidden; }
		part vis : D;
		connection toHidden connect a.q to hidden.p;
		connection toVis connect a.q to vis.p;
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose common::a;
		filter not @Hidden;
	}
}`)
	if got, want := drawnNames(rendering), []string{"Model::common", "a", "a.q", "vis", "vis.p"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if got, want := sortedEdgeLabels(rendering), []string{"toVis"}; !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v", got, want)
	}
}

// A filter excluding the definition that holds one connection leaves the pins
// its ports are on admitted parts to the connections naming those parts.
func TestConnectionContextFilteredHolderKeepsPinsOfAdmittedParts(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	metadata def Hidden;
	part def D {
		@Hidden;
		port p;
		part inner { port s; }
		connection within connect p to inner.s;
	}
	part common {
		part a { port q; }
		part vis : D;
		connection k connect a.q to vis.p;
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext;
		expose common::a;
		expose D::inner;
		filter not @Hidden;
	}
}`)
	if got, want := sortedEdgeLabels(rendering), []string{"k"}; !slices.Equal(got, want) {
		t.Errorf("edges = %v, want %v; nodes %v, notices %q", got, want, drawnNames(rendering), rendering.Notices)
	}
}

// endType is matched below what contains every end: the type of an element
// containing both ends of a connection reaching outside its owner admits none.
func TestConnectionContextEndTypeIgnoresWhatContainsEveryEnd(t *testing.T) {
	rendering := renderSource(t, "Model::v", `package Model {
	private import OpenSysMLRenderings::*;
	part def System;
	part sys : System {
		part outer { port p; }
		part x {
			part y { port q; }
			connection k connect outer.p to y.q;
		}
	}
	view v : StandardViewDefinitions::InterconnectionView {
		@ConnectionContext { ref :>> endType : System; }
		expose sys::x::y;
	}
}`)
	if got, want := drawnNames(rendering), []string{"Model::sys::x::y", "Model::sys::x::y.q"}; !slices.Equal(got, want) {
		t.Errorf("nodes = %v, want %v", got, want)
	}
	if len(rendering.Edges) != 0 {
		t.Errorf("edges = %+v, want none", rendering.Edges)
	}
}
