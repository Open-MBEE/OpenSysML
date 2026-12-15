package view

// Data is the machine-consumable shape of a Rendering: the nodes flattened out
// of the containment tree, the edges between them, the rows of a tabular
// rendering and what the rendering could not represent. It carries no protocol
// or wire concern — a caller speaking one converts it.
type Data struct {
	// View is the rendered view by qualified name, "" for a rendering of exposed
	// elements alone (RenderExposed).
	View string
	// Kind is the rendering produced, and Stated how the kind was decided.
	Kind   Kind
	Stated string
	// Run marks a rendering of a run's trace rather than of a view.
	Run bool
	// RunUntil is the clock instant through which a run rendering was recorded.
	RunUntil float64
	// Nodes are every node of the rendering, parents before children, each
	// naming its parent.
	Nodes []NodeData
	// Edges join nodes by ID.
	Edges []EdgeData
	// Columns and Rows are the tabular rendering, empty for every other kind.
	Columns []string
	Rows    []RowData
	// Header is what a query-result rendering states about its run.
	Header []HeaderField `json:",omitempty"`
	// Lanes are a run timeline's object machines.
	Lanes []Lane
	// Canvas is the drawing surface the view states, nil for none.
	Canvas *Canvas
	// Direction is the flow direction the view states, "" for none.
	Direction Direction `json:",omitempty"`
	// Notes are the note boxes drawn on the canvas, anchored to a node ID or free.
	Notes []Note
	// Frame is the view frame drawn round the rendering, nil for none.
	Frame *Frame `json:",omitempty"`
	// Shown names the optional notation elements the rendering draws.
	Shown []string
	// Notices are what the rendering could not represent and, when it has no
	// node, edge, row or lane, why it has none.
	Notices []string
}

// NodeData is one node of a rendering, with the node it is nested in.
type NodeData struct {
	ID string
	// ElementID is the declared element's durable identity, the EffectiveID the
	// written forms link by. Empty when the node stands for no identified element.
	ElementID string
	Kind      string
	Name      string
	// NameSynthesized marks a Name the model did not give: a name to key by, not one a picture shows.
	NameSynthesized bool
	Type            string
	Detail          string
	// Text heads a node whose name is not shown, in place of its kind: a value
	// specification's literal, an accept's event, a send's message.
	Text string
	// StandIn marks a node a migration made up that stands for no element of its
	// source, which a positioned drawing may elide.
	StandIn bool
	// Inherited marks a usage the owner it is drawn or listed under has through
	// typing, subclassification or subsetting rather than declares; the notation
	// prefixes its name with `^`. Name stays the bare name.
	Inherited bool `json:",omitempty"`
	// Rank is the node's place among the siblings a Rank annotation of the view
	// orders, 1 for the first; 0 is a node it does not rank.
	Rank int `json:",omitempty"`
	// InheritedBy is the owner an inherited node is drawn as a member of — a case's role,
	// a state or step of a general's body: a Layout naming it as that owner's places it alone.
	InheritedBy Origin `json:",omitzero"`
	// Arrow is "right" or "left" on an item box drawn on a connection line.
	Arrow string `json:",omitempty"`
	// Parallel marks a state whose substates run in parallel, «parallel» in its name compartment.
	Parallel bool `json:",omitempty"`
	// Shape is the notation outline of the node, derived from its metaclass and
	// the rendering kind; empty when no shape was derived.
	Shape Shape `json:",omitempty"`
	// Ports are the pins drawn on the node's border, which an edge may end at.
	Ports []Port
	// Parent is the ID of the node this one is nested in, "" for a root.
	Parent string
	// Compartment names the compartment of Parent this node is a row of, ""
	// for a node drawn as a box of its own.
	Compartment string
	Origin      Origin
	// Geometry is where the node is drawn, nil when no Layout positions it.
	Geometry *Geometry
	// Style is how the node is drawn, nil when no Style colours it.
	Style *Style
	// Verdict is the worst verification verdict overlaid on a requirement, ""
	// when none is.
	Verdict string `json:",omitempty"`
	// Fitted marks a swimlane the Layout about its performer does not place: the Layout is another lane's.
	Fitted bool
}

// DrawnForPerformer reports a node standing for a performer of what it is drawn in, a
// swimlane or a `performed by` row: no member of it, and no owner of what it holds.
func (n NodeData) DrawnForPerformer() bool {
	return n.Kind == swimlaneKind || n.Kind == performedByRowKind
}

// EdgeData is one edge of a rendering, joining two node IDs.
type EdgeData struct {
	// ElementID is the declared connection's durable identity, the EffectiveID
	// the written forms link by. Empty when no element declares the edge.
	ElementID string
	From      string
	To        string
	// FromPort and ToPort are the ports the edge ends at, "" for the node itself.
	FromPort string
	ToPort   string
	// Label is the edge's own text; FromLabel and ToLabel name its ends, drawn
	// beside them, "" for an unnamed end.
	Label     string
	FromLabel string
	ToLabel   string
	// Name is the edge's own name, "" for one anonymous or named by a migration.
	Name   string
	Kind   EdgeKind
	Origin Origin
	// InheritedBy is the owner the edge of an inherited member is drawn for — a case's
	// role: a Route naming the member as that owner's steers it alone.
	InheritedBy Origin `json:",omitzero"`
	// Route is the waypoints the edge follows, empty when no Route gives any.
	Route []Point
	// Style is how the edge is drawn, nil when no Style colours it.
	Style *Style
}

