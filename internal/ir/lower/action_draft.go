package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// flowDraft is a flow while lowering builds it, keyed by declaration because inheritance
// still adds, replaces and drops nodes; seal numbers them and files each table by id.
type flowDraft struct {
	// ActionGraph is the flow being built: what it records that no node keys is written to it directly.
	*ActionGraph

	// Nodes in the graph (InitialNode, FinalNode, ExecutionNode, etc.), in graph order.
	Nodes []ast.Node

	// Edges: source node → successions in declaration order.
	Edges map[ast.Node][]ActionEdge

	// Multiplicities are the declarations on action nodes themselves.
	Multiplicities map[ast.Node]*ast.Multiplicity

	// DataFlows: source node → list of object flows
	DataFlows map[ast.Node][]ObjectFlow

	// Bodies: node → the statements that node executes, in declaration order
	Bodies map[ast.Node][]Statement

	// Features: node → the parameters and attributes the node declares itself,
	// in declaration order.
	Features map[ast.Node][]Feature

	// Scopes: node → the namespace the node owns, which its features resolve in.
	Scopes map[ast.Node]*symbols.Scope

	// Accepts: node → the message that node waits for
	Accepts map[ast.Node]Accept

	// Subflows: node → the flow the node's own members state.
	Subflows map[ast.Node]*Subflow

	// Initial is the node a `first` names or the body's start node, nil for neither.
	Initial ast.Node

	doneMarker ast.Node

	// Finals are the final nodes.
	Finals []ast.Node

	// StatementRuns marks the nodes that stand for a run of statements, each keyed
	// by the first statement of the run.
	StatementRuns map[ast.Node]bool

	// Performs records the inherited action type a redefining node performs
	// when the node has no own invocation.
	Performs map[ast.Node]PerformedType

	// MergedTypedSubflows records typed action nodes whose body was merged into
	// their subflow.
	MergedTypedSubflows map[ast.Node]PerformedType

	replacedByIncompatible map[ast.Node]ast.Node

	// BlockNodes: node → the action nodes the blocks of its body declare, in declaration order.
	BlockNodes map[ast.Node][]ast.Node

	// enclosesBlocks records that the flow lowered whole, so its nodes enclose the
	// block flows their bodies state.
	enclosesBlocks bool

	// impliedSteps: chained action → the step a succession end chaining to it
	// through an object implies, where the body states no step performing it.
	impliedSteps map[chainKey]ast.Node
}

// newFlowDraft starts the draft of a flow whose body is declared in scope.
func newFlowDraft(scope *symbols.Scope) *flowDraft {
	return (&flowDraft{
		ActionGraph:    &ActionGraph{Scope: scope},
		Nodes:          make([]ast.Node, 0),
		Edges:          make(map[ast.Node][]ActionEdge),
		Multiplicities: make(map[ast.Node]*ast.Multiplicity),
		DataFlows:      make(map[ast.Node][]ObjectFlow),
		Bodies:         make(map[ast.Node][]Statement),
		Accepts:        make(map[ast.Node]Accept),
		Finals:         make([]ast.Node, 0),
	}).open()
}

// open has the flow answer from the draft until it is sealed, so that a question
// lowering asks of the flow midway reads what is built so far.
func (d *flowDraft) open() *flowDraft {
	d.draft = d
	return d
}

// seal numbers the draft's nodes from 1 in the order of Nodes and files what it holds
// of each under that id; the draft is not to be written to again.
func (d *flowDraft) seal() *ActionGraph {
	g := d.ActionGraph
	d.internExprs()
	n := len(d.Nodes) + 1
	g.ids = make(map[ast.Node]program.NodeID, len(d.Nodes))
	g.nodes = make([]flowNode, 1, n)
	g.Origins = make([]program.Origin, 1, n)
	g.Kinds = make([]program.NodeKind, 1, n)
	g.Provenance.nodes = make([]ast.Node, 1, n)
	paths := originPaths{}
	for _, node := range d.Nodes {
		if _, seen := g.ids[node]; seen {
			continue
		}
		g.ids[node] = program.NodeID(tableIndex(len(g.Provenance.nodes)))
		g.Provenance.nodes = append(g.Provenance.nodes, node)
		kind := d.nodeKind(node)
		g.Kinds = append(g.Kinds, kind)
		g.Origins = append(g.Origins, g.nodeOrigin(node, kind, paths))
		rec := d.record(node)
		if sub := rec.subflow; sub != nil && sub.Graph != nil && sub.Graph.Enclosing == g {
			sub.Graph.enclosingNode = g.ids[node]
		}
		if len(rec.flows) > 0 {
			g.flowSources = append(g.flowSources, g.ids[node])
		}
		g.nodes = append(g.nodes, rec)
	}
	g.initial = g.ids[d.Initial]
	g.finals = g.nodeIDs(d.Finals)
	g.draft = nil
	g.stampIDs()
	if d.enclosesBlocks {
		encloseBlockFlows(g)
	}
	return g
}

