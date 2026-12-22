package view

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/view/layout"
)

type dotLayoutSnapshot struct {
	nodes map[string]dotLayoutNode
	edges map[[2]string][]dotLayoutEdge
}

type dotLayoutNode struct {
	Name, BB, Pos, Width, Height, Label, XLP, LP, LWidth, LHeight, Shape string
	ID                                                                   int `json:"_gvid"`
}

type dotLayoutEdge struct {
	Tail, Head         int
	TailPort, HeadPort string
	Pos, LP, XLP       string
	HeadLP             string `json:"head_lp"`
	TailLP             string `json:"tail_lp"`
}

func snapshotDOT(ctx context.Context, source string, positioned, routed bool) (*dotLayoutSnapshot, error) {
	path, err := layout.Locate()
	var missing *layout.NotFoundError
	if errors.As(err, &missing) || errors.Is(err, layout.ErrUnavailable) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	answer, err := layout.Snapshot(ctx, path, source, positioned, routed)
	if err != nil {
		return nil, err
	}
	var graph struct {
		Objects []dotLayoutNode
		Edges   []dotLayoutEdge
	}
	if err := json.Unmarshal(answer, &graph); err != nil {
		return nil, fmt.Errorf("read DOT geometry: %w", err)
	}
	s := &dotLayoutSnapshot{nodes: map[string]dotLayoutNode{}, edges: map[[2]string][]dotLayoutEdge{}}
	names := map[int]string{}
	for _, node := range graph.Objects {
		names[node.ID] = dotQuote(node.Name)
		s.nodes[node.Name] = node
	}
	for _, edge := range graph.Edges {
		key := [2]string{names[edge.Tail], names[edge.Head]}
		if edge.TailPort != "" {
			key[0] += ":" + dotQuote(edge.TailPort)
		}
		if edge.HeadPort != "" {
			key[1] += ":" + dotQuote(edge.HeadPort)
		}
		s.edges[key] = append(s.edges[key], edge)
	}
	return s, nil
}

func (w *dotWriter) snapshotCluster(id string) string {
	if w.snapshot == nil {
		return ""
	}
	return w.snapshot.nodes[id].BB
}

func (w *dotWriter) writeDOTNode(id, indent string, attrs []string) {
	fmt.Fprintf(&w.b, "%s%s [%s];\n", indent, dotQuote(id), strings.Join(w.snapshotNode(id, attrs), ", "))
}

func (w *dotWriter) snapshotNode(id string, attrs []string) []string {
	if w.snapshot != nil {
		if node := w.snapshot.nodes[id]; node.Pos != "" {
			width, height := node.Width, node.Height
			if node.Shape == "plain" {
				attrs = append(attrs, "shape=none", dotMarginZero)
			}
			if node.Shape == "doublecircle" {
				// Graphviz adds four points on each side for the outer ring.
				width, height = insetDoubleCircle(width), insetDoubleCircle(height)
			}
			attrs = writeGeometry(attrs, "pos", strings.TrimSuffix(node.Pos, "!")+"!", "width", width,
				"height", height, "fixedsize", "true", "xlp", node.XLP)
		} else if w.snapshotError == nil {
			w.snapshotError = fmt.Errorf("missing Pilot layout for DOT node %q", id)
		}
	}
	return attrs
}

func insetDoubleCircle(diameter string) string {
	inches, _ := strconv.ParseFloat(diameter, 64)
	return formatCoord(max(0, inches-8.0/72))
}

func (w *dotWriter) snapshotEdge(from, to string, attrs []string) []string {
	if w.snapshot == nil {
		return attrs
	}
	key := [2]string{from, to}
	edges := w.snapshot.edges[key]
	if len(edges) == 0 {
		if w.snapshotError == nil {
			w.snapshotError = fmt.Errorf("missing Pilot layout for DOT edge %s -> %s", from, to)
		}
		return attrs
	}
	edge := edges[0]
	w.snapshot.edges[key] = edges[1:]
	return writeGeometry(attrs, "pos", edge.Pos, "lp", edge.LP, "head_lp", edge.HeadLP, "tail_lp", edge.TailLP, "xlp", edge.XLP)
}

func writeGeometry(attrs []string, pairs ...string) []string {
	for i := 0; i < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			attrs = append(attrs, pairs[i]+"="+dotQuote(pairs[i+1]))
		}
	}
	return dotOverridden(attrs)
}
