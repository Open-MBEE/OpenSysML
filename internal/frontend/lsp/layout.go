//go:build !sysml_lsp_core

package lsp

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view"
	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

// MethodLayout places the boxes of a drawing a client sized itself with the
// Graphviz layered layout the DOT and draw.io forms are placed with.
const MethodLayout = "opensysml/layout"

// LayoutCapability is the experimental capability the server advertises when
// it serves opensysml/layout.
const LayoutCapability = "openSysmlLayout"

// LayoutTimeout is how long Graphviz is given to place a drawing before the
// request fails, and the client lays the drawing out itself.
const LayoutTimeout = 15 * time.Second

// LayoutParams is the drawing to place: a rendering's nodes at the sizes the
// client draws them, and its edges.
type LayoutParams struct {
	// Direction is the flow direction, TB, BT, LR or RL; empty is top to bottom.
	Direction string       `json:"direction,omitempty"`
	Nodes     []LayoutNode `json:"nodes"`
	Edges     []LayoutEdge `json:"edges,omitempty"`
	// Gap is the room between neighbouring nodes and ranks, Pad the room a
	// container keeps round its members, in pixels.
	Gap float64 `json:"gap"`
	// RankGap is the room between ranks where it differs from Gap; absent is Gap.
	RankGap float64 `json:"rankGap,omitzero"`
	Pad     float64 `json:"pad"`
}

// LayoutNode is one box to place. A node others name as Parent is a
// container, Width by Height its header; Rank is the rendering node's rank.
type LayoutNode struct {
	ID     string  `json:"id"`
	Parent string  `json:"parent,omitempty"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Beside is the room the box keeps clear on each side along its rank, for what is written beside it.
	Beside float64 `json:"beside,omitzero"`
	Rank   int     `json:"rank,omitzero"`
}

// LayoutEdge joins two nodes by id.
type LayoutEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// LayoutResult is every node's box by id, in pixels from the drawing's top-left corner. Where no
// Graphviz runs, Boxes is absent and Unavailable says why, so the client lays the drawing out itself.
type LayoutResult struct {
	Boxes       map[string]LayoutBox `json:"boxes,omitempty"`
	Unavailable string               `json:"unavailable,omitempty"`
}

// LayoutBox is a placed node: its top-left corner and size.
type LayoutBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Layout answers opensysml/layout. A host without Graphviz is an answer, not a failure; a drawing
// that is no graph, or that Graphviz has not laid out by LayoutTimeout or the request's cancellation, is an error.
func (s *Server) Layout(ctx context.Context, params *LayoutParams) (*LayoutResult, error) {
	g := view.LayeredGraph{Direction: view.Direction(params.Direction), Gap: params.Gap, RankGap: params.RankGap, Pad: params.Pad}
	for _, node := range params.Nodes {
		g.Nodes = append(g.Nodes, view.LayeredNode{ID: node.ID, Parent: node.Parent, Width: node.Width, Height: node.Height, Beside: node.Beside, Rank: node.Rank})
	}
	for _, edge := range params.Edges {
		g.Edges = append(g.Edges, view.LayeredEdge{From: edge.From, To: edge.To})
	}
	laid, err := g.Graph()
	if err != nil {
		return nil, fmt.Errorf("%s: %w", MethodLayout, err)
	}
	path, err := layout.Locate()
	if err != nil {
		var missing *layout.NotFoundError
		if errors.As(err, &missing) || errors.Is(err, layout.ErrUnavailable) {
			return &LayoutResult{Unavailable: err.Error()}, nil
		}
		return nil, fmt.Errorf("%s: %w", MethodLayout, err)
	}
	ctx, cancel := context.WithTimeout(ctx, LayoutTimeout)
	defer cancel()
	placed, err := layout.PlaceContext(ctx, path, laid)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", MethodLayout, err)
	}
	out := &LayoutResult{Boxes: make(map[string]LayoutBox, len(placed))}
	for id, box := range placed {
		out.Boxes[id] = LayoutBox(box)
	}
	return out, nil
}
