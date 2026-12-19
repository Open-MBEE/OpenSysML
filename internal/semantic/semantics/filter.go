package semantics

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Element filters (KerML 8.2.4 ElementFilterMembership, SysML v2 7.4.4) select
// which of a namespace's imported memberships are memberships of it, and which
// elements an import brings in. A filter condition is a predicate over one
// candidate *element* — not over a value — evaluated with the candidate as the
// implicit `self`, so it is answered here, against symbols, and not by the
// runtime value evaluator, which has no instance to evaluate against while names
// are still being resolved.
//
// Evaluation is in two steps, both memoized: a condition is compiled once to a
// symbols.FilterPredicate whose element references are resolved, and the
// predicate is then run against each candidate. The compiled form is also what a
// library carries in its index cache, so a filtered import selects the same
// elements whether its library was parsed or restored.
//
// Reading a feature bound to nothing yields the empty sequence, which orderings
// (declared over `DataValue[1]`) propagate and `==`/`!=` (over `[0..1]`) decide
// against any value. Nothing is not true, so the candidate is not selected: a
// verdict, not the unevaluable case, and so not reported.

var (
	// ErrFilterUnevaluable reports a filter condition outside the subset of
	// predicates the evaluator implements, or one naming something that does
	// not resolve. Such a condition selects nothing and rejects nothing: it is
	// reported, and the candidate is kept, so that an unevaluable filter never
	// silently hides model content.
	ErrFilterUnevaluable = errors.New("filter condition cannot be evaluated")

	// ErrFilterNotBoolean reports a filter condition that evaluates to
	// something other than a boolean, which cannot select elements.
	ErrFilterNotBoolean = errors.New("filter condition is not boolean-valued")
)

// FilterError is why a filter condition could not decide a candidate. Reason
// describes the part at fault in the terms a diagnostic message uses, and Span
// locates it.
type FilterError struct {
	Reason string
	Span   source.Span
	Err    error
}

func (e *FilterError) Error() string {
	if e.Reason == "" {
		return e.Err.Error()
	}
	return e.Err.Error() + ": " + e.Reason
}

func (e *FilterError) Unwrap() error { return e.Err }

// filterKey memoizes one candidate's verdict for one compiled condition.
type filterKey struct {
	pred *symbols.FilterPredicate
	cand *symbols.Symbol
}

// filterVerdict is a decided candidate: the truth value, or why there is none.
type filterVerdict struct {
	value bool
	err   error
}

// SatisfiesElementFilter reports whether cand is selected by the filter
// condition. It is the form the symbol layer's enumeration installs (see
// symbols.Index.SetElementFilter): a condition that cannot be evaluated, or that
// is not boolean-valued, keeps the candidate rather than dropping it — the
// diagnostic is what reports it (see passes.checkElementFilters), because losing
// model content silently is worse than surfacing an element a filter meant to
// hide.
func (m *Model) SatisfiesElementFilter(f symbols.ElementFilter, cand *symbols.Symbol) bool {
	ok, err := m.EvalElementFilter(f, cand)
	if err != nil {
		return true
	}
	return ok
}

// filterSubject is the memberElement a condition is judged on: what an alias names
// (KerML 8.3.4.13.4). A miss is not kept, so the alias's own reference still reports.
func (m *Model) filterSubject(cand *symbols.Symbol) *symbols.Symbol {
	if cand.Kind != symbols.SymbolAlias || m.resolver == nil {
		return cand
	}
	seen := map[*symbols.Symbol]bool{}
	for cur := cand; cur != nil && !seen[cur]; {
		if cur.Kind != symbols.SymbolAlias {
			return cur
		}
		seen[cur] = true
		next, ok := m.resolver.AliasTarget(cur)
		if !ok {
			break
		}
		cur = next
	}
	return cand
}

// EvalElementFilter evaluates a filter condition for one candidate element,
// returning whether the candidate is selected, or a *FilterError saying why no
// verdict is possible.
func (m *Model) EvalElementFilter(f symbols.ElementFilter, cand *symbols.Symbol) (bool, error) {
	if cand == nil {
		return true, &FilterError{Err: ErrFilterUnevaluable, Reason: "there is no element to evaluate it for", Span: f.Span}
	}
	pred := m.CompileElementFilter(f)
	if pred == nil {
		return true, &FilterError{Err: ErrFilterUnevaluable, Reason: "the condition is empty", Span: f.Span}
	}
	cand = m.filterSubject(cand)
	defer m.own(cand).LeaveDoc()
	key := filterKey{pred: pred, cand: cand}
	if v, ok := m.filterVerdicts[key]; ok {
		return v.value, v.err
	}
	val, err := m.evalPredicate(pred, cand)
	if err == nil && val.Kind == symbols.FilterValueEmpty {
		val = boolValue(false) // nothing is not true, so it selects nothing
	}
	if err == nil && val.Kind != symbols.FilterValueBool {
		err = &FilterError{Err: ErrFilterNotBoolean, Reason: describeValueKind(val.Kind), Span: pred.Span}
	}
	verdict := filterVerdict{value: err == nil && val.Bool, err: err}
	// Only a decided verdict is remembered. A condition can be unevaluable
	// because the element it names is not indexed yet — an import is expanded
	// while the index is still filling — and re-deciding it later is what keeps
	// the answer from depending on when it was first asked; nor is one decided
	// over the partial `about` index while it is being built.
	if err == nil && !m.aboutBuilding {
		journal(m, m.filterVerdicts, key, cand.Decl)
		m.filterVerdicts[key] = verdict
	}
	return verdict.value, verdict.err
}

// CompileElementFilter returns the condition compiled to a predicate over a
// candidate element, by resolving the elements it names against the scope it was
// written in. Returns nil for an empty condition.
func (m *Model) CompileElementFilter(f symbols.ElementFilter) *symbols.FilterPredicate {
	if f.Expr == nil {
		return nil
	}
	defer m.ownScope(f.Scope).LeaveDoc()
	if pred, ok := m.filterPreds[f.Expr]; ok {
		return pred
	}
	// The names a condition uses are not subject to the condition itself, so
	// they resolve through the namespace's imports unfiltered.
	var pred *symbols.FilterPredicate
	if FilterNestsTooDeep(f.Expr) {
		pred = evaluatorUnsupported(spanOf(f.Expr), filterDepthLimitation, nil)
	} else {
		m.resolver.InCondition(func() { pred = m.compileCondition(f.Scope, f.Expr) })
	}
	journal(m, m.filterPreds, f.Expr, f.Expr)
	m.filterPreds[f.Expr] = pred
	return pred
}

// MaxFilterDepth bounds how deep a filter condition nests the expressions compiling it
// descends into: compiling and evaluating recurse per level, on a depth the document chooses.
const MaxFilterDepth = 256

const filterDepthLimitation = "the condition nests its operators too deeply"

// FilterNestsTooDeep reports whether a condition nests operators, sequences, constructor
// arguments and feature chains past MaxFilterDepth, at no call depth of its own.
func FilterNestsTooDeep(expr ast.Node) bool {
	type level struct {
		node  ast.Node
		depth int
	}
	pending := []level{{expr, 1}}
	for len(pending) > 0 {
		at := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		operands, nests := nestedOperands(at.node)
		if !nests {
			continue
		}
		if at.depth > MaxFilterDepth {
			return true
		}
		for _, o := range operands {
			pending = append(pending, level{o, at.depth + 1})
		}
	}
	return false
}

// nestedOperands is the expressions one level below an expression that nests others,
// and false for one that nests none.
func nestedOperands(n ast.Node) ([]ast.Node, bool) {
	switch e := n.(type) {
	case *ast.OperatorExpr:
		return e.Operands, true
	case *ast.SequenceExpr:
		return e.Elements, true
	case *ast.ConstructorExpr:
		return constructorArgs(e), true
	case *ast.FeatureChainExpr:
		return []ast.Node{e.Operand}, true
	}
	return nil, false
}

// compileCondition compiles one filter expression, resolving every element it
// names. A part of the condition it does not implement compiles to a
// FilterUnsupported node carrying the reason, so that the whole condition is
// still a predicate — one that reports instead of deciding.
func (m *Model) compileCondition(scope *symbols.Scope, n ast.Node) *symbols.FilterPredicate {
	switch e := n.(type) {
	case *ast.OperatorExpr:
		if v, ok := EvalConst(n); ok {
			return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: constValue(v), Span: spanOf(n)}
		}
		return m.compileOperator(scope, e)
	case *ast.FeatureChainExpr:
		return m.compileFeatureChain(scope, e)
	case *ast.FeatureReference:
		return m.compileReference(scope, e.Name, spanOf(e))
	case *ast.LiteralInteger, *ast.LiteralReal, *ast.LiteralBool, *ast.LiteralInfinity:
		if v, ok := EvalConst(n); ok {
			return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: constValue(v), Span: spanOf(n)}
		}
	case *ast.LiteralString:
		return &symbols.FilterPredicate{
			Op:    symbols.FilterConst,
			Value: symbols.FilterValue{Kind: symbols.FilterValueString, Str: source.StringValue(e.Value)},
			Span:  spanOf(e),
		}
	case *ast.NullExpr:
		// `null` is the empty sequence, and model-level evaluable (KerML 7.4.9).
		return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: emptyValue(), Span: spanOf(e)}
	case *ast.ConstructorExpr:
		return m.compileConstructor(scope, e)
	}
	return unsupported(spanOf(n), fmt.Sprintf("%s is not a supported filter condition", describeNode(n)))
}

// compileConstructor compiles `new T(…)`: model-level evaluable when its
// arguments are (KerML 7.4.9), and yielding an instance, never a truth value.
func (m *Model) compileConstructor(scope *symbols.Scope, e *ast.ConstructorExpr) *symbols.FilterPredicate {
	instance, fault := m.constructedInstance(scope, e)
	if fault != nil {
		return fault
	}
	for _, arg := range constructorArgs(e) {
		if p := m.compileCondition(scope, arg); p.Op == symbols.FilterUnsupported {
			return p
		}
	}
	for _, arg := range e.NamedArgs {
		if p := m.compileCondition(scope, arg.Value); p.Op == symbols.FilterUnsupported {
			return p
		}
	}
	return instance
}

