// Package lower provides AST → execution IR lowering.
// Converts declarative members (TransitionMember, EntryMember) to
// operational graphs (nodes + edges) that executors consume.
package lower

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ActionGraph is the execution IR for actions.
// Nodes represent control flow points, edges represent flow paths.
type ActionGraph struct {
	// Scope is the scope the action's body was declared in, in which every
	// expression written directly among its members resolves its names. A nested
	// node or a body-local block carries its own scope instead.
	Scope *symbols.Scope

	// Attributes are the attribute defaults the action declares, in order.
	Attributes []Attribute

	// Parameters are the directed parameters the action declares itself (`in
	// bread : Bread;`, `out toast : Toast;`, `return r;`), in declaration order:
	// the pins on its own frame. A usage's inherited ones are its type's.
	Parameters []Feature

	// nodes is what the flow records of each node, by id, dense from 1 in graph
	// order; nodes[0] is unused.
	nodes []flowNode

	// draft is the flow's draft while lowering builds it, nil once it is sealed.
	draft *flowDraft

	// ids is the one map back from a declaration to the id of the node lowered from it.
	ids map[ast.Node]program.NodeID

	// Origins is each node's origin by id; Origins[0] is unused.
	Origins []program.Origin

	// Kinds is each node's kind by id; Kinds[0] is unused.
	Kinds []program.NodeKind

	// Provenance maps the ids back to the declarations they were lowered from.
	Provenance Provenance

	// footprints is, by id, what advancing a token through the node may read, write,
	// send, accept and converge on; computed on the first call of footprintList.
	footprints     []Footprint
	footprintsOnce sync.Once
	// bindingFootprints is, by id, what binding the node's features, pins and payload
	// touches, apart from its body's statements; computed by bindingFootprintList.
	bindingFootprints     []Footprint
	bindingFootprintsOnce sync.Once

	// incoming is, by id, the successions into the node; computed on the first call of IncomingOf.
	incoming     [][]ActionEdge
	incomingOnce sync.Once

	// hosts is the order of each statement list a node's performance has run, computed
	// on the first call of HostedOrder for the list.
	hosts sync.Map
	// inPlace is the order of each statement list of a node another flow's node has
	// run in place, computed on the first call of InPlaceOrder for the list.
	inPlace sync.Map

	// Bindings are the bindings with an end at a node's pin (`bind add.a = x;`).
	Bindings []PinBinding

	// OwnBindings are the bindings between two features of the action itself
	// (`bind a = b;`), which hold the two equal throughout a performance.
	OwnBindings []OwnBinding

	// ValueBindings are the bindings a node's pins state by their values naming a
	// feature (`in b = bread;`, `in t = heat.t;`, `out x :>> x = y;`), one per pin,
	// in node then declaration order, with the other end resolved as a Binding's
	// is: a view draws them. The executor reads a pin's value as the pin's own,
	// so only an `inout` pin's, which writes back, is in Bindings as well.
	ValueBindings []PinBinding

	// Enclosing and enclosingNode are the graph and its node a nested flow runs under,
	// whose pins a write under the flow streams from; nil and 0 for the outermost flow.
	Enclosing     *ActionGraph
	enclosingNode program.NodeID

	// initial is the node the flow's ordered part starts at: the one a `first`
	// names, else its one node no succession leads to; 0 where neither exists.
	initial program.NodeID

	// concurrent are the composite subactions no succession leads to, other than initial, in
	// declaration order: each starts with the flow, unordered against the others (StartFlow).
	concurrent []program.NodeID

	// Invalid is the error a stated body's flow failed to lower with,
	// reported at initialize().
	Invalid error

	// finals are the flow's final nodes; there may be several.
	finals []program.NodeID

	// flowSources are the nodes an object flow leaves, in id order.
	flowSources []program.NodeID

	// Connections are the connectors declared in the action body, which is how
	// a `send ... via <port>` finds the ports it reaches.
	Connections []Connection

	// UnstatedCaseFlow marks an unordered case body lifted into an action graph.
	UnstatedCaseFlow bool

	// resolver is the name-resolution tier's, by which lowering tells the metadata
	// it gives a meaning to (Probability) from any other; nil reads none.
	resolver *resolve.Resolver
	sem      *semantics.Model
	// isolated serves the graph's lazy queries; isolatedOf is the state machine's instead,
	// for a flow standing in for one of its behaviors.
	isolated   querySemantics
	isolatedOf *querySemantics

	// Exprs is the table the graph's ExprIDs index, shared with the flows of its blocks.
	Exprs *ExprTable
	// Ends holds the binding ends written at a node's pin, which no body evaluates.
	Ends *ExprTable

	// lowering holds the declarations whose action content is being lowered on
	// this path.
	lowering []ast.Node
	// unfolded memoizes, on the outermost flow, the flow each deferred typed body
	// lowered to, keyed by its node, so a recursive definition is lowered once.
	unfolded map[ast.Node]*ActionGraph
	// unfoldMu guards unfolded.
	unfoldMu sync.Mutex

	// inherited are the actions the action specializes, nearest general first.
	inherited []Inherited

	// generals are the bodies of the actions the action specializes, nearest first.
	generals []*symbols.Scope

	// declaredIn: inherited node, flow or binding declaration → the scope of the
	// general's body it was written in, which says which document declares it.
	declaredIn map[ast.Node]*symbols.Scope
}

// flowNode is what a flow records of one node.
type flowNode struct {
	// edges are the successions out of the node, in declaration order.
	edges []ActionEdge
	// multiplicity is the one the node's declaration states.
	multiplicity *ast.Multiplicity
	// flows are the object flows out of the node.
	flows []ObjectFlow
	// body is the statements the node executes, in declaration order.
	body []Statement
	// features are the parameters and attributes the node declares itself, in
	// declaration order; each performance of the node holds its own values.
	features []Feature
	// scope is the namespace the node owns, which its features resolve in.
	scope *symbols.Scope
	// accept is the message the node waits for, nil for a node that accepts none.
	accept *Accept
	// subflow is the flow the node's own members state, nil for a node stating none; the
	// node completes only when that flow does (action_subflow.go).
	subflow *Subflow
	// statementRun marks a node of a block's own flow that stands for a run of
	// statements rather than for an action node (block_graph.go).
	statementRun bool
	// order is the order metadata of a body lowered as part of a calculation
	// block's own flow.
	order *StatementOrder
	// blockNodes are the action nodes the blocks of the body (an `if` branch, a loop
	// body) declare, in declaration order: subperformances reached by name from it.
	blockNodes []ast.Node
	// performs is the inherited action type a redefining node performs when it has
	// no invocation of its own.
	performs *PerformedType
	// mergedType is the typing whose body was merged into the node's subflow, so
	// the runtime does not perform the typing a second time.
	mergedType *PerformedType
}

// PerformedType is an action invocation inherited through action-node
// redefinition, resolved where the redefined node was declared.
type PerformedType struct {
	// Target is the name of a type performed by typing as the closed form writes it, and
	// Referrer the name of the redefined node performing by reference subsetting.
	Target, Referrer string
	// Name is the action named, the last member of a `part.callee`; empty when the
	// redefined node names none.
	Name string
	// Path is the whole of a `part.callee` as written, empty for any other name.
	Path string
	// Segments spell a name written by typing, as a lookup of it is recorded; Global
	// is its leading `::`.
	Segments []NameSegment
	Global   bool
	// Callee is the action Name denotes where the node was declared, nil when it
	// denotes none or the graph was lowered without a resolver.
	Callee *symbols.Symbol
	// Referenced is set for an action named by reference subsetting, Chained for a
	// `part.callee` among those, and Self when the reference names the node itself.
	Referenced, Chained, Self bool
	// Named is set when a name was written, which `''` is too, and Simple when it is
	// written as one segment and not as a `part.callee`.
	Named, Simple bool
	// Performer is the operand of a `part.callee`, which denotes the object performing.
	Performer program.ExprID
	Scope     *symbols.Scope
}

// NameSegment is one segment of a qualified name as written; Chained marks one
// reached through a feature chain.
type NameSegment struct {
	Text    string
	Chained bool
}

// performedDraft is a performed type as lowering finds it written: target for one
// performed by typing, else referrer, the redefined node performing by reference subsetting.
type performedDraft struct {
	target   *ast.QualifiedName
	referrer *ast.Usage
	Scope    *symbols.Scope
}

// close reads what the draft's syntax names into the record the interpreter
// performs by, resolving in the scope the redefined node was declared in.
func (d performedDraft) close(resolver *resolve.Resolver, exprs *ExprTable) *PerformedType {
	p := &PerformedType{Target: ast.QualifiedNameText(d.target), Scope: d.Scope}
	if d.referrer != nil {
		p.Referrer, _ = ast.EffectiveName(d.referrer)
	}
	d.fill(p, resolver, exprs)
	return p
}

func (d performedDraft) fill(p *PerformedType, resolver *resolve.Resolver, exprs *ExprTable) {
	switch {
	case d.target != nil:
		p.Name = d.target.Text()
		p.Named = true
		p.Simple = len(d.target.Parts) == 1
		p.Global = d.target.Global
		for _, seg := range d.target.Parts {
			p.Segments = append(p.Segments, NameSegment{Text: seg.Text, Chained: seg.Chained})
		}
		if resolver != nil && p.Scope != nil {
			if callee, ok := resolver.ResolveQualified(p.Scope, d.target); ok {
				p.Callee = callee
			}
		}
	case d.referrer != nil:
		call, ok := ReferencedCall(d.referrer)
		if !ok {
			return
		}
		p.Referenced = true
		p.Name = call.Target.Text()
		p.Named = true
		p.Simple = call.Chain == nil && len(call.Target.Parts) == 1
		scope := p.Scope
		var target ast.Node = call.Target
		if call.Chain != nil {
			p.Chained = true
			p.Path = FeaturePath(call.Chain)
			p.Performer = exprs.Intern(call.Chain.Operand, p.Scope)
			// A `::>` target is written in the usage's head, so it resolves in the scope
			// enclosing the usage, where a parameter of the typed def cannot shadow it.
			if scope != nil {
				if owner := scope.Owner(); owner != nil && owner.Decl == ast.Node(d.referrer) && scope.Parent() != nil {
					scope = scope.Parent()
				}
			}
			target = call.Chain
		}
		if resolver != nil && scope != nil {
			if callee, ok := resolver.ResolveReferenceTarget(scope, d.referrer, target); ok {
				p.Callee = callee
			}
		}
		p.Self = p.Callee != nil && p.Callee.Decl == ast.Node(d.referrer)
	}
}

// Incoming returns the successions into node, in the declaration order of the
// nodes they leave. The result is shared: callers must not modify it.
func (g *ActionGraph) Incoming(node ast.Node) []ActionEdge { return g.IncomingOf(g.ids[node]) }

// recordDeclaredIn records the scope of the body an inherited declaration was written in.
func (g *ActionGraph) recordDeclaredIn(decl ast.Node, scope *symbols.Scope) {
	if decl == nil || scope == nil {
		return
	}
	if g.declaredIn == nil {
		g.declaredIn = make(map[ast.Node]*symbols.Scope)
	}
	g.declaredIn[decl] = scope
}

// DeclScope is the scope a declaration of the graph was written in, where the
// names its expressions spell resolve: the general's body where inherited, else
// the action's own.
func (g *ActionGraph) DeclScope(decl ast.Node) *symbols.Scope {
	if decl != nil {
		if declared := g.declaredIn[decl]; declared != nil {
			return declared
		}
	}
	return g.Scope
}

// DocOf is the document a declaration of the graph was written in: the general's
// where inherited, else the action's own; "" outside any document.
func (g *ActionGraph) DocOf(decl ast.Node) string {
	return symbols.DocNameOf(g.DeclScope(decl))
}

// Inherited lists the declarations the action's content came from besides its
// own — the actions it specializes, then those its subflows specialize — each once.
func (g *ActionGraph) Inherited() []Inherited {
	var out []Inherited
	seen := make(map[ast.Node]bool)
	var collect func(g *ActionGraph)
	collect = func(g *ActionGraph) {
		for _, in := range g.inherited {
			if !seen[in.decl] {
				seen[in.decl] = true
				out = append(out, in)
			}
		}
		for _, node := range g.decls() {
			if sub := g.subflowAt(node); sub != nil && sub.Graph != nil {
				collect(sub.Graph)
			}
		}
	}
	collect(g)
	return out
}

// ActionEdge is one succession out of a node: the node it leaves, the target it reaches, the
// guard it carries and its declaration (nil when implicit). No two edges of a graph compare equal.
// Probability is the weight its `@Probability` states, nil for an unweighted succession.
// Name is the name the succession was declared with, "" for an anonymous one.
type ActionEdge struct {
	source ast.Node
	target ast.Node
	// SourceID and TargetID are the succession's ends in the graph's identity table.
	SourceID, TargetID program.NodeID
	guard              ast.Node
	// GuardID is the guard in the table of the flow the succession was lowered for, 0 for none.
	GuardID            program.ExprID
	decl               ast.Node
	Probability        *Probability
	Name               string
	sourceMultiplicity *ast.Multiplicity
	targetMultiplicity *ast.Multiplicity
	// DeclaredOrder marks the succession a block's declaration order synthesizes
	// rather than the model states: the executor's order, not a written one.
	DeclaredOrder bool
	// Carries marks the succession of a succession flow, which delivers a value
	// as well as ordering its ends.
	Carries bool
	// Flow is the position (ObjectFlow.Index) of that succession flow among those of
	// the node the succession leaves; 0 for a succession that carries nothing.
	Flow uint32
	// gate is the succession that leads to a succession flow, whose guard and name the
	// edge takes; nil when the flow follows its source unconditionally.
	gate ast.Node
	// Else marks the `else <target>;` branch of a decision, taken when no guarded
	// branch of the same decision is (ControlFlowEdge.IsElse).
	Else bool
}

// Statement is one lowered statement in an action node's body. Statements are
// kept in declaration order so the executor never walks the node's members
// again to find them.
type Statement interface {
	statement()
}

// Send is a lowered send statement. Message stays an expression because its
// value is only known at execution time.
//
// Target is the name the send addressed, empty for a broadcast. IsVia records
// that the name is a port of the sender rather than a receiver, in which case it
// is the whole path the port was written as and the message goes to whatever the
// graph's Connections join that port to.
//
// TargetSym is the feature a via target resolves to where it was written, so
// routing matches the feature the name denotes rather than the name alone: a
// port a behavior declares under a connected port's name shadows that port.
// It is nil where the scope tree alone does not resolve the path.
type Send struct {
	message ast.Node
	// MessageID is Message in the table of the flow or body the statement was lowered for.
	MessageID program.ExprID
	Target    string
	TargetSym *symbols.Symbol
	node      ast.Node
	// TargetPath records that Target is a feature chain (`a.b`) reaching through
	// the sender's features, rather than a name in a namespace (`R`, `P::R`).
	TargetPath bool
	// TargetExpr is the receiver expression of an addressed send as written; the
	// runtime evaluates it to objects where Target carries no name or path.
	targetExpr ast.Node
	// TargetExprID is TargetExpr in the table of the flow or body the statement was lowered for.
	TargetExprID program.ExprID
	IsVia        bool
	// ViaSelf records a via path written from `this`, whose root is a feature of
	// the sender even where the behavior binds that name to another object.
	ViaSelf bool
	// Receiver is the name addressed by a routed send, empty when omitted.
	Receiver     string
	ReceiverPath bool
	// ReceiverExpr is the `to` expression of a routed send, likewise evaluated to
	// objects where Receiver carries no name the sender resolves.
	receiverExpr ast.Node
	// ReceiverExprID is ReceiverExpr in the table of the flow or body the statement was lowered for.
	ReceiverExprID program.ExprID
	Scope          *symbols.Scope // the scope the statement was declared in
}

func (Send) statement() { /* marker: closed Statement set */ }

// Assign is a lowered assignment: `assign <Target> := <Value>`. Target is the
// feature written — the target's last segment — empty when the target names no
// feature.
type Assign struct {
	Target string
	// Qualified marks a namespace-qualified target (`Scope::azimuth`): it names
	// the feature on the object its qualifier names, no host binding applies.
	Qualified bool
	// Owner is the qualifier's symbol (`Probe` in `Probe::count`) and Feature the
	// feature it names; both are set only when Qualified is.
	Owner   *symbols.Symbol
	Feature *symbols.Symbol
	// Chain is the chained target the assignment writes through (`s.reading`),
	// nil when the target was a plain name the body's host binds.
	Chain *AssignTarget
	value ast.Node
	// ValueID is Value in the table of the flow or body the statement was lowered for.
	ValueID program.ExprID
	Node    ast.Node       // the statement itself, for diagnostics
	Scope   *symbols.Scope // the scope the statement was declared in
}

