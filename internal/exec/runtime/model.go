package runtime

import (
	"errors"
	"sort"
	"sync"

	"github.com/Open-MBEE/OpenSysML/internal/ir/lower"
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// errNoArgumentTyper reports a call reached on a semantic model with no argument
// typing installed: the run would select among overloads by arity alone, weaker
// than the checker did, so it selects nothing.
var errNoArgumentTyper = errors.New("no argument typing installed on the semantic model")

// selectCall is the declaration e calls in scope as the checker selects it, from the
// semantic model's typing of the arguments; errNoArgumentTyper when none is installed.
func (m *Model) selectCall(scope *symbols.Scope, e *ast.InvocationExpr, performs semantics.Performs) (*semantics.InvocationSelection, error) {
	if !m.semantics.HasArgumentTyper() {
		return nil, errNoArgumentTyper
	}
	return m.semantics.SelectCall(scope, e, performs), nil
}

// Model is the model-derived part of execution: the semantic model and resolver a
// run reads, and what is memoized from them — calc shapes, write targets,
// invocation targets, literal values, effective features, the behaviors a type
// binds — which the model fixes and no run changes. Every context built over one
// Model reuses it, so a run pays for none of it again; the run-derived state, what
// a run creates and a snapshot captures, is the Context's.
//
// The memo tables fill lazily into plain maps, as the resolver's and the semantic
// model's do, so a Model is for one goroutine at a time: one per analysis worker.
type Model struct {
	semantics *semantics.Model
	resolver  *resolve.Resolver

	features map[*symbols.Symbol][]EffectiveFeature
	// bodyFeatures memoizes loopBodyFeatures by the scope of the loop's body.
	bodyFeatures map[*symbols.Scope][]EffectiveFeature
	// effectiveTypes memoizes effectiveTypes by feature symbol.
	effectiveTypes map[*symbols.Symbol][]*symbols.Symbol
	// declaresChains memoizes, by type, whether it or a member source of it
	// declares a nested redefinition chain (see pendingNestedRedefinitions).
	declaresChains map[*symbols.Symbol]bool
	// chainHosts memoizes isChainHost by feature symbol (see hostsChain).
	chainHosts map[*symbols.Symbol]bool

	// arrayFeatures memoizes the declarations of Collections::Array's features
	// by name; see arrayFeatureSymbols.
	arrayFeatures map[*symbols.Symbol]string

	// frameFeatures memoizes the declarations of the MeasurementReferences features
	// a coordinate frame, scale or transformation is read by; see frameFeatureSymbols.
	frameFeatures map[*symbols.Symbol]string

	// denotedFeatures memoizes, per type, the name of its feature each declared
	// feature symbol denotes on an object of that type: itself or a redefinition.
	denotedFeatures map[*symbols.Symbol]map[*symbols.Symbol]string

	// holders memoizes, per type, the features whose stated value lists each
	// named feature of the type.
	holders map[*symbols.Symbol]map[string][]string

	// returnedParams memoizes, per calc shape, the parameters its result passes on;
	// returnedStack is the shapes under analysis, returnedProvisional those awaiting
	// the root of their call cycle.
	returnedParams      map[*loadedCalc]*returnedAnalysis
	returnedStack       []*returnedAnalysis
	returnedProvisional []*returnedAnalysis

	// redefined memoizes, per feature of a type, the features it redefines
	// transitively; callers read the shared slice and never append to it.
	redefined map[featureOfType][]*symbols.Symbol
	// chainDeclarations memoizes the declarations a chain expression's segments name per base.
	chainDeclarations map[chainDeclarationsKey]*chainDecls

	// writeTargets memoizes the declaration an assignment's target names, per
	// scope the statement was written in: what a value written must conform to.
	writeTargets map[writeTargetKey]*writeTarget

	// calcShapes memoizes resolved calc invocation interfaces (parameters,
	// defaults, result expression) per calc symbol.
	calcShapes map[*symbols.Symbol]*loadedCalc

	// constraintSteps memoizes the step each member of a constraint body lowers
	// to, one lowering per member node however often a check reads the body.
	constraintSteps map[ast.Node]lower.Statement
	// exprs is the table of what the runtime lowers apart from a flow: the ids of those
	// steps, of conditions, bindings, objectives, feature defaults and satisfy subjects.
	exprs *lower.ExprTable
	// activityOperands memoizes, per read of a state's activity (`fill.sub.isActive`),
	// the node naming the state the read is of (`fill.sub`), so a chain spelled in
	// one qualified name is resolved as an endpoint once rather than per evaluation.
	activityOperands map[*ast.FeatureChainExpr]ast.Node
	// activitySplits memoizes, per such read, the operand split at one of its
	// members into the prefix naming a machine usage and the state path within it.
	activitySplits   map[activitySplitKey]activitySplit
	constraintBodies sync.Map
	// names memoizes the resolver's unqualified lookups by scope, name and
	// exclusion: a run reads the same names on every step. A plain map, under
	// the Model's one-goroutine contract like the other memos.
	names map[nameKey]nameHit
	// footprints memoizes what an expression reads, by scope and expression: a
	// loop re-reads its condition and a branch its guard on every pass.
	footprints map[footprintKey]lower.Footprint
	// orders memoizes lower.BodyStatementOrder by the body or block the statements
	// are, and stamped a statement's footprint stamped for one performed node
	// (actionStmtHost.statementFootprint): every execution of a body reads both.
	orders  map[orderKey]*lower.StatementOrder
	stamped map[stampedFootprint]lower.Footprint

	// predicateShapes memoizes the invocation interfaces of constraints and
	// requirements applied as predicates.
	predicateShapes map[*symbols.Symbol]*loadedCalc

	// librarySymbols memoizes the library declaration each qualified name denotes;
	// see librarySymbol.
	librarySymbols map[string]*symbols.Symbol

	// verificationCases memoizes the verification cases declared under a scope;
	// see verificationCasesIn.
	verificationCases map[*symbols.Scope][]*symbols.Symbol

	// libraryPerformances memoizes, per model calc, the inherited library function a
	// call of it applies; nil for a calc that computes on its own.
	libraryPerformances map[*symbols.Symbol]*libraryPerformance

	// invocationTargets memoizes what each lowered invocation denotes where it is
	// evaluated; the model does not change under one Model.
	invocationTargets map[*lower.ExprEntry]map[invocationKey]*invocationTarget

	// lowered holds the expressions evaluated from their tree, each lowered once
	// per scope it is evaluated in.
	lowered map[loweredKey]*lower.ExprEntry

	// census memoizes the object usages the model's namespaces declare; see modelUsages.
	census *usageCensus

	// behaving memoizes runsBehaviors per type; the model is fixed for the Model's life.
	behaving map[*symbols.Symbol]bool
	// alone memoizes, per feature name, the one-name slice boundConnectorsOf answers with; callers read it.
	alone map[string][]string
	// dataTypes memoizes, per type, whether holdsData finds it a data type.
	dataTypes map[*symbols.Symbol]bool
	// behavingFeatures memoizes behavingParts and redefGroups redefinitionGroups, per type.
	behavingFeatures map[*symbols.Symbol][]int
	redefGroups      map[*symbols.Symbol][][]string
	// slots memoizes featureSlot: the name a type holds each feature's value under.
	slots map[featureOfType]string
	// subsetters memoizes, per type, the features subsetting each named feature of it
	// under any of its redefinition names; callers read the shared slice.
	subsetters map[*symbols.Symbol]map[string][]EffectiveFeature
	// reaching memoizes reachingSubsetters per type; callers read the shared slice.
	reaching map[*symbols.Symbol][]reachingSubsetter
	// declaredReaching memoizes declaredReachingSubsetters per declaring symbol, so the
	// types inheriting one walk its nested usages once between them.
	declaredReaching map[*symbols.Symbol][]reachingSubsetter
	// subsetted memoizes subsettedNames per feature of a type, declaredSubsetted
	// declaredSubsettedNames; callers read the shared slices.
	subsetted         map[featureOfType][]string
	declaredSubsetted map[featureOfType][]string
	// relationships memoizes relationshipsOfKind per feature and kind, related relatedFeatures
	// per feature, owner and kind; callers read the shared slices, which have no spare capacity.
	relationships map[relationshipsKey][]*ast.Relationship
	related       map[relatedKey][]*symbols.Symbol
	// subsetsTransitively memoizes the walk of the same name per feature, owner and target.
	subsetsTransitively map[subsettingKey]bool

	// toolExecutions memoizes toolExecutionOf per action; toolUnits the units tool
	// answers spell, per scope they are read in.
	toolExecutions map[*symbols.Symbol]*toolExecution
	toolUnits      map[toolUnitKey]semantics.Unit

	// objectConns memoizes the connections declared by each type an object is
	// of, which a behavior that object performs routes over.
	objectConns map[*symbols.Symbol][]lower.Connection

	// namespaceConns memoizes the connections the packages and namespaces declare at
	// their own level, which a behavior of an object a usage of one stands for routes over.
	namespaceConns      []lower.Connection
	namespaceConnsBuilt bool

	// bindingIR memoizes binding connectors declared by each materialized
	// object type, including bindings inherited from its supertypes.
	bindingIR map[*symbols.Symbol][]lower.Binding
	// flowIR memoizes the streaming flows between features each type declares.
	flowIR map[*symbols.Symbol][]lower.FeatureFlow
	// hoistingBindings marks the declarations whose connectors' bindings are being
	// collected, so a connector typed by its own holder's definition ends the descent.
	hoistingBindings map[*symbols.Symbol]bool
	bindingRoots     map[*symbols.Symbol]map[string]bool
	bindingFeatures  map[*symbols.Symbol]map[string][]lower.Binding

	// namespaceUsageIndex is the model's namespace-owned bindings walked once, on the
	// first namespace denotation that needs them; namespaceSubsetters likewise.
	namespaceUsageIndex *namespaceModelIndex
	namespaceSubsetters map[*symbols.Symbol][]*symbols.Symbol

	// classifierBehaviors memoizes the behaviors each type binds to its objects:
	// the machines it exhibits and the actions it performs.
	classifierBehaviors map[*symbols.Symbol][]classifierBehaviorDecl

	// actionGraphs memoizes, per action, its lowered flow and performance shape;
	// actionInterfaces the interface a tool performance binds. Lazy, like names.
	actionGraphs     map[*symbols.Symbol]*loweredAction
	actionInterfaces map[*symbols.Symbol]*loweredAction
	// stateGraphs memoizes, per state machine, its lowered graph. Lazy, like names.
	stateGraphs map[*symbols.Symbol]*lower.StateGraph
	// declaredShapes memoizes, by the usage performed through, the shape of a
	// performance whose features are that usage's members (ActionExecutor.declared).
	declaredShapes map[*symbols.Symbol]*performanceShape

	behaviorOrdersReady bool
	behaviorOrders      []lower.BehaviorOrder
	behaviorOrdersByEnd map[*symbols.Symbol][]lower.BehaviorOrder

	// triggerTypes memoizes the definition an accept's type reference denotes in the
	// scope it is written in, and signalMatches whether a signal conforms to one; a
	// machine judges every message in flight against every trigger it holds each step.
	triggerTypes  map[triggerTypeKey]*symbols.Symbol
	signalMatches map[signalMatchKey]bool
	// conformers memoizes, by an accept type's declaration, what may carry it.
	conformers map[ast.Node]*signalConformers

	// sources holds the text of the files the model was read from, by name, so an
	// error about a declaration can say where it was written. A file no caller
	// registered is reported by name and byte offset instead.
	sources map[string]*source.SourceFile

	// scopes holds the scope trees the caller resolves references in; declared
	// maps each element's key to the symbol they declare for it, built on first use.
	scopes   []*symbols.Scope
	declared map[symbols.ElementKey]*symbols.Symbol

	// parse reads the notation text a run receives as text: a witness file's input
	// values and the units a tool answers in; installed by SetExpressionParser.
	parse ExpressionParser
}

// aloneNamed is the shared one-name slice holding name.
func (m *Model) aloneNamed(name string) []string {
	alone, ok := m.alone[name]
	if !ok {
		alone = []string{name}
		m.alone[name] = alone
	}
	return alone
}

// ExpressionParser reads text, from origin, as exactly one expression written in scope, lowered;
// false for anything else. A Model's builder supplies it: the runtime neither parses nor lowers text.
type ExpressionParser func(origin, text string, scope *symbols.Scope) (*lower.ExprTable, program.ExprID, bool)

// errNoExpressionParser is the typed error a run returns on reaching notation text
// to read with no ExpressionParser installed on its Model.
var errNoExpressionParser = errors.New("no expression parser installed on the runtime model")

// SetExpressionParser installs the parser the Model reads witness input values and tool
// units with; units the previous parser read are forgotten, so every lookup goes through it.
func (m *Model) SetExpressionParser(parse ExpressionParser) {
	m.parse = parse
	clear(m.toolUnits)
}

// readExpression reads text as exactly one expression written in scope, with the installed
// parser; nil for text that is not one, err errNoExpressionParser when no parser is installed.
func (m *Model) readExpression(origin, text string, scope *symbols.Scope) (*readExpr, error) {
	if m.parse == nil {
		return nil, errNoExpressionParser
	}
	table, id, ok := m.parse(origin, text, scope)
	if !ok || table.Entry(id) == nil {
		return nil, nil
	}
	return &readExpr{model: m, table: table, lowered: lowered{entry: table.Entry(id)}}, nil
}

// readExpr is an expression read from text: lowered by the installed parser, in no memo of the Model's.
type readExpr struct {
	model *Model
	table *lower.ExprTable
	lowered
}

// forget drops what evaluating the expression memoized by its records, which nothing reads again.
func (r *readExpr) forget() { r.model.forgetInvocations(r.table) }

// NewModel builds the model-derived part of execution over a semantic model and
// the resolver it resolves names with; either may be nil for a context that
// evaluates literals alone. The caller installs the checker's argument typing on
// sem (semantics.Model.SetArgumentTyper) before any call is selected; a run that
// selects a call without one fails with errNoArgumentTyper. Contexts are built
// over it with NewContext.
func NewModel(sem *semantics.Model, resolver *resolve.Resolver) *Model {
	return &Model{
		semantics:           sem,
		resolver:            resolver,
		features:            make(map[*symbols.Symbol][]EffectiveFeature),
		bodyFeatures:        make(map[*symbols.Scope][]EffectiveFeature),
		declaresChains:      make(map[*symbols.Symbol]bool),
		chainHosts:          make(map[*symbols.Symbol]bool),
		denotedFeatures:     make(map[*symbols.Symbol]map[*symbols.Symbol]string),
		holders:             make(map[*symbols.Symbol]map[string][]string),
		returnedParams:      make(map[*loadedCalc]*returnedAnalysis),
		redefined:           make(map[featureOfType][]*symbols.Symbol),
		chainDeclarations:   make(map[chainDeclarationsKey]*chainDecls),
		writeTargets:        make(map[writeTargetKey]*writeTarget),
		calcShapes:          make(map[*symbols.Symbol]*loadedCalc),
		predicateShapes:     make(map[*symbols.Symbol]*loadedCalc),
		constraintSteps:     make(map[ast.Node]lower.Statement),
		exprs:               lower.NewExprTable(resolver),
		activityOperands:    make(map[*ast.FeatureChainExpr]ast.Node),
		activitySplits:      make(map[activitySplitKey]activitySplit),
		librarySymbols:      make(map[string]*symbols.Symbol),
		verificationCases:   make(map[*symbols.Scope][]*symbols.Symbol),
		libraryPerformances: make(map[*symbols.Symbol]*libraryPerformance),
		invocationTargets:   make(map[*lower.ExprEntry]map[invocationKey]*invocationTarget),
		lowered:             make(map[loweredKey]*lower.ExprEntry),
		behaving:            make(map[*symbols.Symbol]bool),
		dataTypes:           make(map[*symbols.Symbol]bool),
		alone:               make(map[string][]string),
		behavingFeatures:    make(map[*symbols.Symbol][]int),
		redefGroups:         make(map[*symbols.Symbol][][]string),
		slots:               make(map[featureOfType]string),
		subsetters:          make(map[*symbols.Symbol]map[string][]EffectiveFeature),
		reaching:            make(map[*symbols.Symbol][]reachingSubsetter),
		declaredReaching:    make(map[*symbols.Symbol][]reachingSubsetter),
		subsetted:           make(map[featureOfType][]string),
		declaredSubsetted:   make(map[featureOfType][]string),
		relationships:       make(map[relationshipsKey][]*ast.Relationship),
		related:             make(map[relatedKey][]*symbols.Symbol),
		subsetsTransitively: make(map[subsettingKey]bool),
		toolExecutions:      make(map[*symbols.Symbol]*toolExecution),
		toolUnits:           make(map[toolUnitKey]semantics.Unit),
		objectConns:         make(map[*symbols.Symbol][]lower.Connection),
		bindingIR:           make(map[*symbols.Symbol][]lower.Binding),
		flowIR:              make(map[*symbols.Symbol][]lower.FeatureFlow),
		hoistingBindings:    make(map[*symbols.Symbol]bool),
		bindingRoots:        make(map[*symbols.Symbol]map[string]bool),
		bindingFeatures:     make(map[*symbols.Symbol]map[string][]lower.Binding),
		classifierBehaviors: make(map[*symbols.Symbol][]classifierBehaviorDecl),
		triggerTypes:        make(map[triggerTypeKey]*symbols.Symbol),
		signalMatches:       make(map[signalMatchKey]bool),
		sources:             make(map[string]*source.SourceFile),
	}
}

// Semantics returns the semantic model the Model is derived from.
func (m *Model) Semantics() *semantics.Model {
	return m.semantics
}

// exprTable is the model's expression table, made on first use by a model built without one.
func (m *Model) exprTable() *lower.ExprTable {
	if m.exprs == nil {
		m.exprs = lower.NewExprTable(m.Resolver())
	}
	return m.exprs
}

// Resolver returns the name resolver the Model resolves references with.
func (m *Model) Resolver() *resolve.Resolver {
	return m.resolver
}

// RegisterSource gives the Model the text of a file it was read from, so an
// error about a declaration in it reports a line and column.
func (m *Model) RegisterSource(sf *source.SourceFile) {
	if sf == nil {
		return
	}
	m.sources[sf.Name()] = sf
}

// Text answers a span in a document from the registered files, falling back to
// the notation lookup the semantic model reads documentation from.
func (m *Model) Text() source.Lookup {
	return source.TextOf(m.sources, m.semantics.SourceText())
}

// Sources returns the registered files of the model, in name order.
func (m *Model) Sources() []*source.SourceFile {
	files := make([]*source.SourceFile, 0, len(m.sources))
	for _, sf := range m.sources {
		files = append(files, sf)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Name() < files[j].Name() })
	return files
}

