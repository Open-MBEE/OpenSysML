package lower

import (
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// NodeForm is how a node of an action graph was written, which decides what a
// consumer checks of it: finer than its NodeKind, which says what it does.
type NodeForm uint8

const (
	// FormOther is a node of no form below.
	FormOther NodeForm = iota
	FormInitial
	FormFinal
	FormFork
	FormJoin
	FormMerge
	FormDecision
	// FormAction is an action node written with the `action` keyword in a flow.
	FormAction
	// FormUsage is a usage standing as a node: a nested or performed action, an accept.
	FormUsage
	FormLoop
	FormIf
	FormAssign
	FormSend
	FormTerminate
)

// FormOf is how the node behind id was written.
func (g *ActionGraph) FormOf(id program.NodeID) NodeForm {
	switch g.Provenance.Node(id).(type) {
	case *ast.InitialNode:
		return FormInitial
	case *ast.FinalNode:
		return FormFinal
	case *ast.ForkNode:
		return FormFork
	case *ast.JoinNode:
		return FormJoin
	case *ast.MergeNode:
		return FormMerge
	case *ast.DecisionNode:
		return FormDecision
	case *ast.ActionExecutionNode:
		return FormAction
	case *ast.Usage:
		return FormUsage
	case *ast.WhileLoopActionNode:
		return FormLoop
	case *ast.IfActionNode:
		return FormIf
	case *ast.AssignmentActionNode:
		return FormAssign
	case *ast.SendStatement:
		return FormSend
	case *ast.TerminateStatement:
		return FormTerminate
	}
	return FormOther
}

// NodeStep is how the interpreter performs a node when a token reaches it.
type NodeStep uint8

const (
	// StepRefused is a node the interpreter cannot perform; StepRefusal says why.
	StepRefused NodeStep = iota
	StepInitial
	StepFinal
	StepFork
	StepJoin
	StepMerge
	StepDecision
	// StepAction is an action node written with the `action` keyword in a flow.
	StepAction
	// StepNested is a usage performed as a nested action, or a nested case.
	StepNested
	// StepStatement is a node that runs the one statement, or the run of them, it stands for.
	StepStatement
)

// StepOf is how the interpreter performs the node behind id.
func (g *ActionGraph) StepOf(id program.NodeID) NodeStep {
	switch n := g.Provenance.Node(id).(type) {
	case *ast.InitialNode:
		return StepInitial
	case *ast.FinalNode:
		return StepFinal
	case *ast.ForkNode:
		return StepFork
	case *ast.JoinNode:
		return StepJoin
	case *ast.MergeNode:
		return StepMerge
	case *ast.DecisionNode:
		return StepDecision
	case *ast.ActionExecutionNode:
		return StepAction
	case *ast.Usage:
		if n.Kind.IsAction() || IsCaseNode(n) {
			return StepNested
		}
		if g.StatementRun(id) || n.Kind == ast.UsageConstraint || n.IsMessage() {
			return StepStatement
		}
	case *ast.PerformActionNode, *ast.WhileLoopActionNode, *ast.IfActionNode,
		*ast.AssignmentActionNode, *ast.SendStatement, *ast.TerminateStatement:
		return StepStatement
	}
	return StepRefused
}

// StepRefusal is the message refusing the node behind id, which StepOf answers StepRefused for.
func (g *ActionGraph) StepRefusal(id program.NodeID) string {
	node := g.Provenance.Node(id)
	if usage, ok := node.(*ast.Usage); ok {
		return fmt.Sprintf("unsupported usage kind in action: %v", usage.Kind)
	}
	return fmt.Sprintf("unsupported node type: %T", node)
}

// FormName names the form of the node behind id for a message refusing it.
func (g *ActionGraph) FormName(id program.NodeID) string {
	return fmt.Sprintf("%T", g.Provenance.Node(id))
}

// Invokes reports whether the node behind id performs another action rather
// than stating a body of its own, as the interpreter decides it.
func (g *ActionGraph) Invokes(id program.NodeID) bool {
	switch n := g.Provenance.Node(id).(type) {
	case *ast.ActionExecutionNode:
		return n.ActionRef != nil
	case *ast.Usage:
		if n.PerformedInvocation() != nil {
			return true
		}
		for _, rel := range n.Relationships {
			if rel.Kind != ast.RelTyping && rel.Kind != ast.RelReferences {
				continue
			}
			if _, ok := rel.Target.(*ast.QualifiedName); ok {
				return true
			}
		}
	}
	return false
}

// PerformsCall reports whether the node behind id is a usage naming an action it performs (UsageCall).
func (g *ActionGraph) PerformsCall(id program.NodeID) bool {
	usage, ok := g.Provenance.Node(id).(*ast.Usage)
	if !ok {
		return false
	}
	_, performs := UsageCall(usage)
	return performs
}

// CaseNode reports whether the node behind id is a nested analysis or verification case.
func (g *ActionGraph) CaseNode(id program.NodeID) bool {
	usage, ok := g.Provenance.Node(id).(*ast.Usage)
	return ok && IsCaseNode(usage)
}

// ExpressionOf is the expression an action node written `action a = e` computes, 0 for none.
func (g *ActionGraph) ExpressionOf(id program.NodeID) program.ExprID {
	if action, ok := g.Provenance.Node(id).(*ast.ActionExecutionNode); ok {
		return g.Exprs.Intern(action.Expression, g.Scope)
	}
	return 0
}

// NodeName is the name a message calls the node behind id by, "" when it has none.
func (g *ActionGraph) NodeName(id program.NodeID) string {
	if g == nil || int(id) >= len(g.Origins) {
		return ""
	}
	return g.Origins[id].Name
}

// NamesOf lists every name the node behind id answers to: its name, then the
// short name a usage or a definition declares when that is another name.
func (g *ActionGraph) NamesOf(id program.NodeID) []string {
	name := g.NodeName(id)
	var names []string
	if name != "" {
		names = append(names, name)
	}
	var short string
	switch n := g.Provenance.Node(id).(type) {
	case *ast.Usage:
		short = n.Ident.ShortName
	case *ast.Definition:
		short = n.Ident.ShortName
	}
	if short != "" && short != name {
		names = append(names, short)
	}
	return names
}

// DeclaresFunction reports whether the node behind id is a function, which alone may declare a `return` parameter.
func (g *ActionGraph) DeclaresFunction(id program.NodeID) bool {
	return semantics.DeclaresFunction(g.Provenance.Node(id))
}

// TraceLabel names the node behind id as a trace names it: by its name, else by what it does.
func (g *ActionGraph) TraceLabel(id program.NodeID) string {
	return NodeLabel(g.Provenance.Node(id))
}

func labelOr(name, kind string) string {
	if name != "" {
		return name
	}
	return kind
}

// declared is the declaration behind id, nil for a nil graph and for an id it does not index.
func (g *ActionGraph) declared(id program.NodeID) ast.Node {
	if g == nil {
		return nil
	}
	return g.Provenance.Node(id)
}

// HasStepMultiplicityOf is HasStepMultiplicity of the node behind id.
func (g *ActionGraph) HasStepMultiplicityOf(id program.NodeID, model *semantics.Model) bool {
	return g.HasStepMultiplicity(g.declared(id), model)
}

// PerformsStepOf reports whether a performance of the flow can reach the node behind id: not
// an abstract or `ref` usage no succession touches, which no flow starts at.
func (g *ActionGraph) PerformsStepOf(id program.NodeID) bool {
	node := g.declared(id)
	return node == nil || id == g.initial || len(g.IncomingOf(id)) > 0 || performedStep(g, node)
}

// StepCountOf is StepCount of the node behind id.
func (g *ActionGraph) StepCountOf(id program.NodeID, model *semantics.Model) (int64, error) {
	return g.StepCount(g.declared(id), model)
}

// CheckStepOf is CheckStep of the node behind id.
func (g *ActionGraph) CheckStepOf(id program.NodeID, model *semantics.Model) error {
	return g.CheckStep(g.declared(id), model)
}

// DeclaredStep is a flow of the one step and the step's id in it, for asking the step questions
// of a performance no flow orders (a state's entry, do or exit); no flow for a nil step.
func DeclaredStep(step *ast.Usage, scope *symbols.Scope) (*ActionGraph, program.NodeID) {
	if step == nil {
		return nil, 0
	}
	draft := newFlowDraft(scope)
	draft.Nodes = []ast.Node{step}
	draft.Scopes = map[ast.Node]*symbols.Scope{step: scope}
	if step.Multiplicity != nil {
		draft.Multiplicities = map[ast.Node]*ast.Multiplicity{step: step.Multiplicity}
	}
	graph := draft.seal()
	return graph, graph.ids[step]
}

// StepErrorOf is StepError for the node behind id.
func (g *ActionGraph) StepErrorOf(id program.NodeID, model *semantics.Model, code, reason string, declaration ast.Node) *StepMultiplicityError {
	return g.StepError(g.declared(id), model, code, reason, declaration)
}

// StatesMultiplicity reports whether the node states how many times it is performed.
func (g *ActionGraph) StatesMultiplicity(id program.NodeID) bool {
	return g.node(id).multiplicity != nil
}

// Waits reports whether a node of the flow accepts a message.
func (g *ActionGraph) Waits() bool {
	if g == nil {
		return false
	}
	for id := range g.nodes {
		if g.nodes[id].accept != nil {
			return true
		}
	}
	return false
}

// statesObjectFlow reports whether an object flow leaves a node of the flow.
func (g *ActionGraph) statesObjectFlow() bool { return len(g.flowSources) > 0 }

// ReceivesFlow reports whether an object flow of the flow ends at the node behind id.
func (g *ActionGraph) ReceivesFlow(id program.NodeID) bool {
	if g == nil {
		return false
	}
	for _, source := range g.flowSources {
		for _, flow := range g.node(source).flows {
			if flow.TargetID == id {
				return true
			}
		}
	}
	return false
}

// PassesValues reports whether the flow binds or carries a value between the pins of its nodes.
func (g *ActionGraph) PassesValues() bool {
	return g != nil && (len(g.Bindings) > 0 || len(g.ValueBindings) > 0 || g.statesObjectFlow())
}

// MultiplicityTextOf is MultiplicityText of the node behind id.
func (g *ActionGraph) MultiplicityTextOf(id program.NodeID, model *semantics.Model) string {
	return g.MultiplicityText(g.Provenance.Node(id), model)
}

// CrossesPerPerformanceOf is CrossesPerPerformance of the node behind id.
func (g *ActionGraph) CrossesPerPerformanceOf(id program.NodeID, model *semantics.Model) bool {
	return g.CrossesPerPerformance(g.Provenance.Node(id), model)
}

// ReadsAtStartOf reports whether a performance of the node behind id, beginning,
// evaluates initial values at its start shot before its body runs.
func (g *ActionGraph) ReadsAtStartOf(id program.NodeID) bool {
	n := g.node(id)
	return len(n.body) > 0 && slices.ContainsFunc(n.features, func(f Feature) bool { return f.value != nil })
}

// BodyDividesOf is BodyDivides of the node behind id.
func (g *ActionGraph) BodyDividesOf(id program.NodeID) bool {
	return BodyDivides(g, g.Provenance.Node(id))
}

// BodyOrderOf is BodyStatementOrder of stmts, a body of the node behind id.
func (g *ActionGraph) BodyOrderOf(id program.NodeID, stmts []Statement) *StatementOrder {
	return BodyStatementOrder(g, g.Provenance.Node(id), stmts)
}

// Timed reports whether the accept waits on the clock rather than for a message.
func (a Accept) Timed() bool {
	_, timed := a.Trigger.(*ast.TimeEvent)
	return timed
}

// For reports a `for` loop, which iterates over a collection.
func (l Loop) For() bool { return l.Kind == ast.LoopFor }

// PostTested reports a loop whose condition is tested after each run of its body.
func (l Loop) PostTested() bool { return l.Kind == ast.LoopUntil }

// Word is the keyword the loop was written with.
func (l Loop) Word() string { return l.Kind.String() }

// Same reports whether l and other are one loop statement.
func (l Loop) Same(other Loop) bool { return l.Node == other.Node }

// Chained reports an assignment whose target walks a feature chain.
func (a Assign) Chained() bool { return a.Chain != nil }

// Signal names the signal type the send posts: the type its message names, else
// the form its message was written in where it is a value.
func (s Send) Signal() string {
	switch m := s.message.(type) {
	case *ast.QualifiedName:
		return ast.QualifiedText(m)
	case *ast.InvocationExpr:
		return ast.QualifiedText(m.Type)
	}
	return NodeLabel(s.message)
}

// Written is where the flow was declared and whether it was declared at all.
func (f ObjectFlow) Written() (source.Span, bool) {
	if f.decl == nil {
		return source.Span{}, false
	}
	return f.decl.Span(), true
}

// Carrying reports whether the succession is the one flow's declaration states.
func (e ActionEdge) Carrying(flow ObjectFlow) bool {
	return e.Flow != 0 && e.Flow == flow.Index && e.SourceID == flow.SourceID
}

// FlowKey names an object flow within its graph: the node it leaves and its position among that node's.
type FlowKey struct {
	Source program.NodeID
	Index  uint32
}

// Key is the flow's name within its graph.
func (f ObjectFlow) Key() FlowKey { return FlowKey{Source: f.SourceID, Index: f.Index} }

// CountsTarget reports whether the succession states a multiplicity at its target end.
func (e ActionEdge) CountsTarget() bool { return e.targetMultiplicity != nil }

// ScopeOf is the namespace the node behind id owns, nil for none.
func (g *ActionGraph) ScopeOf(id program.NodeID) *symbols.Scope {
	return g.scopeAt(g.Provenance.Node(id))
}

// Footprint is what evaluating the expression in scope reads and writes.
func (e *ExprEntry) Footprint(resolver *resolve.Resolver, sem *semantics.Model, scope *symbols.Scope) Footprint {
	if e == nil {
		return ExpressionFootprint(resolver, sem, scope, nil)
	}
	return ExpressionFootprint(resolver, sem, scope, e.Tree)
}

// Gated reports a succession flow a succession leads to, which may guard it.
func (f ObjectFlow) Gated() bool { return f.gate != nil }

// statedMultiplicities adds to into the multiplicity each node of the flow states, by its declaration.
func (g *ActionGraph) statedMultiplicities(into map[ast.Node]*ast.Multiplicity) {
	for id, node := range g.Provenance.nodes {
		if multiplicity := g.node(program.NodeID(tableIndex(id))).multiplicity; multiplicity != nil {
			into[node] = multiplicity
		}
	}
}