func (Assign) statement() { /* marker: closed Statement set */ }

// AssignTarget is a chained assignment target: `assign a.b.c := v` walks `b`
// from `a` and writes `c` on the object it reaches.
type AssignTarget struct {
	// Base is the expression the chain starts from, evaluated in the statement's
	// own scope.
	base ast.Node
	// BaseID is Base in the table of the flow or body the statement was lowered for.
	BaseID program.ExprID
	// Steps are the features walked from Base to the object written, in order.
	Steps []string
	// Text is the target as written (`a.b.c`), for diagnostics.
	Text string
}

// assignTarget reports the chained target an assignment states, flattening a
// nested chain into one walk. It reports false for a plain or
// namespace-qualified name, neither of which reaches through an object. A chain
// from a computed base (`gauges#(1).reading`) is a walk from that expression,
// written for diagnostics as the base elided.
func assignTarget(node ast.Node) (*AssignTarget, string, bool) {
	chain, ok := node.(*ast.FeatureChainExpr)
	if !ok {
		return nil, "", false
	}
	base, segments := flattenChain(chain)
	if base == nil || len(segments) == 0 {
		return nil, "", false
	}
	text := FeaturePath(node)
	if text == "" {
		text = "(…)." + strings.Join(segments, ".")
	}
	return &AssignTarget{
		base:  base,
		Steps: segments[:len(segments)-1],
		Text:  text,
	}, segments[len(segments)-1], true
}

// flattenChain returns the node a feature chain starts from and every feature
// segment walked from it: `a.b.c` is one walk from `a`, not a walk through the
// value of `a.b`. It returns no segments when one of them names nothing.
func flattenChain(chain *ast.FeatureChainExpr) (ast.Node, []string) {
	var segments []string
	for {
		if chain.Member == nil || len(chain.Member.Parts) == 0 {
			return nil, nil
		}
		names := make([]string, 0, len(chain.Member.Parts))
		for _, part := range chain.Member.Parts {
			if part.Text == "" {
				return nil, nil
			}
			names = append(names, part.Text)
		}
		segments = append(names, segments...)
		inner, nested := chain.Operand.(*ast.FeatureChainExpr)
		if !nested {
			return chain.Operand, segments
		}
		chain = inner
	}
}

// Declare is a lowered declaration in a body-local block: `attribute i = 0;`
// written inside a loop or an `if` branch. The name it declares is a member of
// that block, so the executor binds it in the block's own frame and discards it
// when the block exits. Value is nil when the declaration carried none.
type Declare struct {
	Name  string
	value ast.Node
	// ValueID is Value in the table of the flow or body the statement was lowered for.
	ValueID  program.ExprID
	Binding  bool
	BodyData bool           // expression-valued state action execution stored as state data
	node     ast.Node       // the declaration itself, for diagnostics
	Scope    *symbols.Scope // the scope the declaration was written in
	// Symbol is the feature the declaration introduces, which the block's frame
	// binds its value by; nil when no scope declares Node.
	Symbol *symbols.Symbol
	// Restated reports a declaration whose value a more specific calc states: Scope and
	// Symbol are that calc's and its redefining feature, Name the one the body reads.
	Restated bool
}

func (Declare) statement() { /* marker: closed Statement set */ }

// DeclareUsage is a calc usage declared in a body-local block: `calc p : Pair {
// in k = h; }` written inside a loop or an `if` branch. It states no step of the
// computation; it declares the usage and marks where it becomes reachable, so
// the statements after it read its outputs from one evaluation of its body per
// execution of the block.
type DeclareUsage struct {
	Name  string
	node  *ast.Usage     // the declaration itself, for diagnostics
	Scope *symbols.Scope // the scope the usage was declared in
}

func (DeclareUsage) statement() { /* marker: closed Statement set */ }

// Block is a lowered body-local statement list: the body of a loop or of one
// branch of a conditional. It is a namespace of its own (symbols/builder.go), so
// the names its Declare statements introduce do not leak out of it.
type Block struct {
	Statements []Statement
	Node       ast.Node // the loop or branch the block belongs to
	// Order is the statement order of a calculation or constraint block, and of an assignment
	// performing its body before its write; other action blocks leave it nil.
	Order *StatementOrder
	// Scope is the block's own scope, which its declarations, and a loop's
	// condition, resolve in.
	Scope *symbols.Scope
	// Graph is the block's own token flow, present where a member of the block is
	// an action node rather than a statement — a nested action declaration, a
	// `perform` — which only a flow of its own executes with the succession
	// semantics it has (block_graph.go). Statements is empty for such a block: the
	// statements are the bodies of the flow's nodes.
	Graph *ActionGraph
	// Own marks the flow a case body states of its own (case_body.go), which runs
	// in the body's frame rather than a block's so its results read what it left.
	Own bool
	// Stated marks Graph as the token flow the body's successions, control nodes
	// or accepts state; unset, Graph runs the body's steps in declaration order.
	Stated bool
}

// A block is a statement in its own right: the anonymous action usage a loop or
// branch body is written as (`loop action { … } until c;`) runs its statements
// in its own namespace.
func (Block) statement() { /* marker: closed Statement set */ }

// Loop is a lowered loop statement. Kind says when the condition is tested:
// before each iteration (`while`), after each iteration (`loop … until`), or
// not at all, iteration being driven by a collection (`for`).
//
// Condition and Collection stay expressions because their values are only known
// at execution time. The iteration count is bounded by the executor's step
// budget, so a loop that never terminates fails the run rather than hanging it.
type Loop struct {
	Kind      ast.LoopKind
	condition ast.Node // nil for `for`, and for a `loop` written without `until`
	// ConditionID is Condition in the table of the flow or body the statement was lowered for.
	ConditionID program.ExprID
	// Until is the condition a `while` loop's `until` clause tests after each
	// iteration (`while c { … } until d;`), nil when it carries none.
	until ast.Node
	// UntilID is Until in the table of the flow or body the statement was lowered for.
	UntilID  program.ExprID
	Variable string // `for` only: the name each element is bound to
	// VariableSymbol is the `for` variable's declaration, which its body reads by either name.
	VariableSymbol *symbols.Symbol
	Bound          bool     // `for` only: a variable is declared, the empty name included
	collection     ast.Node // `for` only: the collection iterated over
	// CollectionID is Collection in the table of the flow or body the statement was lowered for.
	CollectionID program.ExprID
	Body         Block
	// BodyAction is the action usage the loop declares as its body (`loop action
	// body { … }`, `loop action { … }`), nil for a body of statements alone.
	BodyAction *symbols.Symbol
	Node       ast.Node // the loop itself, for diagnostics
	// Scope is the scope the loop was declared in, which its collection is evaluated in, before the
	// variable is bound; its condition resolves in Body.Scope, which the body declares into.
	Scope *symbols.Scope
}

func (Loop) statement() { /* marker: closed Statement set */ }

// loopBodyAction is the action usage a loop declares as its body (`loop action body
// { … }`, named or not), a member of the body's scope; nil for a body of statements alone.
func loopBodyAction(m *ast.WhileLoopActionNode, bodyScope *symbols.Scope) *symbols.Symbol {
	if bodyScope == nil {
		return nil
	}
	for _, member := range m.Body {
		usage, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || !usage.IsBodyParameter {
			continue
		}
		if usage.Ident.Name == "" {
			return anonymousMemberOf(bodyScope, usage)
		}
		if sym, found := bodyScope.LookupLocal(usage.Ident.Name); found && sym != nil && sym.Decl == usage {
			return sym
		}
	}
	return nil
}

// anonymousMemberOf is the member of scope the unnamed declaration decl declares, nil if none.
func anonymousMemberOf(scope *symbols.Scope, decl ast.Node) *symbols.Symbol {
	var member *symbols.Symbol
	scope.ForEachAnonymousMember(func(sym *symbols.Symbol) bool {
		if sym.Decl == decl {
			member = sym
		}
		return member == nil
	})
	return member
}

// If is a lowered conditional. The condition is evaluated in the enclosing
// body, outside both branches. Else is nil when the conditional declared none.
type If struct {
	condition ast.Node
	// ConditionID is Condition in the table of the flow or body the statement was lowered for.
	ConditionID program.ExprID
	Then        Block
	Else        *Block
	node        ast.Node       // the conditional itself, for diagnostics
	Scope       *symbols.Scope // the scope the conditional, and so its condition, was declared in
}

func (If) statement() { /* marker: closed Statement set */ }

// Return is a lowered `return`: the value the enclosing behavior computes,
// possibly from inside a block. Value is nil when it named no expression.
type Return struct {
	value ast.Node
	// ValueID is Value in the table of the flow or body the statement was lowered for.
	ValueID program.ExprID
	node    ast.Node       // the return itself, for diagnostics
	Scope   *symbols.Scope // the scope the returned expression was written in
}

func (Return) statement() { /* marker: closed Statement set */ }

// EffectKind names a statement that acts on the world outside the body it
// stands in.
type EffectKind int

const (
	EffectPerform EffectKind = iota
	EffectAccept
	EffectTerminate
	// EffectStart is `perform obj.beh.start;`: the behavior the chain names begins on
	// its object and runs on its own, the statement done once it has started.
	EffectStart
)

func (k EffectKind) String() string {
	switch k {
	case EffectPerform:
		return "perform"
	case EffectAccept:
		return "accept"
	case EffectTerminate:
		return "terminate"
	case EffectStart:
		return "start"
	default:
		return "effect"
	}
}

// Effect is a statement acting on the world outside the body — perform, accept,
// terminate, start — lowered so a host rejecting it (a calculation) can say so.
type Effect struct {
	Kind  EffectKind
	Node  ast.Node
	Scope *symbols.Scope // the scope the statement was declared in
	// Terminates says what a terminate ends, Terminated the action node it names
	// (TerminateNode): its name and where it was declared.
	Terminates TerminateTarget
	Terminated program.Origin
	// target is that node, or the behavior a start begins (`obj.beh`); targetExpr is the
	// target as written (a start's `start`), nil for none.
	target     ast.Node
	targetExpr ast.Node
	// TargetExprID is TargetExpr in the table of the flow or body the statement was lowered for.
	TargetExprID program.ExprID
	// Started is the behavior a start begins, nil for any other effect.
	Started *StartedBehavior
}

// StartedBehavior is what `perform obj.beh.start` begins, settled where it was written.
type StartedBehavior struct {
	// Text is the behavior as written, `obj.beh` or `beh`.
	Text string
	// Chained says an object is named; Performer is then the expression denoting it.
	Chained   bool
	Performer program.ExprID
	// Member is the feature binding the behavior, nil where the name denotes none.
	Member *symbols.Symbol
}

// startedBehaviorOf is what a start of target, written by node in scope, begins.
func startedBehaviorOf(node, target ast.Node, scope *symbols.Scope, exprs *ExprTable) *StartedBehavior {
	started := &StartedBehavior{Text: referenceText(target)}
	if chain, ok := target.(*ast.FeatureChainExpr); ok {
		started.Chained = true
		started.Performer = exprs.Intern(chain.Operand, scope)
	}
	if exprs.resolver != nil {
		started.Member, _ = exprs.resolver.ResolveReferenceTarget(scope, node, target)
	}
	return started
}

// referenceText renders a reference as written: a name, or a chain joined by dots.
func referenceText(node ast.Node) string {
	chain, ok := node.(*ast.FeatureChainExpr)
	if !ok {
		return NameText(ast.AsQualifiedName(node))
	}
	operand, member := referenceText(chain.Operand), NameText(chain.Member)
	if operand == "" || member == "" {
		return ""
	}
	return operand + "." + member
}

// performEffect lowers a `perform`: one naming the `start` of a behavior held by
// an object (`perform obj.beh.start`) starts it, any other performs what it names.
func performEffect(node ast.Node, scope *symbols.Scope) Effect {
	if started, ref, ok := startedBehavior(node, scope); ok {
		return Effect{Kind: EffectStart, Node: node, Scope: scope, target: started, targetExpr: ref}
	}
	return Effect{Kind: EffectPerform, Node: node, Scope: scope}
}

// startedBehavior reports the behavior a perform starts: the operand of a
// reference chain ending in the `start` shot every behavior has, the operand
// itself a behavior an object holds where the scope can say what it names.
func startedBehavior(node ast.Node, scope *symbols.Scope) (started, ref ast.Node, ok bool) {
	var target ast.Node
	switch n := node.(type) {
	case *ast.PerformActionNode:
		target = n.ActionRef
	case *ast.Usage:
		for _, rel := range n.Relationships {
			if rel != nil && rel.Kind == ast.RelReferences {
				target = rel.Target
				break
			}
		}
	}
	chain, isChain := target.(*ast.FeatureChainExpr)
	if !isChain || chain.Member == nil || len(chain.Member.Parts) != 1 || chain.Member.Parts[0].Text != ast.StartFeature {
		return nil, nil, false
	}
	switch chain.Operand.(type) {
	case *ast.FeatureChainExpr, *ast.QualifiedName, *ast.FeatureReference:
	default:
		return nil, nil, false
	}
	if !namesStartableBehavior(chain.Operand, scope) {
		return nil, nil, false
	}
	return chain.Operand, chain, true
}

// namesStartableBehavior reports whether the `start` of the feature a path names is
// the shot every behavior has, not a `start` the feature's type declares itself; a
// path the scope cannot follow is taken as written and left to the runtime to refuse.
func namesStartableBehavior(operand ast.Node, scope *symbols.Scope) bool {
	path := FeaturePath(operand)
	if scope == nil || path == "" {
		return true
	}
	segments := strings.Split(path, ".")
	sym, ok := resolve.FeatureSymbolInScope(scope, segments)
	if !ok || sym == nil || sym.Decl == nil {
		return true
	}
	if _, startable := StartableBehaviorOf(sym.Decl); startable {
		return true
	}
	_, declared := resolve.FeatureSymbolInScope(scope, append(segments, ast.StartFeature))
	return !declared
}

// TerminateTarget is what a terminate names, settled where it was written.
type TerminateTarget int

const (
	// TerminateContaining is a terminate naming nothing: the containing performance ends.
	TerminateContaining TerminateTarget = iota
	// TerminateEnclosing is a terminate action usage: the performance its node is a step of ends.
	TerminateEnclosing
	// TerminateNode names an action usage (Effect.Terminated): a node of an enclosing flow,
	// or else the action occurrence the name denotes, evaluated as TerminateOccurrence is.
	TerminateNode
	// TerminateOccurrence names an occurrence by an expression the executor evaluates.
	TerminateOccurrence
)

// terminateTarget settles what a terminate written in scope names: a name reaching an
// action usage is a node; anything else is an expression denoting an occurrence.
func terminateTarget(m *ast.TerminateStatement, scope *symbols.Scope) (ast.Node, program.Origin, TerminateTarget) {
	if m.Target == nil {
		return nil, program.Origin{}, TerminateContaining
	}
	qn := ast.AsQualifiedName(m.Target)
	if qn == nil || len(qn.Parts) == 0 {
		return nil, program.Origin{}, TerminateOccurrence
	}
	if node, declared, found, _ := resolve.ActionNodeInScope(scope, qn); found {
		return node, terminatedOrigin(node, symbols.DocNameOf(declared)), TerminateNode
	}
	segments := make([]string, len(qn.Parts))
	for i, part := range qn.Parts {
		segments[i] = part.Text
	}
	if sym, ok := resolve.FeatureSymbolInScope(scope, segments); ok {
		if usage, isUsage := sym.Decl.(*ast.Usage); isUsage && usage.Kind.IsAction() {
			return usage, terminatedOrigin(usage, sym.DocName), TerminateNode
		}
	}
	return nil, program.Origin{}, TerminateOccurrence
}

// terminatedOrigin names the action node a terminate ends as a message does, with where
// it was declared.
func terminatedOrigin(node ast.Node, doc string) program.Origin {
	return program.Origin{Doc: doc, Span: node.Span(), Name: originName(node)}
}

func (Effect) statement() { /* marker: closed Statement set */ }

// Unsupported is a body member the lowering layer recognizes but cannot yet
// turn into an executable statement. It is lowered rather than dropped so that
// reaching it fails the execution with a diagnostic instead of silently
// producing a wrong answer. Description names the construct.
type Unsupported struct {
	Description string
	node        ast.Node
	Scope       *symbols.Scope // the scope the member was declared in
}

func (Unsupported) statement() { /* marker: closed Statement set */ }

