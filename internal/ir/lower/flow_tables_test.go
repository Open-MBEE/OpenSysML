package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// flowTable is what a flow records of its nodes under one heading, keyed by the
// declaration of each node recording something there.
func flowTable[T any](g *ActionGraph, of func(id program.NodeID, rec *flowNode) (T, bool)) map[ast.Node]T {
	table := make(map[ast.Node]T)
	for i, id := range g.NodeIDs() {
		if value, ok := of(id, g.node(id)); ok {
			table[g.decls()[i]] = value
		}
	}
	return table
}

func flowEdges(g *ActionGraph) map[ast.Node][]ActionEdge {
	return flowTable(g, func(_ program.NodeID, rec *flowNode) ([]ActionEdge, bool) { return rec.edges, len(rec.edges) > 0 })
}

func flowDataFlows(g *ActionGraph) map[ast.Node][]ObjectFlow {
	return flowTable(g, func(_ program.NodeID, rec *flowNode) ([]ObjectFlow, bool) { return rec.flows, len(rec.flows) > 0 })
}

func flowBodies(g *ActionGraph) map[ast.Node][]Statement {
	return flowTable(g, func(_ program.NodeID, rec *flowNode) ([]Statement, bool) { return rec.body, len(rec.body) > 0 })
}

func flowAccepts(g *ActionGraph) map[ast.Node]Accept {
	return flowTable(g, func(id program.NodeID, _ *flowNode) (Accept, bool) { return g.AcceptOf(id) })
}

func flowSubflows(g *ActionGraph) map[ast.Node]*Subflow {
	return flowTable(g, func(_ program.NodeID, rec *flowNode) (*Subflow, bool) { return rec.subflow, rec.subflow != nil })
}

func flowFootprints(g *ActionGraph) map[ast.Node]Footprint {
	return flowTable(g, func(id program.NodeID, _ *flowNode) (Footprint, bool) { return g.FootprintOf(id) })
}

func flowBindingFootprints(g *ActionGraph) map[ast.Node]Footprint {
	return flowTable(g, func(id program.NodeID, _ *flowNode) (Footprint, bool) { return g.BindingFootprintOf(id), true })
}

// at is what a sealed flow records of the node lowered from decl.
func (g *ActionGraph) at(decl ast.Node) *flowNode { return g.node(g.ids[decl]) }