// RegisterScope gives the Model a scope tree the caller resolves references in,
// so a declaration carried over by Adopt is rebound to the symbol that tree
// declares for it rather than to the index's own.
func (m *Model) RegisterScope(scope *symbols.Scope) {
	if scope == nil {
		return
	}
	m.scopes = append(m.scopes, scope)
	m.declared = nil
	m.census = nil
	m.conformers = nil
	m.namespaceUsageIndex = nil
	m.namespaceSubsetters = nil
	m.behaviorOrdersReady = false
	m.behaviorOrders = nil
	m.behaviorOrdersByEnd = nil
}

// declaredSymbol is the symbol a registered scope tree declares for the
// declaration sym stands for, or sym itself when none does (a library declaration,
// or a Model resolving in the index's tree alone).
func (m *Model) declaredSymbol(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.Decl == nil || len(m.scopes) == 0 {
		return sym
	}
	if m.declared == nil {
		m.declared = make(map[symbols.ElementKey]*symbols.Symbol)
		for _, scope := range m.scopes {
			collectDeclared(scope, m.declared)
		}
	}
	if local, ok := m.declared[symbols.KeyOf(sym)]; ok {
		return local
	}
	return sym
}

// nameKey is a memoized unqualified lookup: the name, the scope it was looked
// up from, and the declaration hidden from it (nil for none).
type nameKey struct {
	scope     *symbols.Scope
	name      string
	excluding ast.Node
}