// constructedInstance is the instance `new T(…)` yields before its arguments are looked
// at, or the reason its type cannot be constructed.
func (m *Model) constructedInstance(scope *symbols.Scope, e *ast.ConstructorExpr) (instance, fault *symbols.FilterPredicate) {
	span := spanOf(e)
	if e.Type == nil {
		return nil, unsupported(span, "the constructor names no type")
	}
	_, typeFQN, ok := m.resolveType(scope, e.Type)
	if !ok {
		return nil, unsupported(span, fmt.Sprintf("the constructed type %s does not resolve", e.Type.Text()))
	}
	return &symbols.FilterPredicate{
		Op:    symbols.FilterConst,
		Value: symbols.FilterValue{Kind: symbols.FilterValueInstance, RefFQN: typeFQN},
		Span:  span,
	}, nil
}

// compileOperator compiles the operators a filter condition is written with:
// classification against a metadata type, boolean composition, and comparison.
func (m *Model) compileOperator(scope *symbols.Scope, e *ast.OperatorExpr) *symbols.FilterPredicate {
	span := spanOf(e)
	switch e.Operator {
	case ast.OpAt, ast.OpMetaAt:
		return m.compileClassification(scope, e)

	case ast.OpNot:
		if len(e.Operands) != 1 {
			return unsupported(span, "`not` needs one operand")
		}
		return &symbols.FilterPredicate{
			Op:       symbols.FilterNot,
			Operands: []*symbols.FilterPredicate{m.compileCondition(scope, e.Operands[0])},
			Span:     span,
		}
	}
	if composesFilterOperands(e.Operator) {
		if len(e.Operands) != 2 {
			return unsupported(span, fmt.Sprintf("`%s` needs two operands", e.Operator))
		}
		return &symbols.FilterPredicate{
			Op: binaryFilterOp(e.Operator),
			Operands: []*symbols.FilterPredicate{
				m.compileCondition(scope, e.Operands[0]),
				m.compileCondition(scope, e.Operands[1]),
			},
			Span: span,
		}
	}
	return unsupported(span, fmt.Sprintf("the `%s` operator is not supported in a filter condition", e.Operator))
}

// composesFilterOperands reports whether compileOperator compiles op from its two
// operands: Boolean composition and comparison.
func composesFilterOperands(op ast.OperatorKind) bool {
	switch op {
	case ast.OpAnd, ast.OpConditionalAnd, ast.OpOr, ast.OpConditionalOr,
		ast.OpXor, ast.OpImplies, ast.OpEq, ast.OpNeq, ast.OpLt, ast.OpLe,
		ast.OpGt, ast.OpGe:
		return true
	}
	return false
}

// compileClassification compiles `@T` and `@@T`. The operand is the element the
// condition is evaluated for, which the syntax leaves out; an explicit `self`
// says the same thing, and any other operand is a reference judged by its referent.
func (m *Model) compileClassification(scope *symbols.Scope, e *ast.OperatorExpr) *symbols.FilterPredicate {
	if len(e.Operands) == 0 {
		return m.classificationPredicate(scope, e)
	}
	reference, ok := e.Operands[0].(*ast.FeatureReference)
	if len(e.Operands) > 1 || !ok || reference.Name == nil {
		return unsupported(spanOf(e), fmt.Sprintf("`%s` in a filter condition classifies the element being filtered or one it names", e.Operator))
	}
	referent, ok := m.resolver.ResolveQualified(scope, reference.Name)
	if !ok || referent == nil {
		if isSelfReference(reference) {
			// Unresolved where nothing has a `self`, which name resolution reports.
			return m.classificationPredicate(scope, e)
		}
		return unresolvedReference(spanOf(reference), fmt.Sprintf("%s does not resolve", reference.Name.Text()))
	}
	if m.IsSelf(referent) {
		return m.classificationPredicate(scope, e)
	}
	return m.compileReferentClassification(scope, e, referent)
}

// compileReferentClassification compiles `x @ T` and `x @@ T` for a referent that is not the
// candidate's `self`: one answer for every candidate. `x @@ T` is `x.metadata @ T`, a
// metadata access, which is always model-level evaluable and reads the named element's own
// metadata, whatever kind of element it is (KerML 8.3.4.8.15, 8.4.4.9.8 rule 4). `x @ T`
// holds a feature reference, so x is a feature (8.3.4.8) that evaluates to its value when it
// has one and otherwise to itself, an element no type classifies (8.4.4.9.8 rule 3, 7.4.9.2).
func (m *Model) compileReferentClassification(scope *symbols.Scope, e *ast.OperatorExpr, referent *symbols.Symbol) *symbols.FilterPredicate {
	span := spanOf(e)
	if resolved, ok := m.resolver.ResolveAliasTarget(referent); ok && resolved != nil {
		referent = resolved
	}
	if e.Operator == ast.OpMetaAt {
		test := m.classificationPredicate(scope, e)
		if test.Op != symbols.FilterUnsupported {
			// The referent's metadata is read per evaluation: the `about` index it comes
			// from may be partial while a condition is compiled.
			test.Subject = referent
		}
		return test
	}
	if !referent.IsFeature() {
		return unsupported(span, fmt.Sprintf("%s is not a feature, so `@` has no value of it to classify", m.fqnOf(referent)))
	}
	if reason, notEvaluable := m.referenceNotEvaluable(referent); notEvaluable {
		return unsupported(span, reason)
	}
	test := m.classificationPredicate(scope, e)
	if test.Op == symbols.FilterUnsupported {
		return test
	}
	holds := false
	if usage, ok := referent.Decl.(*ast.Usage); ok && usage.Value != nil {
		if reason, refused := m.valueNotClassifiable(referent); refused {
			return unsupported(span, reason)
		}
		if holds, ok = m.constantClassifiedBy(m.operandValue(referent, usage.Value), m.predicateType(test)); !ok {
			return evaluatorUnsupported(span, operandValueLimitation, nil)
		}
	} else if referent.Recorded() && referent.Facts.Modifiers.Has(symbols.ModValued) {
		// A record keeps that the feature has a value, not the value.
		return evaluatorUnsupported(span, operandValueLimitation, nil)
	}
	return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: boolValue(holds), Span: span}
}

// operandValueLimitation is the reason `x @ T` reports for a feature whose value is not a
// literal constant, or is one that T may classify by its magnitude.
const operandValueLimitation = "the operand of `@` has a value that OpenSysML does not classify in a filter condition"

// scalarValueTypes are the library types of the constants a filter condition folds.
var scalarValueTypes = map[symbols.FilterValueKind]string{
	symbols.FilterValueBool:     "ScalarValues::Boolean",
	symbols.FilterValueInt:      "ScalarValues::Integer",
	symbols.FilterValueRational: "ScalarValues::Rational",
	symbols.FilterValueReal:     "ScalarValues::Real",
	symbols.FilterValueString:   "ScalarValues::String",
}

// constantClassifiedBy reports whether typ classifies the constant value compiles to: the
// empty sequence has no value to classify, and a scalar is classified by the supertypes of
// its library type. ok is false for a value that is no such constant, and for a scalar type
// outside those supertypes, which may classify the constant by its magnitude (`Natural`).
func (m *Model) constantClassifiedBy(value *symbols.FilterPredicate, typ *symbols.Symbol) (holds, ok bool) {
	if value == nil || value.Op != symbols.FilterConst || typ == nil {
		return false, false
	}
	if value.Value.Kind == symbols.FilterValueEmpty {
		return false, true
	}
	scalar := m.libraryTypeByFQN(scalarValueTypes[value.Value.Kind])
	root := m.libraryTypeByFQN("ScalarValues::ScalarValue")
	if scalar == nil || root == nil {
		return false, false
	}
	if scalar == typ || m.Conforms(scalar, typ) {
		return true, true
	}
	return false, typ != root && !m.Conforms(typ, root)
}

// classificationPredicate compiles the test `@T`/`@@T` states, leaving the
// element it is evaluated for to the caller: a filter condition supplies the
// candidate, and the value evaluator the element its subject denotes.
func (m *Model) classificationPredicate(scope *symbols.Scope, e *ast.OperatorExpr) *symbols.FilterPredicate {
	span := spanOf(e)
	op := symbols.FilterClassify
	if e.Operator == ast.OpMetaAt {
		op = symbols.FilterMetaClassify
	}
	if e.TypeRef == nil {
		return unsupported(span, fmt.Sprintf("`%s` names no type", e.Operator))
	}
	typ, typeFQN, ok := m.resolveType(scope, e.TypeRef)
	if !ok {
		return unsupported(span, fmt.Sprintf("the metadata type %s does not resolve", e.TypeRef.Text()))
	}
	return &symbols.FilterPredicate{Op: op, TypeFQN: typeFQN, Type: typ, Span: span}
}

// EvalClassification evaluates the classification `@T`/`@@T` that e writes
// against one element, for a caller that has settled which element the subject
// denotes — the runtime value evaluator, whose `@` has a subject expression a
// filter condition has no equivalent of. e's operand is not looked at here.
//
// The type is resolved and the verdict decided by the same code a filter
// condition is compiled and run with, so a classification cannot answer one way
// in a filter and another in an expression. A condition outside the evaluable
// subset — a type that does not resolve — is a *FilterError wrapping
// ErrFilterUnevaluable, as it is at the model level.
func (m *Model) EvalClassification(scope *symbols.Scope, e *ast.OperatorExpr, elem *symbols.Symbol) (bool, error) {
	if e == nil {
		return false, &FilterError{Err: ErrFilterUnevaluable, Reason: "there is no classification to evaluate"}
	}
	if elem == nil {
		return false, UnevaluableClassification("there is no element to classify", spanOf(e))
	}
	pred := m.classificationPredicate(scope, e)
	val, err := m.evalPredicate(pred, m.indexedElement(elem))
	if err != nil {
		return false, err
	}
	if val.Kind != symbols.FilterValueBool {
		return false, &FilterError{Err: ErrFilterNotBoolean, Reason: describeValueKind(val.Kind), Span: pred.Span}
	}
	return val.Bool, nil
}

