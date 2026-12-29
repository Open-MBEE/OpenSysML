package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// StateBehavior is one behavior a state machine performs: an entry, do or exit
// behavior of a state, or one effect of a transition. Every form it may be
// written in — an inline action body, an assignment, a send, a performed action
// — is lowered into the statements the runtime executes.
type StateBehavior struct {
	// ID names the behavior among those of the machine it was lowered for, 0 outside one.
	ID program.BehaviorID
	// Node is the behavior's declaration, unwrapped of the membership the parser
	// puts it in, and is what a diagnostic about it names.
	Node ast.Node
	// Name is the name the behavior was declared with, "" for an anonymous one.
	Name string
	// Written names a usage as a diagnostic does: its name, else the whole path it
	// references (`a.b`), "<anonymous>" for neither; "" for a behavior that is no usage.
	Written string
	// Body are the behavior's statements in declaration order. An inline action
	// body is one block, since it is a namespace of its own; every other form
	// lowers to the one statement it states.
	Body []Statement
	// nodes are the action nodes the blocks of Body declare, in declaration order,
	// each of which performs as a subperformance of the behavior's.
	nodes []ast.Node
	// multiplicities are the declared action-node multiplicities in Body.
	multiplicities map[ast.Node]*ast.Multiplicity
	// multiplicity is a declaration on the entry, do or exit behavior itself.
	multiplicity *ast.Multiplicity
	// Scope is the scope the behavior was declared in, which its own statements
	// and the action name it performs resolve in.
	Scope *symbols.Scope
	// owner is the state whose attributes the behavior reads and writes: the
	// state it belongs to, or the source of the transition it is an effect of.
	owner *ast.StateNode
	// OwnerID is owner by id in the machine the behavior was lowered for, 0 for none.
	OwnerID program.StateID
	// block is the transition whose body the behavior is one step of, nil for a performance
	// of its own. The steps of that body share it: a `terminate` in one ends them all.
	block ast.Node
	// StepOf names that body in the sealed machine by the ID of its first step, the
	// behavior's own where it is the first; 0 for a performance of its own.
	StepOf program.BehaviorID
	// Ordered marks a Body whose statements run in the order written where a
	// schedule would otherwise pick it: a terminate node's body, then its terminate.
	Ordered bool
}

// StateBehaviors are the lowered entry, do and exit behaviors of one state, each
// in declaration order.
type StateBehaviors struct {
	Entry []StateBehavior
	Do    []StateBehavior
	Exit  []StateBehavior
}

// LowerBehaviors lowers the actions of an entry, do or exit member, or the
// effects of a transition, in the scope they were declared in; block is the
// transition whose body they are the steps of, nil for any other. resolver is
// the name-resolution tier's, by which a body's Probability metadata is read
// (ToActionGraphWith).
func LowerBehaviors(actions []ast.Node, block ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable) []StateBehavior {
	if len(actions) == 0 {
		return nil
	}
	behaviors := make([]StateBehavior, 0, len(actions))
	for _, action := range actions {
		if actual := unwrapMembership(action); actual != nil {
			behaviors = append(behaviors, lowerStateBehavior(actual, block, scope, resolver, exprs))
		}
	}
	return behaviors
}

// writtenName is deliberately not ast.EffectiveName: a diagnostic names the whole
// path written, `a.b`, where the effective name is just the feature named, `b`.
func writtenName(u *ast.Usage) string {
	if u.Ident.Name != "" {
		return u.Ident.Name
	}
	for _, rel := range u.Relationships {
		if rel.Kind != ast.RelReferences && rel.Kind != ast.RelTyping {
			continue
		}
		switch target := rel.Target.(type) {
		case *ast.QualifiedName:
			return target.Text()
		case *ast.FeatureChainExpr:
			return "feature chain " + target.Member.Text()
		}
	}
	return "<anonymous>"
}

// Step is a flow of the behavior as one step and the step's id in it, for asking the
// step questions (DeclaredStep); no flow for a behavior that is no usage.
func (b StateBehavior) Step() (*ActionGraph, program.NodeID) {
	usage, _ := b.Node.(*ast.Usage)
	return DeclaredStep(usage, b.Scope)
}

