package lower

import (
	"iter"
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CalcEnv is what lowering a calc reads beyond the syntax tree: the semantic
// model and resolver, and which library calcs the runtime realizes itself.
type CalcEnv struct {
	Semantics *semantics.Model
	Resolver  *resolve.Resolver
	// Realized reports a library calc the runtime realizes rather than runs as
	// written; it contributes no members to the chain of a calc specializing it.
	Realized func(*symbols.Symbol) bool
}

// qualifiedName renders a symbol's qualified name, falling back to its local
// name when no index is reachable.
func (env CalcEnv) qualifiedName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	if env.Resolver != nil && env.Resolver.Index() != nil {
		if fqn := env.Resolver.Index().GetFQN(sym); fqn != "" {
			return fqn
		}
	}
	return sym.Name
}

// CalcTrees is what a lowered calc still keeps as syntax trees beside its program.Calc,
// until expressions are lowered: the body, the bindings and the table its ExprIDs index.
type CalcTrees struct {
	// Body is the computation the calc states, lowered in the scope of the calc that
	// declares it, in declaration order; BodyOrder is its calculation-statement order.
	Body      []Statement
	BodyOrder *StatementOrder
	// Steps is Body without the bindings of its `out` features, which are
	// evaluated when those features are read rather than run as statements.
	Steps []Statement
	// Nodes are the action nodes the body's flow performs as the steps of a case.
	Nodes    []ast.Node
	Bindings []Binding
	// Exprs is the table the calc's ExprIDs index: each expression lowered in the
	// scope of the calc declaring it.
	Exprs ExprTable
	// BindingExprs is the table the ids of Bindings' ends index, apart from Exprs, whose
	// entries are the expressions the calc's own body and defaults read.
	BindingExprs ExprTable
}

// Expr is the syntax of the expression behind an id, nil for none.
func (t *CalcTrees) Expr(id program.ExprID) ast.Node {
	if t == nil {
		return nil
	}
	return t.Exprs.Tree(id)
}

// intern lowers node, written in the scope of the first of declarers that has
// one, and gives it an id; 0 for nil.
func (t *CalcTrees) intern(node ast.Node, declarers ...*symbols.Symbol) program.ExprID {
	if node == nil {
		return 0
	}
	var scope *symbols.Scope
	for _, sym := range declarers {
		if sym != nil && sym.Scope != nil {
			scope = sym.Scope
			break
		}
	}
	return t.Exprs.Intern(node, scope)
}

// IsCalcDecl reports whether a declaration is a calc definition or usage, or an
// analysis or verification case, each a calculation (SysML v2 §7.22, §7.23).
func IsCalcDecl(decl ast.Node) bool {
	switch d := decl.(type) {
	case *ast.Definition:
		return d.Kind == ast.DefCalc || d.Kind == ast.DefAnalysisCase || d.Kind == ast.DefVerificationCase
	case *ast.Usage:
		return d.Kind == ast.UsageCalc || d.Kind == ast.UsageAnalysisCase || d.Kind == ast.UsageVerificationCase
	default:
		return false
	}
}

// IsPredicateDecl reports a declaration an invocation applies as a predicate: a
// constraint or requirement definition or usage, an objective among the latter.
func IsPredicateDecl(decl ast.Node) bool {
	if _, ok := ast.OwnedConstraintOf(decl); ok {
		return true
	}
	switch d := decl.(type) {
	case *ast.Definition:
		return d.Kind == ast.DefConstraint || d.Kind == ast.DefRequirement
	case *ast.Usage:
		return d.Kind == ast.UsageConstraint || d.Kind == ast.UsageRequirement || d.Kind == ast.UsageObjective
	}
	return false
}

// PredicateKind names the kind of predicate sym declares, as verdicts name it.
func PredicateKind(sym *symbols.Symbol) string {
	if sym == nil {
		return "requirement"
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		if d.Kind == ast.DefConstraint {
			return "constraint"
		}
	case *ast.Usage:
		switch d.Kind {
		case ast.UsageConstraint:
			return "constraint"
		case ast.UsageObjective:
			return "objective"
		}
	}
	return "requirement"
}

// isVerificationCase reports whether sym declares a verification case, reading
// its declaration when it has one and its symbol kind otherwise.
func isVerificationCase(sym *symbols.Symbol) bool {
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.Kind == ast.DefVerificationCase
	case *ast.Usage:
		return d.Kind == ast.UsageVerificationCase
	}
	if sym.Decl != nil {
		return false
	}
	return sym.Kind == symbols.SymbolVerificationCaseDef || sym.Kind == symbols.SymbolVerificationCaseUsage
}

// CalcKind names what sym declares — a calc, an analysis case or a verification
// case — as diagnostics refer to it.
func CalcKind(sym *symbols.Symbol) string {
	switch {
	case sym == nil:
		return "calc"
	case isVerificationCase(sym):
		return "verification"
	case PerformsSteps(sym.Decl):
		return "analysis"
	default:
		return "calc"
	}
}

// UnwrappedDeclMembers is ast.DeclMembers extended to named owned constraints,
// with the Membership wrappers the parser produces unwrapped.
func UnwrappedDeclMembers(decl ast.Node) []ast.Node {
	if body, ok := constraintMemberBody(decl); ok {
		return body
	}
	members := ast.DeclMembers(decl)
	if members == nil {
		return nil
	}
	out := make([]ast.Node, 0, len(members))
	for member := range EachUnwrappedDeclMember(decl) {
		out = append(out, member)
	}
	return out
}

// EachUnwrappedDeclMember yields what UnwrappedDeclMembers lists without building the list.
func EachUnwrappedDeclMember(decl ast.Node) iter.Seq[ast.Node] {
	return func(yield func(ast.Node) bool) {
		if body, ok := constraintMemberBody(decl); ok {
			for _, member := range body {
				if !yield(member) {
					return
				}
			}
			return
		}
		for _, member := range ast.DeclMembers(decl) {
			if !yield(unwrapMembership(member)) {
				return
			}
		}
	}
}