// Assert is an `assert constraint` a succession orders among a flow's steps: the
// flow reaching it checks the conditions Sym states.
type Assert struct {
	Node  *ast.Usage
	Sym   *symbols.Symbol // the assertion's symbol, nil where the scope does not declare it
	Scope *symbols.Scope  // the scope the assertion was declared in
}

func (Assert) statement() { /* marker: closed Statement set */ }

// Accept is a lowered accept parameter: `action r accept msg : Warning;`.
// SignalType is the parameter's declared type name as written, naming none when it was
// declared without one, in which case the node accepts a message of any type.
//
// ViaPort is the port named by `accept msg : Warning via p`, empty when the
// accept named none. A port-routed message is only offered to an accept on the
// port it arrived at, so the two forms do not consume each other's messages.
//
// The trigger is the time or change event of `accept at t` / `accept after d` /
// `accept when c`, nil when the accept waits for a message instead.
type Accept struct {
	ParamName  string
	SignalType TypeName
	ViaPort    string
	ViaSelf    bool // ViaPort was written from `this`, as Send.ViaSelf
	subsets    ast.Node
	// SubsetsID is the event feature the payload subsets (`accept :> shutDown`), as written,
	// in the table of the flow; 0 for none. The accept waits for that one event.
	SubsetsID program.ExprID
	// SubsetsHolderID is what holds that event where it is named by a chain (`a.b` of
	// `accept :> a.b.done`), in the same table; 0 where it is named any other way.
	SubsetsHolderID program.ExprID
	trigger         ast.Node
	// Awaits is the kind of event the trigger is and how it is named.
	Awaits Awaited
	// TriggerExprID is the condition of a change trigger or the time of a timed one in
	// the table of the flow, lowered in the flow's scope; 0 for a trigger stating none.
	TriggerExprID program.ExprID
	// Scope is the scope the accept was declared in, in which SignalType resolves.
	Scope *symbols.Scope
	// Keeper reports the accept keeps the signal for a state deferring it, as a
	// DeferredKeeper annotation on the node declares (`#MigrationMetadata::DeferredKeeper
	// action receive accept kept : Sig;`): it takes an occurrence no other accept
	// of the state's behavior is ready for.
	Keeper bool
	// Payload is the feature the accept declares its payload as, which the nodes
	// of its body resolve ParamName to where no nearer declaration binds the name.
	Payload *symbols.Symbol
}

// Attribute is a lowered attribute default written among a behavior's members
// (`attribute h : LengthValue = 500.0 [m];`), whose Value resolves in the
// graph's own scope.
type Attribute struct {
	Name string
	// Direction is the parameter direction written, DirNone for a plain attribute.
	Direction program.Direction
	IsResult  bool // a `return` parameter, what the behavior yields
	// Type is the declared type as written (`Natural`, `Vehicle::Mode`), "" without one.
	Type  string
	value ast.Node
	// ValueID is Value in the table of the flow or machine the attribute was lowered for.
	ValueID program.ExprID
	Binding bool
	Node    ast.Node // the declaration itself, for diagnostics
	// Scope is the scope the declaration was written in, in which its default
	// resolves; nil where the owner's own scope resolves it.
	Scope *symbols.Scope
	// Optional reports an effective multiplicity with lower bound 0 (`x : Integer[0..1]`):
	// the feature may hold no value at all. The run resolves it, as it does Scope.
	Optional bool
	// Symbol is the feature the attribute declares, which a performance holding it
	// binds its cell by; nil when no scope declares Node.
	Symbol *symbols.Symbol
	// Shadowed marks an inherited feature a same-named member of the specialization
	// hides without redefining it (KerML 1.0 §8.2.3.5.3): both are held, and Name is
	// then the hidden one's owner-qualified key (ShadowedKey).
	Shadowed bool
}

// ShadowedKey is the name a performance binds a hidden inherited feature under:
// the declaring type's name and the feature's, `Base::go`, which no simple name
// spells.
func ShadowedKey(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if sym.OwnerScope != nil {
		if owner := sym.OwnerScope.Owner(); owner != nil && owner.Named() {
			return owner.Name + "::" + sym.Name
		}
	}
	return "::" + sym.Name
}

// TypeText spells the type a usage declares with `:` as the notation writes it
// (each segment quoted when it must be), or "" without one.
func TypeText(u *ast.Usage) string {
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		qn, ok := rel.Target.(*ast.QualifiedName)
		if !ok || len(qn.Parts) == 0 {
			continue
		}
		segments := make([]string, 0, len(qn.Parts))
		for _, part := range qn.Parts {
			segments = append(segments, source.NameText(part.Text))
		}
		text := strings.Join(segments, "::")
		if qn.Global {
			text = "$::" + text
		}
		return text
	}
	return ""
}

// Output reports whether the feature is written back rather than read: an `out`
// or `return` parameter, which no caller and no witness may fix.
func (a Attribute) Output() bool {
	return a.Direction == program.DirOut || a.IsResult
}

// Feature is one parameter or attribute an action node declares itself. Value
// is its declared value (nil when none), resolving in Scope, the node's scope.
type Feature struct {
	Name      string
	Direction program.Direction
	IsResult  bool // a `return` parameter, what the node stands for read as a value
	// ValueID is Value in the table of the flow or machine the feature was lowered for.
	ValueID program.ExprID
	value   ast.Node
	Binding bool
	Node    ast.Node // the declaration, for diagnostics
	Scope   *symbols.Scope
	Symbol  *symbols.Symbol
	// Shadowed marks an inherited feature a same-named nearer feature hides without
	// redefining it; Name is then its ShadowedKey (see Attribute.Shadowed).
	Shadowed bool
}

// valueIsBinding reports whether the declaration uses a live `=` value.
func valueIsBinding(value ast.Node, isInitial, isDefault bool) bool {
	return value != nil && !isInitial && !isDefault
}

// Output reports whether the feature is written back rather than read: an `out`
// or `return` parameter.
func (f Feature) Output() bool {
	return f.Direction == program.DirOut || f.IsResult
}

// PinBinding is a binding connector with an end at a pin of a node, or of the node its path
// reaches under that one (`leg.inner.v`: node leg, path [inner], pin v); the Other fields are its other end.
type PinBinding struct {
	node  ast.Node
	path  []ast.Node
	Pin   string
	other ast.Node
	// OtherID is the other end in the table of the flow the binding was lowered for, and
	// OtherEndID an end at a node's pin in the table of such ends; one of them is 0.
	OtherID, OtherEndID program.ExprID
	otherNode           ast.Node
	otherPath           []ast.Node
	// NodeID and OtherNodeID are the nodes of the two ends in the graph's identity table, 0 for none.
	NodeID, OtherNodeID program.NodeID
	// PathNodes and OtherPathNodes are the nodes each end steps through under those, every
	// one named in the nested flow it is a node of.
	PathNodes, OtherPathNodes []FlowNode
	OtherPin                  string
	// OtherChain is the chain the other end walks to the object whose feature
	// OtherFeature it names (`holder.inner.mark`); nil for a node's pin or a plain name.
	OtherChain   *AssignTarget
	OtherFeature string
	// OtherOwner is the qualifier's symbol when the other end was qualified
	// (`Bench::level`), and OtherFeatureSym the feature it names.
	OtherOwner      *symbols.Symbol
	OtherFeatureSym *symbols.Symbol
	// OtherOwnerConstraints are additional featuring types the same holder must specialize.
	OtherOwnerConstraints []*symbols.Symbol
	// OtherParameter is the parameter of the action itself the other end names
	// (`toast`, `ToastBread::bread`, one a usage inherits from its type), "" for
	// an end naming none; the action's own frame holds that pin.
	OtherParameter string
	Scope          *symbols.Scope // the scope the binding was written in
	// Origin is where the binding was written, Kind "binding".
	Origin program.Origin
	// Sym is the element the binding's declaration declares, the connector of a `bind` and the
	// pin of a value; nil when its scope declares none.
	Sym *symbols.Symbol
	// Name is the name a `bind` was written with, "" for one without and for a pin's value.
	Name string
	// DeclaredName is the name the binding's declaration goes by, a pin's value included: the one
	// written, else the name of the feature it redefines; "" for neither.
	DeclaredName string
	// PinSym is the pin a binding from its own value is at, as the node's body declares it; nil for
	// another binding and where no body declares the pin.
	PinSym *symbols.Symbol
	// FromValue marks the binding a pin's own value states (`inout n = ticks;`): the
	// value is the pin's initial value alone when no feature around the node holds it.
	FromValue bool
	// InitializerOnly retains a pin initializer's dependency without connecting its ends.
	InitializerOnly bool
}

// FlowKind is how a data flow carries its values: streaming, as a `flow` is unless
// designated otherwise (Flows::Flow), or as a succession flow (Flows::SuccessionFlow).
type FlowKind int

const (
	// FlowStreaming delivers each value the source pin takes to the target's ongoing
	// performances, or ahead of its next one while none is under way.
	FlowStreaming FlowKind = iota
	// FlowSuccession delivers the value the source pin holds once the source
	// completes, and the target begins no sooner.
	FlowSuccession
)

// String names the kind as the notation spells it.
func (k FlowKind) String() string {
	if k == FlowSuccession {
		return "succession flow"
	}
	return "flow"
}

// ObjectFlow represents a data flow edge between pins.
type ObjectFlow struct {
	// Name is the flow's own name, when it was declared with one
	// (`flow generateToAmplify from a.out to b.in;`), and "" for the anonymous
	// form and for a flow the notation writes as an edge.
	Name      string
	SourcePin string
	TargetPin string
	// target is the declaration of the node the flow enters.
	target ast.Node
	// SourceID and TargetID are the node the flow leaves and the one it enters, in the graph's identity table.
	SourceID, TargetID program.NodeID
	// Kind is how the flow carries its values, as its declaration designated.
	Kind FlowKind
	// decl is the declaration the flow was written as, for a consumer that
	// reports where it comes from.
	decl ast.Node
	// gate is the succession whose target is this succession flow
	// (`first a if g then f;`): the flow moves its value only when that succession is taken.
	gate ast.Node
	// Index is the flow's 1-based position among the flows of the node it leaves,
	// which with SourceID names it within the graph.
	Index uint32
}

// ToActionGraph converts an action AST (Usage or Definition) to an ActionGraph.
// scope is the scope the action's body was declared in — the scope the action
// itself owns — which every expression the graph carries is evaluated in.
// Returns error if graph is malformed (e.g., no initial node, dangling edges).
// Without the name-resolution tier's resolver a Probability annotation cannot be
// told from any other metadata, so an annotated succession is refused with a
// ProbabilityError; a caller holding a resolver uses ToActionGraphWith.
func ToActionGraph(actionDecl ast.Node, scope *symbols.Scope) (*ActionGraph, error) {
	return ToActionGraphWith(actionDecl, scope, nil)
}

// Resolver is the resolver the graph was lowered with, nil for none.
func (g *ActionGraph) Resolver() *resolve.Resolver { return g.resolver }

// querySemantics is where the graph's lazy queries keep their isolated semantics.
func (g *ActionGraph) querySemantics() *querySemantics {
	if g.isolatedOf != nil {
		return g.isolatedOf
	}
	return &g.isolated
}

// Semantics is the semantic model over the graph's resolver, built once and
// shared by every footprint of the graph; nil without a resolver.
func (g *ActionGraph) Semantics() *semantics.Model {
	if g.sem == nil && g.resolver != nil {
		g.sem = semantics.NewModel(g.resolver)
	}
	return g.sem
}

// ToActionGraphWith is ToActionGraph reading the metadata the resolver identifies:
// a succession's `@Probability { p = ...; }` becomes its edge's weight.
func ToActionGraphWith(actionDecl ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) (*ActionGraph, error) {
	typing := true
	if usage, ok := actionDecl.(*ast.Usage); ok && usage.Kind.IsAction() {
		typing, _ = mergedTypedActionBody(usage, scope)
	}
	return toActionGraphWithTyping(actionDecl, scope, resolver, typing)
}

func toActionGraphWithTyping(actionDecl ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, typing bool) (*ActionGraph, error) {
	return toActionGraphWithTypingAndAncestors(actionDecl, scope, resolver, typing, nil)
}

func toActionGraphWithTypingAndAncestors(
	actionDecl ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, typing bool, ancestors []ast.Node,
) (*ActionGraph, error) {
	members, err := actionMembers(actionDecl)
	if err != nil {
		return nil, err
	}
	graph, err := lowerActionFlowWithTypingAndAncestors(members, scope, resolver, nil, typing, ancestors)
	if err != nil {
		return nil, err
	}
	return graph, nil
}

func lowerActionFlow(members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) (*ActionGraph, error) {
	return lowerActionFlowWithTyping(members, scope, resolver, false)
}

func lowerActionFlowWithTyping(members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, typing bool) (*ActionGraph, error) {
	return lowerActionFlowWithTypingAndAncestors(members, scope, resolver, nil, typing, nil)
}

func lowerActionFlowWithTypingAndAncestors(
	members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, typing bool, ancestors []ast.Node,
) (*ActionGraph, error) {
	draft, err := draftActionFlow(members, scope, resolver, exprs, typing, ancestors)
	if draft == nil {
		return nil, err
	}
	return draft.seal(), err
}

// draftActionFlow lowers the members of an action body to the draft of its flow, for
// the caller to seal; with an error the draft holds what was lowered before it.
func draftActionFlow(
	members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, typing bool, ancestors []ast.Node,
) (graph *flowDraft, err error) {
	if exprs == nil {
		exprs = NewExprTable(resolver)
	}
	generals, cyclic := resolve.ActionGeneralization(scope, typing)
	if cyclic {
		graph = newFlowDraft(scope)
		graph.resolver, graph.Exprs = resolver, exprs
		graph.lowering = actionLoweringAncestors(scope, ancestors)
		return graph, fmt.Errorf("%w: %s", ErrCyclicSpecialization, actionDescription(scope))
	}
	graph, err = collectActionNodesWithAncestors(members, scope, resolver, exprs, ancestors)
	if err != nil {
		return graph, err
	}
	// The initial node is optional at graph construction time; the executor's
	// initialize() reports its absence.
	graph.generals = generals
	edges := &actionEdgeLowerer{graph: graph, scope: scope, weights: &probabilityReader{resolver: resolver, scope: scope}}
	for _, member := range members {
		if err := edges.member(unwrapMembership(member)); err != nil {
			return graph, err
		}
	}
	inheritedGates, err := mergeInheritedActionContent(graph, generals)
	if err != nil {
		return graph, err
	}
	edges.gates = append(edges.gates, inheritedGates...)
	if err := lowerInheritedPinConnections(graph, generals); err != nil {
		return graph, err
	}
	lowerValueBindings(graph)
	if err := edges.resolveGates(); err != nil {
		return graph, err
	}
	if err := checkProbabilities(graph); err != nil {
		return graph, err
	}
	recordBlockNodes(graph)
	graph.enclosesBlocks = true
	return graph, nil
}

func actionLoweringAncestors(scope *symbols.Scope, ancestors []ast.Node) []ast.Node {
	out := slices.Clone(ancestors)
	add := func(node ast.Node) {
		if node == nil {
			return
		}
		for _, existing := range out {
			if existing == node {
				return
			}
		}
		out = append(out, node)
	}
	if scope != nil {
		add(scope.Node())
	}
	return out
}

// actionEdgeLowerer lowers the members of an action body that connect its nodes,
// once the nodes themselves are collected.
type actionEdgeLowerer struct {
	graph        *flowDraft
	scope        *symbols.Scope
	weights      *probabilityReader
	nodes        nodeLookup
	incompatible map[ast.Node]ast.Node
	// gates are the successions leading to a name no node answers to, resolved
	// against the succession flows once every flow is lowered.
	gates []pendingGate
	// unconditional indexes, per source node, the edges addEdge compares against.
	unconditional map[ast.Node]*unconditionalEdges
	// model evaluates the multiplicities addEdge compares, built on first need.
	model *semantics.Model
}

// pendingGate is a succession whose target names no node: the edge it states,
// its source resolved, and the reference its target end wrote.
type pendingGate struct {
	edge   ActionEdge
	target ast.Node
	scope  *symbols.Scope
}

func (l *actionEdgeLowerer) member(member ast.Node) error {
	switch n := member.(type) {
	case *ast.InitialNode:
		return l.initial(n)
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode, *ast.DecisionNode:
		return l.weights.refuseStrayIn(nil, ast.NodeBodyMembers(n))
	case *ast.SuccessionEdge:
		return l.successionEdge(n)
	case *ast.ControlFlowEdge:
		return l.controlFlowEdge(n)
	case *ast.TransitionMember:
		return l.transition(n)
	case *ast.ObjectFlowEdge:
		return l.objectFlowEdge(n)
	case *ast.Usage:
		return l.usage(n)
	case *ast.PrefixMetadata:
		return l.weights.refuseStray(n)
	}
	return nil
}

