package lower

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/bir"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// UnclosedError is a record of a lowered graph the closed form has no table for.
type UnclosedError struct {
	// What names the record, as a message says it.
	What string
}

func (e *UnclosedError) Error() string { return "behavior IR: no closed form for " + e.What }

// Closed is the flow in closed form: every flow it reaches, each record's references
// as indices into the artifact's own tables. A deferred body is lowered to be included.
func (g *ActionGraph) Closed() (*bir.Artifact, error) {
	if g == nil {
		return nil, &UnclosedError{What: "no action graph"}
	}
	if g.draft != nil {
		return nil, &UnclosedError{What: "an action graph still being lowered"}
	}
	c := newCloser(bir.KindAction, g.resolver)
	c.art.Root = c.flowRef(g)
	return c.finish()
}

// Closed is the machine in closed form: its tables and every flow its behaviors reach.
func (g *StateGraph) Closed() (*bir.Artifact, error) {
	if g == nil {
		return nil, &UnclosedError{What: "no state graph"}
	}
	if g.draft != nil {
		return nil, &UnclosedError{What: "a state graph still being lowered"}
	}
	c := newCloser(bir.KindStateMachine, g.resolver)
	c.art.Machine = c.machine(g)
	return c.finish()
}

// GraphID is the digest of the flow's closed form: the same for two lowerings of one model.
func (g *ActionGraph) GraphID() (program.GraphID, error) {
	art, err := g.Closed()
	if err != nil {
		return program.GraphID{}, err
	}
	id, err := bir.Digest(art)
	return program.GraphID(id), err
}

// GraphID is the digest of the machine's closed form: the same for two lowerings of one model.
func (g *StateGraph) GraphID() (program.GraphID, error) {
	art, err := g.Closed()
	if err != nil {
		return program.GraphID{}, err
	}
	id, err := bir.Digest(art)
	return program.GraphID(id), err
}

// closer builds one artifact, numbering each element, scope, expression table and flow
// in the order the walk first meets it.
type closer struct {
	art         *bir.Artifact
	resolver    *resolve.Resolver
	elements    map[*symbols.Symbol]bir.ElementRef
	library     func(*symbols.Symbol) bir.ElementRef
	depend      func(*symbols.Symbol)
	recordOwner func(*symbols.Symbol)
	// symbols are the elements by position.
	symbols []*symbols.Symbol
	scopes  map[*symbols.Scope]bir.ScopeRef
	tables  map[*ExprTable]uint32
	// order are the expression tables by position; extra holds the trees no table of a graph had.
	order []*ExprTable
	extra *ExprTable
	// closed are the expressions of each table written so far.
	closed map[*ExprTable][]bir.Expr
	flows  map[*ActionGraph]bir.FlowRef
	// pending are the flows numbered and not yet written.
	pending []*ActionGraph
	err     error
}

func newCloser(kind string, resolver *resolve.Resolver) *closer {
	return &closer{
		art:      &bir.Artifact{Version: bir.Version, Kind: kind},
		resolver: resolver,
		elements: make(map[*symbols.Symbol]bir.ElementRef),
		scopes:   make(map[*symbols.Scope]bir.ScopeRef),
		tables:   make(map[*ExprTable]uint32),
		closed:   make(map[*ExprTable][]bir.Expr),
		flows:    make(map[*ActionGraph]bir.FlowRef),
	}
}

// finish writes the flows the walk reached, then the expression tables, which grow until then.
func (c *closer) finish() (*bir.Artifact, error) {
	c.drain()
	c.closeExprs()
	c.art.Expressions = make([][]bir.Expr, len(c.order))
	for i, table := range c.order {
		c.art.Expressions[i] = c.closed[table]
	}
	if c.err != nil {
		return nil, c.err
	}
	return c.art, nil
}

// drain writes the flows numbered and not yet written, and the flows those reach.
func (c *closer) drain() {
	for len(c.pending) > 0 {
		g := c.pending[0]
		c.pending = c.pending[1:]
		c.art.Flows[c.flows[g]-1] = c.flow(g)
	}
}

func (c *closer) fail(what string) {
	if c.err == nil {
		c.err = &UnclosedError{What: what}
	}
}

func (c *closer) element(sym *symbols.Symbol) bir.ElementRef {
	if sym == nil {
		return 0
	}
	if c.depend != nil {
		c.depend(sym)
	}
	if ref, ok := c.elements[sym]; ok {
		return ref
	}
	if c.library != nil {
		if ref := c.library(sym); ref != 0 {
			c.elements[sym] = ref
			return ref
		}
	}
	c.art.Elements = append(c.art.Elements, bir.Element{
		Name:          sym.Name,
		QualifiedName: symbols.FQNOf(sym),
		Kind:          sym.Kind.String(),
		Keyword:       sym.Keyword(),
	})
	ref := bir.ElementRef(tableIndex(len(c.art.Elements)))
	c.elements[sym] = ref
	c.symbols = append(c.symbols, sym)
	return ref
}

func (c *closer) scope(scope *symbols.Scope) bir.ScopeRef {
	if scope == nil {
		return 0
	}
	if c.depend != nil {
		for at := scope; at != nil; at = at.Parent() {
			c.depend(at.Owner())
		}
	}
	if ref, ok := c.scopes[scope]; ok {
		return ref
	}
	c.art.Scopes = append(c.art.Scopes, bir.Scope{})
	ref := bir.ScopeRef(tableIndex(len(c.art.Scopes)))
	c.scopes[scope] = ref
	rec := bir.Scope{Owner: c.element(scope.Owner()), Parent: c.scope(scope.Parent()), BodyLocal: scope.BodyLocal()}
	c.art.Scopes[ref-1] = rec
	return ref
}

