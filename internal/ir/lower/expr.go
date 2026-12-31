package lower

import (
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ExprTable is a table of lowered expressions by id, index zero "none".
type ExprTable struct {
	// mu guards entries and interned: a graph's table is interned into on demand.
	mu      sync.RWMutex
	entries []*ExprEntry
	// resolver resolves the names of the expressions interned; nil leaves them to the run.
	resolver *resolve.Resolver
	// interned is the id of each expression interned, by its node and scope: one
	// record however many payloads state the same expression.
	interned map[internedExpr]program.ExprID
}

type internedExpr struct {
	node  ast.Node
	scope *symbols.Scope
}

// NewExprTable is an empty table whose interned expressions resolve with resolver.
func NewExprTable(resolver *resolve.Resolver) *ExprTable {
	return &ExprTable{resolver: resolver}
}

// Intern lowers node, written in scope, and gives it an id; 0 for no node or no table.
func (t *ExprTable) Intern(node ast.Node, scope *symbols.Scope) program.ExprID {
	if t == nil || node == nil {
		return 0
	}
	key := internedExpr{node: node, scope: scope}
	t.mu.Lock()
	defer t.mu.Unlock()
	if id, ok := t.interned[key]; ok {
		return id
	}
	id := t.lower(node, scope, t.resolver)
	if t.interned == nil {
		t.interned = make(map[internedExpr]program.ExprID)
	}
	t.interned[key] = id
	return id
}

// ExprEntry is one lowered expression with where it came from beside it.
type ExprEntry struct {
	program.Expr
	// Tree is the syntax the expression was lowered from.
	Tree ast.Node
	// Scope is where its names were resolved: the only scope its symbols answer for.
	Scope *symbols.Scope
	// Operands are the entries behind Args, in order.
	Operands []*ExprEntry
	// Answer is the entry behind Result, nil for none.
	Answer *ExprEntry
	// Within is where an ExprBody declares its parameters and members and resolves its
	// result: Scope for a body declaring none, nil for any other expression.
	Within *symbols.Scope
}

// Entry is the expression behind an id with its tree and scope, nil for none.
func (t *ExprTable) Entry(id program.ExprID) *ExprEntry {
	if t == nil {
		return nil
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	if int(id) >= len(t.entries) {
		return nil
	}
	return t.entries[id]
}

// Each visits the table's expressions in id order; it stops where visit answers false.
func (t *ExprTable) Each(visit func(*ExprEntry) bool) {
	if t == nil {
		return
	}
	t.mu.RLock()
	entries := t.entries
	t.mu.RUnlock()
	for _, entry := range entries {
		if entry != nil && !visit(entry) {
			return
		}
	}
}

// At is the lowered expression behind an id, nil for none.
func (t *ExprTable) At(id program.ExprID) *program.Expr {
	if entry := t.Entry(id); entry != nil {
		return &entry.Expr
	}
	return nil
}

// Tree is the syntax the expression behind an id was lowered from, nil for none.
func (t *ExprTable) Tree(id program.ExprID) ast.Node {
	if entry := t.Entry(id); entry != nil {
		return entry.Tree
	}
	return nil
}

// LowerExpr lowers the expression node, written in scope, into a table of its
// own: every name it reads is resolved here, once, and recorded beside its spelling.
func LowerExpr(node ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) (*ExprTable, program.ExprID) {
	table := &ExprTable{}
	return table, table.Lower(node, scope, resolver)
}

// ExpressionReader is parse followed by lowering in the scope the text is read in: what
// a frontend installs on a runtime model, which neither parses nor lowers.
func ExpressionReader(parse func(origin, text string) (ast.Node, bool), resolver *resolve.Resolver) func(origin, text string, scope *symbols.Scope) (*ExprTable, program.ExprID, bool) {
	return func(origin, text string, scope *symbols.Scope) (*ExprTable, program.ExprID, bool) {
		node, ok := parse(origin, text)
		if !ok {
			return nil, 0, false
		}
		table, id := LowerExpr(node, scope, resolver)
		return table, id, true
	}
}

// Lower adds the expression node, written in scope, to the table and returns its
// id. It never fails: a name resolving to nothing is for the run reading it to report.
func (t *ExprTable) Lower(node ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) program.ExprID {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.lower(node, scope, resolver)
}

// lower is Lower for a caller holding the table's lock.
func (t *ExprTable) lower(node ast.Node, scope *symbols.Scope, resolver *resolve.Resolver) program.ExprID {
	l := exprLowering{table: t, scope: scope, resolver: resolver, doc: symbols.DocNameOf(scope)}
	return l.lower(node)
}

// exprLowering lowers the expressions of one tree, all written in one scope.
type exprLowering struct {
	table    *ExprTable
	scope    *symbols.Scope
	resolver *resolve.Resolver
	doc      string
	// shared are the operands two records read, by node: the id of each once lowered, none before.
	shared map[ast.Node]program.ExprID
}

// lower appends the record of node, then those of its operands; a shared operand has one record.
func (l *exprLowering) lower(node ast.Node) program.ExprID {
	t := l.table
	pending, isShared := l.shared[node]
	if pending != 0 {
		return pending
	}
	if len(t.entries) == 0 {
		t.entries = make([]*ExprEntry, 1, 4)
	}
	entry := &ExprEntry{Tree: node, Scope: l.scope}
	id := program.ExprID(tableIndex(len(t.entries)))
	t.entries = append(t.entries, entry)
	if isShared {
		l.shared[node] = id
	}
	expr := &entry.Expr
	expr.Origin.Doc = l.doc
	var operands []ast.Node
	switch n := node.(type) {
	case *ast.LiteralInteger:
		expr.Kind, expr.Text = program.ExprInt, n.Value
		expr.Const, _ = semantics.ParseInteger(n.Value)
	case *ast.LiteralReal:
		// A literal beyond the default budget is left for a run granted more to read.
		expr.Kind, expr.Text = program.ExprReal, n.Value
		expr.Const, _ = semantics.ParseRational(n.Value, semantics.DefaultMaxIntegerBits)
	case *ast.LiteralBool:
		expr.Kind, expr.Const = program.ExprBool, semantics.Value{Kind: semantics.ValBool, Bool: n.Value}
	case *ast.LiteralString:
		expr.Kind, expr.Text = program.ExprString, source.StringValue(n.Value)
	case *ast.LiteralInfinity:
		expr.Kind, expr.Const = program.ExprInfinity, semantics.Value{Kind: semantics.ValInfinity}
	case *ast.NullExpr:
		expr.Kind = program.ExprNull
	case *ast.FeatureReference:
		expr.Kind = program.ExprRef
		if n == nil {
			return id
		}
		l.reference(expr, n.Name)
	case *ast.QualifiedName:
		expr.Kind = program.ExprRef
		l.reference(expr, n)
	case *ast.FeatureChainExpr:
		expr.Kind = program.ExprChain
		if n == nil {
			return id
		}
		if n.Member != nil && len(n.Member.Parts) > 0 {
			base, parts := ast.FeatureChainBase(n)
			operands, expr.Chain = []ast.Node{base}, spelled(parts)
		}
	case *ast.OperatorExpr:
		expr.Kind, expr.Op, operands = program.ExprOp, OperatorOf(n.Operator), n.Operands
		if n.TypeRef != nil {
			l.typeRef(&expr.Ref, n.TypeRef)
		}
	case *ast.SequenceExpr:
		expr.Kind, operands = program.ExprSequence, n.Elements
	case *ast.IndexExpr:
		expr.Kind, expr.Bracket, operands = program.ExprIndex, n.Bracket, []ast.Node{n.Operand, n.Index}
	case *ast.CollectExpr:
		expr.Kind, operands = program.ExprCollect, []ast.Node{n.Operand, n.Body}
	case *ast.SelectExpr:
		expr.Kind, operands = program.ExprSelect, []ast.Node{n.Operand, n.Body}
	case *ast.InvocationExpr:
		expr.Kind = program.ExprInvoke
		operands = l.invocation(expr, n)
	case *ast.ConstructorExpr:
		expr.Kind = program.ExprConstruct
		written(&expr.Ref, n.Type)
		operands = l.arguments(expr, n.Args, n.NamedArgs)
	case *ast.BodyExpr:
		expr.Kind = program.ExprBody
		l.body(entry, n)
	case *ast.MetadataAccessExpr:
		expr.Kind = program.ExprMetadata
		written(&expr.Ref, n.Ref)
	case nil:
		return id
	}
	expr.Origin.Span = node.Span()
	if n := len(operands); n > 0 {
		expr.Args, entry.Operands = make([]program.ExprID, 0, n), make([]*ExprEntry, 0, n)
	}
	for _, operand := range operands {
		arg := l.lower(operand)
		expr.Args = append(expr.Args, arg)
		entry.Operands = append(entry.Operands, t.entries[arg])
	}
	return id
}

// body records the shape of a body expression: its parameters by name, and its
// result lowered in the scope they are declared in, beside the body rather than under it.
func (l *exprLowering) body(entry *ExprEntry, n *ast.BodyExpr) {
	entry.Params = make([]program.SymbolRef, len(n.Params))
	for i := range n.Params {
		entry.Params[i].Name, entry.Params[i].Span = n.Params[i].Name, n.Params[i].Span
	}
	entry.Locals = len(n.Members)
	entry.Within = l.scope
	if inner := symbols.BodyExprScope(l.scope, n); inner != nil {
		entry.Within = inner
	}
	if n.Result == nil {
		return
	}
	entry.Result = l.table.lower(n.Result, entry.Within, l.resolver)
	entry.Answer = l.table.entries[entry.Result]
}

// invocation records what a call applies and returns its operands: the receiver of
// `x->F(a)` first, or for `x.f(a)` the chain applied and what its last member is read from.
func (l *exprLowering) invocation(expr *program.Expr, n *ast.InvocationExpr) []ast.Node {
	written(&expr.Ref, n.Type)
	if n.Type != nil && len(n.Type.Parts) > 1 {
		expr.Path = spelled(n.Type.Parts)
	}
	var operands []ast.Node
	if chain := semantics.ChainCallee(n); chain != nil {
		expr.Applied = true
		operands = []ast.Node{chain, chain.Operand}
		// Both read the chain's first operand, which is lowered once however deep the calls nest.
		if chain.Member != nil && len(chain.Member.Parts) > 0 {
			l.share(ast.FeatureChainBase(chain))
		}
	} else if n.Operand != nil {
		expr.Receiver = true
		operands = []ast.Node{n.Operand}
	}
	return append(operands, l.arguments(expr, n.Args, n.NamedArgs)...)
}

// share marks node as an operand two records read. The segments are FeatureChainBase's, unused.
func (l *exprLowering) share(node ast.Node, _ []ast.NameSegment) {
	if node == nil {
		return
	}
	if l.shared == nil {
		l.shared = map[ast.Node]program.ExprID{}
	}
	if _, ok := l.shared[node]; !ok {
		l.shared[node] = 0
	}
}

// arguments records the labels of an argument list and returns the arguments as
// written, those bound by position before those bound by name.
func (l *exprLowering) arguments(expr *program.Expr, args []ast.Node, named []ast.NamedArg) []ast.Node {
	operands := append([]ast.Node(nil), args...)
	if len(named) == 0 {
		return operands
	}
	expr.Named = make([]program.SymbolRef, len(named))
	for i, arg := range named {
		written(&expr.Named[i], arg.Name)
		operands = append(operands, arg.Value)
	}
	return operands
}

// written records a name as spelled, for the run to resolve.
func written(ref *program.SymbolRef, qn *ast.QualifiedName) {
	if qn == nil || len(qn.Parts) == 0 {
		return
	}
	ref.Name, ref.Span = qn.Text(), qn.Span()
}

// typeRef records the type an operator names (`x as T`, `x istype T`), resolved
// as a reference written in the scope is.
func (l *exprLowering) typeRef(ref *program.SymbolRef, qn *ast.QualifiedName) {
	ref.Name, ref.Span = qn.Text(), qn.Span()
	if l.resolver == nil {
		return
	}
	if sym, ok := l.resolver.ResolveQualified(l.scope, qn); ok {
		ref.Sym = sym
	}
}

// spelled is the segments of a name as written, each for the run to resolve.
func spelled(parts []ast.NameSegment) []program.SymbolRef {
	refs := make([]program.SymbolRef, len(parts))
	for i, part := range parts {
		refs[i].Name, refs[i].Span = part.Text, part.Span
	}
	return refs
}

// reference records a name read as what it names: a simple name by the lookup an
// evaluator makes outward from the scope, a qualified one by reading it there.
func (l *exprLowering) reference(expr *program.Expr, qn *ast.QualifiedName) {
	if qn == nil || len(qn.Parts) == 0 {
		return
	}
	expr.Global = qn.Global
	expr.Ref.Name, expr.Ref.Span = qn.Text(), qn.Span()
	if len(qn.Parts) == 1 {
		if l.resolver != nil && l.scope != nil {
			if sym, ok := l.resolver.LookupName(l.scope, expr.Ref.Name); ok {
				expr.Ref.Sym = sym
			}
		}
		return
	}
	// A qualified name keeps its segments, each resolved as far as the name reaches.
	expr.Path = spelled(qn.Parts)
	if l.resolver == nil {
		return
	}
	reading := l.resolver.ReadQualified(l.scope, qn)
	if sym, ok := reading.Symbol(); ok {
		expr.Ref.Sym = sym
	}
	for i := range expr.Path {
		expr.Path[i].Sym, _ = reading.Part(i)
	}
}

// OperatorOf is the IR's operator for the syntax tree's, which it mirrors by number.
func OperatorOf(kind ast.OperatorKind) program.Operator {
	return program.Operator(kind) // #nosec G115 -- the ladder has far fewer than 256 operators
}

// OperatorKindOf is the syntax tree's operator for the IR's.
func OperatorKindOf(op program.Operator) ast.OperatorKind {
	return ast.OperatorKind(op)
}
