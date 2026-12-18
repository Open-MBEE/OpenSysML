package lower

import (
	"cmp"
	"errors"
	"fmt"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ProbabilityFQN names the OpenSysML metadata type by which a model weights the
// successions out of a decision node; ProbabilityFeature is the weight it binds.
const (
	ProbabilityFQN     = semantics.ProbabilityFQN
	ProbabilityFeature = semantics.ProbabilityFeature
)

// ProbabilityTolerance is how far the constant weights out of one decision may
// sum from 1.0 and still be taken as summing to it.
const ProbabilityTolerance = 1e-6

const acceptPrefix = "accept "

// Probability is the weight a succession's `@Probability { p = ...; }` states for
// its branch: the expression bound to p, read where the succession's guard is.
type Probability struct {
	expr ast.Node
	// ExprID is Expr in the table of the flow or machine the weight was lowered for.
	ExprID program.ExprID
	// node is the annotation, for the span a message about the weight points at.
	node ast.Node
}

// Span is where the annotation is written.
func (p *Probability) Span() source.Span { return p.node.Span() }

// Constant is the weight when its expression is a number computed from literals
// alone (0.7, 1 - 0.3); a weight computed from features is known only when drawn.
func (p *Probability) Constant() (float64, bool) {
	v, ok := semantics.EvalConst(p.expr)
	if !ok || !v.IsNumeric() {
		return 0, false
	}
	return v.AsReal(), true
}

// constantNonNumber reports a weight computed from literals alone that is no
// number at all (true, *): a value the draw could never take as a probability.
func (p *Probability) constantNonNumber() bool {
	v, ok := semantics.EvalConst(p.expr)
	return ok && !v.IsNumeric()
}

// WeightInRange reports whether a drawn or constant weight is a probability.
func WeightInRange(w float64) bool {
	return !math.IsNaN(w) && w >= 0 && w <= 1
}

// ErrProbability is the typed error every ill-formed use of Probability wraps.
var ErrProbability = errors.New("invalid Probability metadata")

// ProbabilityError reports Probability metadata the lowering cannot give a
// meaning: at what node, and why.
type ProbabilityError struct {
	Node   ast.Node
	Reason string
}

func (e *ProbabilityError) Error() string {
	return fmt.Sprintf("%v: %s", ErrProbability, e.Reason)
}

// Is makes every ProbabilityError match ErrProbability.
func (e *ProbabilityError) Is(target error) bool { return target == ErrProbability }

// Span is where the offending annotation or succession is written.
func (e *ProbabilityError) Span() source.Span {
	if e.Node == nil {
		return source.Span{}
	}
	return e.Node.Span()
}

// probabilityReader reads Probability annotations by resolving the type each
// annotation names; with no resolver it refuses an annotated succession instead.
type probabilityReader struct {
	resolver *resolve.Resolver
	scope    *symbols.Scope
}

// read returns the Probability the members of a succession's body state, nil for
// none, and refuses a body that states it twice or binds anything but p.
func (r *probabilityReader) read(members []ast.Node) (*Probability, error) {
	if r == nil || r.resolver == nil {
		return nil, refuseUnreadable(members)
	}
	var found *Probability
	for _, member := range members {
		typ, body, ok := annotationOf(unwrapMembership(member))
		if !ok || !r.isProbability(typ) {
			continue
		}
		if found != nil {
			return nil, &ProbabilityError{Node: unwrapMembership(member),
				Reason: "a succession states its probability once; this one states it twice"}
		}
		p, err := r.probabilityOf(unwrapMembership(member), body)
		if err != nil {
			return nil, err
		}
		found = p
	}
	return found, nil
}

// refuseUnreadable refuses a succession body that annotates the succession when no
// resolver can say whether the annotation's type is Probability, so no weight is dropped.
func refuseUnreadable(members []ast.Node) error {
	for _, member := range members {
		if _, _, ok := annotationOf(unwrapMembership(member)); ok {
			return &ProbabilityError{Node: unwrapMembership(member), Reason: "the succession is annotated, and without a resolver " +
				"the annotation cannot be told from a Probability; lower the action with a resolver"}
		}
	}
	return nil
}

// refuseStray refuses a Probability written as a member of the action body itself,
// which annotates the action, not the succession that follows it.
func (r *probabilityReader) refuseStray(member ast.Node) error {
	if r == nil || r.resolver == nil {
		return nil
	}
	typ, _, ok := annotationOf(member)
	if !ok || !r.isProbability(typ) {
		return nil
	}
	return &ProbabilityError{Node: member, Reason: "Probability annotates the action here, not a succession; " +
		"write it in the succession's body: first d then t { @Probability { p = <weight>; } }"}
}

// refuseStrayIn refuses a Probability among a flow node's prefixes or body
// members, which annotate the node rather than a succession out of it.
func (r *probabilityReader) refuseStrayIn(prefixes []*ast.PrefixMetadata, members []ast.Node) error {
	for _, prefix := range prefixes {
		if err := r.refuseStray(prefix); err != nil {
			return err
		}
	}
	for _, member := range members {
		if err := r.refuseStray(unwrapMembership(member)); err != nil {
			return err
		}
	}
	return nil
}

// annotationOf returns the type name and body of a metadata annotation written as
// a member: `@Probability { ... }` or `metadata : Probability { ... }`.
func annotationOf(member ast.Node) (*ast.QualifiedName, []ast.Node, bool) {
	switch n := member.(type) {
	case *ast.PrefixMetadata:
		return n.Type, n.Body, n.Type != nil
	case *ast.Usage:
		if n.Kind != ast.UsageMetadata {
			return nil, nil, false
		}
		for _, rel := range n.Relationships {
			if rel == nil || rel.Kind != ast.RelTyping {
				continue
			}
			if qn, ok := rel.Target.(*ast.QualifiedName); ok {
				return qn, n.Members, true
			}
		}
	}
	return nil, nil, false
}

// isProbability reports whether a metadata type name resolves to Probability.
func (r *probabilityReader) isProbability(typ *ast.QualifiedName) bool {
	sym, ok := r.resolver.ResolveQualified(r.scope, typ)
	if !ok || sym == nil {
		return false
	}
	if target, aliasOK := r.resolver.ResolveAliasTarget(sym); aliasOK {
		sym = target
	}
	return symbols.FQNOf(sym) == ProbabilityFQN
}

// probabilityOf reads the one binding of p an annotation body makes.
func (r *probabilityReader) probabilityOf(annotation ast.Node, body []ast.Node) (*Probability, error) {
	var p *Probability
	for _, member := range body {
		usage, ok := unwrapMembership(member).(*ast.Usage)
		if !ok {
			continue
		}
		name := metadataFeatureName(usage)
		if name != ProbabilityFeature {
			return nil, &ProbabilityError{Node: usage,
				Reason: fmt.Sprintf("Probability declares %s and nothing named %q", ProbabilityFeature, name)}
		}
		if usage.Value == nil {
			return nil, &ProbabilityError{Node: usage, Reason: "p is declared without a value"}
		}
		if p != nil {
			return nil, &ProbabilityError{Node: usage, Reason: "p is bound twice"}
		}
		p = &Probability{expr: usage.Value, node: annotation}
	}
	if p == nil {
		return nil, &ProbabilityError{Node: annotation,
			Reason: "Probability binds no p; write @Probability { p = <weight>; }"}
	}
	return p, nil
}

// metadataFeatureName is the feature a metadata body member binds: the name it
// declares (`p = 0.7`) or the one it redefines (`:>> p = 0.7`).
func metadataFeatureName(u *ast.Usage) string {
	for _, rel := range u.Relationships {
		if rel == nil || rel.Kind != ast.RelRedefines {
			continue
		}
		if qn, ok := rel.Target.(*ast.QualifiedName); ok && len(qn.Parts) > 0 {
			return qn.Parts[len(qn.Parts)-1].Text
		}
	}
	return u.Ident.Name
}

// checkProbabilities refuses weights where they have no meaning: on a succession out
// of anything but a decision node, on some but not all of a decision's, a constant
// outside 0..1, or constants out of one decision that do not sum to 1.
func checkProbabilities(graph *flowDraft) error {
	for _, node := range graph.Nodes {
		edges := graph.Edges[node]
		weighted := 0
		for _, edge := range edges {
			if edge.Probability != nil {
				weighted++
			}
		}
		if weighted == 0 {
			continue
		}
		if _, decision := node.(*ast.DecisionNode); !decision {
			for _, edge := range edges {
				if edge.Probability != nil {
					return &ProbabilityError{Node: edge.Probability.node, Reason: fmt.Sprintf(
						"the succession out of %s is weighted, but only a succession out of a decision node can be",
						controlNodeName(node))}
				}
			}
		}
		if weighted < len(edges) {
			for _, edge := range edges {
				if edge.Probability == nil {
					return &ProbabilityError{Node: successionNode(edge), Reason: fmt.Sprintf(
						"decision node %s weights %d of its %d successions; weight every one or none",
						controlNodeName(node), weighted, len(edges))}
				}
			}
		}
		if err := checkConstantWeights(node, edges); err != nil {
			return err
		}
	}
	return nil
}

// checkConstantWeights refuses a constant weight outside 0..1 and, where every
// weight out of the node is constant, a sum other than 1 within ProbabilityTolerance.
func checkConstantWeights(node ast.Node, edges []ActionEdge) error {
	sum, allConstant := 0.0, true
	for _, edge := range edges {
		if edge.Probability.constantNonNumber() {
			return &ProbabilityError{Node: edge.Probability.node, Reason: fmt.Sprintf(
				"p = %s is not a number", writtenValue(edge.Probability.expr))}
		}
		w, ok := edge.Probability.Constant()
		if !ok {
			allConstant = false
			continue
		}
		if !WeightInRange(w) {
			return &ProbabilityError{Node: edge.Probability.node, Reason: fmt.Sprintf(
				"p = %s lies outside 0.0..1.0", writtenValue(edge.Probability.expr))}
		}
		sum += w
	}
	if allConstant && math.Abs(sum-1) > ProbabilityTolerance {
		return &ProbabilityError{Node: node, Reason: fmt.Sprintf(
			"the probabilities out of decision node %s sum to %s, not 1.0",
			controlNodeName(node), strconv.FormatFloat(sum, 'g', -1, 64))}
	}
	return nil
}

// successionNode is the declaration a message about an edge points at: its own,
// or its source node's for an implied succession.
func successionNode(edge ActionEdge) ast.Node {
	if edge.decl != nil {
		return edge.decl
	}
	return edge.source
}

// TriggerName describes a transition's trigger for a diagnostic and a choice
// line, as the runtime spells it: the signal or operation accepted, or the
// event's kind alone.
func TriggerName(trigger ast.Node) string {
	switch t := trigger.(type) {
	case nil:
		return ""
	case *ast.AcceptEvent:
		return acceptPrefix + orAnyName(ast.SimpleName(t.SignalType))
	case *ast.CallEvent:
		return "call " + orAnyName(ast.SimpleName(t.Operation))
	case *ast.TimeEvent:
		return "time"
	case *ast.ChangeEvent:
		return "change"
	default:
		return fmt.Sprintf("%T", trigger)
	}
}

// TriggerKind is the kind of event an accept or a transition waits for.
type TriggerKind uint8

const (
	// TriggerNone is no event: a completion transition, an accept taking a message.
	TriggerNone TriggerKind = iota
	TriggerAccept
	TriggerCall
	TriggerChange
	TriggerAfter
	TriggerAt
	// TriggerOther is a trigger written as none of these, which no run executes.
	TriggerOther
)

// Timed reports a trigger waiting for the clock, relative or absolute.
func (k TriggerKind) Timed() bool { return k == TriggerAfter || k == TriggerAt }

// Awaited is what an accept or a transition waits for, as a run asks it of the record.
type Awaited struct {
	Kind TriggerKind
	// Name names the event as a trace does (`accept Ping`, `time`), "" for none.
	Name string
	// Text describes the event as it was written (`accept after delay`), for a diagnostic.
	Text string
}

// awaitedOf describes the event trigger waits for.
func awaitedOf(trigger ast.Node) Awaited {
	awaited := Awaited{Name: TriggerName(trigger), Text: TriggerName(trigger)}
	switch t := trigger.(type) {
	case nil:
	case *ast.AcceptEvent:
		awaited.Kind = TriggerAccept
	case *ast.CallEvent:
		awaited.Kind = TriggerCall
	case *ast.ChangeEvent:
		awaited.Kind = TriggerChange
		awaited.Text = joinWords("accept", "when", ast.SimpleName(t.Condition))
	case *ast.TimeEvent:
		awaited.Kind, awaited.Text = TriggerAfter, joinWords("accept", "after", ast.SimpleName(t.Duration))
		if t.Absolute {
			awaited.Kind, awaited.Text = TriggerAt, joinWords("accept", "at", ast.SimpleName(t.Duration))
		}
	default:
		awaited.Kind = TriggerOther
	}
	return awaited
}

// joinWords joins the words of a description, dropping the ones that are empty.
func joinWords(words ...string) string {
	kept := make([]string, 0, len(words))
	for _, w := range words {
		if w != "" {
			kept = append(kept, w)
		}
	}
	return strings.Join(kept, " ")
}

// orAnyName names a type or operation, or reports that any is accepted.
func orAnyName(name string) string {
	if name == "" {
		return "any"
	}
	return name
}

// TriggerKey is the key of the event a transition reacts to: the transitions
// out of one state sharing it compete for the same occurrences and are checked
// for their weights as one group; "" keys the completion group. The lowered
// transition's resolved GroupKey is returned when set.
func TriggerKey(trans *Transition) string {
	if trans.GroupKey != "" {
		return trans.GroupKey
	}
	return triggerKey(trans, nil)
}

// triggerKey spells a transition's group key, resolving the signal or
// operation the trigger names through resolver when one is available, so two
// spellings of one definition group and same-named types of different
// namespaces do not; what cannot be resolved keys on its written name.
func triggerKey(trans *Transition, resolver *resolve.Resolver) string {
	operand := func(node ast.Node) string {
		if node == nil {
			return "any"
		}
		if qn := ast.AsQualifiedName(node); qn != nil {
			if resolver != nil {
				if sym, ok := resolver.ResolveQualified(trans.Scope, qn); ok {
					if fqn := symbols.FQNOf(sym); fqn != "" {
						return "sym:" + fqn
					}
				}
			}
			if text := ast.QualifiedText(qn); text != "" {
				return "qn:" + text
			}
		}
		return exprKeyOrUnique(node)
	}
	key := TriggerName(trans.Trigger)
	switch t := trans.Trigger.(type) {
	case nil:
		return ""
	case *ast.AcceptEvent:
		if t.Subsets != nil {
			key = "accept :> " + operand(t.Subsets)
		} else {
			key = acceptPrefix + operand(t.SignalType)
		}
	case *ast.CallEvent:
		key = "call " + operand(t.Operation)
	case *ast.TimeEvent:
		keyword := "after"
		if t.Absolute {
			keyword = "at"
		}
		key = acceptPrefix + keyword + " " + exprKeyOrUnique(t.Duration)
	case *ast.ChangeEvent:
		key = "accept when " + exprKeyOrUnique(t.Condition)
	}
	if trans.Via != "" {
		if trans.ViaSelf {
			key += " via this." + trans.Via
		} else {
			key += " via " + trans.Via
		}
	}
	return key
}

// triggerSpelling is the trigger's human spelling, for diagnostics — the
// resolved group key would name symbols a reader does not write.
func triggerSpelling(trans *Transition) string {
	key := TriggerName(trans.Trigger)
	switch t := trans.Trigger.(type) {
	case *ast.AcceptEvent:
		if t.Subsets != nil {
			key = "accept :> " + triggerOperand(t.Subsets)
		}
	case *ast.CallEvent:
		key = "call " + triggerOperand(t.Operation)
	case *ast.TimeEvent:
		keyword := "after"
		if t.Absolute {
			keyword = "at"
		}
		key = acceptPrefix + keyword + " " + writtenValue(t.Duration)
	case *ast.ChangeEvent:
		key = "accept when " + writtenValue(t.Condition)
	}
	if trans.Via != "" {
		if trans.ViaSelf {
			key += " via this." + trans.Via
		} else {
			key += " via " + trans.Via
		}
	}
	return key
}

// triggerOperand renders the name a trigger carries, or its expression.
func triggerOperand(node ast.Node) string {
	if path := FeaturePath(node); path != "" {
		return path
	}
	return writtenValue(node)
}

// exprKeyOrUnique renders a trigger's expression losslessly, or falls back to
// the node's source span so an unrenderable trigger spells a key no other
// transition's can collapse into.
func exprKeyOrUnique(node ast.Node) string {
	if key, ok := exprKey(node); ok {
		return key
	}
	span := node.Span()
	return fmt.Sprintf("#%d+%d", span.Offset, span.Len)
}

// exprKey renders an expression structurally for identity — distinct from
// writtenValue, which renders for diagnostics and collapses whole node kinds to
// "an expression". ok is false for a kind exprKey does not cover.
func exprKey(node ast.Node) (string, bool) {
	switch n := node.(type) {
	case nil:
		return "", true
	case *ast.LiteralBool:
		return "bool:" + strconv.FormatBool(n.Value), true
	case *ast.LiteralInteger:
		return "int:" + n.Value, true
	case *ast.LiteralReal:
		return "real:" + n.Value, true
	case *ast.LiteralString:
		return "str:" + strconv.Quote(n.Value), true
	case *ast.LiteralInfinity:
		return "inf", true
	case *ast.NullExpr:
		return "null", true
	case *ast.FeatureReference, *ast.QualifiedName, *ast.FeatureChainExpr:
		if path := FeaturePath(node); path != "" {
			return "ref:" + path, true
		}
		return "", false
	case *ast.OperatorExpr:
		operands, ok := exprKeyList(n.Operands)
		if !ok {
			return "", false
		}
		return "(" + n.Operator.String() + operands + exprKeyRef(n.TypeRef) + ")", true
	case *ast.IndexExpr:
		pair, ok := exprKeyList([]ast.Node{n.Operand, n.Index})
		if !ok {
			return "", false
		}
		kind := "#"
		if n.Bracket {
			kind = "[]"
		}
		return "(" + kind + pair + ")", true
	case *ast.InvocationExpr:
		operand, ok := exprKeyOperand(n.Operand)
		if !ok {
			return "", false
		}
		args, ok := exprKeyArgs(n.Args, n.NamedArgs)
		if !ok {
			return "", false
		}
		return "(call" + exprKeyRef(n.Type) + operand + args + ")", true
	case *ast.ConstructorExpr:
		args, ok := exprKeyArgs(n.Args, n.NamedArgs)
		if !ok {
			return "", false
		}
		return "(new" + exprKeyRef(n.Type) + args + ")", true
	case *ast.SequenceExpr:
		elements, ok := exprKeyList(n.Elements)
		if !ok {
			return "", false
		}
		return "(seq" + elements + ")", true
	case *ast.CollectExpr:
		return exprKeyBodyForm("collect", n.Operand, n.Body)
	case *ast.SelectExpr:
		return exprKeyBodyForm("select", n.Operand, n.Body)
	case *ast.MetadataAccessExpr:
		return "(meta " + ast.QualifiedText(n.Ref) + ")", true
	case *ast.CastExpr:
		if n.Multiplicity != nil {
			return "", false
		}
		return "(as " + ast.QualifiedText(n.TargetType) + ")", true
	default:
		return "", false
	}
}

// exprKeyList renders nodes space-separated; an unrenderable one fails the
// whole list, so its parent falls back to a unique span key rather than
// collapsing with a shape differing only inside it.
func exprKeyList(nodes []ast.Node) (string, bool) {
	var out string
	for _, node := range nodes {
		key, ok := exprKey(node)
		if !ok {
			return "", false
		}
		out += " " + key
	}
	return out, true
}

// exprKeyBodyForm keys a collect/select: operand plus the body's parameters and
// result; a body with declared members stays unkeyed.
func exprKeyBodyForm(kind string, operand, body ast.Node) (string, bool) {
	operandKey, ok := exprKey(operand)
	if !ok {
		return "", false
	}
	lambda, isBody := body.(*ast.BodyExpr)
	if !isBody {
		bodyKey, ok := exprKey(body)
		if !ok {
			return "", false
		}
		return "(" + kind + " " + operandKey + " " + bodyKey + ")", true
	}
	if len(lambda.Members) > 0 {
		return "", false
	}
	params := make([]string, len(lambda.Params))
	for i, param := range lambda.Params {
		if param.Type != nil || param.Multiplicity != nil || param.Value != nil || param.IsReference || len(param.Members) > 0 || len(param.Relationships) > 0 {
			return "", false
		}
		params[i] = param.Name
	}
	result, ok := exprKey(lambda.Result)
	if !ok {
		return "", false
	}
	return "(" + kind + " " + operandKey + " {" + strings.Join(params, ",") + " " + result + "})", true
}

// exprKeyOperand renders an optional receiver position.
func exprKeyOperand(operand ast.Node) (string, bool) {
	if operand == nil {
		return "", true
	}
	key, ok := exprKey(operand)
	if !ok {
		return "", false
	}
	return " " + key, true
}

// exprKeyRef renders a named type position.
func exprKeyRef(ref *ast.QualifiedName) string {
	if ref == nil {
		return ""
	}
	return " " + ast.QualifiedText(ref)
}

// exprKeyArgs renders positional then named arguments in written order; an
// unrenderable value fails the whole list.
func exprKeyArgs(args []ast.Node, named []ast.NamedArg) (string, bool) {
	out, ok := exprKeyList(args)
	if !ok {
		return "", false
	}
	for _, arg := range named {
		key, ok := exprKey(arg.Value)
		if !ok {
			return "", false
		}
		out += " " + ast.QualifiedText(arg.Name) + "=" + key
	}
	return out, true
}

// TransitionGroups returns the positions of the transitions out of source that
// compete for one event: every branch out of a pseudostate, and for a state the
// completion transitions and the transitions of each trigger spelling, each
// group in declaration order.
func TransitionGroups(source ast.Node, transitions []*Transition) [][]int {
	if pseudo, pseudostate := source.(*ast.PseudostateNode); pseudostate {
		// Only choice and junction pick one branch: a fork fires all of them and
		// join, history and the rest have no pick, so no group weighs them.
		if pseudo.Kind != ast.PseudostateChoice && pseudo.Kind != ast.PseudostateJunction {
			return nil
		}
		all := make([]int, len(transitions))
		for i := range transitions {
			all[i] = i
		}
		return [][]int{all}
	}
	var keys []string
	byKey := map[string][]int{}
	for i, trans := range transitions {
		key := TriggerKey(trans)
		if _, seen := byKey[key]; !seen {
			keys = append(keys, key)
		}
		byKey[key] = append(byKey[key], i)
	}
	groups := make([][]int, 0, len(keys))
	for _, key := range keys {
		groups = append(groups, byKey[key])
	}
	return groups
}

// transitionSources lists the vertices transitions leave, states then
// pseudostates in declaration order, so the first refusal is deterministic.
func (g *StateGraph) transitionSources() []ast.Node {
	seen := make(map[ast.Node]bool)
	var sources []ast.Node
	add := func(node ast.Node) {
		if node == nil || seen[node] || len(g.transitionsFrom(node)) == 0 {
			return
		}
		seen[node] = true
		sources = append(sources, node)
	}
	for _, state := range g.stateDecls() {
		add(state)
	}
	for _, ps := range g.pseudoDecls() {
		add(ps)
	}
	// Graph-only states are in no vertex list, but statesInOrder reaches them.
	for _, state := range g.statesInOrder() {
		add(state)
	}
	// What is left are the terminate actions a transition leaves.
	var rest []ast.Node
	if g.draft != nil {
		for node := range g.draft.Transitions {
			if !seen[node] {
				rest = append(rest, node)
			}
		}
	} else {
		for _, usage := range g.terminateDecls() {
			if len(g.transitionsFrom(usage)) > 0 {
				rest = append(rest, usage)
			}
		}
	}
	slices.SortFunc(rest, func(a, b ast.Node) int {
		return cmp.Or(cmp.Compare(a.Span().Offset, b.Span().Offset), cmp.Compare(a.Span().Len, b.Span().Len))
	})
	return append(sources, rest...)
}

// checkTransitionProbabilities refuses transition weights that have no meaning:
// on some but not all of the transitions of one group — the completion
// transitions of a state, the transitions of one trigger spelling, or every
// branch out of a pseudostate — a constant outside 0..1, or the constants of
// one group that do not sum to 1.
func checkTransitionProbabilities(graph *StateGraph) error {
	for _, source := range graph.transitionSources() {
		transitions := graph.transitionsFrom(source)
		groups := TransitionGroups(source, transitions)
		if pseudo, pseudostate := source.(*ast.PseudostateNode); pseudostate && len(groups) == 0 {
			// A weight on a branch no pick draws among is refused outright.
			for _, trans := range transitions {
				if trans.Probability != nil {
					return &ProbabilityError{Node: trans.Probability.node, Reason: fmt.Sprintf(
						"a transition out of a %s cannot be weighted; Probability weights the branches of a choice or junction, a state's completion transitions, or the transitions on one trigger",
						pseudo.Kind)}
				}
			}
		}
		for _, group := range groups {
			if err := checkTransitionGroup(source, transitions, group); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkTransitionGroup refuses the weights of one group of competing
// transitions, as checkConstantWeights refuses a decision's.
func checkTransitionGroup(source ast.Node, transitions []*Transition, group []int) error {
	weighted := 0
	for _, pos := range group {
		if transitions[pos].Probability != nil {
			weighted++
		}
	}
	if weighted == 0 {
		return nil
	}
	competing := "transitions"
	if _, isState := source.(*ast.StateNode); isState {
		if key := triggerSpelling(transitions[group[0]]); key != "" {
			competing += " on " + key
		} else {
			competing = "completion transitions"
		}
	}
	if weighted < len(group) {
		for _, pos := range group {
			if transitions[pos].Probability == nil {
				return &ProbabilityError{Node: transitionDecl(transitions[pos], source), Reason: fmt.Sprintf(
					"%s weights %d of its %d %s; %s carries no weight — weight every one or none",
					transitionVertexName(source), weighted, len(group), competing,
					transitionLabel(transitions, pos))}
			}
		}
	}
	sum, allConstant := 0.0, true
	for _, pos := range group {
		p := transitions[pos].Probability
		if p.constantNonNumber() {
			return &ProbabilityError{Node: p.node, Reason: fmt.Sprintf(
				"weight of %s out of %s: p = %s is not a number",
				transitionLabel(transitions, pos), transitionVertexName(source), writtenValue(p.expr))}
		}
		w, ok := p.Constant()
		if !ok {
			allConstant = false
			continue
		}
		if !WeightInRange(w) {
			return &ProbabilityError{Node: p.node, Reason: fmt.Sprintf(
				"weight of %s out of %s: p = %s lies outside 0.0..1.0",
				transitionLabel(transitions, pos), transitionVertexName(source), writtenValue(p.expr))}
		}
		sum += w
	}
	if allConstant && math.Abs(sum-1) > ProbabilityTolerance {
		return &ProbabilityError{Node: transitionDecl(transitions[group[0]], source), Reason: fmt.Sprintf(
			"the probabilities of the %s out of %s sum to %s, not 1.0",
			competing, transitionVertexName(source), strconv.FormatFloat(sum, 'g', -1, 64))}
	}
	return nil
}

// transitionVertexName names a transition's source vertex for a message.
func transitionVertexName(source ast.Node) string {
	switch n := source.(type) {
	case *ast.StateNode:
		return "state " + orAnonymous(n.Name)
	case *ast.PseudostateNode:
		return fmt.Sprintf("%s %s", n.Kind, n.Name)
	}
	return "vertex"
}

// transitionDecl is the node a message about a transition points at: its
// declaration, or its source when it has none.
func transitionDecl(trans *Transition, source ast.Node) ast.Node {
	if trans.Decl != nil {
		return trans.Decl
	}
	return source
}

// transitionLabel names a transition out of a vertex by its own name or by
// declared position and target, as a choice line does.
func transitionLabel(transitions []*Transition, pos int) string {
	if transitions[pos].Name != "" {
		return "transition " + transitions[pos].Name
	}
	return fmt.Sprintf("%d->%s", pos+1, vertexNameOf(transitions[pos].target))
}

// vertexNameOf names a transition's endpoint vertex, "" for anything else.
func vertexNameOf(node ast.Node) string {
	switch n := node.(type) {
	case *ast.StateNode:
		return n.Name
	case *ast.PseudostateNode:
		return n.Name
	}
	return ""
}