func (c *closer) table(table *ExprTable) uint32 {
	if table == nil {
		return 0
	}
	if at, ok := c.tables[table]; ok {
		return at
	}
	c.order = append(c.order, table)
	at := tableIndex(len(c.order))
	c.tables[table] = at
	return at
}

func (c *closer) flowRef(g *ActionGraph) bir.FlowRef {
	if g == nil {
		return 0
	}
	if ref, ok := c.flows[g]; ok {
		return ref
	}
	c.art.Flows = append(c.art.Flows, bir.Flow{})
	ref := bir.FlowRef(tableIndex(len(c.art.Flows)))
	c.flows[g] = ref
	c.pending = append(c.pending, g)
	return ref
}

// body is where a record's expressions are: the table its ids index and the flow its nodes are of.
type closedBody struct {
	table *ExprTable
	flow  *ActionGraph
}

// expr names the expression id of the body's table, else lowers tree, written in scope.
func (c *closer) expr(in closedBody, id program.ExprID, tree ast.Node, scope *symbols.Scope) *bir.ExprRef {
	if id != 0 && in.table.Entry(id) != nil {
		return &bir.ExprRef{Table: c.table(in.table), ID: uint32(id)}
	}
	return c.tree(tree, scope)
}

// tree lowers an expression no table of a graph holds into the artifact's own table.
func (c *closer) tree(tree ast.Node, scope *symbols.Scope) *bir.ExprRef {
	if tree == nil {
		return nil
	}
	if c.extra == nil {
		c.extra = NewExprTable(c.resolver)
	}
	id := c.extra.Intern(tree, scope)
	entry := c.extra.Entry(id)
	if entry == nil || entry.Kind == program.ExprNone {
		c.fail(fmt.Sprintf("a %T read as an expression", tree))
		return nil
	}
	if c.depend != nil {
		c.expressionDependencies(entry)
	}
	return &bir.ExprRef{Table: c.table(c.extra), ID: uint32(id)}
}

func (c *closer) expressionDependencies(entry *ExprEntry) {
	for at := entry.Scope; at != nil; at = at.Parent() {
		c.depend(at.Owner())
	}
	c.depend(entry.Ref.Sym)
	for _, refs := range [][]program.SymbolRef{entry.Named, entry.Path, entry.Chain, entry.Params} {
		for _, ref := range refs {
			c.depend(ref.Sym)
		}
	}
	for _, operand := range entry.Operands {
		if operand != nil {
			c.expressionDependencies(operand)
		}
	}
	if entry.Answer != nil {
		c.expressionDependencies(entry.Answer)
	}
}

func (c *closer) name(ref program.SymbolRef) bir.Name {
	return bir.Name{Name: ref.Name, Element: c.element(ref.Sym)}
}

func (c *closer) names(refs []program.SymbolRef) []bir.Name {
	if len(refs) == 0 {
		return nil
	}
	out := make([]bir.Name, len(refs))
	for i, ref := range refs {
		out[i] = c.name(ref)
	}
	return out
}

var exprKindNames = [...]string{
	program.ExprNone:      "none",
	program.ExprInt:       "int",
	program.ExprReal:      "real",
	program.ExprBool:      "bool",
	program.ExprString:    "string",
	program.ExprInfinity:  "infinity",
	program.ExprNull:      "null",
	program.ExprRef:       "ref",
	program.ExprChain:     "chain",
	program.ExprOp:        "op",
	program.ExprSequence:  "sequence",
	program.ExprIndex:     "index",
	program.ExprCollect:   "collect",
	program.ExprSelect:    "select",
	program.ExprInvoke:    "invoke",
	program.ExprConstruct: "construct",
	program.ExprBody:      "body",
	program.ExprMetadata:  "metadata",
}

// closeExprs writes the expressions the tables gained since it last ran.
func (c *closer) closeExprs() {
	for i := 0; i < len(c.order); i++ {
		table := c.order[i]
		c.closed[table] = c.exprs(table, c.closed[table])
	}
}

// exprsClosed reports whether every expression of every table is written.
func (c *closer) exprsClosed() bool {
	for _, table := range c.order {
		if len(c.closed[table]) != max(len(table.entries), 1)-1 {
			return false
		}
	}
	return true
}

// exprs appends to out the expressions of table that out does not hold yet.
func (c *closer) exprs(table *ExprTable, out []bir.Expr) []bir.Expr {
	if out == nil {
		out = make([]bir.Expr, 0, max(len(table.entries), 1)-1)
	}
	for id := len(out) + 1; id < len(table.entries); id++ {
		entry := table.entries[id]
		if entry == nil {
			out = append(out, bir.Expr{Kind: exprKindNames[program.ExprNone]})
			continue
		}
		e := &entry.Expr
		if int(e.Kind) >= len(exprKindNames) {
			c.fail(fmt.Sprintf("expression kind %d", e.Kind))
			continue
		}
		rec := bir.Expr{
			Kind:     exprKindNames[e.Kind],
			Bracket:  e.Bracket,
			Global:   e.Global,
			Receiver: e.Receiver,
			Applied:  e.Applied,
			Named:    c.names(e.Named),
			Path:     c.names(e.Path),
			Chain:    c.names(e.Chain),
			Params:   c.names(e.Params),
			Result:   bir.ExprID(e.Result),
			Locals:   e.Locals,
			Text:     e.Text,
			Scope:    c.scope(entry.Scope),
		}
		if e.Op != program.OpInvalid {
			rec.Op = e.Op.String()
		}
		for _, arg := range e.Args {
			rec.Args = append(rec.Args, bir.ExprID(arg))
		}
		if e.Ref != (program.SymbolRef{}) {
			ref := c.name(e.Ref)
			rec.Ref = &ref
		}
		if e.Kind == program.ExprBool {
			value := e.Const.Bool
			rec.Bool = &value
		}
		out = append(out, rec)
	}
	return out
}