// nameHit is what a lookup found.
type nameHit struct {
	sym *symbols.Symbol
	ok  bool
}

// resolvedName is the resolver's LookupName (LookupNameExcluding when excluding
// is set), memoized: the model does not change under a run, so a name read on
// every step of a loop is resolved once.
func (m *Model) resolvedName(scope *symbols.Scope, name string, excluding ast.Node) (*symbols.Symbol, bool) {
	key := nameKey{scope: scope, name: name, excluding: excluding}
	if hit, ok := m.names[key]; ok {
		return hit.sym, hit.ok
	}
	var sym *symbols.Symbol
	var ok bool
	if excluding == nil {
		sym, ok = m.resolver.LookupName(scope, name)
	} else {
		sym, ok = m.resolver.LookupNameExcluding(scope, name, excluding)
	}
	if m.names == nil {
		m.names = map[nameKey]nameHit{}
	}
	m.names[key] = nameHit{sym: sym, ok: ok}
	return sym, ok
}

// loweredKey names an expression as one evaluation reads it: its names resolve
// in the scope it is evaluated in, and one expression may be evaluated in several.
type loweredKey struct {
	scope *symbols.Scope
	expr  ast.Node
}

// loweredExpr is node lowered for evaluation in scope, lowering it on first use.
func (m *Model) loweredExpr(scope *symbols.Scope, node ast.Node) lowered {
	key := loweredKey{scope: scope, expr: node}
	entry, ok := m.lowered[key]
	if !ok {
		table, id := lower.LowerExpr(node, scope, m.resolver)
		entry = table.Entry(id)
		if m.resolver.Journaling() {
			// A request's expression is forgotten with what the resolver memoized of its nodes.
			m.resolver.Journal(node, func() {
				delete(m.lowered, key)
				m.forgetInvocations(table)
			})
		}
		m.lowered[key] = entry
	}
	return lowered{entry: entry}
}