// UnevaluableClassification reports a classification whose subject the caller
// could not settle — an expression denoting no element — as the same
// ErrFilterUnevaluable a filter condition outside the evaluable subset reports.
func UnevaluableClassification(reason string, span source.Span) error {
	return &FilterError{Err: ErrFilterUnevaluable, Reason: reason, Span: span}
}

const singleFeatureFilter = "a filter condition reads a single feature of an annotation"

// compileFeatureChain compiles the value of a feature of an annotation of the
// candidate: `(as Safety).isMandatory` reads isMandatory from the candidate's
// Safety annotation.
func (m *Model) compileFeatureChain(scope *symbols.Scope, e *ast.FeatureChainExpr) *symbols.FilterPredicate {
	span := spanOf(e)
	if e.Member == nil {
		return unsupported(span, singleFeatureFilter)
	}
	if len(e.Member.Parts) != 1 {
		switch r := chainRoot(e).(type) {
		case *ast.CastExpr:
			return unsupported(span, singleFeatureFilter)
		case *ast.OperatorExpr:
			if r.Operator == ast.OpAs {
				return unsupported(span, singleFeatureFilter)
			}
		}
		return m.compileChainRead(scope, e, span)
	}
	feature := e.Member.Parts[0].Text
	switch operand := e.Operand.(type) {
	case *ast.CastExpr:
		if operand.TargetType == nil {
			return unsupported(span, "the cast names no type")
		}
		typ, typeFQN, ok := m.resolveType(scope, operand.TargetType)
		if !ok {
			return unsupported(span, fmt.Sprintf("the metadata type %s does not resolve", operand.TargetType.Text()))
		}
		return &symbols.FilterPredicate{
			Op:         symbols.FilterFeature,
			TypeFQN:    typeFQN,
			Type:       typ,
			Feature:    feature,
			ResultType: m.filterMemberType(typ, feature),
			Span:       span,
		}
	case *ast.OperatorExpr:
		// `self.f` and `(self as T).f` are written this way too; only the
		// annotation form carries a metadata type to read the feature from.
		if operand.Operator == ast.OpAs && operand.TypeRef != nil {
			typ, typeFQN, ok := m.resolveType(scope, operand.TypeRef)
			if !ok {
				return unsupported(span, fmt.Sprintf("the metadata type %s does not resolve", operand.TypeRef.Text()))
			}
			return &symbols.FilterPredicate{
				Op:         symbols.FilterFeature,
				TypeFQN:    typeFQN,
				Type:       typ,
				Feature:    feature,
				ResultType: m.filterMemberType(typ, feature),
				Span:       span,
			}
		}
	}
	return m.compileChainRead(scope, e, span)
}

// chainRedirectLimitation is the reason a valued hop before the last reports:
// the spec redirects the chain's evaluation through that feature's value.
const chainRedirectLimitation = "a feature on the chain before the last one has a value, which OpenSysML does not follow when reading the chain"

// chainValueLimitation is the reason a read feature's unevaluable value reports.
const chainValueLimitation = "the value of the feature the chain reads is not a number, boolean or arithmetic over them, which OpenSysML does not evaluate in a filter condition"

// chainReflectiveLimitation is the reason a chain reading a metaclass feature
// reports: the read is reflective, against the candidate element.
const chainReflectiveLimitation = "a filter condition reads a feature of a metaclass through a chain, which OpenSysML does not evaluate (known limitation: the chain is read from the candidate element)"

// chainUnvaluedLimitation is the reason a chain whose read feature has no
// value reports: a value inherited through redefinition is not followed.
const chainUnvaluedLimitation = "the feature the chain reads has no value of its own (a value inherited through redefinition is not followed), so OpenSysML does not evaluate it in a filter condition"

// chainQualifiedLimitation is the reason a hop that is a qualified name, not a
// member of the preceding feature, reports.
const chainQualifiedLimitation = "the chain reads through a qualified name that does not name a member of the preceding feature, which OpenSysML does not evaluate in a filter condition"

// compileChainRead compiles a chain rooted in a feature with no featuring
// type, which is model-level evaluable whatever the hop count: the chain is an
// operator over `'.'` [KerML, 8.3.4.8.4] and its value is the read feature's,
// evaluated where that feature is written [KerML, 8.3.4.8.5].
func (m *Model) compileChainRead(scope *symbols.Scope, e *ast.FeatureChainExpr, span source.Span) *symbols.FilterPredicate {
	root, ok := chainRoot(e).(*ast.FeatureReference)
	if !ok || root.Name == nil {
		return unresolvedReference(span, "the chain operand names nothing")
	}
	rootSym, ok := m.resolver.ResolveQualified(scope, root.Name)
	if !ok || rootSym == nil {
		return unresolvedReference(span, fmt.Sprintf("%s does not resolve", root.Name.Text()))
	}
	if reason, notEvaluable := m.referenceNotEvaluable(rootSym); notEvaluable {
		return unsupported(span, reason)
	}
	if IsMetadataType(m.ownerOf(rootSym)) {
		read := rootSym
		if r, ok := m.resolver.ResolveTarget(scope, e); ok && r != nil {
			read = r
		}
		return evaluatorUnsupported(span, chainReflectiveLimitation, read)
	}
	hops := chainHops(e)
	cur := rootSym
	soFar := root.Name.Text()
	for i, hop := range hops {
		next, ok := m.LookupMember(cur, hop)
		if !ok || next == nil {
			if resolved, resolvedOk := m.resolver.ResolveTarget(scope, e); resolvedOk && resolved != nil {
				return evaluatorUnsupported(span, chainQualifiedLimitation, resolved)
			}
			return unresolvedReference(span, fmt.Sprintf("%s has no feature %s to read", soFar, hop))
		}
		if IsMetadataType(m.ownerOf(next)) {
			return evaluatorUnsupported(span, chainReflectiveLimitation, next)
		}
		if i < len(hops)-1 {
			if u, isUsage := next.Decl.(*ast.Usage); isUsage && u.Value != nil {
				return evaluatorUnsupported(span, chainRedirectLimitation, next)
			}
		}
		cur = next
		soFar += "." + hop
	}
	read := cur
	if u, isUsage := read.Decl.(*ast.Usage); isUsage && u.Value != nil {
		if v, ok := m.EvalIn(scope, e); ok {
			return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: constValue(v), ResultType: read, Span: span}
		}
		return evaluatorUnsupported(span, chainValueLimitation, read)
	}
	return evaluatorUnsupported(span, chainUnvaluedLimitation, read)
}

// compileReference compiles a name a filter condition uses as a value: a feature
// of a metadata type, read from the candidate's annotation of that type
// (`Safety::level`), or an element compared by identity, such as an enumeration
// literal.
func (m *Model) compileReference(scope *symbols.Scope, qn *ast.QualifiedName, span source.Span) *symbols.FilterPredicate {
	if qn == nil || len(qn.Parts) == 0 {
		return unsupported(span, "the reference names nothing")
	}
	sym, ok := m.resolver.ResolveQualified(scope, qn)
	if !ok || sym == nil {
		return unresolvedReference(span, fmt.Sprintf("%s does not resolve", qn.Text()))
	}
	if owner := m.ownerOf(sym); owner != nil && IsMetadataType(owner) {
		ownerFQN := m.fqnOf(owner)
		if ownerFQN == "" {
			return unsupported(span, fmt.Sprintf("the metadata type of %s has no qualified name", qn.Text()))
		}
		return &symbols.FilterPredicate{
			Op:         symbols.FilterFeature,
			TypeFQN:    ownerFQN,
			Type:       owner,
			Feature:    SimpleSymbolName(sym),
			ResultType: sym,
			Span:       span,
		}
	}
	if reason, notEvaluable := m.referenceNotEvaluable(sym); notEvaluable {
		return unsupported(span, reason)
	}
	fqn := m.fqnOf(sym)
	if fqn == "" {
		return unsupported(span, fmt.Sprintf("%s has no qualified name to compare", qn.Text()))
	}
	return &symbols.FilterPredicate{
		Op:         symbols.FilterConst,
		Value:      symbols.FilterValue{Kind: symbols.FilterValueRef, RefFQN: fqn},
		ResultType: sym,
		Span:       span,
	}
}

func (m *Model) filterMemberType(typ *symbols.Symbol, feature string) *symbols.Symbol {
	if typ == nil {
		return nil
	}
	member, _ := m.LookupMember(typ, feature)
	return member
}

// chainHops is the member names a chain reads, root outward, so `a.b.c` and
// `(a.b).c` are the same hop list.
func chainHops(e *ast.FeatureChainExpr) []string {
	// A chain is written as deep as it is long, so its links are walked in a loop.
	var links []*ast.FeatureChainExpr
	for chain := e; chain != nil; chain, _ = chain.Operand.(*ast.FeatureChainExpr) {
		links = append(links, chain)
	}
	var hops []string
	for _, chain := range slices.Backward(links) {
		if chain.Member != nil {
			for _, p := range chain.Member.Parts {
				hops = append(hops, p.Text)
			}
		}
	}
	return hops
}

func chainRoot(n ast.Node) ast.Node {
	for {
		chain, ok := n.(*ast.FeatureChainExpr)
		if !ok {
			return n
		}
		n = chain.Operand
	}
}

// operandValue compiles the value of a feature `@` classifies, once for every classification
// that names the feature.
func (m *Model) operandValue(feature *symbols.Symbol, value ast.Node) *symbols.FilterPredicate {
	defer m.own(feature).LeaveDoc()
	if cached, ok := m.operandValues[feature]; ok {
		return cached
	}
	m.resolver.Enter()
	out := m.compileCondition(feature.OwnerScope, value)
	if m.resolver.Leave() {
		journal(m, m.operandValues, feature, feature.Decl)
		m.operandValues[feature] = out
	}
	return out
}