func closedOrigin(o program.Origin) bir.Origin {
	return bir.Origin{Path: o.Path, Element: o.Element, Kind: o.Kind, Name: o.Name}
}

func (c *closer) multiplicity(m *ast.Multiplicity, scope *symbols.Scope) *bir.Multiplicity {
	if m == nil {
		return nil
	}
	return &bir.Multiplicity{Lower: c.tree(m.Lower, scope), Upper: c.tree(m.Upper, scope), Range: m.IsRange}
}

func direction(d ast.FeatureDirection) string {
	if d == ast.DirNone {
		return ""
	}
	return d.String()
}

func (c *closer) features(in closedBody, features []Feature) []bir.Feature {
	var out []bir.Feature
	for _, f := range features {
		out = append(out, bir.Feature{
			Name:      f.Name,
			Direction: direction(f.Direction),
			IsResult:  f.IsResult,
			Value:     c.expr(in, f.ValueID, f.value, f.Scope),
			Binding:   f.Binding,
			Element:   c.element(f.Symbol),
			Scope:     c.scope(f.Scope),
			Shadowed:  f.Shadowed,
		})
	}
	return out
}

// attributes closes attribute records; declared is the scope an inherited one was written in, nil for none.
func (c *closer) attributes(in closedBody, attributes []Attribute, declared map[ast.Node]*symbols.Scope) []bir.Feature {
	var out []bir.Feature
	for _, a := range attributes {
		out = append(out, bir.Feature{
			DeclaredIn: c.scope(declared[a.Node]),
			Name:       a.Name,
			Direction:  direction(a.Direction),
			IsResult:   a.IsResult,
			Type:       a.Type,
			Value:      c.expr(in, a.ValueID, a.value, a.Scope),
			Binding:    a.Binding,
			Optional:   a.Optional,
			Element:    c.element(a.Symbol),
			Scope:      c.scope(a.Scope),
			Shadowed:   a.Shadowed,
		})
	}
	return out
}

func (c *closer) inherited(list []Inherited) []bir.Inherited {
	var out []bir.Inherited
	for _, in := range list {
		out = append(out, bir.Inherited{Name: declName(in.decl), Body: c.scope(in.Body)})
	}
	return out
}

func (c *closer) connections(list []Connection) []bir.Connection {
	var out []bir.Connection
	for _, conn := range list {
		rec := bir.Connection{
			Name:          conn.Name,
			Variation:     conn.Variation,
			Variant:       conn.Variant,
			VariationDecl: c.element(conn.VariationDecl),
			Owner:         bir.OwnerBehavior,
			Scope:         c.scope(conn.Scope),
		}
		if conn.Owner == OwnerObject {
			rec.Owner = bir.OwnerObject
		}
		for _, end := range conn.Ends {
			rec.Ends = append(rec.Ends, bir.ConnectionEnd{
				Path:   end.Path,
				Target: c.tree(end.target, conn.Scope),
				Index:  c.tree(end.index, conn.Scope),
			})
		}
		out = append(out, rec)
	}
	return out
}

func (c *closer) statementOrder(o *StatementOrder) *bir.StatementOrder {
	if o == nil {
		return nil
	}
	return &bir.StatementOrder{
		Fixed:     o.fixed,
		Dependent: o.dependent,
		Shared:    o.shared,
		Before:    o.before,
		Skipped:   o.skipped,
		Sequenced: o.sequenced,
	}
}

func (c *closer) assignTarget(in closedBody, t *AssignTarget, scope *symbols.Scope) *bir.AssignTarget {
	if t == nil {
		return nil
	}
	return &bir.AssignTarget{Base: c.expr(in, t.BaseID, t.base, scope), Steps: t.Steps, Text: t.Text}
}

func (c *closer) block(in closedBody, b Block) *bir.Block {
	return &bir.Block{
		Statements: c.statements(in, b.Statements),
		Order:      c.statementOrder(b.Order),
		Scope:      c.scope(b.Scope),
		Flow:       c.flowRef(b.Graph),
		Own:        b.Own,
		Stated:     b.Stated,
	}
}

func (c *closer) statements(in closedBody, stmts []Statement) []bir.Statement {
	var out []bir.Statement
	for _, stmt := range stmts {
		out = append(out, c.statement(in, stmt))
	}
	return out
}

