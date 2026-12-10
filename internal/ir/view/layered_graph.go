package view

import (
	"context"
	"fmt"
	"math"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// Bounds on a LayeredGraph: a client's drawing, not a model, so its size is
// checked before Graphviz is started on it.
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
	Rank          int
}

// LayeredEdge joins two nodes by ID; one naming no node is skipped.
type LayeredEdge struct {
	From, To string
}

// Place lays the graph out with the Graphviz at path, until ctx ends, and answers
// every node's box in pixels from the drawing's top-left corner.
func (g LayeredGraph) Place(ctx context.Context, path string) (map[string]layout.Box, error) {
	laid, err := g.graph()
	if err != nil {
		return nil, err
	}
	return layout.PlaceContext(ctx, path, laid)
}

// graph is the positions-only graph Graphviz lays out: the nodes nested under
// their parents in the order given, the edges ranked as a rendering's are.
func (g LayeredGraph) graph() (layout.Graph, error) {
	if len(g.Nodes) > LayeredGraphMaxNodes {
		return layout.Graph{}, fmt.Errorf("layout of %d nodes: at most %d are laid out", len(g.Nodes), LayeredGraphMaxNodes)
	}
	if len(g.Edges) > LayeredGraphMaxEdges {
		return layout.Graph{}, fmt.Errorf("layout of %d edges: at most %d are laid out", len(g.Edges), LayeredGraphMaxEdges)
	}
	if g.Direction != "" {
		if _, ok := ParseDirection(string(g.Direction)); !ok {
			return layout.Graph{}, fmt.Errorf("layout direction %q: a direction is %s", g.Direction, DirectionNames())
		}
	}
	if !lengthWithin(g.Gap) || !lengthWithin(g.RankGap) || !lengthWithin(g.Pad) {
		return layout.Graph{}, fmt.Errorf("layout gap %v, rank gap %v and pad %v: each is a length from 0 to %v pixels", g.Gap, g.RankGap, g.Pad, layeredGraphMaxSide)
	}
	nodes := make(map[string]*Node, len(g.Nodes))
	sizes := make(map[string]LayeredNode, len(g.Nodes))
	for _, node := range g.Nodes {
		if node.ID == "" {
			return layout.Graph{}, fmt.Errorf("layout node without an id")
		}
		if _, twice := nodes[node.ID]; twice {
			return layout.Graph{}, fmt.Errorf("layout node %q is given twice", node.ID)
		}
		if !lengthWithin(node.Width) || !lengthWithin(node.Height) {
			return layout.Graph{}, fmt.Errorf("layout node %q is %v by %v: a side is from 0 to %v pixels", node.ID, node.Width, node.Height, layeredGraphMaxSide)
		}
		if node.Rank < 0 {
			return layout.Graph{}, fmt.Errorf("layout node %q has rank %d: a rank counts from 1", node.ID, node.Rank)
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
		}
		if nodes[at] != nil {
			return layout.Graph{}, fmt.Errorf("layout node %q is nested in itself", node.ID)
		}
		parent.Children = append(parent.Children, nodes[node.ID])
	}
	for _, edge := range g.Edges {
		drawing.Edges = append(drawing.Edges, Edge{From: edge.From, To: edge.To})
	}
	out := layout.Graph{Direction: string(g.Direction), Gap: g.Gap, RankGap: g.RankGap, Pad: g.Pad, Edges: drawing.layeredEdges()}
	out.Edges = append(out.Edges, drawing.wrapLinks(out.Edges)...)
	var sized func(node *Node) layout.Node
	sized = func(node *Node) layout.Node {
		size := sizes[node.ID]
		laid := layout.Node{ID: node.ID, Width: size.Width, Height: size.Height}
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