// valueNotClassifiable reports why the value of a feature `@` classifies cannot be compiled:
// it classifies, directly or through the values it classifies in turn, a feature whose value
// is still being compiled, or it does so through more values than MaxFilterDepth.
func (m *Model) valueNotClassifiable(feature *symbols.Symbol) (string, bool) {
	// heights holds, for a feature already followed, how many values its longest chain compiles.
	compiling, heights := map[*symbols.Symbol]bool{}, map[*symbols.Symbol]int{}
	reason := ""
	tooMany := func() {
		reason = fmt.Sprintf("the value of %s classifies values through too many features", m.fqnOf(feature))
	}
	var visit func(sym *symbols.Symbol) int
	visit = func(sym *symbols.Symbol) int {
		usage, ok := sym.Decl.(*ast.Usage)
		if !ok || usage.Value == nil {
			return 0
		}
		if height, followed := heights[sym]; followed {
			if len(compiling)+height > MaxFilterDepth {
				tooMany()
			}
			return height
		}
		if len(compiling) >= MaxFilterDepth {
			tooMany()
			return 0
		}
		compiling[sym] = true
		height := 1
		ast.Inspect(usage.Value, func(n ast.Node) bool {
			if reason != "" {
				return false
			}
			// Only `x @ T` compiles the value of x; `x @@ T` reads its metadata.
			op, ok := n.(*ast.OperatorExpr)
			if !ok || op.Operator != ast.OpAt || len(op.Operands) != 1 {
				return true
			}
			ref, ok := op.Operands[0].(*ast.FeatureReference)
			if !ok {
				return true
			}
			target, ok := m.resolveExprTarget(sym.OwnerScope, ref.Name)
			switch {
			case !ok:
			case compiling[target]:
				reason = fmt.Sprintf("the value of %s classifies %s again and is not model-level evaluable", m.fqnOf(target), m.fqnOf(target))
			default:
				height = max(height, 1+visit(target))
			}
			return reason == ""
		})
		delete(compiling, sym)
		if reason == "" {
			heights[sym] = height
		}
		return height
	}
	visit(feature)
	return reason, reason != ""
}

func (m *Model) referenceNotEvaluable(sym *symbols.Symbol) (string, bool) {
	if sym == nil {
		return "the reference does not resolve", true
	}
	if resolved, ok := m.resolver.ResolveAliasTarget(sym); ok && resolved != nil {
		sym = resolved
	}
	owner := m.ownerOf(sym)
	if IsMetadataType(owner) {
		return "", false
	}
	if isFeaturingType(owner) {
		return fmt.Sprintf(
			"%s is featured within type %s and is not model-level evaluable",
			m.fqnOf(sym), m.fqnOf(owner)), true
	}
	featuredBy := fmt.Sprintf("%s is featured by a type and is not model-level evaluable", m.fqnOf(sym))
	if sym.Recorded() && len(sym.RecordedRelationships(ast.RelFeaturedBy)) != 0 {
		return featuredBy, true
	}
	usage, ok := sym.Decl.(*ast.Usage)
	if !ok {
		return "", false
	}
	for _, rel := range usage.Relationships {
		if rel.Kind == ast.RelFeaturedBy {
			return featuredBy, true
		}
	}
	if usage.Value == nil {
		return "", false
	}
	if !m.ModelLevelEvaluable(sym.OwnerScope, usage.Value) {
		return fmt.Sprintf("%s is not model-level evaluable", m.fqnOf(sym)), true
	}
	return "", false
}

func unresolvedReference(span source.Span, reason string) *symbols.FilterPredicate {
	return &symbols.FilterPredicate{
		Op:              symbols.FilterUnsupported,
		UnsupportedKind: symbols.FilterUnsupportedNotBoolean,
		Reason:          reason,
		Span:            span,
	}
}

func describeResultType(sym *symbols.Symbol) string {
	if sym == nil {
		return "an unsupported expression"
	}
	if name := SimpleSymbolName(sym); name != "" {
		return "a " + name + " result"
	}
	return "a non-Boolean result"
}

func isFeaturingType(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	switch sym.Kind {
	case symbols.SymbolPartDef, symbols.SymbolAttributeDef,
		symbols.SymbolItemDef, symbols.SymbolOccurrenceDef,
		symbols.SymbolIndividualDef, symbols.SymbolViewDef,
		symbols.SymbolViewpointDef, symbols.SymbolRenderingDef,
		symbols.SymbolConcernDef, symbols.SymbolConnectionDef,
		symbols.SymbolFlowDef, symbols.SymbolPortDef,
		symbols.SymbolInterfaceDef, symbols.SymbolAllocationDef,
		symbols.SymbolActionDef, symbols.SymbolStateDef,
		symbols.SymbolCalcDef, symbols.SymbolConstraintDef,
		symbols.SymbolRequirementDef, symbols.SymbolCaseDef,
		symbols.SymbolAnalysisCaseDef, symbols.SymbolVerificationCaseDef,
		symbols.SymbolUseCaseDef, symbols.SymbolPartUsage,
		symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage, symbols.SymbolItemUsage,
		symbols.SymbolOccurrenceUsage, symbols.SymbolIndividualUsage,
		symbols.SymbolMetadataUsage, symbols.SymbolViewUsage,
		symbols.SymbolViewpointUsage, symbols.SymbolRenderingUsage,
		symbols.SymbolConcernUsage, symbols.SymbolConnectionUsage,
		symbols.SymbolBindingUsage, symbols.SymbolSuccessionUsage,
		symbols.SymbolFlowUsage, symbols.SymbolSuccessionFlowUsage, symbols.SymbolPortUsage,
		symbols.SymbolInterfaceUsage, symbols.SymbolAllocationUsage,
		symbols.SymbolActionUsage, symbols.SymbolAcceptActionUsage, symbols.SymbolAssignmentActionUsage, symbols.SymbolPerformActionUsage,
		symbols.SymbolIfActionUsage, symbols.SymbolWhileLoopActionUsage, symbols.SymbolForLoopActionUsage,
		symbols.SymbolTerminateActionUsage, symbols.SymbolSendActionUsage, symbols.SymbolStateUsage,
		symbols.SymbolCalcUsage, symbols.SymbolConstraintUsage,
		symbols.SymbolRequirementUsage, symbols.SymbolCaseUsage,
		symbols.SymbolAnalysisCaseUsage, symbols.SymbolVerificationCaseUsage,
		symbols.SymbolUseCaseUsage, symbols.SymbolKerMLType:
		return true
	}
	return false
}

// evalPredicate runs a compiled condition against one candidate element.
func (m *Model) evalPredicate(p *symbols.FilterPredicate, cand *symbols.Symbol) (symbols.FilterValue, error) {
	switch p.Op {
	case symbols.FilterUnsupported:
		return symbols.FilterValue{}, &FilterError{Err: ErrFilterUnevaluable, Reason: p.Reason, Span: p.Span}

	case symbols.FilterConst:
		return p.Value, nil

	case symbols.FilterClassify, symbols.FilterMetaClassify:
		if p.Subject != nil {
			cand = m.indexedElement(p.Subject)
		}
		return boolValue(m.classifiedByType(cand, m.predicateType(p), p.TypeFQN)), nil

	case symbols.FilterFeature:
		return m.featureValue(cand, p)

	case symbols.FilterNot:
		v, err := m.evalBool(p.Operands[0], cand)
		if err != nil {
			return symbols.FilterValue{}, err
		}
		if v.Kind == symbols.FilterValueEmpty {
			return v, nil
		}
		return boolValue(!v.Bool), nil

	case symbols.FilterAnd, symbols.FilterOr, symbols.FilterXor, symbols.FilterImplies:
		left, err := m.evalBool(p.Operands[0], cand)
		if err != nil {
			return symbols.FilterValue{}, err
		}
		// Nothing to decide from yields nothing, leaving the candidate
		// unselected rather than the condition rejected.
		if left.Kind == symbols.FilterValueEmpty {
			return left, nil
		}
		// `and`, `or` and `implies` are decided by their left operand alone
		// where it settles the answer, so the right one is not evaluated. This
		// is what makes the guarded form filters are written in work: in
		// `@Safety and (as Safety).level > 4` the feature is only read from an
		// element the guard established has that annotation to read it from.
		if decided, ok := shortCircuit(p.Op, left.Bool); ok {
			return boolValue(decided), nil
		}
		right, err := m.evalBool(p.Operands[1], cand)
		if err != nil {
			return symbols.FilterValue{}, err
		}
		if right.Kind == symbols.FilterValueEmpty {
			return right, nil
		}
		return boolValue(evalFilterBool(p.Op, left.Bool, right.Bool)), nil

	case symbols.FilterEq, symbols.FilterNeq, symbols.FilterLt, symbols.FilterLe,
		symbols.FilterGt, symbols.FilterGe:
		return m.evalComparison(p, cand)
	}
	return symbols.FilterValue{}, &FilterError{Err: ErrFilterUnevaluable, Reason: "unknown filter operation", Span: p.Span}
}

// evalBool evaluates an operand a boolean operator needs: a boolean, or nothing
// at all, which the operator propagates.
func (m *Model) evalBool(p *symbols.FilterPredicate, cand *symbols.Symbol) (symbols.FilterValue, error) {
	v, err := m.evalPredicate(p, cand)
	if err != nil {
		return symbols.FilterValue{}, err
	}
	if v.Kind != symbols.FilterValueBool && v.Kind != symbols.FilterValueEmpty {
		return symbols.FilterValue{}, &FilterError{Err: ErrFilterNotBoolean, Reason: describeValueKind(v.Kind), Span: p.Span}
	}
	return v, nil
}

// shortCircuit reports the value a boolean operator's left operand settles on
// its own, and whether it does.
func shortCircuit(op symbols.FilterOp, left bool) (bool, bool) {
	switch op {
	case symbols.FilterAnd:
		return false, !left
	case symbols.FilterOr:
		return true, left
	case symbols.FilterImplies:
		return true, !left
	default: // symbols.FilterXor needs both operands
		return false, false
	}
}

