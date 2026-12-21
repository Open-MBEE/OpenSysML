package passes

import (
	"fmt"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// featureValue is the value part of a feature declaration: the span from its
// operator through its expression, and whether it is a `default`
// (KerML FeatureValue::isDefault).
type featureValue struct {
	span      source.Span
	isDefault bool
}

// featureValueOf returns the value part declared on sym, if any.
func featureValueOf(sym *symbols.Symbol) (featureValue, bool) {
	if sym.Recorded() {
		// A recorded feature's value part has no span; its record says whether
		// there is one and whether it is a default.
		mods := sym.Facts.Modifiers
		return featureValue{isDefault: mods.Has(symbols.ModDefault)}, mods.Has(symbols.ModValued)
	}
	if oc, ok := ast.OwnedConstraintOf(sym.Decl); ok {
		if oc.Value == nil {
			return featureValue{}, false
		}
		return featureValue{span: valuePartSpan(oc.ValueOperatorSpan, oc.Value), isDefault: oc.ValueIsDefault}, true
	}
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		if d.Value == nil {
			return featureValue{}, false
		}
		return featureValue{span: valuePartSpan(d.ValueOperatorSpan, d.Value), isDefault: d.ValueIsDefault}, true
	case *ast.SubjectMember:
		if d.BindingExpr == nil {
			return featureValue{}, false
		}
		return featureValue{span: valuePartSpan(d.ValueOperatorSpan, d.BindingExpr), isDefault: d.ValueIsDefault}, true
	case *ast.Relationship:
		// A satisfy's `by x` binds its subject parameter to x (SysML 8.2.2.21.2 SatisfactionFeatureValue).
		if d.Kind != ast.RelSubject || d.Target == nil {
			return featureValue{}, false
		}
		return featureValue{span: d.Target.Span()}, true
	}
	return featureValue{}, false
}

// valuePartSpan covers a value part from its operator through its expression.
func valuePartSpan(op source.Span, value ast.Node) source.Span {
	span := value.Span()
	if op.Len == 0 || op.Offset > span.Offset {
		return span
	}
	return source.Span{Offset: op.Offset, Len: span.End() - op.Offset}
}

// checkFeatureValueOverriding flags a feature value on a feature that redefines,
// directly or transitively, a feature bound with `=` rather than `default`
// (KerML 1.0 §8.3.4.10.2 FeatureValue, validateFeatureValueOverriding).
func (cc *constraintChecker) checkFeatureValueOverriding(sym *symbols.Symbol) {
	value, ok := featureValueOf(sym)
	if !ok || inAnnotationBody(sym) {
		return
	}
	if bound := cc.boundFeatureAmong(cc.model.AllRedefinedFeatures(sym)); bound != nil {
		cc.reportFeatureValueOverriding(value.span, bound)
	}
}

// checkConstructorValueOverriding flags a `new T(…)` argument binding a feature bound with `=`,
// itself or through what it redefines: the argument redefines it with a value (KerML §8.3.4.10.2).
func (cc *constraintChecker) checkConstructorValueOverriding(scope *symbols.Scope, e *ast.ConstructorExpr) {
	if e == nil || e.Type == nil || cc.model == nil || cc.resolver == nil {
		return
	}
	typ, ok := cc.resolver.ResolveQualified(scope, e.Type)
	if !ok || typ == nil {
		return
	}
	if target, aliasOK := cc.resolver.ResolveAliasTarget(typ); aliasOK {
		typ = target
	}
	features := cc.model.ConstructibleFeatures(typ)
	for i, arg := range e.Args {
		if i >= len(features) {
			break
		}
		cc.checkConstructorArgument(arg, features[i])
	}
	for _, na := range e.NamedArgs {
		if na.Name == nil || na.Value == nil {
			continue
		}
		feature, ok := cc.resolver.ResolveReference(resolve.Reference{Scope: scope, QN: na.Name, Constructed: e.Type})
		if !ok || feature == nil {
			continue
		}
		cc.checkConstructorArgument(na.Value, feature)
	}
}

// checkConstructorArgument reports value, bound to feature by a constructor
// argument, when feature or a feature it redefines is bound with `=`.
func (cc *constraintChecker) checkConstructorArgument(value ast.Node, feature *symbols.Symbol) {
	chain := append([]*symbols.Symbol{feature}, cc.model.AllRedefinedFeatures(feature)...)
	if bound := cc.boundFeatureAmong(chain); bound != nil {
		cc.reportFeatureValueOverriding(value.Span(), bound)
	}
}

// boundFeatureAmong returns the first feature of candidates whose value is
// written with `=` rather than `default`, or nil.
func (cc *constraintChecker) boundFeatureAmong(candidates []*symbols.Symbol) *symbols.Symbol {
	for _, candidate := range candidates {
		if bound, ok := featureValueOf(candidate); ok && !bound.isDefault {
			return candidate
		}
	}
	return nil
}

// reportFeatureValueOverriding reports the value at span as overriding the
// binding value of bound (pilot: `Cannot override a binding feature value`).
func (cc *constraintChecker) reportFeatureValueOverriding(span source.Span, bound *symbols.Symbol) {
	name := cc.featureName(bound)
	cc.diags = append(cc.diags, diag.Diagnostic{
		Severity: diag.SeverityError,
		Span:     span,
		Message: fmt.Sprintf(
			"cannot override the binding value of %s: a value written with `=` is fixed for every feature redefining it; "+
				"write it as `default =` on %s to allow overriding, or remove this value",
			name, name),
		Code:   "feature-value-overriding",
		Source: "constraint",
	})
}

// featureName is the qualified name the index knows sym by, or its own name;
// an unnamed feature (a `return` result) is named by its owner.
func (cc *constraintChecker) featureName(sym *symbols.Symbol) string {
	if !sym.Named() {
		if sym.OwnerScope != nil && sym.OwnerScope.Owner() != nil {
			return "the unnamed feature of " + cc.featureName(sym.OwnerScope.Owner())
		}
		return "an unnamed feature"
	}
	if cc.resolver != nil && cc.resolver.Index() != nil {
		if fqn := cc.resolver.Index().GetFQN(sym); fqn != "" {
			return fqn
		}
	}
	return sym.Name
}

// inAnnotationBody reports whether sym is declared in the body of a prefix
// metadata annotation, at any depth. Such a declaration restates a metaclass
// feature to bind the value the annotation carries — the body's own mechanism,
// not an override of the feature's declared value.
func inAnnotationBody(sym *symbols.Symbol) bool {
	for scope := sym.OwnerScope; scope != nil; {
		if scope.BodyLocal() {
			_, isAnnotation := scope.Node().(*ast.PrefixMetadata)
			return isAnnotation
		}
		owner := scope.Owner()
		if owner == nil || !owner.DeclaresUsage() {
			return false
		}
		scope = owner.OwnerScope
	}
	return false
}
