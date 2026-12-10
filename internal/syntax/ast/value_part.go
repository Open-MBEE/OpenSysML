package ast

import (
	"fmt"
	"sort"
)

// ValuePartOf is the value part a declaration writes (KerML 8.3.3.3.5
// FeatureValue): the expression, and whether its operator is `default` or `:=`.
// ok is false for a node that declares no value.
func ValuePartOf(node Node) (value Node, isDefault, isInitial, ok bool) {
	switch n := node.(type) {
	case *Usage:
		value, isDefault, isInitial = n.Value, n.ValueIsDefault, n.ValueIsInitial
	case *SubjectMember:
		value, isDefault, isInitial = n.BindingExpr, n.ValueIsDefault, n.ValueIsInitial
	case *AssumeMember:
		value, isDefault, isInitial = n.Value, n.ValueIsDefault, n.ValueIsInitial
	case *RequireMember:
		value, isDefault, isInitial = n.Value, n.ValueIsDefault, n.ValueIsInitial
	case *Relationship:
		// A satisfy's `by s` declares a subject parameter whose value is s (SysML v2 8.3.19).
		if n.Kind == RelSubject {
			value = n.Target
		}
	}
	if value == nil {
		return nil, false, false, false
	}
	return value, isDefault, isInitial, true
}

// ExpressionOperand is an operand at the slot the RDF conversion names it by, bound to `in` parameter
// Index (-1: none); Argument: written in an argument list, so its ParameterMembership is public, not private.
type ExpressionOperand struct {
	Node     Node
	Slot     string
	Index    int
	Argument bool
	// Name is the parameter a named argument (`f(x = 1)`) binds; nil for a positional one.
	Name *QualifiedName
}

// ExpressionOperands are an expression's operands in the order the RDF conversion
// writes them, and its type argument's parameter index (-1 when it has none).
func ExpressionOperands(node Node) (operands []ExpressionOperand, typeArgument int) {
	positional := func(nodes []Node, first int, argument bool) {
		for i, n := range nodes {
			if n != nil {
				operands = append(operands, ExpressionOperand{Node: n, Slot: fmt.Sprintf("a%d", i), Index: first + i, Argument: argument})
			}
		}
	}
	invocation := func(receiver Node, function *QualifiedName, args []Node, named []NamedArg, bare bool) {
		first := 0
		if receiver != nil && function == nil && ReceiverChain(receiver) != nil {
			// `q.p.f(1)`: the receiver is the chain naming the function, not an operand.
			receiver = nil
		}
		if receiver != nil {
			index := -1
			if function != nil {
				index, first = 0, 1
			}
			operands = append(operands, ExpressionOperand{Node: receiver, Slot: "operand", Index: index})
		}
		positional(args, first, !bare)
		first += len(args)
		for i, arg := range named {
			if arg.Value != nil {
				operands = append(operands, ExpressionOperand{Node: arg.Value, Slot: fmt.Sprintf("n%d", i), Index: first + i, Argument: true, Name: arg.Name})
			}
		}
	}
	switch n := node.(type) {
	case *OperatorExpr:
		if ExpressionTypeResult(n) != nil {
			if n.Operator != OpAll {
				positional(n.Operands, 0, false)
			}
			return operands, -1
		}
		positional(n.Operands, 0, false)
		if n.TypeRef != nil {
			return operands, len(n.Operands)
		}
		return operands, -1
	case *FeatureChainExpr:
		source, _ := FeatureChainLinks(n)
		positional([]Node{source}, 0, false)
	case *IndexExpr:
		positional([]Node{n.Operand, n.Index}, 0, false)
	case *CollectExpr:
		positional([]Node{n.Operand, n.Body}, 0, false)
	case *SelectExpr:
		positional([]Node{n.Operand, n.Body}, 0, false)
	case *SequenceExpr:
		if tail := SequenceTail(n); tail != nil {
			positional([]Node{n.Elements[0], tail}, 0, false)
		} else {
			positional(n.Elements, 0, false)
		}
	case *TimeEvent:
		// `after d` / `at t` write an ArgumentMember (SysML.xtext TriggerInvocationExpression).
		positional([]Node{n.Duration}, 0, true)
	case *InvocationExpr:
		invocation(n.Operand, n.Type, n.Args, n.NamedArgs, n.BareArgument)
	case *ConstructorExpr:
		invocation(nil, n.Type, n.Args, n.NamedArgs, false)
	}
	return operands, -1
}

// ExpressionTypeResult is the type `x as T`, `x meta T`, `(as T)` and `all T` name, which types the
// expression's result rather than an `in` parameter (KerML.xtext TypeResultMember); nil otherwise.
func ExpressionTypeResult(node Node) *QualifiedName {
	switch n := node.(type) {
	case *CastExpr:
		return n.TargetType
	case *OperatorExpr:
		switch n.Operator {
		case OpAs, OpMeta:
			return n.TypeRef
		case OpAll:
			if len(n.Operands) != 1 {
				return nil
			}
			switch operand := n.Operands[0].(type) {
			case *FeatureReference:
				return operand.Name
			case *QualifiedName:
				return operand
			}
		}
	}
	return nil
}