// evalFilterBool applies a boolean operator to both operands, for the cases the
// left one does not settle.
func evalFilterBool(op symbols.FilterOp, l, r bool) bool {
	switch op {
	case symbols.FilterAnd:
		return l && r
	case symbols.FilterOr:
		return l || r
	case symbols.FilterXor:
		return l != r
	default: // symbols.FilterImplies
		return !l || r
	}
}

// evalComparison compares two operands of a filter condition: numbers and
// booleans by value, strings by text, and elements — an enumeration literal, or
// an annotation feature bound to one — by identity.
func (m *Model) evalComparison(p *symbols.FilterPredicate, cand *symbols.Symbol) (symbols.FilterValue, error) {
	left, err := m.evalPredicate(p.Operands[0], cand)
	if err != nil {
		return symbols.FilterValue{}, err
	}
	right, err := m.evalPredicate(p.Operands[1], cand)
	if err != nil {
		return symbols.FilterValue{}, err
	}
	equality := p.Op == symbols.FilterEq || p.Op == symbols.FilterNeq
	if left.Kind == symbols.FilterValueEmpty || right.Kind == symbols.FilterValueEmpty {
		if !equality { // an ordering needs a value on each side to compare
			return emptyValue(), nil
		}
		// `==` is declared over `[0..1]`: nothing equals only nothing.
		both := left.Kind == right.Kind
		return boolValue(both == (p.Op == symbols.FilterEq)), nil
	}
	if equality && (left.Kind == symbols.FilterValueRef || right.Kind == symbols.FilterValueRef ||
		left.Kind == symbols.FilterValueString || right.Kind == symbols.FilterValueString ||
		left.Kind == symbols.FilterValueBool || right.Kind == symbols.FilterValueBool) {
		if left.Kind != right.Kind {
			return symbols.FilterValue{}, &FilterError{
				Err:    ErrFilterUnevaluable,
				Reason: fmt.Sprintf("comparing %s with %s", describeValueKind(left.Kind), describeValueKind(right.Kind)),
				Span:   p.Span,
			}
		}
		same := left == right
		return boolValue(same == (p.Op == symbols.FilterEq)), nil
	}
	if left.Kind == symbols.FilterValueQuantity || right.Kind == symbols.FilterValueQuantity {
		return m.compareQuantityValues(p, left, right)
	}
	if order, ok := exactFilterOrder(left, right); ok {
		var holds bool
		switch p.Op {
		case symbols.FilterEq:
			holds = order == 0
		case symbols.FilterNeq:
			holds = order != 0
		default:
			holds, _ = OrderSatisfies(filterOrderOp(p.Op), order)
		}
		return boolValue(holds), nil
	}
	l, lok := numericValue(left)
	r, rok := numericValue(right)
	if !lok || !rok {
		return symbols.FilterValue{}, &FilterError{
			Err:    ErrFilterUnevaluable,
			Reason: fmt.Sprintf("comparing %s with %s", describeValueKind(left.Kind), describeValueKind(right.Kind)),
			Span:   p.Span,
		}
	}
	switch p.Op {
	case symbols.FilterEq:
		return boolValue(l == r), nil
	case symbols.FilterNeq:
		return boolValue(l != r), nil
	case symbols.FilterLt:
		return boolValue(l < r), nil
	case symbols.FilterLe:
		return boolValue(l <= r), nil
	case symbols.FilterGt:
		return boolValue(l > r), nil
	default: // symbols.FilterGe
		return boolValue(l >= r), nil
	}
}

// compareQuantityValues compares a quantity with another quantity or a bare
// number in the left operand's unit; incommensurable units are unevaluable,
// never an inequality decided over magnitudes. Points on two measurement
// scales, or on one and in a unit, meet only through the scale's anchor, a
// value the runtime reads; the filter leaves them unevaluated.
func (m *Model) compareQuantityValues(p *symbols.FilterPredicate, left, right symbols.FilterValue) (symbols.FilterValue, error) {
	lq, lok := asQuantity(left)
	rq, rok := asQuantity(right)
	if !lok || !rok {
		return symbols.FilterValue{}, &FilterError{
			Err:    ErrFilterUnevaluable,
			Reason: fmt.Sprintf("comparing %s with %s", describeValueKind(left.Kind), describeValueKind(right.Kind)),
			Span:   p.Span,
		}
	}
	lscale, lpoint := m.MeasurementScaleOf(lq.Unit.Term)
	rscale, rpoint := m.MeasurementScaleOf(rq.Unit.Term)
	if (lpoint || rpoint) && lscale != rscale && !isBareZero(*lq) && !isBareZero(*rq) {
		scale, other := lscale, rq.Unit
		if scale == nil {
			scale, other = rscale, lq.Unit
		}
		return symbols.FilterValue{}, &FilterError{
			Err:    ErrFilterUnevaluable,
			Reason: fmt.Sprintf("comparing a point on the measurement scale %s with %s: the scale's anchor is a value only the runtime reads", m.fqnOf(scale), other),
			Span:   p.Span,
		}
	}
	c, err := CompareMagnitudes(*lq, *rq)
	if err != nil {
		return symbols.FilterValue{}, &FilterError{Err: ErrFilterUnevaluable, Reason: err.Error(), Span: p.Span}
	}
	switch p.Op {
	case symbols.FilterEq:
		return boolValue(c == 0), nil
	case symbols.FilterNeq:
		return boolValue(c != 0), nil
	case symbols.FilterLt:
		return boolValue(c < 0), nil
	case symbols.FilterLe:
		return boolValue(c <= 0), nil
	case symbols.FilterGt:
		return boolValue(c > 0), nil
	default: // symbols.FilterGe
		return boolValue(c >= 0), nil
	}
}

// featureValue reads a feature a filter condition asks of a candidate: from an
// annotation binding it, else from the candidate itself when the predicate's type
// is a reflective metaclass (KerML 1.1 §8.2.4).
func (m *Model) featureValue(cand *symbols.Symbol, p *symbols.FilterPredicate) (symbols.FilterValue, error) {
	v, err := m.annotationFeatureValue(cand, p)
	if err != nil || v.Kind != symbols.FilterValueEmpty {
		return v, err
	}
	return m.metaclassFeatureValue(cand, p)
}

// metaclassFeatureValue answers a metaclass feature from the candidate element.
// A feature of a metaclass it is an instance of but whose value we cannot derive
// is unevaluable, which is observably not false.
func (m *Model) metaclassFeatureValue(cand *symbols.Symbol, p *symbols.FilterPredicate) (symbols.FilterValue, error) {
	if !isReflectiveMetaclassFQN(p.TypeFQN) {
		return emptyValue(), nil
	}
	meta := m.metaclassOf(cand)
	if meta == nil {
		return symbols.FilterValue{}, &FilterError{
			Err:    ErrFilterUnevaluable,
			Reason: fmt.Sprintf("what %s is an instance of is not known, so %s::%s cannot be read from it", candidateName(cand), p.TypeFQN, p.Feature),
			Span:   p.Span,
		}
	}
	if !m.metaclassConformsTo(cand, m.predicateType(p), p.TypeFQN) {
		return emptyValue(), nil // not an instance of that metaclass: nothing to read
	}
	if v, ok := m.reflectiveFeatureValue(cand, p.Feature); ok {
		return v, nil
	}
	return symbols.FilterValue{}, &FilterError{
		Err:    ErrFilterUnevaluable,
		Reason: fmt.Sprintf("the metaclass feature %s::%s is not derived from a declaration", p.TypeFQN, p.Feature),
		Span:   p.Span,
	}
}

// isReflectiveMetaclassFQN reports whether a name is a metaclass of the abstract
// syntax, which the standard library declares under KerML and SysML.
func isReflectiveMetaclassFQN(fqn string) bool {
	return strings.HasPrefix(fqn, "KerML::") || strings.HasPrefix(fqn, "SysML::")
}

// candidateName names a candidate for a diagnostic message.
func candidateName(cand *symbols.Symbol) string {
	if name := SimpleSymbolName(cand); name != "" {
		return name
	}
	return "the candidate element"
}

// annotationFeatureValue reads the value the candidate's annotation of the
// predicate's metadata type binds its feature to. A feature nothing binds, or one
// read from an annotation the candidate does not carry, has an empty value
// sequence, which leaves the comparison reading it false rather than unevaluable.
func (m *Model) annotationFeatureValue(cand *symbols.Symbol, p *symbols.FilterPredicate) (symbols.FilterValue, error) {
	typ := m.predicateType(p)
	for _, a := range m.annotationsOf(cand) {
		if !a.ownedBy(cand) || !m.annotationConforms(a, typ, p.TypeFQN) {
			continue
		}
		v, ok := a.value(p.Feature)
		if !ok {
			continue
		}
		if v.Kind == symbols.FilterValueUnknown {
			return symbols.FilterValue{}, &FilterError{
				Err:    ErrFilterUnevaluable,
				Reason: fmt.Sprintf("the value %s::%s is bound to is not a constant", p.TypeFQN, p.Feature),
				Span:   p.Span,
			}
		}
		return v, nil
	}
	return emptyValue(), nil
}

// annotatedBy reports whether the candidate is annotated by metadata conforming
// to the named type, however the annotation is stated, or is of that metaclass.
func (m *Model) annotatedBy(cand *symbols.Symbol, typeFQN string) bool {
	typ := m.typeByFQN(typeFQN)
	for _, a := range m.annotationsOf(cand) {
		if m.annotationConforms(a, typ, typeFQN) {
			return true
		}
	}
	return m.metaclassConformsTo(cand, typ, typeFQN)
}

// classifiedByType reports whether `@T` holds for the candidate: `@Safety` holds for an
// element owning metadata of a type specializing Safety as well as of Safety itself. The
// candidate's own metaclass counts as such metadata, which is what makes `@SysML::PartUsage`
// select the part usages among the candidates. `@@T` tests the same metadata
// (KerML 1.0 §7.4.9.2: its operand is `x.metadata`, annotations then metaobject).
// The metadata read is the candidate's own (KerML 8.3.4.13.4 ownedAnnotation, 8.3.4.8.15
// ownedElement): an annotation stated `about` it from elsewhere is not among it.
// typ is nil when the name resolved to none.
func (m *Model) classifiedByType(cand, typ *symbols.Symbol, typeFQN string) bool {
	for _, a := range m.annotationsOf(cand) {
		if a.ownedBy(cand) && m.annotationConforms(a, typ, typeFQN) {
			return true
		}
	}
	return m.metaclassConformsTo(cand, typ, typeFQN)
}