func (c *closer) statement(in closedBody, stmt Statement) bir.Statement {
	switch s := stmt.(type) {
	case Assert:
		rec := bir.Statement{Kind: bir.StmtAssert, Scope: c.scope(s.Scope), Element: c.element(s.Sym)}
		if s.Node != nil {
			rec.Name, _ = ast.EffectiveName(s.Node)
		}
		return rec
	case Assign:
		return bir.Statement{
			Kind:      bir.StmtAssign,
			Scope:     c.scope(s.Scope),
			Target:    s.Target,
			Qualified: s.Qualified,
			Owner:     c.element(s.Owner),
			Feature:   c.element(s.Feature),
			Chain:     c.assignTarget(in, s.Chain, s.Scope),
			Value:     c.expr(in, s.ValueID, s.value, s.Scope),
		}
	case Block:
		return bir.Statement{Kind: bir.StmtBlock, Scope: c.scope(s.Scope), Block: c.block(in, s)}
	case Declare:
		return bir.Statement{
			Kind:     bir.StmtDeclare,
			Scope:    c.scope(s.Scope),
			Name:     s.Name,
			Element:  c.element(s.Symbol),
			Value:    c.expr(in, s.ValueID, s.value, s.Scope),
			Binding:  s.Binding,
			BodyData: s.BodyData,
			Restated: s.Restated,
		}
	case DeclareUsage:
		return bir.Statement{Kind: bir.StmtDeclareUsage, Scope: c.scope(s.Scope), Name: s.Name}
	case Effect:
		return c.effect(in, s)
	case If:
		rec := bir.Statement{
			Kind:      bir.StmtIf,
			Scope:     c.scope(s.Scope),
			Condition: c.expr(in, s.ConditionID, s.condition, s.Scope),
			Then:      c.block(in, s.Then),
		}
		if s.Else != nil {
			rec.Else = c.block(in, *s.Else)
		}
		return rec
	case Loop:
		return bir.Statement{
			Kind:            bir.StmtLoop,
			Scope:           c.scope(s.Scope),
			Loop:            s.Kind.String(),
			Condition:       c.expr(in, s.ConditionID, s.condition, s.Scope),
			Until:           c.expr(in, s.UntilID, s.until, s.Scope),
			Variable:        s.Variable,
			VariableElement: c.element(s.VariableSymbol),
			Bound:           s.Bound,
			Collection:      c.expr(in, s.CollectionID, s.collection, s.Scope),
			Block:           c.block(in, s.Body),
			BodyAction:      c.element(s.BodyAction),
		}
	case Return:
		return bir.Statement{Kind: bir.StmtReturn, Scope: c.scope(s.Scope), Value: c.expr(in, s.ValueID, s.value, s.Scope)}
	case Send:
		return bir.Statement{
			Kind:          bir.StmtSend,
			Scope:         c.scope(s.Scope),
			Message:       c.expr(in, s.MessageID, s.message, s.Scope),
			Target:        s.Target,
			TargetElement: c.element(s.TargetSym),
			TargetPath:    s.TargetPath,
			TargetExpr:    c.expr(in, s.TargetExprID, s.targetExpr, s.Scope),
			IsVia:         s.IsVia,
			ViaSelf:       s.ViaSelf,
			Receiver:      s.Receiver,
			ReceiverPath:  s.ReceiverPath,
			ReceiverExpr:  c.expr(in, s.ReceiverExprID, s.receiverExpr, s.Scope),
		}
	case Unsupported:
		return bir.Statement{Kind: bir.StmtUnsupported, Scope: c.scope(s.Scope), Description: s.Description}
	}
	c.fail(fmt.Sprintf("a %T statement", stmt))
	return bir.Statement{}
}

var terminateTargets = [...]string{
	TerminateContaining: "containing",
	TerminateEnclosing:  "enclosing",
	TerminateNode:       "node",
	TerminateOccurrence: "occurrence",
}

// call closes the action a node or a perform statement names.
func (c *closer) call(call PerformedCall, ok bool, scope *symbols.Scope) *bir.Call {
	if !ok {
		return nil
	}
	rec := &bir.Call{Target: ast.QualifiedNameText(call.Target), Referenced: call.Referrer != nil}
	if call.Chain != nil {
		rec.Chain = c.tree(call.Chain, scope)
	}
	if call.Expr != nil {
		rec.Invoke = c.tree(call.Expr, scope)
	}
	return rec
}

// How an object flow carries its values, as the form spells it.
const (
	flowKindStreaming  = "streaming"
	flowKindSuccession = "succession"
)

var nodeForms = [...]string{
	FormInitial:   "initial",
	FormFinal:     "final",
	FormFork:      "fork",
	FormJoin:      "join",
	FormMerge:     "merge",
	FormDecision:  "decision",
	FormAction:    "action",
	FormUsage:     "usage",
	FormLoop:      "loop",
	FormIf:        "if",
	FormAssign:    "assign",
	FormSend:      "send",
	FormTerminate: "terminate",
}

func (c *closer) effect(in closedBody, s Effect) bir.Statement {
	rec := bir.Statement{
		Kind:       bir.StmtEffect,
		Scope:      c.scope(s.Scope),
		Effect:     s.Kind.String(),
		TargetExpr: c.expr(in, s.TargetExprID, s.targetExpr, s.Scope),
	}
	if s.Kind == EffectPerform {
		call, ok := StatementCall(s.Node)
		rec.Call = c.call(call, ok, s.Scope)
	}
	if s.Kind == EffectTerminate {
		if int(s.Terminates) >= len(terminateTargets) {
			c.fail(fmt.Sprintf("terminate target %d", s.Terminates))
			return rec
		}
		rec.Terminates = terminateTargets[s.Terminates]
	}
	if s.Target == nil {
		return rec
	}
	if in.flow != nil {
		if id, ok := in.flow.ids[s.Target]; ok {
			rec.TargetNode = bir.NodeID(id)
			return rec
		}
	}
	if name, ok := nodeName(s.Target); ok {
		rec.TargetName = name
		return rec
	}
	rec.Started = c.tree(s.Target, s.Scope)
	if chain, ok := s.Target.(*ast.FeatureChainExpr); ok && s.Started != nil {
		rec.StartedOn = c.expr(in, s.Started.Performer, chain.Operand, s.Scope)
	}
	return rec
}