// forgetInvocations drops what was memoized of the invocations in table, each
// record once: an operand two records share is not reached once per reader.
func (m *Model) forgetInvocations(table *lower.ExprTable) {
	for id := program.ExprID(1); ; id++ {
		entry := table.Entry(id)
		if entry == nil {
			return
		}
		if entry.Kind == program.ExprInvoke {
			delete(m.invocationTargets, entry)
		}
	}
}

type footprintKey struct {
	scope *symbols.Scope
	expr  ast.Node
}

// orderKey names a statement list by the node whose body or block it is, its first
// statement's syntax and its length: one list per model has those. A list whose
// first statement has no syntax (keyed returns false) is not memoized.
type orderKey struct {
	node, first ast.Node
	n           int
}

func statementListKey(node ast.Node, stmts []lower.Statement) (key orderKey, keyed bool) {
	key = orderKey{node: node, first: lower.StatementNode(stmts[0]), n: len(stmts)}
	return key, key.first != nil
}

// stampedFootprint keys a statement's footprint stamped for one performed node.
type stampedFootprint struct {
	list orderKey
	i    int
	node ast.Node
}

// statementOrder is lower.BodyStatementOrder of stmts, statements of node's body in
// graph or of a block within it, computed once per model; graph may be nil for a
// body lowered without one, whose statements resolve in scope.
func (m *Model) statementOrder(graph *lower.ActionGraph, scope *symbols.Scope, node ast.Node, stmts []lower.Statement) *lower.StatementOrder {
	key, keyed := statementListKey(node, stmts)
	if order, known := m.orders[key]; known && keyed {
		return order
	}
	var order *lower.StatementOrder
	if graph != nil {
		order = graph.StatementOrderOf(nodeID(graph, node))
	}
	if order == nil {
		if graph == nil && scope != nil {
			graph = &lower.ActionGraph{Scope: scope}
		}
		order = lower.BodyStatementOrder(graph, node, stmts)
	}
	if keyed {
		if m.orders == nil {
			m.orders = map[orderKey]*lower.StatementOrder{}
		}
		m.orders[key] = order
	}
	return order
}