// RowData is one row of a tabular rendering: its cells, one per column, and
// where the element it reports was declared.
type RowData struct {
	Cells  []string
	Origin Origin
}

// Data is the rendering in machine-consumable form.
func (r *Rendering) Data() Data {
	return r.showing(nil).data(nil)
}

// DataWith is the rendering in machine-consumable form as the display options ask: each node's ports filtered, the
// optional notation elements shown, the roles cases share drawn, and a positioned tree's unplaced members folded into rows.
func (r *Rendering) DataWith(options Options) Data {
	r = foldCompartments(r.sharingRoles(options.Roles).showing(options.Show), options.Compartments)
	ports := r.portView(options.Ports)
	return r.data(&ports)
}

func (r *Rendering) data(ports *portView) Data {
	out := Data{
		View:      r.View,
		Kind:      r.Kind,
		Stated:    r.Stated,
		Run:       r.Run,
		RunUntil:  r.RunUntil,
		Columns:   r.Columns,
		Header:    r.Header,
		Lanes:     r.Lanes,
		Canvas:    r.Canvas,
		Direction: r.Direction,
		Notes:     r.Notes,
		Frame:     r.Frame,
		Shown:     r.Shown.Names(),
		Notices:   r.notices(),
	}
	if refusals := refusedPictureNotices(r.Pictures, r.pictureRefusals()); len(refusals) > 0 {
		out.Notices = append(append([]string(nil), out.Notices...), refusals...)
	}
	// A consumer given no node, edge, row or lane is told why, rather than left to show nothing.
	if r.blank() {
		out.Notices = append(append([]string(nil), out.Notices...), r.blankNotice())
	}
	for _, root := range r.Roots {
		out.Nodes = appendNodeData(out.Nodes, root, "", ports)
	}
	for i := range out.Nodes {
		out.Nodes[i].Shape = NodeShape(out.Kind, out.Nodes[i])
	}
	for _, edge := range r.Edges {
		out.Edges = append(out.Edges, EdgeData{From: edge.From, To: edge.To, FromPort: edge.FromPort, ToPort: edge.ToPort,
			Label: edge.Label, FromLabel: edge.FromLabel, ToLabel: edge.ToLabel, Name: edge.Name, Kind: edge.Kind, Origin: edge.Origin, InheritedBy: edge.InheritedBy,
			Route: edge.Route, Style: edge.Style, ElementID: edge.ElementID})
	}
	for i, cells := range r.Rows {
		var origin Origin
		if i < len(r.RowOrigins) {
			origin = r.RowOrigins[i]
		}
		out.Rows = append(out.Rows, RowData{Cells: cells, Origin: origin})
	}
	return out
}

// appendNodeData flattens a node and what is nested in it, parents first.
func appendNodeData(out []NodeData, node *Node, parent string, ports *portView) []NodeData {
	if node == nil {
		return out
	}
	nodePorts := node.Ports
	if ports != nil {
		nodePorts = ports.of(node)
	}
	out = append(out, NodeData{
		ID: node.ID, ElementID: node.ElementID, Kind: node.Kind, Name: node.Name, NameSynthesized: node.NameSynthesized, Type: node.Type, Detail: node.Detail,
		Text: node.Text, StandIn: node.StandIn, Inherited: node.Inherited, Rank: node.Rank, InheritedBy: node.InheritedBy, Parallel: node.Parallel, Ports: nodePorts, Parent: parent, Origin: node.Origin,
		Geometry: node.Geometry, Style: node.Style, Verdict: node.Verdict, Arrow: node.Arrow, Fitted: node.Fitted,
	})
	for _, compartment := range node.Compartments {
		for _, row := range compartment.Rows {
			out = append(out, NodeData{
				ID: row.ID, ElementID: row.ElementID, Kind: row.Kind, Name: row.Name, NameSynthesized: row.NameSynthesized, Type: row.Type, Detail: row.Detail,
				Text: row.Text, Inherited: row.Inherited, Parent: node.ID, Compartment: compartment.Name, Origin: row.Origin, Verdict: row.Verdict,
			})
		}
	}
	for _, child := range node.Children {
		out = appendNodeData(out, child, node.ID, ports)
	}
	return out
}

// appendRow adds a row of a tabular rendering and where its element was
// declared, keeping the two in step.
func (r *Rendering) appendRow(cells []string, origin Origin) {
	r.Rows = append(r.Rows, cells)
	r.RowOrigins = append(r.RowOrigins, origin)
}