// trigger is what an accept or a transition waits for, by the event its declaration states.
func (c *closer) trigger(in closedBody, event ast.Node, id program.ExprID, signal TypeName, subsets ast.Node, scope *symbols.Scope) *bir.Trigger {
	switch t := event.(type) {
	case nil:
		if !signal.Written() && subsets == nil {
			return nil
		}
		return &bir.Trigger{Kind: bir.TriggerAccept, Signal: signal.Notation(), Subsets: c.tree(subsets, scope)}
	case *ast.AcceptEvent:
		if !signal.Written() {
			signal = typeNameOf(t.SignalType)
		}
		rec := &bir.Trigger{Kind: bir.TriggerAccept, Signal: signal.Notation(), Subsets: c.tree(t.Subsets, scope)}
		if t.Payload != nil {
			rec.Payload, _ = ast.EffectiveName(t.Payload)
		}
		return rec
	case *ast.CallEvent:
		rec := &bir.Trigger{Kind: bir.TriggerCall, Operation: ast.QualifiedNameText(t.Operation)}
		for _, parameter := range t.Parameters {
			rec.Parameters = append(rec.Parameters, parameter.Text)
		}
		return rec
	case *ast.ChangeEvent:
		return &bir.Trigger{Kind: bir.TriggerChange, Expr: c.expr(in, id, t.Condition, scope)}
	case *ast.TimeEvent:
		kind := bir.TriggerAfter
		if t.Absolute {
			kind = bir.TriggerAt
		}
		return &bir.Trigger{Kind: kind, Expr: c.expr(in, id, t.Duration, scope)}
	}
	c.fail(fmt.Sprintf("a %T trigger", event))
	return nil
}

func (c *closer) performed(p *PerformedType) *bir.PerformedType {
	if p == nil {
		return nil
	}
	return &bir.PerformedType{Target: p.Target, Referrer: p.Referrer, Scope: c.scope(p.Scope)}
}

func nodeNames(nodes []ast.Node) []string {
	var out []string
	for _, node := range nodes {
		name, _ := nodeName(node)
		out = append(out, name)
	}
	return out
}

func (c *closer) pinBindings(in closedBody, bindings []PinBinding) []bir.PinBinding {
	var out []bir.PinBinding
	for _, b := range bindings {
		if b.InitializerOnly {
			continue
		}
		rec := bir.PinBinding{
			Node:            bir.NodeID(b.NodeID),
			Path:            nodeNames(b.path),
			Pin:             b.Pin,
			Other:           c.expr(in, b.OtherID, b.other, b.Scope),
			OtherNode:       bir.NodeID(b.OtherNodeID),
			OtherPath:       nodeNames(b.otherPath),
			OtherPin:        b.OtherPin,
			OtherChain:      c.assignTarget(in, b.OtherChain, b.Scope),
			OtherFeature:    b.OtherFeature,
			OtherOwner:      c.element(b.OtherOwner),
			OtherFeatureSym: c.element(b.OtherFeatureSym),
			OtherParameter:  b.OtherParameter,
			PinElement:      c.element(b.PinSym),
			Scope:           c.scope(b.Scope),
			FromValue:       b.FromValue,
			Name:            b.DeclaredName,
		}
		for _, owner := range b.OtherOwnerConstraints {
			rec.OtherOwnerConstraints = append(rec.OtherOwnerConstraints, c.element(owner))
		}
		out = append(out, rec)
	}
	return out
}

func (c *closer) binding(in closedBody, b Binding) bir.Binding {
	rec := bir.Binding{
		Scope:        c.scope(b.Scope),
		Element:      c.element(b.Sym),
		Origin:       closedOrigin(b.Origin),
		Multiplicity: c.multiplicity(b.multiplicity, b.Scope),
	}
	for i, end := range b.Ends {
		out := bir.BindingEnd{
			Path:         end.Path,
			Expr:         c.expr(in, end.ExprID, end.expr, b.Scope),
			Index:        c.expr(in, end.IndexID, end.index, b.Scope),
			Multiplicity: c.multiplicity(end.multiplicity, b.Scope),
			Default:      end.Default,
		}
		for _, hop := range end.Via {
			out.Via = append(out.Via, bir.Hop{Feature: hop.Feature, Anonymous: hop.Anonymous != nil})
		}
		rec.Ends[i] = out
	}
	return rec
}

// declaredIn is the scope an inherited declaration of the flow was written in, 0 for the flow's own.
func (c *closer) declaredIn(g *ActionGraph, decl ast.Node) bir.ScopeRef {
	if decl == nil {
		return 0
	}
	return c.scope(g.declaredIn[decl])
}

func (c *closer) flow(g *ActionGraph) bir.Flow {
	in := closedBody{table: g.Exprs, flow: g}
	rec := bir.Flow{
		Scope:            c.scope(g.Scope),
		Expressions:      c.table(g.Exprs),
		Attributes:       c.attributes(in, g.Attributes, nil),
		Parameters:       c.features(in, g.Parameters),
		Nodes:            make([]bir.Node, 0, g.NodeCount()),
		Initial:          bir.NodeID(g.initial),
		Bindings:         c.pinBindings(in, g.Bindings),
		ValueBindings:    c.pinBindings(in, g.ValueBindings),
		Enclosing:        c.flowRef(g.Enclosing),
		Connections:      c.connections(g.Connections),
		UnstatedCaseFlow: g.UnstatedCaseFlow,
		Inherited:        c.inherited(g.inherited),
	}
	if g.Enclosing != nil {
		rec.EnclosingNode = uint32(g.enclosingNode)
	}
	if g.Invalid != nil {
		rec.Invalid = g.Invalid.Error()
	}
	for _, id := range g.concurrent {
		rec.Concurrent = append(rec.Concurrent, bir.NodeID(id))
	}
	for _, id := range g.finals {
		rec.Finals = append(rec.Finals, bir.NodeID(id))
	}
	for _, own := range g.OwnBindings {
		rec.OwnBindings = append(rec.OwnBindings, bir.OwnBinding{
			Ends:    own.Ends,
			In:      [2]bir.ScopeRef{c.scope(own.In[0]), c.scope(own.In[1])},
			Binding: c.binding(in, own.Binding),
		})
	}
	for _, general := range g.generals {
		rec.Generals = append(rec.Generals, c.scope(general))
	}
	gates := g.gates()
	for id := 1; id < len(g.nodes); id++ {
		rec.Nodes = append(rec.Nodes, c.node(g, in, program.NodeID(tableIndex(id)), gates))
	}
	return rec
}