// ownFlow is the flow the behavior's body states with its successions, which its
// performance runs as its own; nil for a body stating none.
func (b StateBehavior) ownFlow() *ActionGraph {
	if len(b.Body) == 1 {
		if block, ok := b.Body[0].(Block); ok && block.Stated && block.Own {
			return block.Graph
		}
	}
	return nil
}

// bodyOrder is the order of stmts, statements of the behavior's body or of a block
// within it: that of the behavior's node in its own flow, where its body states one.
func (b StateBehavior) bodyOrder(g *StateGraph, stmts []Statement) *StatementOrder {
	flow := b.ownFlow()
	if flow != nil {
		id, _ := flow.NodeIDOf(b.Node)
		if order := flow.StatementOrderOf(id); order != nil {
			return order
		}
	} else if b.Scope != nil {
		flow = &ActionGraph{Scope: b.Scope}
		if g != nil {
			flow.resolver = g.resolver
			flow.isolatedOf = &g.isolated
		}
	}
	return keptBodyStatementOrder(flow, b.Node, stmts)
}

// lowerStateBehavior lowers one behavior into the statements it states: the
// statements of an inline action body, or the one statement every other form is.
func lowerStateBehavior(action, block ast.Node, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable) StateBehavior {
	behavior := StateBehavior{Node: action, Scope: scope, block: block}
	switch node := action.(type) {
	case *ast.Usage:
		behavior.Name, _ = ast.EffectiveName(node)
		behavior.Written = writtenName(node)
		switch {
		case node.Kind == ast.UsageAction && acceptsMessage(node):
			// `entry accept a : Sig via p;` parks until the occurrence arrives, as the
			// accept node of an action body does (SysML.xtext StateAcceptActionUsage).
			behavior.Body = []Statement{Block{
				Node:   node,
				Scope:  childScope(scope, node),
				Graph:  ToActionNodeFlow(node, scope, resolver),
				Own:    true,
				Stated: true,
			}}
		case node.Kind == ast.UsageAction && node.HasBody && performsAction(node) && declaresOnlyFeatures(node.Members):
			// The body binds the pins of the action performed: the usage is the one
			// node of the behavior's flow, performed as a node of an action body is.
			behavior.Body = []Statement{Block{
				Node:  node,
				Scope: scope,
				Graph: ToActionNodeFlow(node, scope, resolver),
				Own:   true,
			}}
		case node.Kind == ast.UsageAction && node.HasBody && performsAction(node):
			bodyScope := childScope(scope, node)
			behavior.Body = []Statement{Block{
				Node:   node,
				Scope:  bodyScope,
				Graph:  ToActionNodeFlow(node, scope, resolver),
				Own:    true,
				Stated: true,
			}}
		case node.Kind == ast.UsageAction && node.HasBody:
			// The body is a namespace of its own, so its locals are declared in the
			// block's frame rather than in the state machine's data.
			behavior.Body = []Statement{lowerBehaviorBody(node, childScope(scope, node), resolver, exprs)}
		case node.Kind == ast.UsageAction && !performsAction(node):
			// `do action log;` names an action of no content, which executes as nothing.
			behavior.Body = []Statement{}
		default:
			behavior.Body = []Statement{withExprs(performEffect(node, scope), exprs)}
		}
	case *ast.ActionExecutionNode:
		behavior.Name = node.Name
		behavior.Body = lowerActionExecution(node, scope)
		for i, stmt := range behavior.Body {
			behavior.Body[i] = withExprs(stmt, exprs)
		}
	default:
		behavior.Body = []Statement{lowerStatement(action, scope, resolver, exprs, nil)}
	}
	behavior.nodes = blockNodesOf(behavior.Body, nil)
	behavior.multiplicities = make(map[ast.Node]*ast.Multiplicity)
	for _, graph := range BlockFlows(behavior.Body) {
		graph.statedMultiplicities(behavior.multiplicities)
	}
	if usage, ok := action.(*ast.Usage); ok {
		behavior.multiplicity = usage.Multiplicity
	}
	return behavior
}