// initial lowers `first a then b;`, the succession a -> b, as `succession first a then b;` is.
func (l *actionEdgeLowerer) initial(n *ast.InitialNode) error {
	if n.Successor == nil {
		return l.weights.refuseStrayIn(nil, n.Members)
	}
	if !annotationsOnly(n.Members) {
		return fmt.Errorf("action succession has unsupported body")
	}
	weight, err := l.weights.read(n.Members)
	if err != nil {
		return err
	}
	return l.succession(n.First, n.Successor, ActionEdge{guard: n.Guard, decl: n, Probability: weight, targetMultiplicity: n.TargetMultiplicity})
}

func (l *actionEdgeLowerer) successionEdge(n *ast.SuccessionEdge) error {
	sources, err := l.ends(n.Source, n.SourceMember, true)
	if err != nil {
		return err
	}
	targets, err := l.ends(n.Target, n.TargetMember, false)
	if err != nil {
		return err
	}
	if sources == nil {
		return fmt.Errorf("succession edge references undefined source node %s", edgeEnd(n.Source, n.SourceMember))
	}
	if targets == nil {
		return fmt.Errorf("succession edge references undefined target node %s", edgeEnd(n.Target, n.TargetMember))
	}
	weight, err := l.weights.read(n.Members)
	if err != nil {
		return err
	}
	l.addEdges(sources, targets, ActionEdge{
		decl:               n,
		Probability:        weight,
		sourceMultiplicity: n.SourceMultiplicity,
		targetMultiplicity: n.TargetMultiplicity,
	})
	return nil
}

func (l *actionEdgeLowerer) controlFlowEdge(n *ast.ControlFlowEdge) error {
	sources, err := l.ends(n.Source, n.SourceMember, true)
	if err != nil {
		return err
	}
	targets, err := l.ends(n.Target, n.TargetMember, false)
	if err != nil {
		return err
	}
	if sources == nil {
		return fmt.Errorf("control flow edge references undefined source %s", edgeEnd(n.Source, n.SourceMember))
	}
	if targets == nil {
		return fmt.Errorf("control flow edge references undefined target %s", edgeEnd(n.Target, n.TargetMember))
	}
	l.addEdges(sources, targets, ActionEdge{guard: n.Guard, decl: n, Else: n.IsElse})
	return nil
}

func (l *actionEdgeLowerer) transition(n *ast.TransitionMember) error {
	sources, err := l.ends(n.Source, nil, true)
	if err != nil {
		return err
	}
	targets, err := l.ends(n.Target, nil, false)
	if err != nil {
		return err
	}
	if sources == nil {
		return fmt.Errorf("succession references undefined source node %s", edgeEndName(n.Source))
	}
	weight, err := l.weights.read(n.Members)
	if err != nil {
		return err
	}
	edge := ActionEdge{
		guard:              n.Guard,
		decl:               n,
		Probability:        weight,
		Name:               n.Name,
		targetMultiplicity: n.TargetMultiplicity,
	}
	if targets == nil {
		if n.Target != nil && ast.SimpleName(n.Target) != "" {
			l.addGates(sources, edge, n.Target)
			return nil
		}
		return fmt.Errorf("succession references undefined target node %s", edgeEndName(n.Target))
	}
	l.addEdges(sources, targets, edge)
	return nil
}

func (l *actionEdgeLowerer) addEdge(edge ActionEdge) {
	if l.nodes != nil && unconditionalActionEdge(edge) {
		edges := l.graph.Edges[edge.source]
		for _, i := range l.edgesTo(edge.source, edge.target) {
			if existing := edges[i]; l.sameMultiplicities(existing, edge) && l.graph.declaredIn[existing.decl] == nil {
				return
			}
		}
	}
	l.graph.Edges[edge.source] = append(l.graph.Edges[edge.source], edge)
}

// unconditionalActionEdge reports whether edge states nothing but its ends, so
// that a second edge between the same ends repeats it.
func unconditionalActionEdge(edge ActionEdge) bool {
	return edge.guard == nil && edge.Probability == nil && edge.Name == "" && edge.gate == nil && !edge.Carries
}

// unconditionalEdges indexes the unconditional out-edges of one node by target.
type unconditionalEdges struct {
	byTarget map[ast.Node][]int
	// indexed is how many of the node's out-edges byTarget covers.
	indexed int
}

// edgesTo is the positions among source's out-edges of the unconditional ones
// leading to target, indexing the edges appended since it was last asked.
func (l *actionEdgeLowerer) edgesTo(source, target ast.Node) []int {
	index := l.unconditional[source]
	if index == nil {
		if l.unconditional == nil {
			l.unconditional = make(map[ast.Node]*unconditionalEdges)
		}
		index = &unconditionalEdges{byTarget: make(map[ast.Node][]int)}
		l.unconditional[source] = index
	}
	edges := l.graph.Edges[source]
	for i := index.indexed; i < len(edges); i++ {
		if unconditionalActionEdge(edges[i]) {
			index.byTarget[edges[i].target] = append(index.byTarget[edges[i].target], i)
		}
	}
	index.indexed = len(edges)
	return index.byTarget[target]
}

// sameMultiplicities reports whether two edges state the same crossing ranges
// at both ends, evaluating them only when an end states one.
func (l *actionEdgeLowerer) sameMultiplicities(existing, edge ActionEdge) bool {
	if existing.sourceMultiplicity == nil && edge.sourceMultiplicity == nil &&
		existing.targetMultiplicity == nil && edge.targetMultiplicity == nil {
		return true
	}
	if l.model == nil {
		l.model = semantics.NewModel(l.graph.resolver)
	}
	source := func(e ActionEdge) *ast.Multiplicity { return e.sourceMultiplicity }
	target := func(e ActionEdge) *ast.Multiplicity { return e.targetMultiplicity }
	return sameActionEdgeEndMultiplicity(l.graph.ActionGraph, l.model, existing, edge, source) &&
		sameActionEdgeEndMultiplicity(l.graph.ActionGraph, l.model, existing, edge, target)
}

// sameActionEdgeEndMultiplicity compares the end multiplicity that end selects on both edges.
func sameActionEdgeEndMultiplicity(graph *ActionGraph, model *semantics.Model, existing, edge ActionEdge, end func(ActionEdge) *ast.Multiplicity) bool {
	existingMult, edgeMult := end(existing), end(edge)
	if existingMult == nil || edgeMult == nil {
		return existingMult == nil && edgeMult == nil
	}
	existingBounds, err := graph.crossingRange(existing.target, existingMult, existing.decl, model)
	if err != nil {
		return false
	}
	edgeBounds, err := graph.crossingRange(edge.target, edgeMult, edge.decl, model)
	return err == nil && existingBounds == edgeBounds
}

func (l *actionEdgeLowerer) endpoint(ref, member ast.Node, source bool) (ast.Node, error) {
	if l.nodes == nil {
		if member != nil {
			return resolveActionEndpointForEdge(l.graph, ref, member, source), nil
		}
		return resolveActionEndpoint(l.graph, ref, source), nil
	}
	if member != nil {
		if node, found, err := l.memberEndpoint(ref, member, source); found || err != nil {
			return node, err
		}
	}
	return l.namedEndpoint(ref, source)
}

// memberEndpoint is the node the resolved member of an edge end stands for; found is false
// when the end is left to the name ref writes.
func (l *actionEdgeLowerer) memberEndpoint(ref, member ast.Node, source bool) (node ast.Node, found bool, err error) {
	if slices.Contains(l.graph.Nodes, member) {
		return member, true, nil
	}
	name := getNodeName(member)
	if node, err := l.inheritedEndpoint(member, name); node != nil || err != nil {
		return node, node != nil, err
	}
	if final, ok := member.(*ast.FinalNode); ok {
		return ensureInheritedDone(l.graph, final, l.scope), true, nil
	}
	if name == "" {
		return nil, false, nil
	}
	if node := l.nodes(name); node != nil {
		return node, true, nil
	}
	if name != "start" || !source {
		return nil, false, nil
	}
	if l.graph.Initial != nil {
		return l.graph.Initial, true, nil
	}
	return resolveActionEndpoint(l.graph, ref, true), true, nil
}