// gates maps each declared succession of the flow to where it stands.
func (g *ActionGraph) gates() map[ast.Node]bir.EdgeRef {
	gates := make(map[ast.Node]bir.EdgeRef)
	for id := 1; id < len(g.nodes); id++ {
		for i, edge := range g.nodes[id].edges {
			if edge.decl != nil {
				if _, taken := gates[edge.decl]; !taken {
					gates[edge.decl] = bir.EdgeRef{Node: bir.NodeID(tableIndex(id)), Edge: tableIndex(i + 1)}
				}
			}
		}
	}
	return gates
}

func gateOf(gates map[ast.Node]bir.EdgeRef, gate ast.Node) *bir.EdgeRef {
	if ref, ok := gates[gate]; ok {
		return &ref
	}
	return nil
}

func (c *closer) node(g *ActionGraph, in closedBody, id program.NodeID, gates map[ast.Node]bir.EdgeRef) bir.Node {
	n := &g.nodes[id]
	decl := g.Provenance.Node(id)
	scope := g.DeclScope(decl)
	rec := bir.Node{
		DeclaredIn:   c.declaredIn(g, decl),
		Multiplicity: c.multiplicity(n.multiplicity, scope),
		Body:         c.statements(in, n.body),
		Features:     c.features(in, n.features),
		Scope:        c.scope(n.scope),
		StatementRun: n.statementRun,
		Order:        c.statementOrder(n.order),
		Performs:     c.performed(n.performs),
		MergedType:   c.performed(n.mergedType),
	}
	if int(id) < len(g.Kinds) {
		rec.Kind = g.Kinds[id].String()
	}
	rec.Form = nodeForms[g.FormOf(id)]
	rec.CaseNode = g.CaseNode(id)
	// A usage performs as a nested action only when it is one, or a case; any other
	// usage standing as a node runs its statements, whatever types it.
	switch n := decl.(type) {
	case *ast.Usage:
		if n.Kind.IsAction() || rec.CaseNode {
			call, ok := UsageCall(n)
			rec.Call = c.call(call, ok, scope)
		}
	case *ast.ActionExecutionNode:
		call, ok := StatementCall(n)
		rec.Call = c.call(call, ok, scope)
	}
	if action, ok := decl.(*ast.ActionExecutionNode); ok {
		rec.Expression = c.tree(action.Expression, g.Scope)
	}
	if int(id) < len(g.Origins) {
		rec.Origin = closedOrigin(g.Origins[id])
	}
	for _, edge := range n.edges {
		at := g.DeclScope(edge.decl)
		out := bir.Edge{
			Target:             bir.NodeID(edge.TargetID),
			Guard:              c.expr(in, edge.GuardID, edge.guard, at),
			Implicit:           edge.decl == nil,
			DeclaredIn:         c.declaredIn(g, edge.decl),
			Name:               edge.Name,
			SourceMultiplicity: c.multiplicity(edge.sourceMultiplicity, at),
			TargetMultiplicity: c.multiplicity(edge.targetMultiplicity, at),
			DeclaredOrder:      edge.DeclaredOrder,
			Carries:            edge.Carries,
			Flow:               edge.Flow,
			Gated:              edge.gate != nil,
			Gate:               gateOf(gates, edge.gate),
			Else:               edge.Else,
		}
		if p := edge.Probability; p != nil {
			out.Probability = c.expr(in, p.ExprID, p.expr, at)
		}
		rec.Edges = append(rec.Edges, out)
	}
	for _, flow := range n.flows {
		kind := flowKindStreaming
		if flow.Kind == FlowSuccession {
			kind = flowKindSuccession
		}
		rec.Flows = append(rec.Flows, bir.ObjectFlow{
			Name:       flow.Name,
			SourcePin:  flow.SourcePin,
			TargetPin:  flow.TargetPin,
			Target:     bir.NodeID(flow.TargetID),
			Kind:       kind,
			Implicit:   flow.decl == nil,
			DeclaredIn: c.declaredIn(g, flow.decl),
			Gated:      flow.gate != nil,
			Gate:       gateOf(gates, flow.gate),
		})
	}
	if a := n.accept; a != nil {
		rec.Accept = &bir.Accept{
			ParamName: a.ParamName,
			ViaPort:   a.ViaPort,
			ViaSelf:   a.ViaSelf,
			Trigger:   c.acceptTrigger(in, a),
			Scope:     c.scope(a.Scope),
			Keeper:    a.Keeper,
			Payload:   c.element(a.Payload),
		}
	}
	if sub := n.subflow; sub != nil {
		flow, err := sub.Unfold()
		out := &bir.Subflow{Flow: c.flowRef(flow), Deferred: sub.Deferred != nil}
		if err != nil {
			out.Error = err.Error()
		}
		rec.Subflow = out
	}
	for _, block := range g.BlockNodesOf(id) {
		rec.BlockNodes = append(rec.BlockNodes, bir.NodeRef{Flow: c.flowRef(block.Graph), Node: bir.NodeID(block.ID)})
	}
	return rec
}

