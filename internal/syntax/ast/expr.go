package ast

import "github.com/Open-MBEE/OpenSysML/internal/syntax/source"

// OperatorKind enumerates every operator in the KerMLExpressions ladder,
// used by OperatorExpr regardless of arity.
type OperatorKind int

const (
	OpInvalid        OperatorKind = iota
	OpConditional                 // if C ? A else B
	OpNullCoalesce                // ??
	OpImplies                     // implies
	OpOr                          // |
	OpConditionalOr               // or
	OpXor                         // xor
	OpAnd                         // &
	OpConditionalAnd              // and
	OpEq                          // ==
	OpNeq                         // !=
	OpEqEqEq                      // ===
	OpNeqEqEq                     // !==
	OpHasType                     // hastype
	OpIsType                      // istype
	OpAt                          // @
	OpMetaAt                      // @@
	OpAs                          // as
	OpMeta                        // meta
	OpLt                          // <
	OpGt                          // >
	OpLe                          // <=
	OpGe                          // >=
	OpRange                       // ..
	OpAdd                         // +
	OpSub                         // -
	OpMul                         // *
	OpDiv                         // /
	OpMod                         // %
	OpPow                         // ** or ^
	OpNeg                         // unary -
	OpPos                         // unary +
	OpBitNot                      // unary ~
	OpNot                         // unary not
	OpAll                         // extent: all
	OpIndex                       // [ ... ]
)

var operatorNames = map[OperatorKind]string{
	OpConditional: "if", OpNullCoalesce: "??", OpImplies: "implies",
	OpOr: "|", OpConditionalOr: "or", OpXor: "xor", OpAnd: "&",
	OpConditionalAnd: "and", OpEq: "==", OpNeq: "!=", OpEqEqEq: "===",
	OpNeqEqEq: "!==", OpHasType: "hastype", OpIsType: "istype", OpAt: "@",
	OpMetaAt: "@@", OpAs: "as", OpMeta: "meta", OpLt: "<", OpGt: ">",
	OpLe: "<=", OpGe: ">=", OpRange: "..", OpAdd: "+", OpSub: "-",
	OpMul: "*", OpDiv: "/", OpMod: "%", OpPow: "**", OpNeg: "-",
	OpPos: "+", OpBitNot: "~", OpNot: "not", OpAll: "all", OpIndex: "[]",
}

func (k OperatorKind) String() string {
	if s, ok := operatorNames[k]; ok {
		return s
	}
	return "OperatorKind(?)"
}

// LiteralBool is `true`/`false`.
type LiteralBool struct {
	NodeBase
	Value bool
}

// LiteralString is a double-quoted string literal (raw token text, quotes included).
type LiteralString struct {
	NodeBase
	Value string
}

// LiteralInteger is a DECIMAL_VALUE literal (raw text).
type LiteralInteger struct {
	NodeBase
	Value string
}

// LiteralReal is a RealValue literal (raw text).
type LiteralReal struct {
	NodeBase
	Value string
}

// LiteralInfinity is `*` in an expression position.
type LiteralInfinity struct{ NodeBase }

// NullExpr is `null` or `( )`.
type NullExpr struct{ NodeBase }

// FeatureReference is a bare QualifiedName used as an expression.
type FeatureReference struct {
	NodeBase
	Name *QualifiedName
}

// OperatorExpr is any operator application. Operands has 3 elements for
// OpConditional (cond, then, else), 1 for unary/extent, 2 otherwise.
// For OpAt/OpMetaAt/OpAs/OpMeta the RHS type reference is stored in TypeRef.
type OperatorExpr struct {
	NodeBase
	Operator OperatorKind
	Operands []Node
	TypeRef  *QualifiedName // classification/cast RHS, else nil
}

// FeatureChainExpr is `operand . member` (feature chain access).
type FeatureChainExpr struct {
	NodeBase
	Operand Node
	Member  *QualifiedName
}

// IndexExpr is `operand # ( seq )` or `operand [ seq ]`. The two are distinct
// syntaxes: bracket form is the quantity operator, which pairs a magnitude with
// a measurement reference, while `#` indexes a sequence.
type IndexExpr struct {
	NodeBase
	Operand Node
	Index   Node
	Bracket bool // written `operand [ seq ]`
}