// lowerBehaviorBody lowers an inline action body of a behavior. A body stating
// successions or control nodes is the token flow a standalone action's body is
// (ToActionGraph), starting at its one unpreceded node where no `first` says;
// one stating none runs its statements in declaration order.
func lowerBehaviorBody(node *ast.Usage, scope *symbols.Scope, resolver *resolve.Resolver, exprs *ExprTable) Statement {
	if !statesOwnFlow(node.Members) {
		return lowerBlock(node, node.Members, scope, resolver, exprs, nil)
	}
	graph, err := ToActionGraphWith(node, scope, resolver)
	if err != nil {
		return Unsupported{
			Description: "the flow the body states: " + err.Error(),
			node:        node,
			Scope:       scope,
		}
	}
	StartFlow(graph)
	return Block{Node: node, Scope: scope, Graph: graph, Own: true, Stated: true}
}

// lowerActionExecution lowers the step form of a behavior: an expression whose
// value the step names, or a reference to the action it performs.
func lowerActionExecution(node *ast.ActionExecutionNode, scope *symbols.Scope) []Statement {
	switch {
	case node.Expression != nil:
		return []Statement{Declare{Name: node.Name, value: node.Expression, BodyData: true, node: node, Scope: scope, Symbol: scope.MemberDeclaring(node)}}
	case node.ActionRef != nil:
		return []Statement{Effect{Kind: EffectPerform, Node: node, Scope: scope}}
	default:
		// A step stating neither states no behavior, which executes as nothing.
		return []Statement{}
	}
}

// declaresOnlyFeatures reports whether a body declares parameters and attributes
// alone (`inout n = ticks;`), stating no step of its own.
func declaresOnlyFeatures(members []ast.Node) bool {
	for _, member := range members {
		actual := unwrapMembership(member)
		if actual == nil || statesNoStep(actual) || isAnnotation(actual) {
			continue
		}
		if usage, ok := actual.(*ast.Usage); ok && usage.Kind == ast.UsageAttribute && usage.Direction == ast.DirNone {
			if redefinitions, _ := ast.SplitRedefinitions(usage.Relationships); len(redefinitions) > 0 {
				return false
			}
		}
		if m, ok := actual.(*ast.Usage); !ok || !DeclaresNodeFeature(m) {
			return false
		}
	}
	return true
}

// performsAction reports whether a nested action usage names the action it
// performs — by typing, by reference subsetting (a name or a `part.action`
// chain) or by an invocation — rather than stating its own body.
func performsAction(usage *ast.Usage) bool {
	if usage.PerformedInvocation() != nil {
		return true
	}
	for _, rel := range usage.Relationships {
		switch rel.Target.(type) {
		case *ast.QualifiedName:
			if rel.Kind == ast.RelTyping || rel.Kind.ReferenceSubsets() {
				return true
			}
		case *ast.FeatureChainExpr:
			if rel.Kind.ReferenceSubsets() {
				return true
			}
		}
	}
	return false
}

// terminateBehavior is the performance a transition ending at a terminate action
// usage naming an occurrence (`action halt terminate worker;`) makes of it: what
// its body states, as a behavior's inline body runs, then the terminate ending
// what the usage names, with the attributes of owner, the composite state
// declaring the usage, nil for the machine.
func terminateBehavior(usage *ast.Usage, scope *symbols.Scope, owner *ast.StateNode, resolver *resolve.Resolver, exprs *ExprTable) StateBehavior {
	name, _ := ast.EffectiveName(usage)
	var body []Statement
	if usage.HasBody {
		body = append(body, lowerBehaviorBody(usage, childScope(scope, usage), resolver, exprs))
	}
	behavior := StateBehavior{
		Node:           usage,
		Name:           name,
		Body:           append(body, withExprs(terminateUsageEffect(usage, scope), exprs)),
		multiplicities: make(map[ast.Node]*ast.Multiplicity),
		multiplicity:   usage.Multiplicity,
		Scope:          scope,
		owner:          owner,
		Ordered:        true,
	}
	behavior.nodes = blockNodesOf(behavior.Body, nil)
	for _, graph := range BlockFlows(behavior.Body) {
		graph.statedMultiplicities(behavior.multiplicities)
	}
	return behavior
}