// acceptTrigger is an accept's trigger with the type and the event feature the record keeps beside it.
func (c *closer) acceptTrigger(in closedBody, a *Accept) *bir.Trigger {
	t := c.trigger(in, a.trigger, a.TriggerExprID, a.SignalType, a.subsets, a.Scope)
	if t == nil || t.Kind != bir.TriggerAccept {
		return t
	}
	if t.Signal == "" {
		t.Signal = a.SignalType.Notation()
	}
	if t.Subsets == nil {
		t.Subsets = c.tree(a.subsets, a.Scope)
	}
	return t
}

func (c *closer) machine(g *StateGraph) *bir.Machine {
	in := closedBody{table: g.Exprs}
	entries := g.EntryTransitionList()
	entryIDs := make(map[*EntryTransition]bir.EntryID, len(entries))
	for i, entry := range entries {
		if _, seen := entryIDs[entry]; !seen {
			entryIDs[entry] = bir.EntryID(tableIndex(i + 1))
		}
	}
	m := &machineCloser{closer: c, g: g, in: in, entryIDs: entryIDs, declared: make(map[ast.Node]bir.TransitionID)}
	for id, t := range g.TransitionList() {
		if _, taken := m.declared[t.decl]; t.decl != nil && !taken {
			m.declared[t.decl] = bir.TransitionID(tableIndex(id + 1))
		}
	}
	rec := &bir.Machine{
		Scope:           c.scope(g.Scope),
		Expressions:     c.table(g.Exprs),
		Attributes:      c.attributes(in, g.Attributes, g.attributeScope),
		Parallel:        g.MachineParallel,
		State:           bir.StateID(g.machineID),
		Initial:         bir.StateID(g.initial),
		BodyEntries:     m.entries(g.bodyEntries),
		RunToCompletion: m.runToCompletion(g.machineRTC),
		Connections:     c.connections(g.Connections),
		Inherited:       c.inherited(g.inherited),
	}
	for _, id := range g.stateOrder {
		rec.StateOrder = append(rec.StateOrder, bir.StateID(id))
	}
	for _, id := range g.pseudoOrder {
		rec.PseudoOrder = append(rec.PseudoOrder, bir.PseudoID(id))
	}
	for _, id := range g.compositeOrder {
		rec.CompositeOrder = append(rec.CompositeOrder, bir.StateID(id))
	}
	for _, id := range g.topRegions {
		rec.TopRegions = append(rec.TopRegions, bir.RegionID(id))
	}
	for id := 1; id < len(g.states); id++ {
		rec.States = append(rec.States, m.state(id))
	}
	for id := 1; id < len(g.regions); id++ {
		r := &g.regions[id]
		out := bir.Region{
			Owner:   bir.StateID(r.owner),
			Initial: bir.StateID(r.initial),
			State:   bir.StateID(r.state),
			Entries: m.entries(r.entries),
		}
		if id < len(g.RegionOrigins) {
			out.Origin = closedOrigin(g.RegionOrigins[id])
		}
		for _, fork := range r.forks {
			out.Forks = append(out.Forks, bir.PseudoID(fork))
		}
		rec.Regions = append(rec.Regions, out)
	}
	for id := 1; id < len(g.pseudos); id++ {
		rec.Pseudostates = append(rec.Pseudostates, m.pseudo(id))
	}
	for i := range g.terminates {
		t := &g.terminates[i]
		out := bir.Terminate{
			Owner:       bir.StateID(t.owner),
			Completion:  bir.StateID(t.completion),
			Transitions: m.transitions(t.transitions),
		}
		if t.usage != nil {
			out.Name, _ = ast.EffectiveName(t.usage)
		}
		if t.behavior != nil {
			behavior := m.behavior(*t.behavior)
			out.Behavior = &behavior
		}
		rec.Terminates = append(rec.Terminates, out)
	}
	for id, t := range g.TransitionList() {
		rec.Transitions = append(rec.Transitions, m.transition(id+1, t))
	}
	for _, entry := range entries {
		rec.EntryTransitions = append(rec.EntryTransitions, bir.EntryTransition{
			Origin:     closedOrigin(entry.Origin),
			Guard:      c.expr(in, entry.GuardID, entry.guard, entry.Scope),
			Target:     bir.StateID(entry.TargetID),
			Via:        bir.PseudoID(entry.ViaID),
			Effect:     m.behaviors(entry.Effect),
			Scope:      c.scope(entry.Scope),
			SourceText: entry.SourceText,
		})
	}
	return rec
}

// machineCloser closes the records of one machine.
type machineCloser struct {
	*closer
	g        *StateGraph
	in       closedBody
	entryIDs map[*EntryTransition]bir.EntryID
	// declared is the transition each transition declaration lowered to.
	declared map[ast.Node]bir.TransitionID
	// groups numbers the trigger keys met so far.
	groups map[string]uint32
}

func (m *machineCloser) entries(list []*EntryTransition) []bir.EntryID {
	var out []bir.EntryID
	for _, entry := range list {
		out = append(out, m.entryIDs[entry])
	}
	return out
}

func (m *machineCloser) transitions(list []*Transition) []bir.TransitionID {
	var out []bir.TransitionID
	for _, t := range list {
		out = append(out, bir.TransitionID(m.g.TransID[t]))
	}
	return out
}

func (m *machineCloser) runToCompletion(rtc RunToCompletion) *bir.RunToCompletion {
	if rtc == (RunToCompletion{}) {
		return nil
	}
	return &bir.RunToCompletion{
		Value:      m.expr(m.in, rtc.ValueID, rtc.value, rtc.ValueScope),
		ValueScope: m.scope(rtc.ValueScope),
		ValueOwner: bir.StateID(m.g.idOf[rtc.valueOwner]),
		Scope:      bir.StateID(m.g.idOf[rtc.scope]),
	}
}