// constraintMemberBody returns the nested members of an assume or require member
// in either of its forms, and false for every other declaration.
func constraintMemberBody(decl ast.Node) ([]ast.Node, bool) {
	switch m := decl.(type) {
	case *ast.AssumeMember:
		return m.Body, true
	case *ast.RequireMember:
		return m.Body, true
	}
	return nil, false
}

// declScope is the scope a symbol's members are declared in: its own, else its owner's.
func declScope(sym *symbols.Symbol) *symbols.Scope {
	if sym == nil {
		return nil
	}
	if sym.Scope != nil {
		return sym.Scope
	}
	return sym.OwnerScope
}

// memberSymbol returns the symbol scope declares for node, anonymous ones
// included, or nil when there is none.
func memberSymbol(scope *symbols.Scope, node ast.Node) *symbols.Symbol {
	if scope == nil || node == nil {
		return nil
	}
	return scope.MemberDeclaring(node)
}

// SubjectDecl is a case's subject as declared: its name, its binding and the node.
type SubjectDecl struct {
	Name  string
	Value ast.Node
	Node  ast.Node
}

// SubjectDeclaration reads a subject declaration, written as a subject member
// (`subject s : T;`, `subject = expr;`) or a subject-kind usage.
func SubjectDeclaration(member ast.Node) (SubjectDecl, bool) {
	switch m := member.(type) {
	case *ast.SubjectMember:
		name, _ := m.EffectiveName()
		return SubjectDecl{Name: name, Value: m.BindingExpr, Node: m}, true
	case *ast.Usage:
		if m.Kind != ast.UsageSubject {
			return SubjectDecl{}, false
		}
		name, _ := ast.EffectiveName(m)
		return SubjectDecl{Name: name, Value: m.Value, Node: m}, true
	}
	return SubjectDecl{}, false
}

// CalcChain returns the calcs sym takes members from, most general first, then sym;
// non-calc links and the library's frame contribute nothing, a domain library's calc does.
func CalcChain(sym *symbols.Symbol, env CalcEnv) []*symbols.Symbol {
	return memberChain(sym, env, IsCalcDecl)
}

func memberChain(sym *symbols.Symbol, env CalcEnv, declares func(ast.Node) bool) []*symbols.Symbol {
	supers := env.Semantics.MemberSources(sym)
	chain := make([]*symbols.Symbol, 0, len(supers)+1)
	for i := len(supers) - 1; i >= 0; i-- {
		if supers[i] != nil && declares(supers[i].Decl) && (env.Realized == nil || !env.Realized(supers[i])) {
			chain = append(chain, supers[i])
		}
	}
	return append(chain, sym)
}

// calcOrigin names the calc the way a message does.
func calcOrigin(sym *symbols.Symbol, name, kind string) program.Origin {
	var span source.Span
	if sym.Decl != nil {
		span = sym.Decl.Span()
	}
	return program.Origin{
		Doc:  symbols.DocNameOf(declScope(sym)),
		Span: span,
		Path: name,
		Kind: kind,
		Name: name,
	}
}

// ToCalc lowers the invocation interface of the calc sym — parameters, outputs, body and
// result, each resolved across the chain; the runtime judges from it whether the calc computes.
func ToCalc(sym *symbols.Symbol, env CalcEnv) (*program.Calc, *CalcTrees) {
	name := env.qualifiedName(sym)
	kind := CalcKind(sym)
	chain := CalcChain(sym, env)
	calc := &program.Calc{
		Sym:    sym,
		Origin: calcOrigin(sym, name, kind),
		Name:   name,
		Kind:   kind,
		Label:  kind + " " + name,
		Chain:  chain,
	}
	trees := &CalcTrees{Exprs: ExprTable{resolver: env.Resolver}, BindingExprs: ExprTable{resolver: env.Resolver}}
	trees.Body, trees.BodyOrder, calc.BodyOwner = calcBodyWithOrder(chain, env, &trees.Exprs)
	trees.Steps = CalcSteps(trees.Body)
	trees.Nodes = BlockNodes(trees.Steps)
	calc.StepCount = len(trees.Nodes)
	calc.StatesFlow = StatesFlow(trees.Steps)
	calc.PerformsActions = PerformsActions(trees.Steps)
	calc.FlowBody = (calc.StatesFlow || calc.PerformsActions) && flowBody(trees.Steps)
	calc.Params = calcParameters(chain, env, trees, &calc.Aliases)
	calc.Outputs = calcOutputs(chain, env, trees, &calc.Aliases)
	calc.Aliases = aliasShortNames(calc.Aliases, calc.Params, calc.Outputs)
	calc.ParamNames = paramNames(calc.Params)
	calc.DefaultOrder = defaultOrder(calc.Params, calc.Aliases, trees)
	calc.BodyOutputs = assignedOutputs(trees.Steps, calc.Outputs, calc.Aliases)
	trees.Bindings = calcBindings(chain, env)
	for i := range trees.Bindings {
		trees.Bindings[i].Intern(&trees.BindingExprs)
	}
	calc.Result = trees.intern(resultBindingExpr(trees.Bindings), sym)
	calc.Returns = Returns(trees.Body)
	calc.StepsReturn = Returns(trees.Steps)
	return calc, trees
}

// ToPredicate lowers the invocation interface of the predicate sym: its
// parameters, the subject first; its conditions stand for a body.
func ToPredicate(sym *symbols.Symbol, env CalcEnv) (*program.Calc, *CalcTrees) {
	chain := memberChain(sym, env, IsPredicateDecl)
	name := env.qualifiedName(sym)
	if !sym.Named() {
		// An anonymous usage answers to the name it redefines (`objective : MinimizeObjective;`).
		name += env.Semantics.EffectiveNameOf(sym)
	}
	kind := PredicateKind(sym)
	calc := &program.Calc{
		Sym:    sym,
		Origin: calcOrigin(sym, name, kind),
		Name:   name,
		Kind:   kind,
		Label:  kind + " " + name,
		Chain:  chain,
	}
	trees := &CalcTrees{Exprs: ExprTable{resolver: env.Resolver}}
	calc.Params = calcParameters(chain, env, trees, &calc.Aliases)
	calc.Aliases = aliasShortNames(calc.Aliases, calc.Params, nil)
	calc.ParamNames = paramNames(calc.Params)
	calc.DefaultOrder = defaultOrder(calc.Params, calc.Aliases, trees)
	return calc, trees
}