// flowNodeStatementOrder is lower.FlowNodeStatementOrder of stmts, statements of
// the flow node at run in place under a node of host, computed once per model.
func (m *Model) flowNodeStatementOrder(at flowNode, host *lower.ActionGraph, stmts []lower.Statement) *lower.StatementOrder {
	key, keyed := statementListKey(at.node, stmts)
	if order, known := m.orders[key]; known && keyed {
		return order
	}
	order := lower.FlowNodeStatementOrder(at.graph, at.node, host, stmts)
	if keyed {
		if m.orders == nil {
			m.orders = map[orderKey]*lower.StatementOrder{}
		}
		m.orders[key] = order
	}
	return order
}

// expressionFootprint is lower.ExpressionFootprint, computed once per expression.
func (m *Model) expressionFootprint(scope *symbols.Scope, expr ast.Node) lower.Footprint {
	key := footprintKey{scope: scope, expr: expr}
	if fp, ok := m.footprints[key]; ok {
		return fp
	}
	fp := lower.ExpressionFootprint(m.resolver, m.semantics, scope, expr)
	if m.footprints == nil {
		m.footprints = map[footprintKey]lower.Footprint{}
	}
	m.footprints[key] = fp
	return fp
}

// loweredAction is an action lowered once per Model: its graph, and the shape of
// a performance of it once the first performance built one (shape.features set).
type loweredAction struct {
	graph *lower.ActionGraph
	shape performanceShape
}

