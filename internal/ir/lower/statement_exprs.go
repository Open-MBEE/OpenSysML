package lower

import (
	"github.com/Open-MBEE/OpenSysML/internal/ir/program"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// withExprs is stmt with each expression it states interned in exprs, in the scope
// the statement evaluates it in; the statements of its blocks were interned as lowered.
func withExprs(stmt Statement, exprs *ExprTable) Statement {
	if exprs == nil {
		return stmt
	}
	id := func(have *program.ExprID, node ast.Node, scope *symbols.Scope) {
		if *have == 0 {
			*have = exprs.Intern(node, scope)
		}
	}
	switch s := stmt.(type) {
	case Assign:
		id(&s.ValueID, s.value, s.Scope)
		if s.Chain != nil {
			id(&s.Chain.BaseID, s.Chain.base, s.Scope)
		}
		return s
	case Declare:
		id(&s.ValueID, s.value, s.Scope)
		return s
	case Return:
		id(&s.ValueID, s.value, s.Scope)
		return s
	case If:
		id(&s.ConditionID, s.condition, s.Scope)
		return s
	case Loop:
		// A loop's conditions read what its body declares; its collection is read before it.
		id(&s.ConditionID, s.condition, s.Body.Scope.LoopGuard())
		id(&s.UntilID, s.until, s.Body.Scope.LoopGuard())
		id(&s.CollectionID, s.collection, s.Scope)
		return s
	case Send:
		id(&s.MessageID, s.message, s.Scope)
		id(&s.TargetExprID, s.targetExpr, s.Scope)
		id(&s.ReceiverExprID, s.receiverExpr, s.Scope)
		return s
	case Effect:
		id(&s.TargetExprID, s.targetExpr, s.Scope)
		return s
	}
	return stmt
}

// withBindingExprs is binding with the other end it states interned in the scope the binding
// was written in: in ends for an end at a node's pin, read from that pin, else in exprs.
func withBindingExprs(binding PinBinding, exprs, ends *ExprTable) PinBinding {
	if binding.otherNode != nil {
		binding.OtherEndID = ends.Intern(binding.other, binding.Scope)
		return binding
	}
	if exprs == nil {
		return binding
	}
	binding.OtherID = exprs.Intern(binding.other, binding.Scope)
	if binding.OtherChain != nil {
		chain := *binding.OtherChain
		chain.BaseID = exprs.Intern(chain.base, binding.Scope)
		binding.OtherChain = &chain
	} else if binding.FromValue {
		binding.OtherFeature, binding.OtherOwner, binding.OtherFeatureSym, binding.OtherOwnerConstraints = valueBindingTarget(binding, exprs)
	}
	return binding
}

func valueBindingTarget(binding PinBinding, exprs *ExprTable) (string, *symbols.Symbol, *symbols.Symbol, []*symbols.Symbol) {
	if exprs.resolver == nil {
		name, owner, feature, _ := qualifiedEndFeature(binding.other, binding.Scope)
		return name, owner, feature, nil
	}
	expr := exprs.At(binding.OtherID)
	if expr == nil || expr.Kind != program.ExprRef || len(expr.Path) < 2 || expr.Ref.Sym == nil {
		return "", nil, nil, nil
	}
	owner := expr.Path[len(expr.Path)-2].Sym
	if owner == nil || owner.Kind == symbols.SymbolPackage || owner.Kind == symbols.SymbolNamespace {
		return "", nil, nil, nil
	}
	var name *ast.QualifiedName
	switch end := binding.other.(type) {
	case *ast.QualifiedName:
		name = end
	case *ast.FeatureReference:
		name = end.Name
	}
	if holders := exprs.resolver.ReadQualified(binding.Scope, name).FeaturingTypes(); len(holders) > 0 {
		return expr.Ref.Sym.Name, holders[0], expr.Ref.Sym, holders[1:]
	}
	return expr.Path[len(expr.Path)-1].Name, owner, expr.Ref.Sym, nil
}