// ToCalcSignature lowers the bodiless effective inputs of a model calc applying an inherited
// library function, with, per parameter, the index in libInputs of the input it redefines (-1: none).
func ToCalcSignature(sym *symbols.Symbol, libInputs []*symbols.Symbol, env CalcEnv) (*program.Calc, *CalcTrees, []int) {
	name := env.qualifiedName(sym)
	kind := CalcKind(sym)
	calc := &program.Calc{
		Sym:    sym,
		Origin: calcOrigin(sym, name, kind),
		Name:   name,
		Kind:   kind,
		Label:  kind + " " + name,
	}
	trees := &CalcTrees{Exprs: ExprTable{resolver: env.Resolver}}
	var positions []int
	for _, p := range env.Semantics.BehaviorParametersOf(sym) {
		if p.IsResult || (p.Direction != ast.DirIn && p.Direction != ast.DirInOut) {
			continue
		}
		param, position := effectiveParameter(p.Symbol, libInputs, env, trees)
		calc.Params = append(calc.Params, param)
		positions = append(positions, position)
	}
	calc.ParamNames = paramNames(calc.Params)
	calc.DefaultOrder = defaultOrder(calc.Params, calc.Aliases, trees)
	return calc, trees, positions
}

// effectiveParameter is the input parameter sym as a call binds it, with the
// position of the library input it redefines, -1 for none.
func effectiveParameter(sym *symbols.Symbol, libInputs []*symbols.Symbol, env CalcEnv, trees *CalcTrees) (program.CalcParam, int) {
	param := program.CalcParam{Name: sym.Name, Sym: sym, IsCalc: IsCalcUsageSymbol(sym)}
	if effective, _ := ast.EffectiveName(sym.Decl.(*ast.Usage)); effective != "" {
		param.Name = effective
	}
	var dflt ast.Node
	for _, link := range env.Semantics.ParameterRedefinitionChain(sym) {
		owner := link.OwnerScope.Owner()
		// The chain runs nearest first, so each declaration is more general than the recorded ones.
		param.Declarations = slices.Insert(param.Declarations, 0, program.CalcMember{Feature: link, Owner: owner, Name: param.Name})
		if at := slices.Index(libInputs, link); at >= 0 {
			param.Default = trees.intern(dflt, param.Owner)
			return param, at
		}
		if libraryDeclared(link, env) {
			break
		}
		if value := DefaultValueOf(link); dflt == nil && value != nil {
			dflt, param.Owner = value, owner
		}
	}
	param.Default = trees.intern(dflt, param.Owner)
	return param, -1
}

// libraryDeclared reports whether sym was declared by one of the library
// documents rather than by the model under evaluation.
func libraryDeclared(sym *symbols.Symbol, env CalcEnv) bool {
	if env.Resolver == nil {
		return false
	}
	idx := env.Resolver.Index()
	return idx != nil && idx.Library(sym)
}

// DefaultValueOf is the value a feature's declaration binds: a usage's value, a
// subject's binding or an owned constraint's; nil for none.
func DefaultValueOf(featureSym *symbols.Symbol) ast.Node {
	if oc, ok := ast.OwnedConstraintOf(featureSym.Decl); ok {
		return oc.Value
	}
	switch decl := featureSym.Decl.(type) {
	case *ast.Usage:
		return decl.Value
	case *ast.SubjectMember:
		return decl.BindingExpr
	}
	return nil
}

// IsCalcUsageSymbol reports whether sym declares a calc or case usage, the forms whose
// outputs are features; a definition is a type, invoked rather than read.
func IsCalcUsageSymbol(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Decl != nil {
		usage, ok := sym.Decl.(*ast.Usage)
		return ok && (usage.Kind == ast.UsageCalc || usage.Kind == ast.UsageAnalysisCase ||
			usage.Kind == ast.UsageVerificationCase)
	}
	return sym.Kind == symbols.SymbolCalcUsage || sym.Kind == symbols.SymbolAnalysisCaseUsage ||
		sym.Kind == symbols.SymbolVerificationCaseUsage
}

func paramNames(params []program.CalcParam) []string {
	names := make([]string, len(params))
	for i, param := range params {
		names[i] = param.Name
	}
	return names
}

// defaultOrder is the order the defaults of params are evaluated in: each after the
// inputs its expression names, an input's own place deciding among the rest and in a cycle.
func defaultOrder(params []program.CalcParam, aliases map[string]string, trees *CalcTrees) []int {
	index := make(map[string]int, len(params))
	for i, param := range params {
		index[param.Name] = i
	}
	reads := make([][]int, len(params))
	for i, param := range params {
		if param.Default == 0 {
			continue
		}
		ast.Inspect(trees.Exprs.Tree(param.Default), func(node ast.Node) bool {
			if name, ok := node.(*ast.QualifiedName); ok && len(name.Parts) > 0 {
				read, known := index[program.Canonical(aliases, name.Parts[len(name.Parts)-1].Text)]
				if known && read != i {
					reads[i] = append(reads[i], read)
				}
			}
			return true
		})
	}
	order := make([]int, 0, len(params))
	placed := make([]bool, len(params))
	for len(order) < len(params) {
		next := -1
		for i := range params {
			if placed[i] {
				continue
			}
			if next < 0 {
				next = i
			}
			if !slices.ContainsFunc(reads[i], func(read int) bool { return !placed[read] }) {
				next = i
				break
			}
		}
		placed[next] = true
		order = append(order, next)
	}
	return order
}

// CalcInputs returns the inputs the calc sym is invoked with, as ToCalc lowers them: the
// one parameter list the runtime binds and the checker counts arguments against.
func CalcInputs(sym *symbols.Symbol, env CalcEnv) []program.CalcParam {
	var aliases map[string]string
	trees := &CalcTrees{Exprs: ExprTable{resolver: env.Resolver}}
	return calcParameters(CalcChain(sym, env), env, trees, &aliases)
}