// actionGraph is the lowered flow of sym's body, started, lowered once per Model: a
// function of the model alone, completed only by Subflow.Unfold's own lazy memo.
func (m *Model) actionGraph(sym *symbols.Symbol) (*lower.ActionGraph, error) {
	if lowered, ok := m.actionGraphs[sym]; ok {
		return lowered.graph, nil
	}
	graph, err := lower.ToActionGraphWith(sym.Decl, DeclScope(sym), m.resolver)
	if err != nil {
		return nil, err
	}
	lower.StartFlow(graph)
	if m.actionGraphs == nil {
		m.actionGraphs = map[*symbols.Symbol]*loweredAction{}
	}
	m.actionGraphs[sym] = &loweredAction{graph: graph}
	return graph, nil
}

// stateGraph is the lowered graph of sym's body, lowered once per Model: a function of
// the model alone, which every execution of the machine reads and none writes.
func (m *Model) stateGraph(sym *symbols.Symbol) (*lower.StateGraph, error) {
	if graph, ok := m.stateGraphs[sym]; ok {
		return graph, nil
	}
	// Endpoints come from the name-resolution tier, which reported on them already.
	graph, err := lower.ToStateGraphWithEndpoints(sym.Decl, DeclScope(sym), lower.NewLibraryStateTypes(m.resolver))
	if err != nil {
		return nil, err
	}
	if m.stateGraphs == nil {
		m.stateGraphs = map[*symbols.Symbol]*lower.StateGraph{}
	}
	m.stateGraphs[sym] = graph
	return graph, nil
}

// actionInterface is the interface a tool performance of sym binds, lowered once per Model.
func (m *Model) actionInterface(sym *symbols.Symbol) (*lower.ActionGraph, error) {
	if lowered, ok := m.actionInterfaces[sym]; ok {
		return lowered.graph, nil
	}
	graph, err := lower.ToActionInterface(sym.Decl, DeclScope(sym))
	if err != nil {
		return nil, err
	}
	if m.actionInterfaces == nil {
		m.actionInterfaces = map[*symbols.Symbol]*loweredAction{}
	}
	m.actionInterfaces[sym] = &loweredAction{graph: graph}
	return graph, nil
}

// loweredAs is the Model's lowering of action whose graph is graph, nil when the
// graph was lowered elsewhere (a state's do-flow block is).
func (m *Model) loweredAs(action *symbols.Symbol, graph *lower.ActionGraph) *loweredAction {
	if lowered := m.actionGraphs[action]; lowered != nil && lowered.graph == graph {
		return lowered
	}
	if lowered := m.actionInterfaces[action]; lowered != nil && lowered.graph == graph {
		return lowered
	}
	return nil
}
