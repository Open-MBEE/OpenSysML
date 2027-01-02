package lower

import (
	"strconv"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The accessors below hand a reader that attaches to declarations (a view, a
// check) the declaration behind an id or record, and the document it is in.

// StateDecl is the declaration the state was lowered from, nil for no state.
func (g *StateGraph) StateDecl(id program.StateID) ast.Node {
	state := g.StateOf(id)
	if state == nil {
		return nil
	}
	return g.DeclOf(state)
}

// RegionDecl is the declaration the region was built from, nil for no region.
func (g *StateGraph) RegionDecl(id program.RegionID) ast.Node {
	region := g.Provenance.Region(id)
	if region == nil {
		return nil
	}
	return g.RegionDeclOf(region)
}

// VertexDoc is the document the vertex was written in, the machine's for no vertex.
func (g *StateGraph) VertexDoc(ref program.VertexRef) string {
	return g.DocOf(g.VertexDecl(ref))
}

// RegionDoc is the document the region was written in, the machine's for no region.
func (g *StateGraph) RegionDoc(id program.RegionID) string {
	return g.DocOf(g.Provenance.Region(id))
}

// TransitionDoc is the document the transition was written in, the general's where inherited.
func (g *StateGraph) TransitionDoc(t *Transition) string { return g.DocOf(t.decl) }

// EntryDoc is the document the entry transition was written in, the general's where inherited.
func (g *StateGraph) EntryDoc(t *EntryTransition) string { return g.DocOf(t.decl) }

// Completing reports whether the state is the `done` vertex of the body naming it.
func (g *StateGraph) Completing(id program.StateID) bool {
	return g.Completes(g.Provenance.State(id))
}

// StartOfState are the transitions out of the entry action of the state's body,
// those of the region it stands for when it does; 0 is the machine's own body.
func (g *StateGraph) StartOfState(id program.StateID) []*EntryTransition {
	if id == 0 {
		return g.StartOf(nil)
	}
	state := g.StateOf(id)
	if state == nil {
		return nil
	}
	return g.StartOf(state)
}

// StartsBody reports whether the body declaring the state starts in it whatever its guards say.
func (g *StateGraph) StartsBody(id program.StateID) bool {
	state := g.Provenance.State(id)
	if state == nil {
		return false
	}
	var owner ast.Node
	if region := g.regionOf(state); region != nil {
		owner = region
	} else if parent := g.parentState(state); parent != nil {
		owner = parent
	}
	return g.UnconditionalStart(owner) == state
}

// Written reports whether the transition was lowered from a declaration, as every
// transition of a graph is; one a caller builds by hand has no origin.
func (t *Transition) Written() bool { return t.Origin.Kind != "" }

// Declared is the declaration the transition was lowered from.
func (t *Transition) Declared() ast.Node { return t.decl }

// Declared is the declaration the entry transition was lowered from.
func (t *EntryTransition) Declared() ast.Node { return t.decl }

// Declared is the declaration the behavior was lowered from.
func (b StateBehavior) Declared() ast.Node { return b.node }

// EndNames are the names of the vertices the transition leaves and reaches, "" for an unnamed one.
func (t *Transition) EndNames() (source, target string) {
	return siteName(t.source), siteName(t.target)
}

// TargetVertex is the vertex the entry transition reaches first, its
// pseudostate when it runs through one, and that vertex's name.
func (t *EntryTransition) TargetVertex() (program.VertexRef, string) {
	if t.via != nil {
		return program.PseudoVertex(t.ViaID), t.via.Name
	}
	return program.StateVertex(t.TargetID), siteName(t.target)
}

// Guarded reports whether the transition states a guard.
func (t *Transition) Guarded() bool { return t.guard != nil }

// GuardAt is where the transition's guard was written, the zero Extent for none.
func (t *Transition) GuardAt() Extent { return extentOf(t.guard) }

// Guarded reports whether the entry transition states a guard.
func (t *EntryTransition) Guarded() bool { return t.guard != nil }

// GuardAt is where the entry transition's guard was written, the zero Extent for none.
func (t *EntryTransition) GuardAt() Extent { return extentOf(t.guard) }

// Signal is the last segment of the signal type the accept names, false for an accept naming none.
func (a Accept) Signal() (string, bool) { return a.SignalType.Last(), a.SignalType.Written() }

// Declared is the declaration the succession is drawn from: the succession flow
// gating it, else its own.
func (e ActionEdge) Declared() ast.Node {
	if e.gate != nil {
		return e.gate
	}
	return e.decl
}

// Declared is the declaration the object flow was lowered from.
func (f ObjectFlow) Declared() ast.Node { return f.decl }

// PathDecls are the declarations Path steps through into nested flows, which
// this graph does not number.
func (b PinBinding) PathDecls() []ast.Node { return b.path }

// OtherPathDecls are the declarations OtherPath steps through into nested flows.
func (b PinBinding) OtherPathDecls() []ast.Node { return b.otherPath }

// Gated reports whether a succession flow gates the succession.
func (e ActionEdge) Gated() bool { return e.gate != nil }

// AtNode reports whether the binding's own end is at a node rather than at the action itself.
func (b PinBinding) AtNode() bool { return b.node != nil }

// OtherAtNode reports whether the binding's other end is at a node.
func (b PinBinding) OtherAtNode() bool { return b.otherNode != nil }

// Succession is the succession's own declaration, whether or not a flow gates it.
func (e ActionEdge) Succession() ast.Node { return e.decl }

// Doc is the document the inherited declaration was written in, "" outside any.
func (in Inherited) Doc() string { return symbols.DocNameOf(in.Body) }

// Declared is the declaration the graph took content from.
func (in Inherited) Declared() ast.Node { return in.decl }

// Declared is the declaration the feature was lowered from.
func (f Feature) Declared() ast.Node { return f.Node }

// ValueAt is where the feature's value was written, the zero Extent for none.
func (f Feature) ValueAt() Extent { return extentOf(f.value) }

// Bound reports whether the feature states a value.
func (f Feature) Bound() bool { return f.value != nil }

// ValueName is the last segment of the name the feature's value references,
// false for a value that is no reference.
func (f Feature) ValueName() (string, bool) {
	qn := ast.AsQualifiedName(f.value)
	if qn == nil || len(qn.Parts) == 0 {
		return "", false
	}
	return qn.Parts[len(qn.Parts)-1].Text, true
}

// ValueLiteral is the feature's literal value as the notation writes it, ""
// for a value that is no literal.
func (f Feature) ValueLiteral() string {
	switch e := f.value.(type) {
	case *ast.LiteralBool:
		return strconv.FormatBool(e.Value)
	case *ast.LiteralString:
		return e.Value
	case *ast.LiteralInteger:
		return e.Value
	case *ast.LiteralReal:
		return e.Value
	case *ast.LiteralInfinity:
		return "*"
	case *ast.NullExpr:
		return "null"
	}
	return ""
}

// GuardAt is where the succession's guard was written, the zero Extent for none.
func (e ActionEdge) GuardAt() Extent { return extentOf(e.guard) }

// WeightAt is where the succession's probability was written, false for an unweighted one.
func (e ActionEdge) WeightAt() (Extent, bool) {
	if e.Probability == nil {
		return Extent{}, false
	}
	return extentOf(e.Probability.expr), true
}

// MessageAt is where the send's message was written.
func (s Send) MessageAt() Extent { return extentOf(s.message) }

// Constructs is the last segment of the type the send's message constructs,
// false for a message that is any other expression.
func (s Send) Constructs() (string, bool) {
	switch m := s.message.(type) {
	case *ast.ConstructorExpr:
		return endSegment(m.Type), true
	case *ast.InvocationExpr:
		if m.Operand == nil {
			return endSegment(m.Type), true
		}
	}
	return "", false
}

// TargetAt is where the send's `via` or `to` addressee was written, the zero Extent for none.
func (s Send) TargetAt() Extent { return extentOf(s.targetExpr) }

// ReceiverAt is where the `to` receiver of a routed send was written, the zero Extent for none.
func (s Send) ReceiverAt() Extent { return extentOf(s.receiverExpr) }

// Sides are where the assignment's target and value were written, false for an
// assignment lowered from no assignment statement.
func (a Assign) Sides() (target, value Extent, ok bool) {
	stmt, ok := a.Node.(*ast.AssignmentActionNode)
	if !ok {
		return Extent{}, Extent{}, false
	}
	return extentOf(stmt.Target), extentOf(stmt.Value), true
}

// ConditionAt is where the loop's condition was written, the zero Extent for none.
func (l Loop) ConditionAt() Extent { return extentOf(l.condition) }

// UntilAt is where a `while` loop's `until` condition was written, the zero Extent for none.
func (l Loop) UntilAt() Extent { return extentOf(l.until) }

// CollectionAt is where the collection a `for` loop iterates was written.
func (l Loop) CollectionAt() Extent { return extentOf(l.collection) }

// ConditionAt is where the conditional's condition was written.
func (i If) ConditionAt() Extent { return extentOf(i.condition) }

// TargetAt is where the effect's target was written.
func (e Effect) TargetAt() Extent { return extentOf(e.targetExpr) }

// ValueAt is where the returned value was written, the zero Extent for none.
func (r Return) ValueAt() Extent { return extentOf(r.value) }

// Flows reports whether the block's statements are a flow of their own.
func (block Block) Flows() bool { return block.Graph != nil && len(block.Graph.decls()) > 0 }

// Declared is the loop or branch the block belongs to.
func (block Block) Declared() ast.Node { return block.Node }

// At is where the assertion was written, the zero Extent for one lowering supplied.
func (a Assert) At() Extent {
	if a.Node == nil {
		return Extent{}
	}
	return extentOf(a.Node)
}

// Syntax is the returned expression as written, nil for a return of none; a
// reader compiling the expression itself (a query plan) starts from it.
func (r Return) Syntax() ast.Node { return r.value }

// Syntax is the end's expression as written.
func (e BindingEnd) Syntax() ast.Node { return e.expr }

// Syntax is the assigned expression as written.
func (a Assign) Syntax() ast.Node { return a.value }

// Syntax is the declaration's value as written, nil for a declaration stating none.
func (d Declare) Syntax() ast.Node { return d.value }

// Declared is the declaration the body-local feature was lowered from.
func (d Declare) Declared() ast.Node { return d.node }

// Declared is the calc usage the block declares.
func (d DeclareUsage) Declared() *ast.Usage { return d.node }

// DeclareOf is the declaration of a feature a reader meets in a body it walks itself:
// usage under name, with its value as written, resolving in scope.
func DeclareOf(name string, usage *ast.Usage, scope *symbols.Scope) Declare {
	return Declare{Name: name, value: usage.Value, node: usage, Scope: scope}
}

// Declared is the loop as written.
func (l Loop) Declared() ast.Node { return l.Node }

// Declared is the conditional as written.
func (i If) Declared() ast.Node { return i.node }

// Declared is the send as written.
func (s Send) Declared() ast.Node { return s.node }

// Declared is the assignment as written.
func (a Assign) Declared() ast.Node { return a.Node }

// Declared is the performed step as written.
func (e Effect) Declared() ast.Node { return e.Node }

// Declared is the statement no executor runs, as written.
func (u Unsupported) Declared() ast.Node { return u.node }

// Declared is the assertion as written, nil for one lowering supplied.
func (a Assert) Declared() *ast.Usage { return a.Node }

// StatesMultiplicity reports whether the behavior states how many times it is performed.
func (b StateBehavior) StatesMultiplicity() bool { return b.multiplicity != nil }

// Pin reports whether the feature is a parameter: it states a direction or is the result.
func (f Feature) Pin() bool { return f.Direction != ast.DirNone || f.IsResult }

// InOut reports whether the feature is an `inout` parameter.
func (f Feature) InOut() bool { return f.Direction == ast.DirInOut }

// DirectionWord is the direction as the notation writes it, empty for none.
func (f Feature) DirectionWord() string {
	if f.Direction == ast.DirNone {
		return ""
	}
	return f.Direction.String()
}

// Indexed reports whether the end selects one element of its feature.
func (e ConnectionEnd) Indexed() bool { return e.index != nil }

// ConditionSyntax is the conditional's condition as written.
func (i If) ConditionSyntax() ast.Node { return i.condition }

// ConditionSyntax is the loop's condition as written, nil for none.
func (l Loop) ConditionSyntax() ast.Node { return l.condition }

// UntilSyntax is a `while` loop's `until` condition as written, nil for none.
func (l Loop) UntilSyntax() ast.Node { return l.until }

// CollectionSyntax is the collection a `for` loop iterates, as written.
func (l Loop) CollectionSyntax() ast.Node { return l.collection }

// Addressed reports whether the send states the expression its `to` is evaluated from.
func (s Send) Addressed() bool { return s.targetExpr != nil }

// Routed reports whether the send states the expression the `to` of its `via` is evaluated from.
func (s Send) Routed() bool { return s.receiverExpr != nil }

// Valued reports whether the attribute states or was given a value.
func (a Attribute) Valued() bool { return a.value != nil }

// InternedIn is the attribute's value in exprs as read in scope, 0 for none.
func (a Attribute) InternedIn(exprs *ExprTable, scope *symbols.Scope) program.ExprID {
	return exprs.Intern(a.value, scope)
}

// WithValue is the attribute valued by value as written in scope, bound live or once.
func (a Attribute) WithValue(value ast.Node, scope *symbols.Scope, binding bool) Attribute {
	a.value, a.Scope, a.Binding = value, scope, binding
	return a
}

// FeatureIn is the attribute as a feature of a node, its value read in scope.
func (a Attribute) FeatureIn(scope *symbols.Scope) Feature {
	return Feature{
		Name: a.Name, Direction: a.Direction, IsResult: a.IsResult, Binding: a.Binding,
		value: a.value, ValueID: a.ValueID, Node: a.Node, Scope: scope, Symbol: scope.MemberDeclaring(a.Node),
	}
}

// declareIn is the attribute as the statement declaring it in a block, its value read in scope.
func (a Attribute) declareIn(scope *symbols.Scope) Declare {
	return Declare{
		Name: a.Name, value: a.value, ValueID: a.ValueID, Binding: a.Binding,
		node: a.Node, Scope: scope, Symbol: a.Symbol,
	}
}

// Valued reports whether the setting states a value.
func (c RunToCompletion) Valued() bool { return c.value != nil }

// Valued reports whether the return states a value.
func (r Return) Valued() bool { return r.value != nil }

// Valued reports whether the declaration states a value.
func (d Declare) Valued() bool { return d.value != nil }

// Conditioned reports whether the conditional states a condition.
func (i If) Conditioned() bool { return i.condition != nil }

// Conditioned reports whether the loop states a condition before or after its body.
func (l Loop) Conditioned() bool { return l.condition != nil }

// Guarded reports whether the succession states a guard.
func (e ActionEdge) Guarded() bool { return e.guard != nil }

// GuardedFalse reports whether the succession's guard is written as the literal `false`.
func (e ActionEdge) GuardedFalse() bool {
	literal, ok := e.guard.(*ast.LiteralBool)
	return ok && !literal.Value
}

// Written reports whether the binding was lowered from a connector, which gives it its Origin.
func (b Binding) Written() bool { return b.Origin.Kind != "" }