// calcParameters flattens the input parameters declared along chain into signature order:
// a redeclaration stands for what it redefines and keeps its default, a renamed one is aliased.
func calcParameters(chain []*symbols.Symbol, env CalcEnv, trees *CalcTrees, aliases *map[string]string) []program.CalcParam {
	f := &calcInputs{
		index: make(map[string]int), fixed: make(map[program.ExprID]bool),
		stated: make(map[*symbols.Symbol]program.CalcParam), env: env, trees: trees, aliases: aliases,
		keys: unnamedKeys{of: make(map[*symbols.Symbol]string), taken: declaredNames(chain)},
	}
	for _, link := range chain {
		for _, member := range UnwrappedDeclMembers(link.Decl) {
			f.declare(link, member)
		}
	}
	if len(chain) == 0 {
		return f.params
	}
	return inSignatureOrder(f.params, chain[len(chain)-1], env)
}

// calcInputs flattens the inputs declared along a calc's chain, in declaration order.
type calcInputs struct {
	params []program.CalcParam
	index  map[string]int
	// fixed holds the defaults written as a binding (`=`), which no redefinition overrides.
	fixed map[program.ExprID]bool
	// stated is, for each inherited input an owned one has redefined, the input as its general left it.
	stated  map[*symbols.Symbol]program.CalcParam
	keys    unnamedKeys
	env     CalcEnv
	trees   *CalcTrees
	aliases *map[string]string
}

// declare adds the input member of link declares, if it declares one: a subject, an actor
// or an in or inout parameter.
func (f *calcInputs) declare(link *symbols.Symbol, member ast.Node) {
	if subject, ok := SubjectDeclaration(member); ok {
		f.params = subjectParameter(f.params, f.index, f.aliases, linkSubject{link, member, subject}, f.env, f.trees)
		return
	}
	usage, ok := member.(*ast.Usage)
	if !ok {
		return
	}
	actor := usage.Kind == ast.UsageActor
	if !actor && usage.Direction != ast.DirIn && usage.Direction != ast.DirInOut {
		return
	}
	sym := memberSymbol(declScope(link), usage)
	name, _ := ast.EffectiveName(usage)
	unnamed := name == ""
	if unnamed {
		// An unnamed input answers to the name of the parameter its position redefines.
		name = f.env.Semantics.EffectiveNameOf(sym)
	}
	keyed := name == ""
	if keyed {
		// An unnamed input past the inherited ones redefines none (KerML 7.4.7.2) and is keyed by
		// its place; one at the place of an inherited unnamed input redefines it, under its key.
		position := slices.IndexFunc(f.env.Semantics.SignatureParametersOf(link), func(listed semantics.SignatureParameter) bool {
			return listed.Symbol == sym
		})
		if position < 0 {
			return
		}
		name = f.keys.assign(sym, position, f.env)
	}
	param := program.CalcParam{
		Name: name, Default: f.trees.intern(usage.Value, link), Owner: link,
		Sym: sym, IsActor: actor, Unnamed: keyed,
		Declarations: declarationsOf(nil, link, sym, name), IsCalc: IsCalcUsageSymbol(sym),
	}
	if valueIsBinding(usage.Value, usage.ValueIsInitial, usage.ValueIsDefault) {
		f.fixed[param.Default] = true
	}
	// A name an input gave up when it was redeclared under another is free again,
	// unless this input takes it back by redefining that input at its position.
	if at, stale := f.index[name]; stale && f.params[at].Name != name && !redefinesByPosition(sym, f.params[at], f.env) {
		delete(f.index, name)
		delete(*f.aliases, name)
	}
	if merged := redeclaredInputs(f.index, f.keys, f.params, param, unnamed, f.env); len(merged) > 0 {
		f.redeclare(link, param, merged)
		return
	}
	if param.Default == 0 {
		f.shareDefault(link, &param)
	}
	f.index[param.Name] = len(f.params)
	f.params = append(f.params, param)
}

// inherit gives param the inherited default, written in the scope of the calc that stated
// it, when param has none or the inherited one is a fixed binding and param's is not.
func (f *calcInputs) inherit(param *program.CalcParam, inherited program.CalcParam) {
	if inherited.Default != 0 && (param.Default == 0 || f.fixed[inherited.Default] && !f.fixed[param.Default]) {
		param.Default, param.Owner = inherited.Default, inherited.Owner
	}
}

// redeclare puts param in place of the inputs at merged it redefines: one input redefining
// inputs of several generals stands for them all.
func (f *calcInputs) redeclare(link *symbols.Symbol, param program.CalcParam, merged []int) {
	sym, name := param.Sym, param.Name
	at := merged[0]
	var apart []program.CalcParam
	for _, other := range merged {
		if rest, stays := declaredApart(&f.params[other], sym, name, f.env, f.trees); stays {
			apart = append(apart, rest)
		}
	}
	for _, other := range merged {
		f.state(f.params[other])
	}
	// A redeclaration binding no value keeps the inherited one, written in the scope of
	// the calc that stated it: a fixed binding, else the first general's default.
	if param.Default == 0 {
		for _, other := range firstGeneralFirst(merged, f.params, link, f.env) {
			f.inherit(&param, f.params[other])
		}
	}
	var redeclared []program.CalcMember
	for _, other := range merged {
		redeclared = append(redeclared, f.params[other].Declarations...)
		if !slices.ContainsFunc(apart, func(rest program.CalcParam) bool { return rest.Name == f.params[other].Name }) {
			*f.aliases = program.AliasRedefined(*f.aliases, f.params[other].Name, name)
		}
	}
	param.Declarations = declarationsOf(redeclared, link, sym, name)
	f.params[at] = param
	f.index[name] = at
	for i := len(merged) - 1; i > 0; i-- {
		f.params = dropParameter(f.params, f.index, merged[i], at)
	}
	for _, rest := range apart {
		f.index[rest.Name] = len(f.params)
		f.params = append(f.params, rest)
	}
}

// state remembers a redefined input as its general left it, for each of its declarations
// not remembered yet.
func (f *calcInputs) state(redefined program.CalcParam) {
	for _, declared := range redefined.Declarations {
		if _, kept := f.stated[declared.Feature]; !kept {
			f.stated[declared.Feature] = redefined
		}
	}
}