// OperatorSpelling is the operator the form invokes: `[` for the bracket form, `#`
// otherwise; empty for a nil expression.
func (e *IndexExpr) OperatorSpelling() string {
	if e == nil {
		return ""
	}
	if e.Bracket {
		return "["
	}
	return "#"
}

// InvocationExpr is `Type ( args )` or `operand -> Type ( args | body | funcref )`.
type InvocationExpr struct {
	NodeBase
	Operand   Node           // receiver for `->` form, else nil
	Type      *QualifiedName // instantiated type
	Args      []Node         // positional args (Argument) or ...
	NamedArgs []NamedArg     // named args, mutually exclusive with Args
	// BareArgument: Args holds the one operand written without parentheses after
	// `->` (`xs->forAll {…}`, `xs->reduce '+'`), an operand rather than an argument list.
	BareArgument bool
}

// NamedArg is `name = value` in an argument list.
type NamedArg struct {
	Name  *QualifiedName
	Value Node
}

// CollectExpr is `operand . body`.
type CollectExpr struct {
	NodeBase
	Operand Node
	Body    Node
}

// SelectExpr is `operand .? body`.
type SelectExpr struct {
	NodeBase
	Operand Node
	Body    Node
}

// ConstructorExpr is `new Type ( args )`, with positional or named arguments.
type ConstructorExpr struct {
	NodeBase
	Type      *QualifiedName
	Args      []Node
	NamedArgs []NamedArg
}

// BodyExpr is `{ [doc] (in param ;)* (member)* resultExpr }`.
type BodyExpr struct {
	NodeBase
	Params []BodyParam
	// Members are the body's documentation and the features it declares ahead
	// of its result: `private attribute lbcf = …;`.
	Members []Node
	Result  Node
}

// BodyParam is `in name` inside a body expression.
type BodyParam struct {
	Name         string
	Type         *QualifiedName // optional type annotation (e.g., in x : Type)
	Multiplicity *Multiplicity  // optional multiplicity after type (e.g., in x : Type [1])
	Value        Node           // optional default value (e.g., in x = expr)
	IsReference  bool           // true if 'ref' modifier present
	Members      []Node         // optional body members (e.g., in x { doc ... })
	HasBody      bool           // true if written with a body, an empty one too (in x {})
	// Relationships are the specializations the parameter declares other than
	// its typing, which Type carries: `in p :> ISQ::mass` subsets a feature
	// rather than naming a type.
	Relationships []*Relationship
	Span          source.Span
}

// SequenceExpr is a comma-separated list of expressions (flattened).
type SequenceExpr struct {
	NodeBase
	Elements []Node
	tail     *SequenceExpr
}

// Tail is the `b, c` that the binary `,` of `a, b, c` applies to (KerML 8.2.5.8.2), nil for
// two elements or fewer; it is no node of the tree.
func (s *SequenceExpr) Tail() *SequenceExpr { return s.tail }

// LinkTail builds the tails of s once its elements and their spans are set.
func (s *SequenceExpr) LinkTail() {
	for ; len(s.Elements) > 2; s = s.tail {
		rest := s.Elements[1:]
		first, last := rest[0], rest[len(rest)-1]
		if first == nil || last == nil {
			return
		}
		s.tail = &SequenceExpr{Elements: rest}
		s.tail.NodeSpan = source.Span{Offset: first.Span().Offset, Len: last.Span().End() - first.Span().Offset}
	}
}

// MetadataAccessExpr is `ref . metadata`.
type MetadataAccessExpr struct {
	NodeBase
	Ref *QualifiedName
}

// CastExpr represents a type cast: (as Type) or (as Type[mult])
type CastExpr struct {
	NodeBase
	TargetType   *QualifiedName
	Multiplicity *Multiplicity
}

// IsExpression reports whether node is an expression rather than a declaration
// or a statement: what a calculation body ends in as its result.
func IsExpression(node Node) bool {
	switch node.(type) {
	case *LiteralBool, *LiteralString, *LiteralInteger, *LiteralReal, *LiteralInfinity,
		*NullExpr, *FeatureReference, *FeatureChainExpr, *OperatorExpr, *IndexExpr,
		*InvocationExpr, *CollectExpr, *SelectExpr, *ConstructorExpr, *BodyExpr,
		*SequenceExpr, *MetadataAccessExpr, *CastExpr:
		return true
	}
	return false
}