func (m *machineCloser) state(id int) bir.State {
	s := &m.g.states[id]
	rec := bir.State{
		Parent:          bir.StateID(s.parent),
		Region:          bir.RegionID(s.region),
		HiddenRegion:    bir.RegionID(s.hiddenRegion),
		Hidden:          s.hidden,
		Parallel:        s.parallel,
		Completing:      s.completing,
		Initial:         s.initial,
		Scope:           m.scope(s.scope),
		Attributes:      m.attributes(m.in, s.attributes, m.g.attributeScope),
		RunToCompletion: m.runToCompletion(s.rtc),
		Transitions:     m.transitions(s.transitions),
		Entries:         m.entries(s.entries),
	}
	if id < len(m.g.Origins) {
		rec.Origin = closedOrigin(m.g.Origins[id])
	}
	for _, region := range s.regions {
		rec.Regions = append(rec.Regions, bir.RegionID(region))
	}
	if b := s.behaviors; b != nil {
		rec.Entry, rec.Do, rec.Exit = m.behaviors(b.Entry), m.behaviors(b.Do), m.behaviors(b.Exit)
	}
	return rec
}

func (m *machineCloser) pseudo(id int) bir.Pseudostate {
	p := &m.g.pseudos[id]
	rec := bir.Pseudostate{
		Owner:       bir.StateID(p.owner),
		Region:      bir.RegionID(p.region),
		Transitions: m.transitions(p.transitions),
	}
	if id < len(m.g.PseudoOrigins) {
		rec.Origin = closedOrigin(m.g.PseudoOrigins[id])
	}
	if p.fork != nil {
		plan := &bir.ForkPlan{Owner: bir.StateID(m.g.idOf[p.fork.owner])}
		for region, t := range p.fork.branches {
			plan.Branches = append(plan.Branches, m.branch(region, t))
		}
		slices.SortFunc(plan.Branches, func(a, b bir.PlanBranch) int {
			return cmp.Or(cmp.Compare(a.Region, b.Region), cmp.Compare(a.Transition, b.Transition))
		})
		rec.Fork = plan
	}
	if p.join != nil {
		plan := &bir.JoinPlan{Owner: bir.StateID(m.g.idOf[p.join.owner])}
		for t, region := range p.join.Regions {
			plan.Branches = append(plan.Branches, m.branch(region, t))
		}
		slices.SortFunc(plan.Branches, func(a, b bir.PlanBranch) int {
			return cmp.Or(cmp.Compare(a.Transition, b.Transition), cmp.Compare(a.Region, b.Region))
		})
		rec.Join = plan
	}
	return rec
}

func (m *machineCloser) branch(region *ast.StateRegion, t *Transition) bir.PlanBranch {
	return bir.PlanBranch{Region: bir.RegionID(m.g.regionIDOf[region]), Transition: bir.TransitionID(m.g.TransID[t])}
}

// group numbers a transition's trigger key in the order the walk first meets each key.
func (m *machineCloser) group(t *Transition) uint32 {
	key := TriggerKey(t)
	if key == "" {
		return 0
	}
	if at, ok := m.groups[key]; ok {
		return at
	}
	if m.groups == nil {
		m.groups = make(map[string]uint32)
	}
	at := tableIndex(len(m.groups) + 1)
	m.groups[key] = at
	return at
}

func closedVertex(ref program.VertexRef) *bir.VertexRef {
	if ref.IsZero() {
		return nil
	}
	return &bir.VertexRef{Kind: ref.Kind.String(), Index: ref.Index}
}

func (m *machineCloser) transition(id int, t *Transition) bir.Transition {
	rec := bir.Transition{
		Name:      t.Name,
		Source:    closedVertex(t.SourceRef),
		Target:    closedVertex(t.TargetRef),
		Owner:     bir.StateID(t.OwnerID),
		Trigger:   m.trigger(m.in, t.trigger, t.TriggerExprID, t.SignalType, nil, t.Scope),
		Accepted:  t.Accepted,
		Guard:     m.expr(m.in, t.GuardID, t.guard, t.Scope),
		Effect:    m.behaviors(t.Effect),
		Via:       t.Via,
		ViaSelf:   t.ViaSelf,
		Scope:     m.scope(t.Scope),
		BodyScope: m.scope(t.BodyScope),
		Group:     m.group(t),
	}
	if id < len(m.g.TransOrigins) {
		rec.Origin = closedOrigin(m.g.TransOrigins[id])
	}
	if p := t.Probability; p != nil {
		rec.Probability = m.expr(m.in, p.ExprID, p.expr, t.Scope)
	}
	return rec
}

func (m *machineCloser) behaviors(list []StateBehavior) []bir.Behavior {
	var out []bir.Behavior
	for _, b := range list {
		out = append(out, m.behavior(b))
	}
	return out
}

func (m *machineCloser) behavior(b StateBehavior) bir.Behavior {
	rec := bir.Behavior{
		Name:         b.Name,
		Body:         m.statements(m.in, b.Body),
		Nodes:        nodeNames(b.nodes),
		Multiplicity: m.multiplicity(b.multiplicity, b.Scope),
		Scope:        m.scope(b.Scope),
		Owner:        bir.StateID(b.OwnerID),
		Features:     m.features(m.in, m.g.BehaviorFeatures(b)),
		Stepped:      b.block != nil,
		Ordered:      b.Ordered,
	}
	for i, node := range b.nodes {
		if mult := b.multiplicities[node]; mult != nil {
			rec.NodeCounts = append(rec.NodeCounts, bir.NodeCount{Node: tableIndex(i + 1), Multiplicity: *m.multiplicity(mult, b.Scope)})
		}
	}
	rec.Block = m.declared[b.block]
	return rec
}