// shareDefault gives param, a second input redefining inputs another already redefined,
// their default as the first kept it: by the order of the generals, not of its clause.
func (f *calcInputs) shareDefault(link *symbols.Symbol, param *program.CalcParam) {
	var shared []program.CalcParam
	for _, target := range siblingRedeclared(f.params, *param, f.env) {
		if inherited, kept := f.stated[target]; kept {
			shared = append(shared, inherited)
		}
	}
	slots := make([]int, len(shared))
	for i := range slots {
		slots[i] = i
	}
	for _, slot := range firstGeneralFirst(slots, shared, link, f.env) {
		f.inherit(param, shared[slot])
	}
}

// inSignatureOrder puts the flattened inputs in the order an invocation of sym is validated
// against (KerML 7.4.7.2); one the signature does not list, such as an actor, keeps its place.
func inSignatureOrder(params []program.CalcParam, sym *symbols.Symbol, env CalcEnv) []program.CalcParam {
	signature := env.Semantics.SignatureParametersOf(sym)
	position := func(param program.CalcParam) int {
		return slices.IndexFunc(signature, func(listed semantics.SignatureParameter) bool {
			return listed.Symbol == param.Sym || slices.ContainsFunc(param.Declarations, func(declared program.CalcMember) bool {
				return declared.Feature == listed.Symbol
			})
		})
	}
	var slots []int
	var listed []program.CalcParam
	for i, param := range params {
		if position(param) >= 0 {
			slots = append(slots, i)
			listed = append(listed, param)
		}
	}
	slices.SortStableFunc(listed, func(a, b program.CalcParam) int { return position(a) - position(b) })
	for i, slot := range slots {
		params[slot] = listed[i]
	}
	return params
}

// aliasShortNames maps the short name of each declaration of a parameter or output to the
// name it is bound under, so both name one binding; a member's own name is never aliased.
func aliasShortNames(aliases map[string]string, params []program.CalcParam, outputs []program.CalcOutput) map[string]string {
	named := make(map[string]bool, len(params)+len(outputs))
	for _, param := range params {
		named[param.Name] = true
	}
	for _, out := range outputs {
		named[out.Name] = true
	}
	alias := func(declarations []program.CalcMember, name string) {
		for _, declared := range declarations {
			short := declared.Feature.ShortName
			if name == "" || short == "" || named[short] {
				continue
			}
			if _, taken := aliases[short]; taken {
				continue
			}
			if aliases == nil {
				aliases = make(map[string]string)
			}
			aliases[short] = name
		}
	}
	for _, param := range params {
		alias(param.Declarations, param.Name)
	}
	for _, out := range outputs {
		alias(out.Declarations, out.Name)
	}
	return aliases
}

// unnamedKeys is what the inputs with no effective name along one chain are keyed by.
type unnamedKeys struct {
	of map[*symbols.Symbol]string
	// taken holds the names the chain declares and the keys given out, which no new key repeats.
	taken map[string]bool
}

// name is what the flattened inputs index sym by: its key when it has no name.
func (keys unnamedKeys) name(sym *symbols.Symbol) string {
	if key, keyed := keys.of[sym]; keyed {
		return key
	}
	return sym.Name
}

// assign keys the unnamed input sym, at position in the signature of its calc: by the key
// of the unnamed input it redefines at its position, else by one nothing else answers to.
func (keys unnamedKeys) assign(sym *symbols.Symbol, position int, env CalcEnv) string {
	for _, redefined := range env.Semantics.ImplicitParameterRedefinitions(sym) {
		if key, keyed := keys.of[redefined]; keyed {
			keys.of[sym] = key
			return key
		}
	}
	key := program.UnnamedParamName(position)
	for keys.taken[key] {
		key = "<" + key + ">"
	}
	keys.of[sym], keys.taken[key] = key, true
	return key
}

// declaredNames is the set of names the members of the calcs along chain declare.
func declaredNames(chain []*symbols.Symbol) map[string]bool {
	names := make(map[string]bool)
	for _, link := range chain {
		for _, member := range UnwrappedDeclMembers(link.Decl) {
			if subject, ok := SubjectDeclaration(member); ok {
				names[subject.Name] = true
			} else if usage, ok := member.(*ast.Usage); ok {
				if name, _ := ast.EffectiveName(usage); name != "" {
					names[name] = true
				}
			}
		}
	}
	return names
}

// declarationsOf appends the declaration of sym by link, under name, to those it
// redeclares; a member link declares no symbol for states nothing.
func declarationsOf(redeclared []program.CalcMember, link, sym *symbols.Symbol, name string) []program.CalcMember {
	if sym == nil {
		return redeclared
	}
	out := make([]program.CalcMember, len(redeclared), len(redeclared)+1)
	copy(out, redeclared)
	return append(out, program.CalcMember{Feature: sym, Owner: link, Name: name})
}

// redeclaredIndex finds the flattened member sym (named name) redeclares: by its own
// name, by a redefinition (`in y :>> x`), else by its role's position (actor over actor).
func redeclaredIndex(index map[string]int, keys unnamedKeys, sym *symbols.Symbol, name string, env CalcEnv) (int, bool) {
	if at, seen := index[name]; seen {
		return at, true
	}
	for _, redefined := range env.Semantics.RedefinedFeatures(sym) {
		if at, seen := index[keys.name(redefined)]; seen {
			return at, true
		}
	}
	for _, redefined := range env.Semantics.ImplicitRoleRedefinitions(sym) {
		if at, seen := index[keys.name(redefined)]; seen {
			return at, true
		}
	}
	return 0, false
}

// redeclaredInputs lists, in order, the flattened inputs param redeclares. An input its own
// calc declared under another name is a second parameter at that place, never one of them.
func redeclaredInputs(index map[string]int, keys unnamedKeys, params []program.CalcParam, param program.CalcParam, unnamed bool, env CalcEnv) []int {
	at, seen := redeclaredInput(index, keys, param.Sym, param.Name, env)
	if !seen {
		return nil
	}
	_, named := index[param.Name]
	redefined := append([]int{at}, alsoRedeclared(index, keys, param.Sym, at, unnamed || !named, env)...)
	redefined = slices.DeleteFunc(redefined, func(other int) bool {
		return declaringCalc(params[other]) == declaringCalc(param) && params[other].Sym != param.Sym && params[other].Name != param.Name
	})
	return slices.Sorted(slices.Values(redefined))
}

