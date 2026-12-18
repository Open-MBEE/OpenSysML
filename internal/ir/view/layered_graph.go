package view

import (
	"fmt"
	"math"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// Bounds on a LayeredGraph: a client's drawing, not a model, so its size is checked before
// Graphviz is started on it. The edges are the client's and the unseen links its ranks ask for.
const (
	LayeredGraphMaxNodes = 5000
	LayeredGraphMaxEdges = 20000
	layeredGraphMaxSide  = 100000.0
)

// LayeredGraph is a drawing a client sized itself, for the layered layout the
// DOT and draw.io forms use to place: the client's boxes, Graphviz's ranks.
type LayeredGraph struct {
	// Direction is the flow direction; empty is Graphviz's top to bottom.
	Direction Direction
	Nodes     []LayeredNode
	Edges     []LayeredEdge
	// Gap is the room between neighbouring nodes and ranks, Pad the room a
	// container keeps round its members, both in pixels.
	Gap, Pad float64
	// RankGap is the room between ranks where it differs from Gap; zero is Gap.
	RankGap float64
}

// LayeredNode is one box: a leaf Width by Height, a node others name as Parent a container whose
// header is that size. Rank is its place among its siblings as a rendering states it, zero when unranked.
type LayeredNode struct {
	ID, Parent    string
	Width, Height float64
	// Beside is the room the box keeps clear to its left and its right, for what the client writes beside it.
	Beside float64
	Rank   int
}

// LayeredEdge joins two nodes by ID; one naming no node is skipped.
type LayeredEdge struct {
	From, To string
}

// Graph is the positions-only graph Graphviz lays out, or why the drawing is none: the nodes
// nested under their parents in the order given, the edges ranked as a rendering's are.
func (g LayeredGraph) Graph() (layout.Graph, error) {
	if err := g.checkSettings(); err != nil {
		return layout.Graph{}, err
	}
	nodes := make(map[string]*Node, len(g.Nodes))
	sizes := make(map[string]LayeredNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if _, twice := nodes[node.ID]; twice {
			return layout.Graph{}, fmt.Errorf("layout node %q is given twice", node.ID)
		}
		if err := node.check(); err != nil {
			return layout.Graph{}, err
		}
		nodes[node.ID] = &Node{ID: node.ID, Rank: node.Rank}
		sizes[node.ID] = node
	}
	drawing := &Rendering{}
	for _, node := range g.Nodes {
		parent, nested := nodes[node.Parent]
		if !nested {
			drawing.Roots = append(drawing.Roots, nodes[node.ID])
			continue
		}
		// A chain of parents longer than the nodes there are runs round a cycle.
		at, steps := node.Parent, 0
		for ; nodes[at] != nil && steps <= len(g.Nodes); at, steps = sizes[at].Parent, steps+1 {
			// The walk is the loop's header: it stops at a root or past the node count.
		}
		if nodes[at] != nil {
			return layout.Graph{}, fmt.Errorf("layout node %q is nested in itself", node.ID)
		}
		parent.Children = append(parent.Children, nodes[node.ID])
	}
	if links := drawing.rankLinkCount(); len(g.Edges)+links > LayeredGraphMaxEdges {
		return layout.Graph{}, fmt.Errorf("layout of %d edges and %d links between ranks: at most %d are laid out", len(g.Edges), links, LayeredGraphMaxEdges)
	}
	for _, edge := range g.Edges {
		drawing.Edges = append(drawing.Edges, Edge{From: edge.From, To: edge.To})
	}
	out := layout.Graph{Direction: string(g.Direction), Gap: g.Gap, RankGap: g.RankGap, Pad: g.Pad, Room: g.Gap, Edges: drawing.layeredEdges()}
	out.Edges = append(out.Edges, drawing.wrapLinks(out.Edges)...)
	var sized func(node *Node) layout.Node
	sized = func(node *Node) layout.Node {
		size := sizes[node.ID]
		laid := layout.Node{ID: node.ID, Width: size.Width, Height: size.Height, Beside: size.Beside}
		for _, child := range node.Children {
			laid.Children = append(laid.Children, sized(child))
		}
		return laid
	}
	for _, root := range drawing.Roots {
		out.Nodes = append(out.Nodes, sized(root))
	}
	return out, nil
}

// checkSettings refuses a graph over the node or edge limit, or whose direction or lengths no drawing has.
func (g LayeredGraph) checkSettings() error {
	if len(g.Nodes) > LayeredGraphMaxNodes {
		return fmt.Errorf("layout of %d nodes: at most %d are laid out", len(g.Nodes), LayeredGraphMaxNodes)
	}
	if len(g.Edges) > LayeredGraphMaxEdges {
		return fmt.Errorf("layout of %d edges: at most %d are laid out", len(g.Edges), LayeredGraphMaxEdges)
	}
	if g.Direction != "" {
		if _, ok := ParseDirection(string(g.Direction)); !ok {
			return fmt.Errorf("layout direction %q: a direction is %s", g.Direction, DirectionNames())
		}
	}
	if !lengthWithin(g.Gap) || !lengthWithin(g.RankGap) || !lengthWithin(g.Pad) {
		return fmt.Errorf("layout gap %v, rank gap %v and pad %v: each is a length from 0 to %v pixels", g.Gap, g.RankGap, g.Pad, layeredGraphMaxSide)
	}
	return nil
}

// check refuses a node without an id, or whose sides, room or rank no drawing has.
func (node LayeredNode) check() error {
	if node.ID == "" {
		return fmt.Errorf("layout node without an id")
	}
	if !lengthWithin(node.Width) || !lengthWithin(node.Height) {
		return fmt.Errorf("layout node %q is %v by %v: a side is from 0 to %v pixels", node.ID, node.Width, node.Height, layeredGraphMaxSide)
	}
	if !lengthWithin(node.Beside) {
		return fmt.Errorf("layout node %q keeps %v beside it: room is a length from 0 to %v pixels", node.ID, node.Beside, layeredGraphMaxSide)
	}
	if node.Rank < 0 {
		return fmt.Errorf("layout node %q has rank %d: a rank counts from 1", node.ID, node.Rank)
	}
	return nil
}

// lengthWithin tells whether a length is a number a drawing can have.
func lengthWithin(length float64) bool {
	return !math.IsNaN(length) && length >= 0 && length <= layeredGraphMaxSide
}

// wrapLinks are the unseen links wrapping the siblings no edge reaches into rows as long as there are
// rows: unlinked, a layered layout ranks them all first, in one line.
func (r *Rendering) wrapLinks(edges []layout.Edge) []layout.Edge {
	tree := r.nodeTree()
	wired := map[string]bool{}
	for _, edge := range edges {
		if tree.nodes[edge.From] == nil || tree.nodes[edge.To] == nil {
			continue
		}
		for _, end := range []string{edge.From, edge.To} {
			for id := end; id != "" && !wired[id]; id = tree.parents[id] {
				wired[id] = true
			}
		}
	}
	var links []layout.Edge
	var walk func(siblings []*Node)
	walk = func(siblings []*Node) {
		var loose []*Node
		for _, node := range siblings {
			if !wired[node.ID] {
				loose = append(loose, node)
			}
		}
		row := int(math.Ceil(math.Sqrt(float64(len(loose)))))
		for i := row; i < len(loose); i++ {
			links = append(links, layout.Edge{From: loose[i-row].ID, To: loose[i].ID})
		}
		for _, node := range siblings {
			walk(node.Children)
		}
	}
	walk(r.Roots)
	return links
}