// record is what the draft holds of node.
func (d *flowDraft) record(node ast.Node) flowNode {
	rec := flowNode{
		edges:        d.Edges[node],
		multiplicity: d.Multiplicities[node],
		flows:        d.DataFlows[node],
		body:         d.Bodies[node],
		features:     d.Features[node],
		scope:        d.Scopes[node],
		subflow:      d.Subflows[node],
		statementRun: d.StatementRuns[node],
		blockNodes:   d.BlockNodes[node],
	}
	if accept, ok := d.Accepts[node]; ok {
		rec.accept = &accept
	}
	if performs, ok := d.Performs[node]; ok {
		performs.close(d.resolver, d.Exprs)
		rec.performs = &performs
	}
	if merged, ok := d.MergedTypedSubflows[node]; ok {
		merged.close(d.resolver, d.Exprs)
		rec.mergedType = &merged
	}
	return rec
}

// edgesAt is the successions out of the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) edgesAt(decl ast.Node) []ActionEdge {
	if g.draft != nil {
		return g.draft.Edges[decl]
	}
	return g.node(g.ids[decl]).edges
}

// bodyAt is the statements executed by the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) bodyAt(decl ast.Node) []Statement {
	if g.draft != nil {
		return g.draft.Bodies[decl]
	}
	return g.node(g.ids[decl]).body
}

// featuresAt is the features declared by the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) featuresAt(decl ast.Node) []Feature {
	if g.draft != nil {
		return g.draft.Features[decl]
	}
	return g.node(g.ids[decl]).features
}

// flowsAt is the object flows out of the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) flowsAt(decl ast.Node) []ObjectFlow {
	if g.draft != nil {
		return g.draft.DataFlows[decl]
	}
	return g.node(g.ids[decl]).flows
}

// scopeAt is the namespace owned by the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) scopeAt(decl ast.Node) *symbols.Scope {
	if g.draft != nil {
		return g.draft.Scopes[decl]
	}
	return g.node(g.ids[decl]).scope
}

// multiplicityAt is the multiplicity stated on the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) multiplicityAt(decl ast.Node) *ast.Multiplicity {
	if g.draft != nil {
		return g.draft.Multiplicities[decl]
	}
	return g.node(g.ids[decl]).multiplicity
}

// subflowAt is the flow stated by the members of the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) subflowAt(decl ast.Node) *Subflow {
	if g.draft != nil {
		return g.draft.Subflows[decl]
	}
	return g.node(g.ids[decl]).subflow
}

// statementRunAt is whether a run of statements stands behind the node lowered from decl, read from the draft until the flow is sealed.
func (g *ActionGraph) statementRunAt(decl ast.Node) bool {
	if g.draft != nil {
		return g.draft.StatementRuns[decl]
	}
	return g.node(g.ids[decl]).statementRun
}

// node is what the flow records of the node behind id, an empty record for an id
// naming none; shared, not to be modified.
func (g *ActionGraph) node(id program.NodeID) *flowNode {
	if g == nil || id == 0 || int(id) >= len(g.nodes) {
		return &flowNode{}
	}
	return &g.nodes[id]
}

// decls are the declarations the flow's nodes were lowered from, in graph order.
func (g *ActionGraph) decls() []ast.Node {
	if g.draft != nil {
		return g.draft.Nodes
	}
	if len(g.Provenance.nodes) == 0 {
		return nil
	}
	return g.Provenance.nodes[1:]
}