// metaclassConforms reports whether the candidate's own metaclass — the KerML
// metaclass of the declaration, `SysML::PartUsage` for a part usage — conforms to
// the named type: the reflective metaobject among the element's metadata.
func (m *Model) metaclassConforms(cand *symbols.Symbol, typeFQN string) bool {
	return m.metaclassConformsTo(cand, m.typeByFQN(typeFQN), typeFQN)
}

// metaclassConformsTo is metaclassConforms against the element the name already
// resolved to, so a compiled condition is not re-resolved per candidate.
func (m *Model) metaclassConformsTo(cand, typ *symbols.Symbol, typeFQN string) bool {
	meta := m.metaclassOf(cand)
	if meta == nil {
		return false
	}
	if typ != nil {
		return m.Conforms(meta, typ) || (m.isLibraryElement(typ) && m.conformsByLibraryName(meta, typeFQN))
	}
	// The metaclass library is not loaded, so conformance can only be judged on
	// the name the candidate's metaclass has.
	return symbols.LastSegment(typeFQN) == SimpleSymbolName(meta)
}

// MetaclassConforms reports whether a candidate's metaclass conforms to a type.
func (m *Model) MetaclassConforms(cand *symbols.Symbol, typeFQN string) bool {
	return m.metaclassConforms(cand, typeFQN)
}

// InstanceOf reports whether a candidate's metaclass conforms to a metaclass
// Metaclass answered, so a PartUsage is an instance of Usage, Feature and Element.
func (m *Model) InstanceOf(cand, metaclass *symbols.Symbol) bool {
	if m == nil || metaclass == nil {
		return false
	}
	return m.metaclassConformsTo(cand, metaclass, metaclass.Name)
}

// annotationConforms reports whether an annotation's metadata type conforms to
// the type a condition names: the element the name resolved to, through its
// specialization closure, so an alias selects the same type and a namesake
// does not. The name alone decides when it resolved to no element, and across
// copies of a library, whose elements are the one normative element.
func (m *Model) annotationConforms(a annotation, typ *symbols.Symbol, typeFQN string) bool {
	if a.typ == nil {
		return false
	}
	if typ == nil {
		return m.conformsByName(a.typ, typeFQN)
	}
	return m.Conforms(a.typ, typ) || (m.isLibraryElement(typ) && m.conformsByLibraryName(a.typ, typeFQN))
}

// predicateType is the type a compiled condition names: the element it
// resolved to, or the first declared under the name when only that is known.
func (m *Model) predicateType(p *symbols.FilterPredicate) *symbols.Symbol {
	if p.Type != nil {
		return p.Type
	}
	return m.typeByFQN(p.TypeFQN)
}

// isLibraryElement reports whether sym is declared by a library document.
func (m *Model) isLibraryElement(sym *symbols.Symbol) bool {
	return sym != nil && m.resolver != nil && m.resolver.Index() != nil && m.resolver.Index().IsLibraryDocument(sym.DocName)
}

// indexedElement returns the symbol the index holds for sym's element, which is
// the one its annotations are recorded against across index generations. A
// body-local declaration is not indexed and bears an unqualified name, so it is
// judged as itself rather than as a namesake of it.
func (m *Model) indexedElement(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || bodyLocalSymbol(sym) {
		return sym
	}
	// A library element is the library's under its name, whatever a model namespace reads there.
	byFQN := m.symbolByFQN
	if m.isLibraryElement(sym) {
		byFQN = m.libraryElementByFQN
	}
	if indexed := byFQN(m.fqnOf(sym)); indexed != nil && indexed.Kind == sym.Kind {
		return indexed
	}
	return sym
}

// bodyLocalSymbol reports whether sym is declared inside a body, whose names
// exist only within it.
func bodyLocalSymbol(sym *symbols.Symbol) bool {
	for scope := sym.OwnerScope; scope != nil; scope = scope.Parent() {
		if scope.BodyLocal() {
			return true
		}
	}
	return false
}

// conformsByName reports whether sym or a supertype of it carries the qualified
// name typeFQN. A workspace that reindexes holds one element as more than one
// symbol across generations, and a name identifies one element (symbolByFQN
// answers nothing for an ambiguous one), so the name decides what identity cannot.
func (m *Model) conformsByName(sym *symbols.Symbol, typeFQN string) bool {
	return m.conformsByNameIn(sym, typeFQN, false)
}

// conformsByLibraryName is conformsByName where only a library element may match:
// copies of one library declaration are one element, a workspace namesake is not.
func (m *Model) conformsByLibraryName(sym *symbols.Symbol, typeFQN string) bool {
	return m.conformsByNameIn(sym, typeFQN, true)
}

func (m *Model) conformsByNameIn(sym *symbols.Symbol, typeFQN string, libraryOnly bool) bool {
	if sym == nil || typeFQN == "" {
		return false
	}
	if m.resolver == nil || m.resolver.Index() == nil {
		if sym.Name == typeFQN {
			return true
		}
		for _, sup := range m.AllSupertypes(sym) {
			if sup.Name == typeFQN {
				return true
			}
		}
		return false
	}
	// The names are compared segment by segment against the owner chain, so
	// no qualified name is built for the candidate or any supertype.
	parent, leaf := "", typeFQN
	if i := strings.LastIndex(typeFQN, "::"); i >= 0 {
		parent, leaf = typeFQN[:i], typeFQN[i+2:]
	}
	if symbols.FQNIs(sym, parent, leaf) && (!libraryOnly || m.isLibraryElement(sym)) {
		return true
	}
	for _, sup := range m.AllSupertypes(sym) {
		if symbols.FQNIs(sup, parent, leaf) && (!libraryOnly || m.isLibraryElement(sup)) {
			return true
		}
	}
	return false
}

// symbolByFQN returns the single element registered under a qualified name, or
// nil when the name is unknown or names more than one element.
func (m *Model) symbolByFQN(fqn string) *symbols.Symbol {
	if fqn == "" || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	m.resolver.ReadName(fqn)
	if sym, ok := m.filterTypes[fqn]; ok {
		return sym
	}
	var found *symbols.Symbol
	if syms := m.resolver.Index().LookupQualified(fqn); len(syms) == 1 {
		found = syms[0]
	}
	journal(m, m.filterTypes, fqn, nil)
	m.filterTypes[fqn] = found
	return found
}

// libraryElementByFQN is symbolByFQN for a name that addresses a library element,
// which a workspace namespace of the library package's name does not answer for.
func (m *Model) libraryElementByFQN(fqn string) *symbols.Symbol {
	if fqn == "" || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	m.resolver.ReadName(fqn)
	if syms := m.resolver.Index().LookupLibrary(fqn); len(syms) == 1 {
		return syms[0]
	}
	return nil
}

// typeByFQN is the type a filter or classification names: the first element
// under the qualified name, since copies of one library conform by name.
func (m *Model) typeByFQN(fqn string) *symbols.Symbol {
	if fqn == "" || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	m.resolver.ReadName(fqn)
	if sym, ok := m.typeElements[fqn]; ok {
		return sym
	}
	var found *symbols.Symbol
	if syms := m.resolver.Index().LookupQualified(fqn); len(syms) > 0 {
		found = syms[0]
	}
	journal(m, m.typeElements, fqn, nil)
	m.typeElements[fqn] = found
	return found
}

// libraryTypeByFQN is typeByFQN for a name that addresses a library element, which a
// workspace namespace of the library package's name does not answer for.
func (m *Model) libraryTypeByFQN(fqn string) *symbols.Symbol {
	if fqn == "" || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	m.resolver.ReadName(fqn)
	if sym, ok := m.libraryTypes[fqn]; ok {
		return sym
	}
	var found *symbols.Symbol
	if syms := m.resolver.Index().LookupLibrary(fqn); len(syms) > 0 {
		found = syms[0]
	}
	journal(m, m.libraryTypes, fqn, nil)
	m.libraryTypes[fqn] = found
	return found
}

// FilterProblem is a fault in a filter condition itself, found without any
// candidate to evaluate it for: a part of it the evaluator cannot decide, or one
// that yields something other than a boolean where the condition needs a truth
// value. Reason describes the fault for a diagnostic message, and Span locates
// the part of the condition at fault.
type FilterProblem struct {
	// Kind distinguishes a specification fault from an evaluator limitation.
	Kind   FilterProblemKind
	Reason string
	Span   source.Span
}

// FilterProblemKind classifies a filter condition fault.
type FilterProblemKind uint8

const (
	FilterProblemNotBoolean FilterProblemKind = iota
	FilterProblemNotEvaluable
	FilterProblemUnsupported
)

// CheckElementFilter reports the faults of a filter condition, in the order they
// appear in it. It is what the validation pass reports: the same compiled
// predicate the enumeration evaluates is examined, so a condition diagnosed here
// is exactly one whose verdict is not trusted there.
//
// Only faults that hold for every candidate are reported. Whether an annotation
// actually binds a feature is a property of the candidate, not of the condition,
// so it surfaces as an unevaluable verdict during enumeration rather than here.
func (m *Model) CheckElementFilter(f symbols.ElementFilter) []FilterProblem {
	pred := m.CompileElementFilter(f)
	if pred == nil {
		return []FilterProblem{{Kind: FilterProblemNotEvaluable, Reason: "the condition is empty", Span: f.Span}}
	}
	// The constraints are on the membership stating the condition (KerML 8.2.4),
	// so each fault is reported there, once.
	found := m.appendFilterProblems(nil, pred, true)
	if FilterNestsTooDeep(f.Expr) {
		// A condition that is in error is not also reported as merely not evaluated.
		faults := m.appendDeepFilterProblems(nil, f)
		if slices.ContainsFunc(faults, func(p FilterProblem) bool { return p.Kind != FilterProblemUnsupported }) {
			found = faults
		}
	}
	var out []FilterProblem
	seen := map[FilterProblemKind]bool{}
	for _, p := range found {
		if seen[p.Kind] {
			continue
		}
		seen[p.Kind] = true
		p.Span = f.Span
		out = append(out, p)
	}
	for _, p := range out {
		if p.Kind != FilterProblemNotBoolean {
			continue
		}
		return dropUnsupportedProblems(out)
	}
	return out
}