// FeatureChainLinks is the expression a written chain is applied to and the names chained after it
// (`d.c.n`: d, then c and n; KerML 8.2.5.8.2). A parenthesized source (`(d.c).n`) is not flattened.
func FeatureChainLinks(n *FeatureChainExpr) (source Node, links []*QualifiedName) {
	source, links = n.Operand, []*QualifiedName{n.Member}
	for n.Member != nil {
		inner, ok := source.(*FeatureChainExpr)
		if !ok || inner.Member == nil || inner.Span().Offset != n.Span().Offset {
			break
		}
		source, links = inner.Operand, append(links, inner.Member)
		n = inner
	}
	for i, j := 0, len(links)-1; i < j; i, j = i+1, j-1 {
		links[i], links[j] = links[j], links[i]
	}
	return source, links
}

// ReceiverChain is the feature chain a call reached through its receiver names
// its function by (`q.p.f(1)`: q, p, f), one single-segment name per link; nil
// when any link is an expression rather than a name.
func ReceiverChain(receiver Node) []*QualifiedName {
	var links []*QualifiedName
	for {
		switch n := receiver.(type) {
		case *FeatureChainExpr:
			if n.Member == nil || QualifiedNameHasChain(n.Member) {
				return nil
			}
			links = append(links, n.Member)
			receiver = n.Operand
			continue
		case *FeatureReference:
			links = append(links, n.Name)
		case *QualifiedName:
			links = append(links, n)
		default:
			return nil
		}
		break
	}
	if len(links) < 2 {
		return nil
	}
	for i, j := 0, len(links)-1; i < j; i, j = i+1, j-1 {
		links[i], links[j] = links[j], links[i]
	}
	return links
}

// TargetChain splits a feature chain written as an assignment's target (`a.b.c`) into the
// expression it starts from and the features chained onto it; links is nil for any other node.
func TargetChain(target Node) (base Node, links []*QualifiedName) {
	base = target
	for {
		chain, ok := base.(*FeatureChainExpr)
		if !ok || chain.Member == nil {
			break
		}
		links = append(links, chain.Member)
		base = chain.Operand
	}
	for i, j := 0, len(links)-1; i < j; i, j = i+1, j-1 {
		links[i], links[j] = links[j], links[i]
	}
	return base, links
}

// WrittenTarget splits an assignment's target into the expression its chain starts from, nil
// for a name alone, and the features written after it; links is nil for any other target.
func WrittenTarget(target Node) (base Node, links []*QualifiedName) {
	if base, links = TargetChain(target); len(links) > 0 {
		return base, links
	}
	switch t := target.(type) {
	case *QualifiedName:
		return nil, []*QualifiedName{t}
	case *FeatureReference:
		if t.Name != nil {
			return nil, []*QualifiedName{t.Name}
		}
	}
	return nil, nil
}

// QualifiedNameHasChain reports whether name reaches its element through a
// dotted feature chain (`a.b`), which the metamodel owns as a chain feature.
func QualifiedNameHasChain(name *QualifiedName) bool {
	for i := 1; i < len(name.Parts); i++ {
		if name.Parts[i].Chained {
			return true
		}
	}
	return false
}

// BodyDeclaration is one declaration of an expression body (`{ in x; attribute
// y = 2; x + y }`) at the position the RDF conversion numbers it by: Param for a
// parameter, written at slot `in%d`, else Member, written at slot `m%d`.
type BodyDeclaration struct {
	Index  int
	Param  *BodyParam
	Member Node // the member as written, membership wrapper and all
	Decl   Node // the declaration the member holds
}

// Slot is the name the conversion writes the declaration under.
func (d BodyDeclaration) Slot() string {
	if d.Param != nil {
		return fmt.Sprintf("in%d", d.Index)
	}
	return fmt.Sprintf("m%d", d.Index)
}

// BodyDeclarations are the parameters and members of an expression body in the
// order the RDF conversion numbers them: source order across both lists.
func BodyDeclarations(params []BodyParam, members []Node) []BodyDeclaration {
	out := make([]BodyDeclaration, 0, len(params)+len(members))
	for i := range params {
		out = append(out, BodyDeclaration{Param: &params[i]})
	}
	for _, member := range members {
		out = append(out, BodyDeclaration{Member: member, Decl: unwrapMember(member)})
	}
	offset := func(d BodyDeclaration) int {
		if d.Param != nil {
			return d.Param.Span.Offset
		}
		return d.Member.Span().Offset
	}
	sort.SliceStable(out, func(i, j int) bool { return offset(out[i]) < offset(out[j]) })
	for i := range out {
		out[i].Index = i
	}
	return out
}