// inheritedEndpoint is the one node of the graph standing for the inherited step decl, or
// the error of a step that is ambiguous or replaced by something that is no action step.
func (l *actionEdgeLowerer) inheritedEndpoint(decl ast.Node, name string) (ast.Node, error) {
	matches := inheritedNodeMatches(l.graph, l.scope, decl)
	if len(matches) > 1 {
		return nil, fmt.Errorf("%w: %s", ErrAmbiguousInheritedStep, name)
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	if replacement := l.incompatible[decl]; replacement != nil {
		return nil, incompatibleStepError(name, replacement)
	}
	return nil, nil
}

func incompatibleStepError(name string, replacement ast.Node) error {
	return fmt.Errorf("%w: succession end %q is replaced by %s, which is not an action step",
		ErrIncompatibleRedefinedStep, name, ast.SimpleName(replacement))
}

// namedEndpoint is the node the name ref writes stands for, or nil.
func (l *actionEdgeLowerer) namedEndpoint(ref ast.Node, source bool) (ast.Node, error) {
	qn := actionEndpointQualifiedName(ref)
	if qn == nil || len(qn.Parts) == 0 {
		return nil, nil
	}
	name := qn.Parts[len(qn.Parts)-1].Text
	if node := l.nodes(name); node != nil {
		return node, nil
	}
	if name == "start" && source && !isChainEnd(ref) {
		return ensureImpliedStart(l.graph, ref), nil
	}
	if name == "done" && !source && !isChainEnd(ref) {
		return ensureInheritedDone(l.graph, &ast.FinalNode{NodeBase: ast.NodeBase{NodeSpan: ref.Span()}}, l.scope), nil
	}
	decl, _, found, _ := resolve.ActionNodeInScope(l.scope, qn)
	if !found {
		decl, found = resolve.ActionNodeOfBody(l.scope, name)
	}
	if found {
		return l.inheritedEndpoint(decl, name)
	}
	for target, replacement := range l.incompatible {
		if getNodeName(target) == name {
			return nil, incompatibleStepError(name, replacement)
		}
	}
	return nil, nil
}

func (l *actionEdgeLowerer) succession(sourceRef, targetRef ast.Node, edge ActionEdge) error {
	sources, err := l.ends(sourceRef, nil, true)
	if err != nil {
		return err
	}
	targets, err := l.ends(targetRef, nil, false)
	if err != nil {
		return err
	}
	if sources == nil {
		return fmt.Errorf("action succession references undefined source node %s", successionEndText(sourceRef))
	}
	if targets == nil {
		if ast.AsQualifiedName(targetRef) != nil && ast.SimpleName(targetRef) != "" {
			l.addGates(sources, edge, targetRef)
			return nil
		}
		return fmt.Errorf("action succession references undefined target node %s", successionEndText(targetRef))
	}
	l.addEdges(sources, targets, edge)
	return nil
}

// ends resolves an edge end to the nodes it names: its one node, or the steps
// performing the action a feature chain reaches through an object.
func (l *actionEdgeLowerer) ends(ref, member ast.Node, source bool) ([]ast.Node, error) {
	node, err := l.endpoint(ref, member, source)
	if err != nil {
		return nil, err
	}
	if node != nil {
		return []ast.Node{node}, nil
	}
	if member != nil {
		return nil, nil
	}
	switch kind, _ := ClassifyChainEnd(l.graph.Nodes, l.scope, l.graph.resolver, ref); kind {
	case ChainEndAction:
		return l.graph.chainSteps(ref, l.scope), nil
	case ChainEndOccurrence:
		return nil, fmt.Errorf("%w: %s", ErrSuccessionEndNotPerformed, FeaturePath(ref))
	}
	return nil, nil
}

// takesOneSuccession reports whether a succession out of node is one branch of it:
// a decision chooses one, and a merge or join passes its token along one.
func takesOneSuccession(node ast.Node) bool {
	switch node.(type) {
	case *ast.DecisionNode, *ast.MergeNode, *ast.JoinNode:
		return true
	}
	return false
}

// addEdges states edge from every source to every target. A decision, merge or join
// has one succession per branch, so one reaching several steps does so through a fork.
func (l *actionEdgeLowerer) addEdges(sources, targets []ast.Node, edge ActionEdge) {
	for _, source := range sources {
		if len(targets) > 1 && takesOneSuccession(source) {
			fork := &ast.ForkNode{}
			fork.NodeSpan = edge.decl.Span()
			l.graph.Nodes = append(l.graph.Nodes, fork)
			l.graph.recordDeclaredIn(fork, l.scope)
			edge.source, edge.target = source, fork
			l.addEdge(edge)
			for _, target := range targets {
				l.addEdge(ActionEdge{source: fork, target: target, decl: edge.decl})
			}
			continue
		}
		for _, target := range targets {
			edge.source, edge.target = source, target
			l.addEdge(edge)
		}
	}
}

// addGates defers edge from every source until the flows its target may name are lowered.
func (l *actionEdgeLowerer) addGates(sources []ast.Node, edge ActionEdge, target ast.Node) {
	for _, source := range sources {
		edge.source = source
		l.gates = append(l.gates, pendingGate{edge: edge, target: target, scope: l.scope})
	}
}

func (l *actionEdgeLowerer) objectFlowEdge(n *ast.ObjectFlowEdge) error {
	nodes := l.nodes
	if nodes == nil {
		nodes = nodesNamed(l.graph.Nodes)
	}
	sourceNode, sourcePin := flowEnd(nodes, n.Source)
	targetNode, targetPin := flowEnd(nodes, n.Target)
	if sourceNode == nil {
		return fmt.Errorf("object flow edge references undefined source %v", n.Source)
	}
	if targetNode == nil {
		return fmt.Errorf("object flow edge references undefined target %v", n.Target)
	}
	for _, end := range []*ast.QualifiedName{n.Source, n.Target} {
		if err := flowEndReaches(end); err != nil {
			return fmt.Errorf("object flow edge: %w", err)
		}
	}
	l.graph.DataFlows[sourceNode] = append(l.graph.DataFlows[sourceNode], ObjectFlow{
		SourcePin: pinNamed(l.graph, l.scope, sourceNode, sourcePin, nil),
		TargetPin: pinNamed(l.graph, l.scope, targetNode, targetPin, nil),
		target:    targetNode,
		Kind:      FlowStreaming,
		decl:      n,
	})
	return nil
}

func (l *actionEdgeLowerer) usage(n *ast.Usage) error {
	switch n.Kind {
	case ast.UsageAction, ast.UsageUseCase:
		return l.weights.refuseStrayIn(n.Prefixes, n.Members)
	case ast.UsageBinding:
		nodes := l.nodes
		if nodes == nil {
			nodes = nodesNamed(l.graph.Nodes)
		}
		bindings, err := lowerPinBindings(l.graph, nodes, n, l.scope)
		if err != nil {
			return err
		}
		l.graph.Bindings = append(l.graph.Bindings, bindings...)
		l.graph.OwnBindings = append(l.graph.OwnBindings, ownBindings(l.graph, nodes, n, l.scope)...)
	case ast.UsageSuccession:
		return l.successionUsage(n)
	case ast.UsageMetadata:
		return l.weights.refuseStray(n)
	case ast.UsageFlow:
		if n.FlowEnds == nil {
			return nil
		}
		nodes := l.nodes
		if nodes == nil {
			nodes = nodesNamed(l.graph.Nodes)
		}
		source, flow, err := lowerFlow(l.graph, l.scope, nodes, n)
		if err != nil {
			return err
		}
		l.graph.DataFlows[source] = append(l.graph.DataFlows[source], flow)
		succeedFlow(l.graph, source, flow)
	}
	return nil
}

func (l *actionEdgeLowerer) successionUsage(n *ast.Usage) error {
	if len(n.ConnectorEnds) != 2 {
		return fmt.Errorf("action succession must have exactly two connector ends, got %d", len(n.ConnectorEnds))
	}
	if n.Multiplicity != nil {
		return fmt.Errorf("action succession has unsupported multiplicity")
	}
	if !annotationsOnly(n.Members) {
		return fmt.Errorf("action succession has unsupported body")
	}
	for i, end := range n.ConnectorEnds {
		if end.Multiplicity != nil && !hasDeclaredNodeMultiplicity(l.graph, n.ConnectorEnds) {
			return fmt.Errorf("action succession end %d has unsupported multiplicity", i+1)
		}
	}
	weight, err := l.weights.read(n.Members)
	if err != nil {
		return err
	}
	sourceRef := connectorEndReference(n.ConnectorEnds[0])
	targetRef := connectorEndReference(n.ConnectorEnds[1])
	name, _ := ast.EffectiveName(n)
	return l.succession(sourceRef, targetRef, ActionEdge{
		decl:               n,
		Probability:        weight,
		Name:               name,
		sourceMultiplicity: n.ConnectorEnds[0].Multiplicity,
		targetMultiplicity: n.ConnectorEnds[1].Multiplicity,
	})
}

// DeclaredSuccession is the edge a succession declared outside any action states by itself,
// its ends unresolved; it reports false for a declaration that is no two-ended succession.
func DeclaredSuccession(decl ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) (ActionEdge, bool, error) {
	weights := &probabilityReader{resolver: resolver, scope: scope}
	switch n := decl.(type) {
	case *ast.Usage:
		if n.Kind != ast.UsageSuccession || len(n.ConnectorEnds) != 2 {
			return ActionEdge{}, false, nil
		}
		weight, err := weights.read(n.Members)
		if err != nil {
			return ActionEdge{}, false, err
		}
		name, _ := ast.EffectiveName(n)
		return ActionEdge{
			decl:               n,
			Probability:        weight,
			Name:               name,
			sourceMultiplicity: n.ConnectorEnds[0].Multiplicity,
			targetMultiplicity: n.ConnectorEnds[1].Multiplicity,
		}, true, nil
	case *ast.InitialNode:
		if n.Successor == nil {
			return ActionEdge{}, false, nil
		}
		weight, err := weights.read(n.Members)
		if err != nil {
			return ActionEdge{}, false, err
		}
		return ActionEdge{guard: n.Guard, decl: n, Probability: weight, targetMultiplicity: n.TargetMultiplicity}, true, nil
	case *ast.SuccessionEdge:
		weight, err := weights.read(n.Members)
		if err != nil {
			return ActionEdge{}, false, err
		}
		return ActionEdge{decl: n, Probability: weight, sourceMultiplicity: n.SourceMultiplicity, targetMultiplicity: n.TargetMultiplicity}, true, nil
	}
	return ActionEdge{}, false, nil
}

func hasDeclaredNodeMultiplicity(graph *flowDraft, ends []*ast.ConnectorEnd) bool {
	for _, end := range ends {
		node := resolveActionEndpoint(graph, connectorEndReference(end), false)
		if graph.HasStepMultiplicity(node, nil) {
			return true
		}
	}
	return false
}

// lowerInheritedPinConnections lowers the bindings and flows the actions the
// action specializes wrote at pins of its nodes, nearest general first: a node
// the action inherits keeps the connections its declaring action stated at it.
func lowerInheritedPinConnections(graph *flowDraft, bodies []*symbols.Scope) error {
	for _, body := range bodies {
		if !hasInheritedBody(graph, body) {
			graph.inherited = append(graph.inherited, Inherited{decl: body.Node(), Body: body})
		}
		nodes := inheritedNodeLookup(graph, body)
		for _, member := range ast.DeclMembers(body.Node()) {
			u, ok := unwrapMembership(member).(*ast.Usage)
			if !ok {
				continue
			}
			switch u.Kind {
			case ast.UsageBinding:
				if bindsReplacedNode(nodes, body, u) {
					continue
				}
				bindings, err := lowerPinBindings(graph, nodes, u, body)
				if err != nil {
					return err
				}
				graph.recordDeclaredIn(u, body)
				graph.Bindings = append(graph.Bindings, bindings...)
				graph.OwnBindings = append(graph.OwnBindings, ownBindings(graph, nodes, u, body)...)
			case ast.UsageFlow:
				if u.FlowEnds == nil {
					continue
				}
				if from, _ := flowEnd(nodes, u.FlowEnds.From); from == nil {
					continue
				}
				if to, _ := flowEnd(nodes, u.FlowEnds.To); to == nil {
					continue
				}
				source, flow, err := lowerFlow(graph, body, nodes, u)
				if err != nil {
					return err
				}
				graph.recordDeclaredIn(u, body)
				graph.DataFlows[source] = append(graph.DataFlows[source], flow)
				succeedFlow(graph, source, flow)
			}
		}
	}
	return nil
}

// nodeLookup returns the node of a graph a connector end names, nil for none.
type nodeLookup func(name string) ast.Node

// bindsReplacedNode reports whether an end of a general body's binding names a
// node of that body the graph has no node for, so the binding holds at no end.
func bindsReplacedNode(nodes nodeLookup, body *symbols.Scope, u *ast.Usage) bool {
	binding, ok := writtenBinding(u, body)
	if !ok {
		return false
	}
	for _, end := range binding.Ends {
		segments := endSegments(end.expr)
		if len(segments) == 0 {
			continue
		}
		if _, isNode := resolve.ActionNodeOfBody(body, segments[0]); isNode && nodes(segments[0]) == nil {
			return true
		}
	}
	return false
}

// nodesNamed looks a connector end up among nodes by the names they answer to.
func nodesNamed(nodes []ast.Node) nodeLookup {
	return func(name string) ast.Node { return nodeAnswering(nodes, name) }
}

// inheritedNodeLookup resolves an end a general body's connector writes to the
// node of graph standing for the declaration that name has in that body — the
// declaration itself or a node redefining it — never to an unrelated node that
// took the name in the specializing action.
func inheritedNodeLookup(graph *flowDraft, body *symbols.Scope) nodeLookup {
	return func(name string) ast.Node {
		decl, ok := resolve.ActionNodeOfBody(body, name)
		if !ok {
			return nil
		}
		if graph.replacedByIncompatible[decl] != nil {
			return nil
		}
		matches := inheritedNodeMatches(graph, body, decl)
		if len(matches) == 1 {
			return matches[0]
		}
		return nil
	}
}

// resolveFirstNode reinterprets a one-ended `first a;` whose name is a node the
// body declares: a is the flow's first node, so the initial node it parsed as is
// not a node of the graph.
func resolveFirstNode(graph *flowDraft) error {
	initial, ok := graph.Initial.(*ast.InitialNode)
	if !ok || !initial.Named() {
		return nil
	}
	var named ast.Node
	for _, node := range graph.Nodes {
		if node != ast.Node(initial) && nodeAnswersTo(node, initial.Name()) {
			named = node
			break
		}
	}
	if named == nil {
		return nil
	}
	if _, isFinal := named.(*ast.FinalNode); isFinal {
		// A flow cannot start where it ends: naming a final node would retire the
		// token before any succession out of it is taken.
		return fmt.Errorf("first names the final node %s, so the action would end before it started", initial.Name())
	}
	graph.Initial = named
	graph.Nodes = slices.DeleteFunc(graph.Nodes, func(node ast.Node) bool {
		return node == ast.Node(initial)
	})
	return nil
}

// resolveGates reads each succession whose target named no node as leading to the
// succession flow of that name out of its source (`first a if g then f;`): the flow's
// own succession takes the gate's guard, name and weight, and its value moves only
// along it.
func (l *actionEdgeLowerer) resolveGates() error {
	for _, gate := range l.gates {
		source, name := gate.edge.source, ast.SimpleName(gate.target)
		at := -1
		lookupFound := false
		if qn := ast.AsQualifiedName(gate.target); qn != nil {
			segments := make([]string, len(qn.Parts))
			for i, part := range qn.Parts {
				segments[i] = part.Text
			}
			if symbol, ok := resolve.FeatureSymbolInScope(gate.scope, segments); ok {
				lookupFound = true
				if symbol != nil {
					at = slices.IndexFunc(l.graph.DataFlows[source], func(flow ObjectFlow) bool {
						return flow.decl == symbol.Decl
					})
				}
			}
		}
		if !lookupFound {
			at = slices.IndexFunc(l.graph.DataFlows[source], func(flow ObjectFlow) bool { return flow.Name == name })
		}
		if at < 0 {
			if from := flowSourceNamed(l.graph, name); from != nil {
				return fmt.Errorf("action succession leads to flow %s, which leaves %s, not %s",
					name, getNodeName(from), getNodeName(source))
			}
			return fmt.Errorf("action succession references undefined target node %s", successionEndText(gate.target))
		}
		flow := &l.graph.DataFlows[source][at]
		switch {
		case flow.Kind != FlowSuccession:
			return fmt.Errorf("action succession leads to flow %s, which is no succession flow", name)
		case flow.gate != nil:
			return fmt.Errorf("succession flow %s follows more than one succession", name)
		}
		flow.gate = gate.edge.decl
		edges := l.graph.Edges[source]
		i := slices.IndexFunc(edges, func(e ActionEdge) bool { return e.Carries && e.decl == flow.decl })
		if i < 0 {
			return fmt.Errorf("succession flow %s states no succession to gate", name)
		}
		gated := gate.edge
		gated.target, gated.decl, gated.Carries, gated.gate = flow.target, flow.decl, true, gate.edge.decl
		edges[i] = gated
	}
	return nil
}

// flowSourceNamed returns the node the flow of that name leaves, nil for none.
func flowSourceNamed(graph *flowDraft, name string) ast.Node {
	for _, node := range graph.Nodes {
		for _, flow := range graph.DataFlows[node] {
			if flow.Name == name {
				return node
			}
		}
	}
	return nil
}

// lowerPinBindings lowers a binding to one PinBinding per end that addresses a
// pin of a node nodes resolves; a binding addressing no node lowers to nothing.
func lowerPinBindings(graph *flowDraft, nodes nodeLookup, u *ast.Usage, scope *symbols.Scope) ([]PinBinding, error) {
	binding, ok := writtenBinding(u, scope)
	if !ok {
		return nil, nil
	}
	var out []PinBinding
	for i, end := range binding.Ends {
		node, path, pin, err := pinPath(graph, nodes, end.expr)
		if err != nil {
			return nil, err
		}
		if node == nil {
			continue
		}
		if pin == "" {
			return nil, fmt.Errorf("binding end %s names an action node but no pin of it", flowEndText(end.expr))
		}
		other := binding.Ends[1-i].expr
		otherNode, otherPath, otherPin, err := pinPath(graph, nodes, other)
		if err != nil {
			return nil, err
		}
		binding := PinBinding{
			node:         node,
			path:         path,
			Pin:          pin,
			other:        other,
			otherNode:    otherNode,
			otherPath:    otherPath,
			OtherPin:     otherPin,
			Scope:        scope,
			Origin:       binding.Origin,
			Sym:          binding.Sym,
			Name:         binding.Name,
			DeclaredName: declaredName(u),
		}
		if otherNode == nil {
			if chain, feature, ok := assignTarget(other); ok {
				binding.OtherChain, binding.OtherFeature = chain, feature
			}
			binding.OtherParameter = ownParameter(graph.Scope, binding)
		}
		out = append(out, withBindingExprs(binding, graph.Exprs, graph.ends()))
	}
	return out, nil
}

// OwnBinding is a binding between two features of the action it is written in,
// each end the name of one and In the scope declaring it, the action's or a general's.
type OwnBinding struct {
	Ends [2]string
	In   [2]*symbols.Scope
	Binding
}

// ownBindings lowers a binding whose ends each name one feature and no node.
func ownBindings(graph *flowDraft, nodes nodeLookup, u *ast.Usage, scope *symbols.Scope) []OwnBinding {
	binding, ok := writtenBinding(u, scope)
	if !ok {
		return nil
	}
	if binding.multiplicity != nil || binding.Ends[0].multiplicity != nil || binding.Ends[1].multiplicity != nil {
		binding.measure(graph.Semantics())
	}
	own := OwnBinding{Binding: binding}
	for i, end := range binding.Ends {
		name, in := ownEndName(graph, end.expr, scope)
		if end.index != nil || name == "" || namesNode(nodes, scope, in, name) {
			return nil
		}
		own.Ends[i], own.In[i] = name, in
	}
	return []OwnBinding{own}
}

// namesNode reports whether name, read in the scope in, is a node: one of the graph
// for the scope the binding is written in, else one the general in declares.
func namesNode(nodes nodeLookup, scope, in *symbols.Scope, name string) bool {
	if in == scope {
		return nodes(name) != nil
	}
	_, isNode := resolve.ActionNodeOfBody(in, name)
	return isNode
}

// ownEndName is the feature of scope's action a binding end names, and the scope that
// declares it: scope for a plain name, else the action or general qualifying it.
func ownEndName(graph *flowDraft, end ast.Node, scope *symbols.Scope) (string, *symbols.Scope) {
	if ref, ok := end.(*ast.FeatureReference); ok {
		end = ref.Name
	}
	name, ok := end.(*ast.QualifiedName)
	if !ok || len(name.Parts) == 0 {
		return "", nil
	}
	last := name.Parts[len(name.Parts)-1].Text
	if len(name.Parts) == 1 {
		return last, scope
	}
	qualifier := name.Parts[:len(name.Parts)-1]
	owner := qualifyingAction(graph.resolver, scope, qualifier)
	for _, in := range append([]*symbols.Scope{scope}, graph.generals...) {
		if owner != nil && in.Owner() == owner || owner == nil && qualifiedBy(in, qualifier) {
			return last, in
		}
	}
	return "", nil
}

// qualifyingAction is the declaration the qualifier of a binding end resolves to in
// scope, through any alias; nil where there is no resolver or it names nothing.
func qualifyingAction(resolver *resolve.Resolver, scope *symbols.Scope, qualifier []ast.NameSegment) *symbols.Symbol {
	if resolver == nil {
		return nil
	}
	segments := make([]string, len(qualifier))
	for i, part := range qualifier {
		segments[i] = part.Text
	}
	sym, ok := resolver.ResolveSegments(scope, segments...)
	if !ok || sym == nil {
		return nil
	}
	if target, aliased := resolver.ResolveAliasTarget(sym); aliased && target != nil {
		return target
	}
	return sym
}

// qualifiedBy reports whether the qualifier names scope's owner, outward from it.
func qualifiedBy(scope *symbols.Scope, qualifier []ast.NameSegment) bool {
	for i := len(qualifier) - 1; i >= 0; i-- {
		if scope == nil || scope.Owner() == nil || scope.Owner().Name != qualifier[i].Text {
			return false
		}
		scope = scope.Owner().OwnerScope
	}
	return true
}

// pinPath resolves a binding end to the node nodes resolves it to, the nodes it
// reaches through under that one, and the pin: `leg.inner.v` is leg, [inner], v. node
// is nil for an end addressing no node; a path reaching into a node that holds no
// such nested action is an error.
func pinPath(graph *flowDraft, nodes nodeLookup, end ast.Node) (node ast.Node, path []ast.Node, pin string, err error) {
	return pinPathOf(graph.ActionGraph, nodes, end, endSegments(end))
}

// pinPathOf is pinPath over segments, the names of end left once a prefix the
// graph is reached through is dropped.
func pinPathOf(graph *ActionGraph, nodes nodeLookup, end ast.Node, segments []string) (node ast.Node, path []ast.Node, pin string, err error) {
	if len(segments) == 0 {
		return nil, nil, "", nil
	}
	node = nodes(segments[0])
	if node == nil || len(segments) == 1 {
		return node, nil, "", nil
	}
	current, in := node, graph
	for _, name := range segments[1 : len(segments)-1] {
		next, flow := in.nestedNode(current, func(_ *ActionGraph, candidate ast.Node) bool { return nodeAnswersTo(candidate, name) })
		if next == nil {
			return nil, nil, "", fmt.Errorf("binding end %s reaches into %s, which %s; bind at a pin of %s itself",
				flowEndText(end), getNodeName(current), holdsNoNested(current, name), getNodeName(current))
		}
		path = append(path, next)
		current, in = next, flow
	}
	return node, path, segments[len(segments)-1], nil
}

// holdsNoNested says why a node has no nested action of this name to reach into: it
// performs another action, whose nodes are that action's own, or it declares none.
func holdsNoNested(node ast.Node, name string) string {
	if u, ok := node.(*ast.Usage); ok && (typingTarget(u) != nil || u.Value != nil) {
		return "performs an action of its own rather than declaring " + name
	}
	return "declares no nested action " + name
}

// endSegments returns the names a connector end chains, outermost first:
// `leg.inner.v` is [leg inner v]. Empty for an end that is not a name.
func endSegments(end ast.Node) []string {
	switch e := end.(type) {
	case *ast.QualifiedName:
		segments := make([]string, 0, len(e.Parts))
		for _, part := range e.Parts {
			segments = append(segments, part.Text)
		}
		return segments
	case *ast.FeatureChainExpr:
		if operand := endSegments(e.Operand); len(operand) > 0 {
			return append(operand, ast.SimpleName(e.Member))
		}
	case *ast.FeatureReference:
		return endSegments(e.Name)
	}
	return nil
}

// nodeAnswering returns the node among nodes that answers to name, if any.
func nodeAnswering(nodes []ast.Node, name string) ast.Node {
	for _, node := range nodes {
		if nodeAnswersTo(node, name) {
			return node
		}
	}
	return nil
}

// lowerFeatures records the parameters and attributes a node declares itself. An
// `inout` pin valued by a feature name is bound to that feature, as a feature value
// binds the feature to its result, so what the node leaves in the pin writes back.
func lowerFeatures(graph *flowDraft, node *ast.Usage, scope *symbols.Scope) {
	members := make([]effectiveActionMember, 0, len(node.Members))
	for _, member := range node.Members {
		members = append(members, effectiveActionMember{Decl: unwrapMembership(member), Scope: scope})
	}
	lowerEffectiveActionNodeFeatures(graph, node, scope, members)
}

func lowerEffectiveActionNodeFeatures(graph *flowDraft, node *ast.Usage, scope *symbols.Scope, members []effectiveActionMember) {
	if graph.Features == nil {
		graph.Features = make(map[ast.Node][]Feature)
	}
	recordNodeScope(graph, node, scope)
	features := lowerStatedActionNodeFeatures(graph, node, scope, members)
	if typedBody, _ := mergedTypedActionBody(node, scope); typedBody {
		features = appendGeneralActionNodeFeatures(graph, scope, features)
	}
	graph.Features[node] = features
}

// lowerStatedActionNodeFeatures are the features members declare on node, each
// recorded with the scope declaring it and the binding its value states.
func lowerStatedActionNodeFeatures(graph *flowDraft, node *ast.Usage, scope *symbols.Scope, members []effectiveActionMember) []Feature {
	var features []Feature
	for _, member := range members {
		m, ok := member.Decl.(*ast.Usage)
		if !ok {
			continue
		}
		featureScope := member.Scope
		if featureScope == nil {
			featureScope = scope
		}
		if m != node {
			graph.recordDeclaredIn(m, featureScope)
		}
		if m.IsAccept {
			// A message payload is the accept's output pin; `accept when/at/after` binds none.
			if m.Value == nil && m.Ident.HasName() {
				features = append(features, Feature{Name: m.Ident.Name, Direction: program.DirOut, Node: m, Scope: featureScope})
			}
			continue
		}
		feature, ok := declaredFeature(m, featureScope)
		if !ok {
			continue
		}
		features = append(features, feature)
		bindingScope := featureScope
		if bindingScope != nil && bindingScope.Parent() != nil {
			bindingScope = bindingScope.Parent()
		}
		if binding, ok := inoutValueBinding(node, m, feature.Name, bindingScope); ok {
			graph.Bindings = append(graph.Bindings, withBindingExprs(binding, graph.Exprs, graph.ends()))
		}
	}
	return features
}

// appendGeneralActionNodeFeatures adds to features those the generals of the
// action in scope declare, nearest general first.
func appendGeneralActionNodeFeatures(graph *flowDraft, scope *symbols.Scope, features []Feature) []Feature {
	generals, _ := resolve.ActionGeneralization(scope, true)
	seen := make(map[string]bool, len(features))
	for _, feature := range features {
		seen[feature.Name] = true
	}
	for _, general := range generals {
		if general == nil || general.Node() == nil {
			continue
		}
		for _, raw := range ast.DeclMembers(general.Node()) {
			m, ok := unwrapMembership(raw).(*ast.Usage)
			if !ok {
				continue
			}
			feature, ok := generalActionNodeFeature(graph, general, m, features, seen)
			if !ok {
				continue
			}
			seen[feature.Name] = true
			graph.recordDeclaredIn(m, general)
			features = append(features, feature)
		}
	}
	return features
}

// generalActionNodeFeature is the feature m declares in general as the action
// inherits it, false when m declares none or a feature already held redefines it.
func generalActionNodeFeature(graph *flowDraft, general *symbols.Scope, m *ast.Usage, features []Feature, seen map[string]bool) (Feature, bool) {
	if !DeclaresNodeFeature(m) {
		return Feature{}, false
	}
	name, _ := ast.EffectiveName(m)
	if name == "" {
		return Feature{}, false
	}
	feature, ok := declaredFeature(m, general)
	if !ok {
		return Feature{}, false
	}
	if seen[name] {
		// Hidden by a nearer same-named feature: held under its own key
		// unless that feature redefines it (KerML 1.0 §8.2.3.5.3).
		feature.Name, feature.Shadowed = ShadowedKey(general.MemberDeclaring(m)), true
		if feature.Name == "" || seen[feature.Name] || redefinesFeature(graph.resolver, features, name, feature.Node) {
			return Feature{}, false
		}
	}
	return feature, true
}

// declaredFeature is the parameter or attribute a member declares, false for a
// member declaring none or one with no name — but an unnamed result parameter
// (`return : Integer`) is named by the result feature it redefines.
func declaredFeature(m *ast.Usage, scope *symbols.Scope) (Feature, bool) {
	if !DeclaresNodeFeature(m) {
		return Feature{}, false
	}
	name, _ := ast.EffectiveName(m)
	if name == "" && m.IsResult {
		name = ast.ResultFeature
	}
	if name == "" {
		return Feature{}, false
	}
	return Feature{
		Name:      name,
		Direction: DirectionOf(m.Direction),
		IsResult:  m.IsResult,
		value:     m.Value,
		Binding:   valueIsBinding(m.Value, m.ValueIsInitial, m.ValueIsDefault),
		Node:      m,
		Scope:     scope,
		Symbol:    scope.MemberDeclaring(m),
	}, true
}

// redefinesFeature reports whether the feature among features named name
// redefines the declaration hidden by clause.
func redefinesFeature(resolver *resolve.Resolver, features []Feature, name string, hidden ast.Node) bool {
	var target *symbols.Symbol
	for _, feature := range features {
		if feature.Name != name {
			continue
		}
		if feature.Scope != nil {
			target = feature.Scope.MemberDeclaring(hidden)
		}
		if usage, ok := feature.Node.(*ast.Usage); ok {
			var r redefinitionResolver
			if resolver != nil {
				r = resolver
			}
			return redefinesByClause(r, feature.Scope, usage, target)
		}
	}
	return false
}

// redefinitionResolver resolves what a redefinition clause names.
type redefinitionResolver interface {
	RedefinitionTarget(scope *symbols.Scope, decl, target ast.Node) (*symbols.Symbol, bool)
}

// redefinesByClause reports whether usage, declared in scope, redefines target by
// a `:>>` clause; with no resolver, or no target to compare, a clause naming the
// feature's own name is taken at its word.
func redefinesByClause(resolver redefinitionResolver, scope *symbols.Scope, usage *ast.Usage, target *symbols.Symbol) bool {
	name, _ := ast.EffectiveName(usage)
	for _, rel := range usage.Relationships {
		if rel == nil || rel.Kind != ast.RelRedefines || rel.Target == nil {
			continue
		}
		if resolver == nil || target == nil {
			path := FeaturePath(rel.Target)
			if i := strings.LastIndex(path, "::"); i >= 0 {
				path = path[i+2:]
			}
			if i := strings.LastIndex(path, "."); i >= 0 {
				path = path[i+1:]
			}
			if path == name {
				return true
			}
			continue
		}
		if resolved, ok := resolver.RedefinitionTarget(scope, usage, rel.Target); ok && resolved == target {
			return true
		}
	}
	return false
}

// lowerParameters is the directed parameters an action declares among its own
// members, in order: the pins on its frame.
func lowerParameters(members []ast.Node, scope *symbols.Scope) []Feature {
	var params []Feature
	for _, member := range members {
		m, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || m.IsAccept || m.Direction == ast.DirNone && !m.IsResult {
			continue
		}
		if feature, ok := declaredFeature(m, scope); ok {
			params = append(params, feature)
		}
	}
	return params
}

// lowerValueBindings records the binding each node's directed pin states by its
// value naming a feature, once every node is collected so a value naming another
// node's pin (`in t = heat.t;`) finds that node. A value reaching into a node
// that holds no such pin binds the pin to no node and is left to the executor.
func lowerValueBindings(graph *flowDraft) {
	nodes := nodesNamed(graph.Nodes)
	for _, node := range graph.Nodes {
		u, ok := node.(*ast.Usage)
		if !ok {
			continue
		}
		for _, feature := range graph.Features[node] {
			pin, ok := feature.Node.(*ast.Usage)
			if !ok || pin.IsAccept {
				continue
			}
			binding, ok := valueBinding(u, pin, feature.Name, feature.Scope)
			if !ok {
				continue
			}
			if other, path, otherPin, err := pinPath(graph, nodes, binding.other); err == nil && other != nil {
				if otherPin == "" {
					continue
				}
				binding.otherNode, binding.otherPath, binding.OtherPin = other, path, otherPin
			}
			binding = withBindingExprs(binding, graph.Exprs, graph.ends())
			if binding.otherNode == nil {
				binding.OtherParameter = ownParameter(graph.Scope, binding)
			}
			graph.ValueBindings = append(graph.ValueBindings, binding)
		}
	}
}

// ownParameter is the parameter of the action whose body is frame that a
// binding end written in scope names, "" for an end naming none: a bare name
// the frame declares as a parameter, or one of its generals declares (a usage's
// inherited parameter), or the frame's own parameter qualified
// (`ToastBread::bread`). A bare name a scope between the end and the frame
// declares or inherits — a node's own parameter sharing the frame's name — is
// that scope's, not the frame's. An end in a general's body (an inherited
// node's pin) names the frame's parameters as the frame's own body does.
func ownParameter(frame *symbols.Scope, binding PinBinding) string {
	segments := endSegments(binding.other)
	if frame == nil || len(segments) == 0 {
		return ""
	}
	name := segments[len(segments)-1]
	if len(segments) > 1 {
		owner, sym := binding.OtherOwner, binding.OtherFeatureSym
		if !binding.FromValue {
			_, owner, sym, _ = qualifiedEndFeature(binding.other, binding.Scope)
		}
		if owner == nil || sym == nil || len(binding.OtherOwnerConstraints) != 0 || !isParameter(sym.Decl) || !declaresFrame(frame, owner.Decl) {
			return ""
		}
		return name
	}
	for s := binding.Scope; s != nil; s = s.Parent() {
		if declaresFrame(frame, s.Node()) {
			break
		}
		if _, ok := lookupActionLocal(s, name); ok {
			return ""
		}
	}
	if sym, ok := lookupActionLocal(frame, name); ok && isParameter(sym.Decl) {
		return name
	}
	return ""
}

// declaresFrame reports whether decl is the action whose body is frame or one
// of the generals it takes its members from.
func declaresFrame(frame *symbols.Scope, decl ast.Node) bool {
	if frame.Node() == decl {
		return true
	}
	for _, body := range resolve.ActionGeneralBodies(frame) {
		if body.Node() == decl {
			return true
		}
	}
	return false
}

// lookupActionLocal is the symbol a scope declares by name or, for an action's
// body, one of its generals declares: the names its members see before any
// enclosing scope's.
func lookupActionLocal(s *symbols.Scope, name string) (*symbols.Symbol, bool) {
	if sym, ok := s.LookupLocal(name); ok {
		return sym, true
	}
	if !isActionDecl(s.Node()) {
		return nil, false
	}
	for _, body := range resolve.ActionGeneralBodies(s) {
		if sym, ok := body.LookupLocal(name); ok {
			return sym, true
		}
	}
	return nil, false
}

// isParameter reports whether a declaration is a directed parameter or a result.
func isParameter(decl ast.Node) bool {
	u, ok := decl.(*ast.Usage)
	return ok && DeclaresNodeFeature(u) && (u.Direction != ast.DirNone || u.IsResult)
}

// isActionDecl reports whether a node declares an action definition or usage.
func isActionDecl(node ast.Node) bool {
	switch n := node.(type) {
	case *ast.Definition:
		return n.Kind.IsAction()
	case *ast.Usage:
		return n.Kind.IsAction()
	}
	return false
}

// inoutValueBinding lowers the value of a node's `inout` pin that names a feature
// (`inout n = ticks;`) to the binding between the two it states; a value that is
// an expression of another kind is the pin's initial value alone. Which of the two
// a name is (`ticks`, or the literal `Mode::idle`) is settled where the node performs.
func inoutValueBinding(node, pin *ast.Usage, name string, scope *symbols.Scope) (PinBinding, bool) {
	if pin.Direction != ast.DirInOut {
		return PinBinding{}, false
	}
	return valueBinding(node, pin, name, scope)
}

// valueBinding is the binding a directed pin's value states by naming a feature
// (`in b = bread;`, `inout n = ticks;`, `out x :>> x = y;`), as written; false
// for an undirected pin or a value that is an expression of another kind, which
// is the pin's initial value alone.
func valueBinding(node, pin *ast.Usage, name string, scope *symbols.Scope) (PinBinding, bool) {
	if pin.Direction == ast.DirNone && !pin.IsResult || pin.Value == nil || len(endSegments(pin.Value)) == 0 {
		return PinBinding{}, false
	}
	binding := PinBinding{node: node, Pin: name, other: pin.Value, Scope: scope, Origin: bindingOrigin(pin, scope), DeclaredName: declaredName(pin), FromValue: true,
		PinSym: valuedPin(node, pin, scope), Sym: valuedPin(node, pin, scope), InitializerOnly: pin.ValueIsInitial || pin.ValueIsDefault}
	if chain, feature, ok := assignTarget(pin.Value); ok {
		binding.OtherChain, binding.OtherFeature = chain, feature
	}
	return binding, true
}

// valuedPin is the symbol of a pin valued by its own value: the member of scope declaring
// it, else the member of the node's body, which scope holds as a child.
func valuedPin(node, pin *ast.Usage, scope *symbols.Scope) *symbols.Symbol {
	if scope == nil {
		return nil
	}
	if sym := scope.MemberDeclaring(pin); sym != nil {
		return sym
	}
	if scope.Node() != ast.Node(node) {
		scope = scope.ChildFor(node)
	}
	return scope.MemberDeclaring(pin)
}

// qualifiedEndFeature names the feature a qualified path ends in (`Bench::level`
// ends in `level`), when the path resolves to one where it was written: it binds
// the pin to that feature on the object the qualifier names, so the pin writes
// back. A qualified name of another kind (`Mode::idle`) holds a value, not a
// feature. The owner and feature symbols are the qualifier and what it names.
func qualifiedEndFeature(node ast.Node, scope *symbols.Scope) (string, *symbols.Symbol, *symbols.Symbol, bool) {
	if ref, ok := node.(*ast.FeatureReference); ok {
		node = ref.Name
	}
	qn, ok := node.(*ast.QualifiedName)
	if !ok || len(qn.Parts) < 2 {
		return "", nil, nil, false
	}
	segments := make([]string, 0, len(qn.Parts))
	for _, part := range qn.Parts {
		if part.Text == "" {
			return "", nil, nil, false
		}
		segments = append(segments, part.Text)
	}
	if sym, ok := resolve.FeatureSymbolInScope(scope, segments); ok && sym != nil {
		owner, named := resolve.FeatureSymbolInScope(scope, segments[:len(segments)-1])
		if named && owner != nil && owner.Kind != symbols.SymbolPackage && owner.Kind != symbols.SymbolNamespace {
			return segments[len(segments)-1], owner, sym, true
		}
	}
	return "", nil, nil, false
}

// DeclaresNodeFeature reports whether an action member is a parameter or attribute.
func DeclaresNodeFeature(m *ast.Usage) bool {
	if m.IsAccept || m.IsBodyParameter {
		return false
	}
	switch m.Kind {
	case ast.UsageAction, ast.UsageFlow, ast.UsageBinding, ast.UsageSuccession, ast.UsageConnection:
		return false
	}
	return m.Direction != ast.DirNone || m.Kind == ast.UsageAttribute
}

// lowerNodeBody records the statements the body of an action node declares, so
// a body the notation admits on a control node or a succession executes when a
// token reaches it rather than being dropped.
func lowerNodeBody(graph *flowDraft, node ast.Node, members []ast.Node, scope *symbols.Scope) {
	body := childScope(scope, node)
	for _, member := range BodyStatementMembers(members) {
		graph.Bodies[node] = append(graph.Bodies[node], lowerStatement(unwrapMembership(member), body, graph.resolver, graph.Exprs, graph.lowering))
	}
}

// lowerControlFeatures records the directed features a fork, join or merge declares
// (`in ref inputObject1; out ref outputObject1 = inputObject1;`): the values the
// object flows through it carry in and out.
func lowerControlFeatures(graph *flowDraft, node ast.Node, scope *symbols.Scope) {
	if !CarriesObjects(node) {
		return
	}
	body := childScope(scope, node)
	var features []Feature
	for _, member := range ast.NodeBodyMembers(node) {
		m, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || m.Direction != ast.DirIn && m.Direction != ast.DirOut {
			continue
		}
		if feature, ok := declaredFeature(m, body); ok {
			features = append(features, feature)
		}
	}
	if len(features) == 0 {
		return
	}
	if graph.Features == nil {
		graph.Features = make(map[ast.Node][]Feature)
	}
	recordNodeScope(graph, node, body)
	graph.Features[node] = features
}

// CarriesObjects reports whether node is a control node object flows pass
// through, by the features it declares: a fork, a join or a merge.
func CarriesObjects(node ast.Node) bool {
	switch node.(type) {
	case *ast.ForkNode, *ast.JoinNode, *ast.MergeNode:
		return true
	}
	return false
}

// BodyStatementMembers returns the members of a node body that state work to
// perform, in declaration order: what a body declares (a parameter, a doc
// comment) is a feature of the node, not a step of the flow through it.
func BodyStatementMembers(members []ast.Node) []ast.Node {
	var stmts []ast.Node
	for _, member := range members {
		switch m := unwrapMembership(member).(type) {
		case *ast.SendStatement, *ast.AssignmentActionNode, *ast.WhileLoopActionNode,
			*ast.IfActionNode, *ast.TerminateStatement:
			stmts = append(stmts, member)
		case *ast.Usage:
			// A declared action is a feature of the node; only one naming the action
			// it performs is a step (`perform a;`).
			if m.Kind.IsAction() && !m.IsBodyParameter && performsAction(m) {
				stmts = append(stmts, member)
			}
		}
	}
	return stmts
}

// lowerStatement lowers one executable body statement, in the scope it was
// written in. Every form it recognizes is lowered losslessly; a form it does not
// becomes Unsupported, so the executor reports it rather than skipping it.
func lowerStatement(member ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Statement {
	return withExprs(statementOf(member, scope, resolver, exprs, ancestors), exprs)
}

// statementOf is lowerStatement before the statement's own expressions are interned.
func statementOf(member ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Statement {
	switch m := member.(type) {
	case *ast.SendStatement:
		return lowerSend(m, scope)
	case *ast.AssignmentActionNode:
		return lowerAssignment(m, scope, resolver, exprs, ancestors)
	case *ast.WhileLoopActionNode:
		variable, _ := m.Variable.DeclaredName()
		bodyScope := childScope(scope, m)
		return Loop{
			Kind:           m.Kind,
			condition:      m.Condition,
			until:          m.Until,
			Variable:       variable,
			VariableSymbol: bodyScope.MemberDeclaring(m),
			Bound:          m.Variable.Declared(),
			collection:     m.Collection,
			Body:           lowerBlock(m, m.Body, bodyScope, resolver, exprs, ancestors),
			BodyAction:     loopBodyAction(m, bodyScope),
			Node:           m,
			Scope:          scope,
		}
	case *ast.IfActionNode:
		lowered := If{condition: m.Condition, node: m, Scope: scope}
		if m.Then != nil {
			lowered.Then = lowerBlock(m.Then, m.Then.Body, childScope(scope, m.Then), resolver, exprs, ancestors)
		}
		if m.Else != nil {
			block := lowerBlock(m.Else, m.Else.Body, childScope(scope, m.Else), resolver, exprs, ancestors)
			lowered.Else = &block
		}
		return lowered
	case *ast.PerformActionNode:
		return performEffect(m, scope)
	case *ast.TerminateStatement:
		target, terminated, terminates := terminateTarget(m, scope)
		return Effect{Kind: EffectTerminate, Node: m, Scope: scope, Terminates: terminates, Terminated: terminated, target: target, targetExpr: m.Target}
	case *ast.Usage:
		return lowerUsageStatement(m, scope, resolver, exprs, ancestors)
	default:
		return Unsupported{Description: statedFlowKeyword(member), node: member, Scope: scope}
	}
}

// lowerSend lowers a send. A target is either a chain through features
// (`alpha.inPort`) or a name in a namespace (`P::Driver`), which resolve
// differently. A `via` target names a port of the sender, rendered as connector
// ends are so the two match.
func lowerSend(m *ast.SendStatement, scope *symbols.Scope) Statement {
	target, isPath := SendTarget(m.Target)
	var targetSym *symbols.Symbol
	var viaSelf bool
	if m.IsVia {
		target, viaSelf = ViaPortPath(m.Target)
		isPath = true
		targetSym, _ = resolve.FeatureSymbolInScope(scope, strings.Split(FeaturePath(m.Target), "."))
	}
	message := m.Message
	if message == nil {
		message = SendPayload(m)
	}
	if message == nil {
		return Unsupported{
			Description: "a send declaring no message",
			node:        m,
			Scope:       scope,
		}
	}
	// `self` names the sending object, which is where a send addressing no one
	// goes, so the two forms lower alike.
	selfTarget := !isPath && target == "self"
	if selfTarget {
		target = ""
	}
	var targetExpr ast.Node
	if !m.IsVia && !selfTarget {
		targetExpr = m.Target
	}
	receiver, receiverPath := SendTarget(m.Receiver)
	return Send{
		message:      message,
		Target:       target,
		TargetSym:    targetSym,
		node:         m,
		TargetPath:   isPath,
		targetExpr:   targetExpr,
		IsVia:        m.IsVia,
		ViaSelf:      viaSelf,
		Receiver:     receiver,
		ReceiverPath: receiverPath,
		receiverExpr: m.Receiver,
		Scope:        scope,
	}
}

// lowerAssignment lowers an assignment. A chained target writes a feature of
// the object its chain reaches, so the whole walk is carried rather than
// truncated to the last segment; a namespace-qualified target names a feature
// of the object performing the body: `Scope::azimuth` writes feature azimuth on it.
func lowerAssignment(m *ast.AssignmentActionNode, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Statement {
	write := assignmentWrite(m, scope)
	bodyScope := childScope(scope, m)
	var steps []Statement
	var members []ast.Node
	for _, member := range m.Members {
		actual := unwrapMembership(member)
		if u, ok := actual.(*ast.Usage); ok && (u.Direction != ast.DirNone || u.IsResult) {
			// A parameter of the assignment is a feature its steps may read, not a step or a result.
			if name, _ := ast.EffectiveName(u); name != "" {
				declare := Declare{Name: name, value: u.Value, Binding: valueIsBinding(u.Value, u.ValueIsInitial, u.ValueIsDefault), node: u, Scope: bodyScope, Symbol: bodyScope.MemberDeclaring(u)}
				steps = append(steps, withExprs(declare, exprs))
			}
			continue
		}
		if actual != nil && !isAnnotation(actual) && !statesNoStep(actual) {
			members = append(members, member)
		}
	}
	if len(members) == 0 {
		return write
	}
	// The members a body declares are the assignment's own steps: they are performed, then the write is made.
	steps = append(steps, lowerBlock(m, members, bodyScope, resolver, exprs, ancestors), withExprs(write, exprs))
	return Block{Node: m, Scope: scope, Statements: steps, Order: sequencedOrder(scope, steps)}
}

// assignmentWrite is the write an assignment states, apart from what its body declares.
func assignmentWrite(m *ast.AssignmentActionNode, scope *symbols.Scope) Statement {
	if chain, feature, ok := assignTarget(m.Target); ok {
		return Assign{Target: feature, Chain: chain, value: m.Value, Node: m, Scope: scope}
	}
	if qname := ast.AsQualifiedName(m.Target); qname != nil && len(qname.Parts) > 1 {
		if feature, owner, sym, ok := qualifiedEndFeature(m.Target, scope); ok {
			return Assign{Target: feature, Qualified: true, Owner: owner, Feature: sym, value: m.Value, Node: m, Scope: scope}
		}
		return Unsupported{
			Description: "assignment to a qualified target",
			node:        m,
			Scope:       scope,
		}
	}
	name := ast.SimpleName(m.Target)
	if name == "" {
		return Unsupported{
			Description: "assignment to a target naming no feature",
			node:        m,
			Scope:       scope,
		}
	}
	return Assign{
		Target: name,
		value:  m.Value,
		Node:   m,
		Scope:  scope,
	}
}

// lowerUsageStatement lowers a usage in statement position. The
// ActionBodyParameter a loop or branch body is written as is the block itself,
// so its members are the statements: a name it declares only scopes them
// (`loop action charging { … } until charging.done`). An action usage naming
// the action it performs is a performed action, which the host executes or
// rejects as its own purity demands.
func lowerUsageStatement(m *ast.Usage, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Statement {
	if m.IsTerminate {
		return terminateUsageEffect(m, scope)
	}
	if stmt, ok := usageStatement(m, scope); ok {
		return stmt
	}
	if m.Kind.IsAction() && m.IsBodyParameter {
		return lowerBlock(m, m.Members, childScope(scope, m), resolver, exprs, ancestors)
	}
	if m.Kind.IsAction() && performsAction(m) {
		return performEffect(m, scope)
	}
	return Unsupported{Description: usageDescription(m), node: m, Scope: scope}
}

// terminateUsageEffect is the effect a terminate action usage declared in scope
// performs: ending the occurrence it names, or else the performance its node is
// a step of.
func terminateUsageEffect(m *ast.Usage, scope *symbols.Scope) Effect {
	if ts := TerminatedOccurrence(m); ts != nil {
		target, terminated, terminates := terminateTarget(ts, scope)
		return Effect{Kind: EffectTerminate, Node: m, Scope: scope, Terminates: terminates, Terminated: terminated, target: target, targetExpr: ts.Target}
	}
	return Effect{Kind: EffectTerminate, Node: m, Scope: scope, Terminates: TerminateEnclosing}
}

// TerminatedOccurrence returns the occurrence a terminate action usage names
// (`action stop terminate process;`), nil when it terminates its own container.
func TerminatedOccurrence(m *ast.Usage) *ast.TerminateStatement {
	if m == nil || !m.IsTerminate {
		return nil
	}
	return m.Terminates
}

// SendPayload returns the message a send with no argument carries: the value
// its body binds the payload parameter to (`send { in :>> payload = s; }`).
func SendPayload(m *ast.SendStatement) ast.Node {
	if payload := SendPayloadParameter(m); payload != nil {
		return payload.Value
	}
	return nil
}

// SendPayloadParameter returns the body feature redefining SendAction::payload:
// by name in a `:>>` clause, else by position as the first parameter of an argument-less send.
func SendPayloadParameter(m *ast.SendStatement) *ast.Usage {
	var byPosition *ast.Usage
	positional := m.Message == nil && m.Target == nil
	for _, member := range m.Members {
		u, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || u.Direction == ast.DirNone || u.IsResult {
			continue
		}
		redefined := redefinedNames(u)
		for _, target := range redefined {
			if target == "payload" {
				return u
			}
		}
		if positional && len(redefined) == 0 && u.Direction == ast.DirIn {
			byPosition = u
		}
		positional = false
	}
	return byPosition
}

// redefinedNames returns the last segment of every feature a usage redefines.
func redefinedNames(u *ast.Usage) []string {
	var out []string
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != ast.RelRedefines {
			continue
		}
		if name, _ := ast.TargetName(rel.Target); name != "" {
			out = append(out, name)
		}
	}
	return out
}

// lowerBlock lowers the body of a loop or of one branch of a conditional. owner
// is the node the block belongs to, which is the element that owns the block's
// body-local namespace, and scope is the namespace it owns.
func lowerBlock(owner ast.Node, members []ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable, ancestors []ast.Node) Block {
	if statesOwnFlow(members) {
		return lowerStatedBlock(owner, members, scope, resolver, exprs, ancestors)
	}
	if blockNeedsFlow(members) {
		graph := lowerBlockFlow(members, scope, false, resolver, exprs, ancestors)
		return Block{Node: owner, Scope: scope, Graph: graph, Stated: flowStated(graph)}
	}
	block := Block{Node: owner, Scope: scope}
	for _, member := range members {
		actual := unwrapMembership(member)
		if actual == nil || isAnnotation(actual) || statesNoStep(actual) {
			continue
		}
		block.Statements = append(block.Statements, lowerStatement(actual, scope, resolver, exprs, ancestors))
	}
	return block
}

// isAnnotation reports whether a body member annotates the body rather than
// stating a step of it.
func isAnnotation(n ast.Node) bool {
	switch n.(type) {
	case *ast.Comment, *ast.Documentation, *ast.TextualRepresentation, *ast.PrefixMetadata:
		return true
	}
	if usage, ok := n.(*ast.Usage); ok && usage.Kind == ast.UsageMetadata {
		return true
	}
	return false
}

// lowerAttributes returns every attribute declared among a behavior's members,
// in order. An unvalued attribute is still owned by the behavior even though it
// supplies no initial value. A redefinition names the attribute it overrides
// (`attribute :>> x = 5;`), so the effective name is the one bound.
func lowerAttributes(members []ast.Node, scope *symbols.Scope) []Attribute {
	var attrs []Attribute
	for _, member := range members {
		usage, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || usage.Kind != ast.UsageAttribute {
			continue
		}
		name, _ := ast.EffectiveName(usage)
		if name == "" {
			continue
		}
		attrs = append(attrs, Attribute{Name: name, Direction: DirectionOf(usage.Direction), IsResult: usage.IsResult, Type: TypeText(usage), value: usage.Value, Binding: valueIsBinding(usage.Value, usage.ValueIsInitial, usage.ValueIsDefault), Node: usage, Symbol: scope.MemberDeclaring(usage)})
	}
	return attrs
}

// usageDescription names a usage declared where a statement was expected, for
// the error the executor reports when it reaches it.
func usageDescription(u *ast.Usage) string {
	kind := u.Kind.String()
	if name := getNodeName(u); name != "" {
		return fmt.Sprintf("%s usage %q", kind, name)
	}
	return fmt.Sprintf("anonymous %s usage", kind)
}

// acceptPort returns the port an accept action routes through
// (`action r accept msg : T via p`), which the parser records as a reference
// relationship on the accept action, or "" when it named none. The port is the
// whole path it was written as, so a nested one is the port it names; self
// reports that it was written from `this`.
func acceptPort(node *ast.Usage) (port string, self bool) {
	for _, rel := range node.Relationships {
		if rel == nil || rel.Kind != ast.RelVia {
			continue
		}
		if name, self := ViaPortPath(rel.Target); name != "" {
			return name, self
		}
	}
	return "", false
}

// subsettingTarget is the feature a usage subsets (`:> e`, `:>> a.e`) as the
// path written, or "" for none.
func subsettingTarget(usage *ast.Usage) ast.Node {
	for _, rel := range usage.Relationships {
		if rel == nil {
			continue
		}
		switch rel.Kind {
		case ast.RelSubsets, ast.RelRedefines, ast.RelSpecializes, ast.RelReferences:
		default:
			continue
		}
		if FeaturePath(rel.Target) != "" {
			return rel.Target
		}
	}
	return nil
}

// typingTarget returns the name a usage was typed with (`: T`) as written,
// or nil when it was declared without a type.
func typingTarget(usage *ast.Usage) *ast.QualifiedName {
	for _, rel := range usage.Relationships {
		if rel == nil || rel.Kind != ast.RelTyping {
			continue
		}
		if qn := ast.AsQualifiedName(rel.Target); qn != nil && len(qn.Parts) > 0 {
			return qn
		}
	}
	return nil
}

// unwrapMembership extracts the actual member from a Membership wrapper.
// annotationsOnly reports whether a body declares nothing but annotations —
// metadata, comments, documentation — and so nothing the flow depends on.
func annotationsOnly(members []ast.Node) bool {
	for _, member := range members {
		switch n := unwrapMembership(member).(type) {
		case *ast.PrefixMetadata, *ast.Comment, *ast.Documentation:
		case *ast.Usage:
			if n.Kind != ast.UsageMetadata {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func unwrapMembership(node ast.Node) ast.Node {
	if membership, ok := node.(*ast.Membership); ok {
		return membership.Member
	}
	return node
}

// findNodeByName looks up a node by its qualified name.
// edgeEndName renders the name an edge end names, for a message about a node
// the body does not declare.
func edgeEndName(qname *ast.QualifiedName) string {
	if qname == nil || len(qname.Parts) == 0 {
		return "an unnamed node"
	}
	var parts []string
	for _, part := range qname.Parts {
		parts = append(parts, part.Text)
	}
	return strconv.Quote(strings.Join(parts, "::"))
}

// edgeEnd names one end of an edge for a message about a node the body does not
// declare: the name the end references, or the kind of the member the notation
// bound to it by position, which has no name to report.
func edgeEnd(qname *ast.QualifiedName, member ast.Node) string {
	if member != nil {
		return "written as " + statementKeyword(member)
	}
	return edgeEndName(qname)
}

// resolveEnd resolves one end of an edge: the node the end names, or the member
// the notation bound to that end by position (SuccessionEdge.SourceMember), which
// is how an action node member with no name of its own is sequenced.
func resolveEnd(nodes []ast.Node, qname *ast.QualifiedName, member ast.Node) ast.Node {
	if member != nil {
		for _, node := range nodes {
			if node == member {
				return node
			}
		}
		return nil
	}
	return findNodeByName(nodes, qname)
}

// resolveActionEndpointForEdge resolves an edge end, which the notation may have
// bound to a member by position rather than named.
func resolveActionEndpointForEdge(graph *flowDraft, ref, member ast.Node, source bool) ast.Node {
	if member != nil {
		return resolveEnd(graph.Nodes, nil, member)
	}
	return resolveActionEndpoint(graph, ref, source)
}

// resolveActionEndpoint resolves an action edge end, or the implied start/done
// node it names when the body declares no such node.
func resolveActionEndpoint(graph *flowDraft, ref ast.Node, source bool) ast.Node {
	node := findNodeByReference(graph.Nodes, ref)
	if node != nil {
		return node
	}
	name := ast.SimpleName(ref)
	if !isChainEnd(ref) && impliedMarker(name, source, graph.Initial == nil) {
		if source {
			return ensureImpliedStart(graph, ref)
		}
		return ensureImpliedDone(graph, ref)
	}
	if node = ensureInheritedActionNode(graph, ref); node != nil {
		return node
	}
	return nil
}

func ensureImpliedStart(graph *flowDraft, ref ast.Node) ast.Node {
	if graph.Initial != nil {
		return graph.Initial
	}
	first := &ast.QualifiedName{}
	first.NodeSpan = ref.Span()
	first.SetSingleton(ast.NameSegment{Text: "start", Span: ref.Span()})
	initial := &ast.InitialNode{NodeBase: ast.NodeBase{NodeSpan: ref.Span()}, First: first}
	graph.Initial = initial
	graph.Nodes = append(graph.Nodes, initial)
	return initial
}

func ensureImpliedDone(graph *flowDraft, ref ast.Node) ast.Node {
	for _, final := range graph.Finals {
		if getNodeName(final) == "done" {
			return final
		}
	}
	final := &ast.FinalNode{NodeBase: ast.NodeBase{NodeSpan: ref.Span()}}
	graph.Finals = append(graph.Finals, final)
	graph.Nodes = append(graph.Nodes, final)
	return final
}

// findNodeByReference resolves a plain name or a chain to its graph-node root.
// A chain attaches to the node whose body contains that feature.
func findNodeByReference(nodes []ast.Node, ref ast.Node) ast.Node {
	if qname := ast.AsQualifiedName(ref); qname != nil {
		return findNodeByName(nodes, chainRoot(qname))
	}
	chain, ok := ref.(*ast.FeatureChainExpr)
	if !ok {
		return nil
	}
	for {
		operand := chain.Operand
		if nested, ok := operand.(*ast.FeatureChainExpr); ok {
			chain = nested
			continue
		}
		return findNodeByName(nodes, ast.AsQualifiedName(operand))
	}
}

// successionEndText formats an endpoint for an action-succession diagnostic.
func successionEndText(ref ast.Node) string {
	if text := FeaturePath(ref); text != "" {
		return strconv.Quote(text)
	}
	return "an unnamed node"
}

// sequencedMembers collects the members of a body that an edge binds to one of
// its ends by position, the members a `then` sequences without a name.
func sequencedMembers(members []ast.Node) map[ast.Node]bool {
	sequenced := make(map[ast.Node]bool)
	mark := func(ends ...ast.Node) {
		for _, end := range ends {
			if end != nil {
				sequenced[end] = true
			}
		}
	}
	for _, member := range members {
		switch n := unwrapMembership(member).(type) {
		case *ast.SuccessionEdge:
			mark(n.SourceMember, n.TargetMember)
		case *ast.ControlFlowEdge:
			mark(n.SourceMember, n.TargetMember)
		}
	}
	return sequenced
}

// declaresAssertion reports whether any of members is an `assert constraint`.
func declaresAssertion(members []ast.Node) bool {
	for _, member := range members {
		if u, ok := unwrapMembership(member).(*ast.Usage); ok && resolve.IsAssertion(u) {
			return true
		}
	}
	return false
}

// orderedAssertions collects the `assert constraint` members of a body that one
// of its successions names or binds by position, each a step of the flow.
func orderedAssertions(members []ast.Node) map[*ast.Usage]bool {
	if !declaresAssertion(members) {
		return nil
	}
	named := make(map[string]bool)
	name := func(ends ...*ast.QualifiedName) {
		for _, end := range ends {
			if end != nil && len(end.Parts) == 1 {
				named[end.Parts[0].Text] = true
			}
		}
	}
	for _, member := range members {
		switch n := unwrapMembership(member).(type) {
		case *ast.InitialNode:
			name(n.First, n.Successor)
		case *ast.SuccessionEdge:
			name(n.Source, n.Target)
		case *ast.ControlFlowEdge:
			name(n.Source, n.Target)
		case *ast.Usage:
			if n.Kind == ast.UsageSuccession {
				for _, end := range n.ConnectorEnds {
					if ref := connectorEndReference(end); ref != nil && ast.SimpleName(ref) != "" {
						named[ast.SimpleName(ref)] = true
					}
				}
			}
		}
	}
	sequenced := sequencedMembers(members)
	ordered := make(map[*ast.Usage]bool)
	for _, member := range members {
		u, ok := unwrapMembership(member).(*ast.Usage)
		if !ok || !resolve.IsAssertion(u) {
			continue
		}
		if sequenced[u] || named[getNodeName(u)] || named[u.Ident.ShortName] {
			ordered[u] = true
		}
	}
	return ordered
}

func findNodeByName(nodes []ast.Node, qname *ast.QualifiedName) ast.Node {
	if qname == nil || len(qname.Parts) == 0 {
		return nil
	}

	targetName := qname.Parts[len(qname.Parts)-1].Text
	for _, node := range nodes {
		if nodeAnswersTo(node, targetName) {
			return node
		}
	}
	return nil
}

// nodeAnswersTo reports whether name is one of the keys a node is declared
// under: its effective name or, for a usage, its declared short name. A short
// name is a name of its own, so `action <s> :>> takePhoto;` is reachable as
// both `s` and `takePhoto`.
func nodeAnswersTo(node ast.Node, name string) bool {
	if own, named := nodeName(node); named && own == name {
		return true
	}
	u, ok := node.(*ast.Usage)
	return ok && u.Ident.HasShortName() && u.Ident.ShortName == name
}

// nodeHasName reports whether a node has a name to answer to, the empty
// unrestricted name included (KerML §8.2.2.3).
func nodeHasName(node ast.Node) bool {
	_, named := nodeName(node)
	return named
}

// getNodeName extracts the name from a node.
func getNodeName(node ast.Node) string {
	name, _ := nodeName(node)
	return name
}

// nodeName is a node's name and whether it has one, read in one pass: finding a
// succession's end asks both of every node of the graph.
func nodeName(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case *ast.InitialNode:
		name := n.Name()
		return name, name != ""
	case *ast.FinalNode:
		// The node declares no name of its own: a succession reaches it by the
		// name of the library feature it is, `done`.
		return "done", true
	case *ast.ForkNode:
		return n.Name, n.Name != "" || n.NameSpan.Len > 0
	case *ast.JoinNode:
		return n.Name, n.Name != "" || n.NameSpan.Len > 0
	case *ast.MergeNode:
		return n.Name, n.Name != "" || n.NameSpan.Len > 0
	case *ast.DecisionNode:
		return n.Name, n.Name != "" || n.NameSpan.Len > 0
	case *ast.ActionExecutionNode:
		return n.Name, n.Name != ""
	case *ast.Usage:
		// An unnamed usage is named after the feature it references or redefines
		// (`perform increment;` is a node named increment).
		name, span := ast.EffectiveName(n)
		return name, name != "" || span.Len > 0
	}
	return "", false
}

// lowerFlow lowers a flow declared among an action's members
// (`flow generateToAmplify from generateTorque.engineTorque to
// amplifyTorque.engineTorque;`) to the data flow the executor applies when a
// token leaves the source node: the value at the source's pin becomes the value
// at the target's pin. The flow's own name is carried so a diagnostic and the
// REPL can name it.
//
// Both ends must name action nodes of this graph, since a data flow moves a
// value from one node's output to another's input; an end naming anything else
// is reported rather than dropped.
func lowerFlow(graph *flowDraft, scope *symbols.Scope, nodes nodeLookup, flow *ast.Usage) (ast.Node, ObjectFlow, error) {
	name, _ := ast.EffectiveName(flow)
	// An indexed end selects one element of a feature of the flow's owner; a
	// flow between the pins of action nodes moves whole pin values.
	for _, end := range []ast.Node{flow.FlowEnds.From, flow.FlowEnds.To} {
		if _, index := ast.EndSelection(end); index != nil {
			return nil, ObjectFlow{}, fmt.Errorf(
				"flow %s: end %s selects one element of a pin, which a flow between action nodes does not address; flow the whole pin",
				orAnonymous(name), flowEndText(end),
			)
		}
	}
	sourceNode, sourcePin := flowEnd(nodes, flow.FlowEnds.From)
	targetNode, targetPin := flowEnd(nodes, flow.FlowEnds.To)

	if sourceNode == nil {
		return nil, ObjectFlow{}, fmt.Errorf(
			"flow %s: source %s does not name an action node of this action",
			orAnonymous(name), flowEndText(flow.FlowEnds.From),
		)
	}
	if targetNode == nil {
		return nil, ObjectFlow{}, fmt.Errorf(
			"flow %s: target %s does not name an action node of this action",
			orAnonymous(name), flowEndText(flow.FlowEnds.To),
		)
	}
	for _, end := range []ast.Node{flow.FlowEnds.From, flow.FlowEnds.To} {
		if err := flowEndReaches(end); err != nil {
			return nil, ObjectFlow{}, fmt.Errorf("flow %s: %w", orAnonymous(name), err)
		}
	}

	// `flow of engineTorque from a to b` names the feature that flows rather
	// than a pin of each end, so it names the pin at both ends.
	payload := payloadNames(graph, scope, flow)
	sourcePin = pinNamed(graph, scope, sourceNode, sourcePin, payload)
	targetPin = pinNamed(graph, scope, targetNode, targetPin, payload)

	// A flow carries the value of a feature, so an end naming a node alone with
	// no payload to name its pin identifies nothing to move.
	if sourcePin == "" || targetPin == "" {
		return nil, ObjectFlow{}, fmt.Errorf(
			"flow %s: names no feature to carry; write `flow of <payload> from %s to %s` or name a pin at each end",
			orAnonymous(name), flowEndText(flow.FlowEnds.From), flowEndText(flow.FlowEnds.To),
		)
	}

	kind := FlowStreaming
	if flow.IsSuccessionFlow() {
		kind = FlowSuccession
	}
	return sourceNode, ObjectFlow{
		Name:      name,
		SourcePin: sourcePin,
		TargetPin: targetPin,
		target:    targetNode,
		Kind:      kind,
		decl:      flow,
	}, nil
}

// payloadNames are the names a flow's payload names a pin by, the primary one first: the one it
// declares, else those of the feature it redefines (`flow of :>> torque from a to b`).
func payloadNames(graph *flowDraft, scope *symbols.Scope, flow *ast.Usage) []string {
	if name := ast.SimpleName(flow.FlowEnds.Payload); name != "" {
		return []string{name}
	}
	decl := flow.FlowEnds.PayloadDecl
	name, _ := ast.EffectiveName(decl)
	if name == "" {
		return nil
	}
	rel := ast.NamingFeature(decl)
	if rel == nil || decl.Ident.Declared() || graph == nil || graph.resolver == nil || scope == nil {
		return []string{name}
	}
	// The redefined feature may be written by its short name; a pin goes by the primary one.
	if own := scope.ChildFor(flow); own != nil {
		scope = own
	}
	if target, ok := graph.resolver.RedefinitionTarget(scope, decl, rel.Target); ok {
		if primary, named := graph.Semantics().EffectiveNamed(target); named && primary != name {
			return []string{primary, name}
		}
	}
	return []string{name}
}

// pinNamed is the name the pin of node goes by: the one written at the end, else the payload's,
// read as the primary name of the feature of node answering to it, which a short name does too.
func pinNamed(graph *flowDraft, scope *symbols.Scope, node ast.Node, written string, payload []string) string {
	names := payload
	if written != "" {
		names = []string{written}
	}
	if len(names) == 0 {
		return ""
	}
	for _, name := range names {
		if primary, ok := featureAnsweringTo(graph.ActionGraph, scope, node, name); ok {
			return primary
		}
	}
	return names[0]
}

// featureAnsweringTo is the primary name of the feature of node, inherited ones included where
// the graph has a resolver, that name or short name names.
func featureAnsweringTo(graph *ActionGraph, scope *symbols.Scope, node ast.Node, name string) (string, bool) {
	for _, member := range bodyMembers(node) {
		if nodeAnswersTo(member, name) {
			return nodeName(member)
		}
	}
	if graph == nil || graph.resolver == nil || scope == nil {
		return "", false
	}
	body := scope.ChildFor(node)
	if body == nil || body.Owner() == nil {
		return "", false
	}
	sem := graph.Semantics()
	if member, ok := sem.LookupMember(body.Owner(), name); ok {
		return sem.EffectiveNamed(member)
	}
	return "", false
}

// succeedFlow adds the succession a `succession flow` also states: the target
// starts once the source completes and the value has moved.
func succeedFlow(graph *flowDraft, source ast.Node, flow ObjectFlow) {
	if flow.Kind != FlowSuccession {
		return
	}
	graph.Edges[source] = append(graph.Edges[source], ActionEdge{source: source, target: flow.target, decl: flow.decl, Carries: true})
}

// flowEnd resolves one end of a flow to the node it belongs to and the pin it
// names. A chain (`generateTorque.engineTorque`) names a node and its pin; a
// bare name (`generateTorque`) names the node alone, and the pin is whatever
// the flow's payload names.
func flowEnd(nodes nodeLookup, end ast.Node) (ast.Node, string) {
	segments := endSegments(end)
	if len(segments) == 0 {
		return nil, ""
	}
	node := nodes(segments[0])
	if len(segments) == 1 {
		return node, ""
	}
	return node, segments[1]
}

// flowEndReaches reports a flow end reaching into a node's own flow (`leg.inner.v`):
// a flow joins pins of nodes of the one flow it is declared in.
func flowEndReaches(end ast.Node) error {
	if len(endSegments(end)) > 2 {
		return fmt.Errorf("end %s reaches into a node's own flow; a flow joins pins of the nodes of one flow, so declare it in that node or bind the pin instead",
			flowEndText(end))
	}
	return nil
}

// orAnonymous names a declaration that may have been written without a name.
func orAnonymous(name string) string {
	if name == "" {
		return "(anonymous)"
	}
	return name
}

// flowEndText renders one end of a flow for a diagnostic: the chain `a.out` for
// a feature chain, the qualified name for a reference, and a placeholder for an
// end the notation left out, so the message never reads as an empty position.
func flowEndText(end ast.Node) string {
	switch e := end.(type) {
	case *ast.QualifiedName:
		return edgeEndName(e)
	case *ast.FeatureChainExpr:
		base := strings.Trim(flowEndText(e.Operand), `"`)
		return strconv.Quote(base + "." + ast.SimpleName(e.Member))
	case *ast.FeatureReference:
		return edgeEndName(e.Name)
	case *ast.IndexExpr:
		return strconv.Quote(strings.Trim(flowEndText(e.Operand), `"`) + "#(…)")
	}
	return "(nothing)"
}

// statementKeyword names a body statement for a diagnostic.
func statementKeyword(node ast.Node) string {
	switch n := node.(type) {
	case *ast.WhileLoopActionNode:
		return "a '" + n.Kind.String() + "' loop"
	case *ast.IfActionNode:
		return "an 'if' conditional"
	case *ast.AssignmentActionNode:
		return "an assignment"
	case *ast.SendStatement:
		return "a 'send'"
	case *ast.TerminateStatement:
		return "a 'terminate'"
	case *ast.PerformActionNode:
		return "a 'perform'"
	case *ast.Usage:
		// A member bound to an edge by position may be a declaration rather than a
		// statement (`then part { … }`), named by its kind.
		return usageDescription(n)
	default:
		return "a member the body declares"
	}
}