// declaringCalc is the calc whose body declares param: its Owner is where its default was
// written, a general's when the declaration binds none and inherits one.
func declaringCalc(param program.CalcParam) *symbols.Symbol {
	if len(param.Declarations) == 0 {
		return param.Owner
	}
	return param.Declarations[len(param.Declarations)-1].Owner
}

// siblingRedeclared lists the inherited inputs param redefines that an input its own calc
// declared before it redefines too.
func siblingRedeclared(params []program.CalcParam, param program.CalcParam, env CalcEnv) []*symbols.Symbol {
	var shared []*symbols.Symbol
	for _, target := range append(env.Semantics.RedefinedFeatures(param.Sym), env.Semantics.ImplicitParameterRedefinitions(param.Sym)...) {
		redeclares := func(other program.CalcParam) bool {
			return other.Sym != param.Sym && declaringCalc(other) == declaringCalc(param) &&
				slices.ContainsFunc(other.Declarations, func(declared program.CalcMember) bool { return declared.Feature == target })
		}
		if slices.ContainsFunc(params, redeclares) && !slices.Contains(shared, target) {
			shared = append(shared, target)
		}
	}
	return shared
}

// redeclaredInput is redeclaredIndex for an input, which stating neither a name the chain
// knows nor a redefinition redefines the input at its position in a general (KerML 7.4.7.2).
func redeclaredInput(index map[string]int, keys unnamedKeys, sym *symbols.Symbol, name string, env CalcEnv) (int, bool) {
	if at, seen := redeclaredIndex(index, keys, sym, name, env); seen {
		return at, true
	}
	for _, redefined := range env.Semantics.ImplicitParameterRedefinitions(sym) {
		if at, seen := index[keys.name(redefined)]; seen {
			return at, true
		}
	}
	return 0, false
}

// declaredApart takes out of param, which sym redefines under name, the declarations by
// generals unrelated to the one sym redefines: an input of their own, under the name they state.
func declaredApart(param *program.CalcParam, sym *symbols.Symbol, name string, env CalcEnv, trees *CalcTrees) (program.CalcParam, bool) {
	if param.Name == name {
		return program.CalcParam{}, false
	}
	targets := append(env.Semantics.RedefinedFeatures(sym), env.Semantics.ImplicitParameterRedefinitions(sym)...)
	var redefined, rest []program.CalcMember
	for _, declared := range param.Declarations {
		if slices.Contains(targets, declared.Feature) {
			redefined = append(redefined, declared)
		}
	}
	related := func(a, b *symbols.Symbol) bool {
		return a == b || slices.Contains(env.Semantics.MemberSources(a), b) || slices.Contains(env.Semantics.MemberSources(b), a)
	}
	kept := make([]program.CalcMember, 0, len(param.Declarations))
	for _, declared := range param.Declarations {
		if slices.ContainsFunc(redefined, func(target program.CalcMember) bool { return related(target.Owner, declared.Owner) }) {
			kept = append(kept, declared)
		} else {
			rest = append(rest, declared)
		}
	}
	if len(redefined) == 0 || len(rest) == 0 {
		return program.CalcParam{}, false
	}
	apart := *param
	apart.Declarations = rest
	restate := func(into *program.CalcParam) {
		last := into.Declarations[len(into.Declarations)-1]
		into.Sym, into.Owner, into.Default = last.Feature, last.Owner, 0
		for _, declared := range slices.Backward(into.Declarations) {
			if usage, ok := unwrapMembership(declared.Feature.Decl).(*ast.Usage); ok && usage.Value != nil {
				into.Owner, into.Default = declared.Owner, trees.intern(usage.Value, declared.Owner)
				break
			}
		}
	}
	restate(&apart)
	param.Declarations = kept
	if slices.ContainsFunc(rest, func(declared program.CalcMember) bool { return declared.Owner == param.Owner }) {
		restate(param)
	}
	return apart, true
}

// redefinesByPosition reports whether sym, stating no redefinition, sits at the
// position of a declaration of param in a general calc (KerML 7.4.7.2).
func redefinesByPosition(sym *symbols.Symbol, param program.CalcParam, env CalcEnv) bool {
	for _, target := range env.Semantics.ImplicitParameterRedefinitions(sym) {
		if slices.ContainsFunc(param.Declarations, func(declared program.CalcMember) bool { return declared.Feature == target }) {
			return true
		}
	}
	return false
}

// firstGeneralFirst orders the inputs at slots by the general of link each reaches it
// through, in the order link states its generals: what it specializes, then the feature it
// reference-subsets.
func firstGeneralFirst(slots []int, params []program.CalcParam, link *symbols.Symbol, env CalcEnv) []int {
	generals := slices.Clone(env.Semantics.DirectSupertypes(link))
	if referenced := env.Semantics.ReferencedFeature(link); referenced != nil {
		generals = append(generals, referenced)
	}
	general := func(slot int) int {
		owner := params[slot].Owner
		if declarations := params[slot].Declarations; len(declarations) > 0 {
			owner = declarations[len(declarations)-1].Owner
		}
		return slices.IndexFunc(generals, func(g *symbols.Symbol) bool {
			return g == owner || slices.Contains(env.Semantics.MemberSources(g), owner)
		})
	}
	out := slices.Clone(slots)
	slices.SortStableFunc(out, func(a, b int) int { return general(a) - general(b) })
	return out
}

// alsoRedeclared lists the flattened inputs sym redefines besides the one at at: by clause,
// and by its position unless it only restates an input by name (byPosition says it does not).
func alsoRedeclared(index map[string]int, keys unnamedKeys, sym *symbols.Symbol, at int, byPosition bool, env CalcEnv) []int {
	redefined := env.Semantics.RedefinedFeatures(sym)
	if byPosition || len(redefined) != 0 {
		redefined = append(redefined[:len(redefined):len(redefined)], env.Semantics.ImplicitParameterRedefinitions(sym)...)
	}
	var out []int
	for _, feature := range redefined {
		other, seen := index[keys.name(feature)]
		if !seen || other == at || slices.Contains(out, other) {
			continue
		}
		out = append(out, other)
	}
	return out
}