// appendDeepFilterProblems collects the faults of a condition nested past MaxFilterDepth:
// those compiling it would find, reached with a stack of its own instead of by recursion.
func (m *Model) appendDeepFilterProblems(out []FilterProblem, f symbols.ElementFilter) []FilterProblem {
	type operand struct {
		node     ast.Node
		wantBool bool
	}
	folds := constFolds{}
	m.resolver.InCondition(func() {
		pending := []operand{{f.Expr, true}}
		for len(pending) > 0 {
			at := pending[len(pending)-1]
			pending = pending[:len(pending)-1]
			pred, operandsWantBool := m.compileUnnested(f.Scope, at.node, folds)
			if pred != nil {
				out = m.appendFilterProblems(out, pred, at.wantBool)
				continue
			}
			operands := at.node.(*ast.OperatorExpr).Operands
			for i := len(operands) - 1; i >= 0; i-- {
				pending = append(pending, operand{operands[i], operandsWantBool})
			}
		}
	})
	return out
}

// compileUnnested is the predicate compileCondition gives n, or nil for an operator past
// MaxFilterDepth that composes its operands, with whether each must yield a truth value.
func (m *Model) compileUnnested(scope *symbols.Scope, n ast.Node, folds constFolds) (pred *symbols.FilterPredicate, operandsWantBool bool) {
	if !FilterNestsTooDeep(n) {
		return m.compileCondition(scope, n), false
	}
	switch e := n.(type) {
	case *ast.OperatorExpr:
		if kind, ok := folds.of(e); ok {
			return &symbols.FilterPredicate{Op: symbols.FilterConst, Value: kind, Span: spanOf(n)}, false
		}
		switch {
		case e.Operator == ast.OpNot && len(e.Operands) == 1:
			return nil, true
		case composesFilterOperands(e.Operator) && len(e.Operands) == 2:
			return nil, isFilterBoolOp(binaryFilterOp(e.Operator))
		}
		// Every other operator compiles without a look at its operands.
		return m.compileOperator(scope, e), false
	case *ast.ConstructorExpr:
		return m.compileUnnestedConstructor(scope, e, folds), false
	}
	// Nothing else compiles by way of what it nests.
	return m.compileCondition(scope, n), false
}

// constFolds remembers which operator expressions of one condition fold to a constant,
// and of what kind: all a fault is found from, so that no folded value is kept.
type constFolds map[*ast.OperatorExpr]*symbols.FilterValue

// of is the kind of constant e folds to, as a value of that kind, and whether it folds.
// Each expression is evaluated once however many of those around it are asked for.
func (c constFolds) of(e *ast.OperatorExpr) (symbols.FilterValue, bool) {
	kind, known := c[e]
	if !known {
		evalConstUnnested(e, DefaultMaxIntegerBits, func(e *ast.OperatorExpr, v Value, ok bool) {
			c[e] = nil
			if ok {
				c[e] = &symbols.FilterValue{Kind: constValueKind(v), Bool: v.Kind == ValBool && v.Bool}
			}
		})
		kind = c[e]
	}
	if kind == nil {
		return symbols.FilterValue{}, false
	}
	return *kind, true
}

// compileUnnestedConstructor is compileConstructor for a constructor nested past
// MaxFilterDepth: the first argument in written order that is no predicate decides.
func (m *Model) compileUnnestedConstructor(scope *symbols.Scope, e *ast.ConstructorExpr, folds constFolds) *symbols.FilterPredicate {
	instance, fault := m.constructedInstance(scope, e)
	if fault != nil {
		return fault
	}
	pending := constructorArgs(e)
	slices.Reverse(pending)
	for len(pending) > 0 {
		arg := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if c, ok := arg.(*ast.ConstructorExpr); ok && FilterNestsTooDeep(arg) {
			if _, fault := m.constructedInstance(scope, c); fault != nil {
				return fault
			}
			args := constructorArgs(c)
			slices.Reverse(args)
			pending = append(pending, args...)
			continue
		}
		if p, _ := m.compileUnnested(scope, arg, folds); p != nil && p.Op == symbols.FilterUnsupported {
			return p
		}
	}
	return instance
}

// appendFilterProblems collects the faults of a compiled condition. wantBool
// says whether the position the predicate occupies needs a truth value: the
// condition as a whole does, as does every operand of a boolean operator.
func (m *Model) appendFilterProblems(out []FilterProblem, p *symbols.FilterPredicate, wantBool bool) []FilterProblem {
	if p == nil {
		return out
	}
	if p.Op == symbols.FilterUnsupported {
		if p.UnsupportedKind == symbols.FilterUnsupportedNotBoolean {
			if wantBool {
				out = append(out, FilterProblem{
					Kind:   FilterProblemNotBoolean,
					Reason: p.Reason,
					Span:   p.Span,
				})
			}
			return out
		}
		kind := FilterProblemNotEvaluable
		if p.UnsupportedKind == symbols.FilterUnsupportedEvaluator {
			kind = FilterProblemUnsupported
		}
		out = append(out, FilterProblem{Kind: kind, Reason: p.Reason, Span: p.Span})
		if wantBool && m.filterYieldsBool(p) == filterNotBool {
			out = append(out, FilterProblem{
				Kind:   FilterProblemNotBoolean,
				Reason: describeResultType(p.ResultType),
				Span:   p.Span,
			})
		}
		return out
	}
	if wantBool && m.filterYieldsBool(p) == filterNotBool {
		out = append(out, FilterProblem{
			Kind:   FilterProblemNotBoolean,
			Reason: describeValueKind(p.Value.Kind),
			Span:   p.Span,
		})
	}
	operandsWantBool := isFilterBoolOp(p.Op)
	for _, operand := range p.Operands {
		out = m.appendFilterProblems(out, operand, operandsWantBool)
	}
	return out
}

// dropUnsupportedProblems keeps specification faults when a Boolean fault
// already explains why the condition cannot be accepted.
func dropUnsupportedProblems(problems []FilterProblem) []FilterProblem {
	filtered := make([]FilterProblem, 0, len(problems))
	for _, problem := range problems {
		if problem.Kind != FilterProblemUnsupported {
			filtered = append(filtered, problem)
		}
	}
	return filtered
}

// filterBoolness is what is known about the kind of value a compiled condition
// yields before it is run against a candidate.
type filterBoolness uint8

const (
	filterBoolUnknown filterBoolness = iota
	filterIsBool
	filterNotBool
)

// filterYieldsBool reports what is known about a predicate's value kind. The
// value of an annotation feature is only known once a candidate is at hand, so
// its declared result type is used when available.
func (m *Model) filterYieldsBool(p *symbols.FilterPredicate) filterBoolness {
	switch p.Op {
	case symbols.FilterClassify, symbols.FilterMetaClassify, symbols.FilterNot,
		symbols.FilterAnd, symbols.FilterOr, symbols.FilterXor, symbols.FilterImplies,
		symbols.FilterEq, symbols.FilterNeq, symbols.FilterLt, symbols.FilterLe,
		symbols.FilterGt, symbols.FilterGe:
		return filterIsBool
	case symbols.FilterConst:
		if p.Value.Kind == symbols.FilterValueBool {
			return filterIsBool
		}
		if p.Value.Kind == symbols.FilterValueRef && p.ResultType != nil {
			switch prim := m.PrimTypeOf(p.ResultType); prim {
			case PrimBoolean:
				return filterIsBool
			case PrimUnknown:
				return filterBoolUnknown
			default:
				return filterNotBool
			}
		}
		if p.Value.Kind == symbols.FilterValueRef {
			return filterBoolUnknown
		}
		return filterNotBool
	case symbols.FilterFeature, symbols.FilterUnsupported:
		if p.ResultType != nil {
			switch prim := m.PrimTypeOf(p.ResultType); prim {
			case PrimBoolean:
				return filterIsBool
			case PrimUnknown:
				return filterBoolUnknown
			default:
				return filterNotBool
			}
		}
		return filterBoolUnknown
	default:
		return filterBoolUnknown
	}
}

// isFilterBoolOp reports whether an operation needs boolean operands.
func isFilterBoolOp(op symbols.FilterOp) bool {
	switch op {
	case symbols.FilterNot, symbols.FilterAnd, symbols.FilterOr,
		symbols.FilterXor, symbols.FilterImplies:
		return true
	default:
		return false
	}
}

// unsupported builds the predicate node for a condition the evaluator cannot
// decide, carrying the reason a diagnostic reports.
func unsupported(span source.Span, reason string) *symbols.FilterPredicate {
	return &symbols.FilterPredicate{
		Op:              symbols.FilterUnsupported,
		UnsupportedKind: symbols.FilterUnsupportedNotEvaluable,
		Reason:          reason,
		Span:            span,
	}
}

func evaluatorUnsupported(span source.Span, reason string, resultType *symbols.Symbol) *symbols.FilterPredicate {
	return &symbols.FilterPredicate{
		Op:              symbols.FilterUnsupported,
		UnsupportedKind: symbols.FilterUnsupportedEvaluator,
		Reason:          reason,
		ResultType:      resultType,
		Span:            span,
	}
}

// binaryFilterOp maps a binary operator of a filter condition to its predicate
// operation. Only the operators compileOperator admits reach here.
func binaryFilterOp(op ast.OperatorKind) symbols.FilterOp {
	switch op {
	case ast.OpAnd, ast.OpConditionalAnd:
		return symbols.FilterAnd
	case ast.OpOr, ast.OpConditionalOr:
		return symbols.FilterOr
	case ast.OpXor:
		return symbols.FilterXor
	case ast.OpImplies:
		return symbols.FilterImplies
	case ast.OpEq:
		return symbols.FilterEq
	case ast.OpNeq:
		return symbols.FilterNeq
	case ast.OpLt:
		return symbols.FilterLt
	case ast.OpLe:
		return symbols.FilterLe
	case ast.OpGt:
		return symbols.FilterGt
	default: // ast.OpGe
		return symbols.FilterGe
	}
}