// dropParameter removes the input at gone, which the one at into now stands for:
// the names it was indexed by lead to into, and the later inputs move up.
func dropParameter(params []program.CalcParam, index map[string]int, gone, into int) []program.CalcParam {
	for name, i := range index {
		switch {
		case i == gone:
			index[name] = into
		case i > gone:
			index[name] = i - 1
		}
	}
	return slices.Delete(params, gone, gone+1)
}

// linkSubject is the subject a link of a specialization chain declares, with the member declaring it.
type linkSubject struct {
	link    *symbols.Symbol
	member  ast.Node
	subject SubjectDecl
}

// subjectParameter records link's subject among params: refining the subject an
// earlier link declared, else inserting it first, the position a subject binds by.
func subjectParameter(
	params []program.CalcParam, index map[string]int, aliases *map[string]string,
	declared linkSubject, env CalcEnv, trees *CalcTrees,
) []program.CalcParam {
	link, member, subject := declared.link, declared.member, declared.subject
	sym := memberSymbol(declScope(link), member)
	param := program.CalcParam{
		Name: subject.Name, Default: trees.intern(subject.Value, link), Owner: link, IsSubject: true,
		Sym: sym,
	}
	at := -1
	for i := range params {
		if params[i].IsSubject {
			at = i
			break
		}
	}
	if at < 0 {
		if seen, ok := redeclaredIndex(index, unnamedKeys{}, sym, subject.Name, env); ok {
			at = seen
		}
	}
	if at >= 0 {
		// A redeclaration binding no value keeps the inherited binding; one
		// declaring no name keeps the inherited name.
		if param.Default == 0 {
			param.Default, param.Owner = params[at].Default, params[at].Owner
		}
		if param.Name == "" {
			param.Name = params[at].Name
		}
		param.Declarations = declarationsOf(params[at].Declarations, link, sym, subject.Name)
		if params[at].Name != param.Name {
			*aliases = program.AliasRedefined(*aliases, params[at].Name, param.Name)
			delete(index, params[at].Name)
		}
		params[at] = param
		index[param.Name] = at
		return params
	}
	param.Declarations = declarationsOf(nil, link, sym, subject.Name)
	if param.Name == "" {
		param.Name = "subject"
	}
	for name, i := range index {
		index[name] = i + 1
	}
	index[param.Name] = 0
	return append([]program.CalcParam{param}, params...)
}

// calcOutputs flattens the output features declared along chain (most general
// first), as calcParameters does the inputs, recording renamed ones in aliases.
func calcOutputs(chain []*symbols.Symbol, env CalcEnv, trees *CalcTrees, aliases *map[string]string) []program.CalcOutput {
	var outs []program.CalcOutput
	index := make(map[string]int)

	for _, link := range chain {
		for _, member := range UnwrappedDeclMembers(link.Decl) {
			usage, ok := member.(*ast.Usage)
			if !ok {
				continue
			}
			if usage.Direction != ast.DirOut && usage.Direction != ast.DirInOut && !usage.IsResult {
				continue
			}
			// An output written as a redefinition names the one it overrides.
			name, _ := ast.EffectiveName(usage)
			sym := memberSymbol(declScope(link), usage)
			out := program.CalcOutput{Name: name, Value: trees.intern(usage.Value, link), Owner: link, IsResult: usage.IsResult,
				IsInitial: usage.Value != nil && usage.ValueIsInitial, Declarations: declarationsOf(nil, link, sym, name)}
			if usage.Direction == ast.DirInOut {
				// The value an `inout` declares is the default of the parameter, not a
				// binding of the output: the invocation binds it either way.
				out.IsInOut, out.Value = true, 0
			}

			var at int
			var seen bool
			if name != "" {
				at, seen = redeclaredIndex(index, unnamedKeys{}, sym, name, env)
			} else {
				// An anonymous result parameter has no name to redeclare by, so
				// it refines the anonymous result it inherits.
				at, seen = indexOfAnonymousResult(outs)
			}
			if seen {
				out = redeclaredOutput(out, outs[at], link, sym, name)
				if name != "" {
					*aliases = program.AliasRedefined(*aliases, outs[at].Name, name)
					index[name] = at
				}
				outs[at] = out
				continue
			}
			if name != "" {
				index[name] = len(outs)
			}
			outs = append(outs, out)
		}
	}
	return outs
}

// redeclaredOutput is out as the redeclaration of prior: a value it does not state stays prior's.
func redeclaredOutput(out, prior program.CalcOutput, link, sym *symbols.Symbol, name string) program.CalcOutput {
	if out.Value == 0 {
		out.Value = prior.Value
		out.Owner = prior.Owner
		out.IsInitial = prior.IsInitial
	}
	out.Declarations = declarationsOf(prior.Declarations, link, sym, name)
	return out
}

// indexOfAnonymousResult finds the unnamed result parameter among outs, which is
// the one an unnamed redeclaration refines.
func indexOfAnonymousResult(outs []program.CalcOutput) (int, bool) {
	for i, out := range outs {
		if out.Name == "" {
			return i, true
		}
	}
	return 0, false
}

// assignedOutputs are the outputs the body's statements assign, on any path
// through it: what the calc computes, whichever way an execution branches.
func assignedOutputs(stmts []Statement, outputs []program.CalcOutput, aliases map[string]string) map[string]bool {
	declared := make(map[string]string, len(outputs)+len(aliases))
	for _, out := range outputs {
		if out.Name != "" && !out.IsInOut {
			declared[out.Name] = out.Name
		}
	}
	for alias, name := range aliases {
		if _, ok := declared[name]; ok {
			declared[alias] = name
		}
	}
	assigned := make(map[string]bool)
	collectAssignedOutputs(stmts, declared, assigned)
	return assigned
}

// collectAssignedOutputs walks the statements and their blocks for assignments to a
// declared output by any of its names; a chained target writes another object's feature.
func collectAssignedOutputs(stmts []Statement, declared map[string]string, assigned map[string]bool) {
	for _, stmt := range stmts {
		switch s := stmt.(type) {
		case Assign:
			if name, ok := declared[s.Target]; ok && s.Chain == nil {
				assigned[name] = true
			}
		case Block:
			collectAssignedOutputs(s.Steps(), declared, assigned)
		case Loop:
			collectAssignedOutputs(s.Body.Steps(), declared, assigned)
		case If:
			collectAssignedOutputs(s.Then.Steps(), declared, assigned)
			if s.Else != nil {
				collectAssignedOutputs(s.Else.Steps(), declared, assigned)
			}
		}
	}
}

// calcBodyWithOrder returns the body the invoked calc runs — its own, else the closest
// inherited one — with its statement order and the calc whose scope it is written in.
func calcBodyWithOrder(chain []*symbols.Symbol, env CalcEnv, exprs *ExprTable) ([]Statement, *StatementOrder, *symbols.Symbol) {
	var stated []Statement
	var statedOrder *StatementOrder
	var owner *symbols.Symbol
	for i := len(chain) - 1; i >= 0; i-- {
		link := chain[i]
		stmts, order := CalcBodyWithOrder(link.Decl, UnwrappedDeclMembers(link.Decl), link.Scope, env.Resolver, exprs)
		if Returns(stmts) {
			return redefinedDeclarations(stmts, chain[i+1:], env, exprs), order, link
		}
		// A body that computes but returns nothing leaves an inherited result in
		// force, so keep looking up the chain before settling for it.
		if stated == nil && len(stmts) > 0 {
			stated, statedOrder, owner = stmts, order, link
		}
	}
	return stated, statedOrder, owner
}

// redefinedDeclarations restates each attribute the body declares that a more specific link
// redefines with a value, the most specific last: the run binds the redefining feature's value.
func redefinedDeclarations(stmts []Statement, specific []*symbols.Symbol, env CalcEnv, exprs *ExprTable) []Statement {
	if env.Semantics == nil {
		return stmts
	}
	redefining := make(map[*symbols.Symbol]Declare)
	for _, link := range specific {
		scope := declScope(link)
		for _, member := range UnwrappedDeclMembers(link.Decl) {
			usage, ok := member.(*ast.Usage)
			if !ok || usage.Kind != ast.UsageAttribute || usage.Value == nil {
				continue
			}
			sym := memberSymbol(scope, usage)
			if sym == nil {
				continue
			}
			restated := Declare{
				value: usage.Value, Binding: valueIsBinding(usage.Value, usage.ValueIsInitial, usage.ValueIsDefault),
				node: usage, Scope: scope, Symbol: sym, Restated: true,
			}
			for _, redefined := range env.Semantics.AllRedefinedFeatures(sym) {
				redefining[redefined] = restated
			}
		}
	}
	for i, stmt := range stmts {
		declared, ok := stmt.(Declare)
		if !ok || declared.Symbol == nil {
			continue
		}
		if restated, ok := redefining[declared.Symbol]; ok {
			// The body reads the feature under the name it declares it by.
			restated.Name = declared.Name
			stmts[i] = withExprs(restated, exprs)
		}
	}
	return stmts
}

func calcBindings(chain []*symbols.Symbol, env CalcEnv) []Binding {
	var out []Binding
	for _, link := range chain {
		if link != nil {
			out = append(out, ToBindings(link.Decl, declScope(link), env.Semantics)...)
		}
	}
	return out
}

// resultBindingExpr is the expression a binding connector binds to `result`, nil for none.
func resultBindingExpr(bindings []Binding) ast.Node {
	var result ast.Node
	for _, binding := range bindings {
		for i := range binding.Ends {
			if binding.Ends[i].Path != "result" {
				continue
			}
			other := binding.Ends[1-i]
			if other.expr != nil {
				result = other.expr
			}
		}
	}
	return result
}

// CalcStatesComputation reports whether a calc chain states a computation: a body
// that returns or assigns an output, or a binding of the result.
func CalcStatesComputation(chain []*symbols.Symbol, env CalcEnv) bool {
	body, _, _ := calcBodyWithOrder(chain, env, nil)
	if Returns(body) || resultBindingExpr(calcBindings(chain, env)) != nil {
		return true
	}
	var aliases map[string]string
	// The table is discarded: only which outputs are assigned is read, so no name is resolved.
	trees := &CalcTrees{}
	return len(assignedOutputs(CalcSteps(body), calcOutputs(chain, env, trees, &aliases), aliases)) > 0
}

// UnboundResultHint explains a `return` that declares a result parameter without
// binding it (`return h;` declares h, it does not return the member h).
func UnboundResultHint(chain []*symbols.Symbol) string {
	for i := len(chain) - 1; i >= 0; i-- {
		if chain[i] == nil {
			continue
		}
		members := UnwrappedDeclMembers(chain[i].Decl)
		result := unboundResultParameter(members)
		if result == nil {
			continue
		}
		name, _ := ast.EffectiveName(result)
		who, trailing, expr := "the result parameter", "of the body", "<expr>"
		typ := TypeText(result)
		if name != "" {
			spelled := source.NameText(name)
			who = "result parameter " + spelled
			if sibling := valuedMemberNamed(members, name, result); sibling != nil {
				trailing, expr = "`"+spelled+"`", spelled
				if typ == "" {
					typ = TypeText(sibling)
				}
			}
		}
		if typ == "" {
			typ = "<type>"
		}
		return ": " + who + " binds no value; write the result as the trailing expression " + trailing +
			", or bind it with `return : " + typ + " = " + expr + ";`"
	}
	return ""
}

// unboundResultParameter returns the body's `return` member that binds no value.
func unboundResultParameter(members []ast.Node) *ast.Usage {
	for _, member := range members {
		if u, ok := member.(*ast.Usage); ok && u.IsResult && u.Value == nil {
			return u
		}
	}
	return nil
}

// valuedMemberNamed returns the body member called name, other than except,
// whose declaration binds a value; an unbound one would not compute a result.
func valuedMemberNamed(members []ast.Node, name string, except *ast.Usage) *ast.Usage {
	for _, member := range members {
		u, ok := member.(*ast.Usage)
		if !ok || u == except || u.Value == nil {
			continue
		}
		if actual, _ := ast.EffectiveName(u); actual == name {
			return u
		}
	}
	return nil
}