// FilterInteger is the Integer a FilterValueInt holds.
func FilterInteger(v symbols.FilterValue) Value {
	if v.BigInt != nil {
		return BigIntValue(new(big.Int).Set(v.BigInt))
	}
	return IntValue(v.Int)
}

// filterOrderOp is the ordering operator a filter comparison applies.
func filterOrderOp(op symbols.FilterOp) ast.OperatorKind {
	switch op {
	case symbols.FilterLt:
		return ast.OpLt
	case symbols.FilterLe:
		return ast.OpLe
	case symbols.FilterGt:
		return ast.OpGt
	}
	return ast.OpGe
}

// constValue converts a folded constant to the form a filter predicate holds.
func constValue(v Value) symbols.FilterValue {
	out := symbols.FilterValue{Kind: constValueKind(v)}
	switch v.Kind {
	case ValInt:
		if v.IsBigInt() {
			out.BigInt = v.BigInt()
		} else {
			out.Int = v.Int
		}
	case ValReal:
		out.Real = v.Real
	case ValRational:
		out.Rat = v.Rat()
	case ValBool:
		out.Bool = v.Bool
	}
	return out
}

// constValueKind is the kind constValue gives a folded constant, at no copy of its value.
func constValueKind(v Value) symbols.FilterValueKind {
	switch v.Kind {
	case ValInt:
		return symbols.FilterValueInt
	case ValReal:
		return symbols.FilterValueReal
	case ValRational:
		return symbols.FilterValueRational
	case ValBool:
		return symbols.FilterValueBool
	}
	return symbols.FilterValueUnknown
}

// quantityValue converts a folded quantity to the form a filter predicate
// holds; one whose unit cancelled is the bare constant it folded to.
func quantityValue(q Quantity) symbols.FilterValue {
	if q.Unit.None() {
		return constValue(q.Num)
	}
	return symbols.FilterValue{Kind: symbols.FilterValueQuantity, Quantity: &q}
}

// QuantityOf returns the quantity a FilterValueQuantity carries.
func QuantityOf(v symbols.FilterValue) (*Quantity, bool) {
	if v.Kind != symbols.FilterValueQuantity {
		return nil, false
	}
	q, ok := v.Quantity.(*Quantity)
	return q, ok && q != nil
}

// asQuantity views a value as a quantity for comparison: a quantity as itself,
// a bare number as a magnitude of dimension one.
func asQuantity(v symbols.FilterValue) (*Quantity, bool) {
	if q, ok := QuantityOf(v); ok {
		return q, true
	}
	if n, ok := FilterNumber(v); ok {
		return &Quantity{Num: n, Unit: UnitOne()}, true
	}
	return nil, false
}

func boolValue(b bool) symbols.FilterValue {
	return symbols.FilterValue{Kind: symbols.FilterValueBool, Bool: b}
}

// emptyValue is the empty sequence, the value of a feature bound to nothing.
func emptyValue() symbols.FilterValue {
	return symbols.FilterValue{Kind: symbols.FilterValueEmpty}
}

// FilterNumber is the number a FilterValueInt, FilterValueRational or
// FilterValueReal holds.
func FilterNumber(v symbols.FilterValue) (Value, bool) {
	switch v.Kind {
	case symbols.FilterValueInt:
		return FilterInteger(v), true
	case symbols.FilterValueRational:
		return RatValue(new(big.Rat).Set(v.Rat)), true
	case symbols.FilterValueReal:
		return Value{Kind: ValReal, Real: v.Real}, true
	}
	return Value{}, false
}

// exactFilterOrder orders two exact numbers, or an Integer and a non-NaN Real,
// without rounding either: -1, 0 or 1, and whether it applies.
func exactFilterOrder(left, right symbols.FilterValue) (int, bool) {
	l, lok := FilterNumber(left)
	r, rok := FilterNumber(right)
	switch {
	case lok && rok && l.IsExact() && r.IsExact():
		return CompareRat(l, r), true
	case left.Kind == symbols.FilterValueInt && right.Kind == symbols.FilterValueReal && !math.IsNaN(right.Real):
		return CompareIntReal(FilterInteger(left), right.Real), true
	case left.Kind == symbols.FilterValueReal && right.Kind == symbols.FilterValueInt && !math.IsNaN(left.Real):
		return -CompareIntReal(FilterInteger(right), left.Real), true
	}
	return 0, false
}

// numericValue returns a value as a float64 for comparison, and whether it is a
// number at all.
func numericValue(v symbols.FilterValue) (float64, bool) {
	switch v.Kind {
	case symbols.FilterValueInt, symbols.FilterValueRational, symbols.FilterValueReal:
		n, _ := FilterNumber(v)
		return n.AsReal(), true
	default:
		return 0, false
	}
}

// describeValueKind names a value kind for a diagnostic message.
func describeValueKind(k symbols.FilterValueKind) string {
	switch k {
	case symbols.FilterValueBool:
		return "a boolean"
	case symbols.FilterValueInt:
		return "an integer"
	case symbols.FilterValueReal:
		return "a real"
	case symbols.FilterValueRational:
		return "a rational"
	case symbols.FilterValueString:
		return "a string"
	case symbols.FilterValueRef:
		return "an element reference"
	case symbols.FilterValueEmpty:
		return "nothing"
	case symbols.FilterValueInstance:
		return "a constructed instance"
	case symbols.FilterValueQuantity:
		return "a quantity"
	default:
		return "no value"
	}
}

// describeNode names a syntactic form for a diagnostic message.
func describeNode(n ast.Node) string {
	switch n.(type) {
	case nil:
		return "an empty condition"
	case *ast.CastExpr:
		return "a cast on its own"
	case *ast.InvocationExpr:
		return "an invocation"
	case *ast.IndexExpr:
		return "an indexed expression"
	case *ast.BodyExpr:
		return "a body expression"
	case *ast.ErrorNode:
		return "a malformed expression"
	default:
		return "this expression"
	}
}

// isSelfReference reports whether a node is the `self` keyword used as the
// operand of a classification, which names the element being filtered.
func isSelfReference(n ast.Node) bool {
	ref, ok := n.(*ast.FeatureReference)
	if !ok || ref.Name == nil || len(ref.Name.Parts) != 1 {
		return false
	}
	return ref.Name.Parts[0].Text == "self"
}

// resolveType resolves a qualified name written in scope to the element it
// names and the name that element is indexed under.
func (m *Model) resolveType(scope *symbols.Scope, qn *ast.QualifiedName) (*symbols.Symbol, string, bool) {
	sym, ok := m.resolver.ResolveQualified(scope, qn)
	if !ok || sym == nil {
		return nil, "", false
	}
	fqn := m.fqnOf(sym)
	return sym, fqn, fqn != ""
}

// spanOf is a node's span, or the zero span for a missing node.
func spanOf(n ast.Node) source.Span {
	if n == nil {
		return source.Span{}
	}
	return n.Span()
}

// SimpleSymbolName is a symbol's own name (symbols.MemberName), without the
// qualification the name of one restored without its scope may carry.
func SimpleSymbolName(sym *symbols.Symbol) string {
	if sym == nil {
		return ""
	}
	return symbols.MemberName(sym)
}

// ownerSymbol returns the element a symbol is a member of.
func ownerSymbol(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil {
		return nil
	}
	if sym.Expr != nil {
		// An expression element is owned by the feature or expression it is
		// the value, operand or parameter of.
		return sym.Expr.Owner
	}
	if sym.OwnerScope == nil {
		return nil
	}
	return sym.OwnerScope.Owner()
}

// ownerOf is the element declaring sym: its owning scope's owner, or — for a
// symbol restored from a cache record, which carries no scope — the namespace its
// indexed name names.
func (m *Model) ownerOf(sym *symbols.Symbol) *symbols.Symbol {
	if sym != nil && sym.Inclusion != nil {
		return sym.Inclusion.Owner
	}
	if parts := m.namedTriggerPayloadParts(sym); parts != nil {
		// A named trigger payload is declared in the transition's scope and owned by the trigger's accept.
		return parts.accepter
	}
	if owner := m.statementOwner(sym); owner != nil {
		return owner
	}
	if owner := ownerSymbol(sym); owner != nil {
		if usage := m.metadataBodyOwner(sym, owner); usage != nil {
			return usage
		}
		return owner
	}
	if body := m.bodyDeclaredBy(sym); body != nil {
		return body
	}
	if sym == nil || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	fqn := m.fqnOf(sym)
	i := strings.LastIndex(fqn, "::")
	if i < 0 {
		return nil
	}
	// A library element's owner is the library's, whatever a model namespace reads under its name.
	lookup := m.resolver.Index().LookupQualified
	if m.isLibraryElement(sym) {
		lookup = m.resolver.Index().LookupLibrary
	}
	if owners := lookup(fqn[:i]); len(owners) == 1 {
		return owners[0]
	}
	return nil
}

// IsMetadataType reports whether a symbol is a metadata definition or a KerML
// metaclass — the types an annotation can have.
// metadataBodyOwner is the metadata usage (`@M { x = 1; }` or `#M`) whose body
// declares sym: that scope is owned by the metadata definition, not the usage.
func (m *Model) metadataBodyOwner(sym, owner *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.OwnerScope == nil || sym.Expr != nil || sym.Implicit != nil {
		return nil
	}
	node := sym.OwnerScope.Node()
	if node == nil || owner.Decl == node {
		return nil
	}
	usage, ok := m.SymbolDeclaring(sym.OwnerScope, node)
	if !ok || usage == nil || usage.Decl != node || usage.Kind != symbols.SymbolMetadataUsage {
		return nil
	}
	return usage
}

func IsMetadataType(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	return sym.Kind == symbols.SymbolMetadataDef || sym.Kind == symbols.SymbolMetaclass
}
