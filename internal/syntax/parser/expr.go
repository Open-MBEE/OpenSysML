package parser

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ParseOneExpression parses text, read from origin, as exactly one expression; false
// for anything else: a diagnostic, a trailing remainder, or no expression at all.
func ParseOneExpression(origin, text string) (ast.Node, bool) {
	p := New(source.New(origin, []byte(text)))
	expr := p.ParseExpression()
	return expr, expr != nil && len(p.Diagnostics) == 0 && p.Offset() == len(text)
}

// ParseExpression parses a full expression (conditional at the lowest level).
func (p *Parser) ParseExpression() ast.Node {
	return p.parseConditional()
}

// ParseMultiplicity parses one multiplicity beginning with `[` (SysML.xtext:878, 887; formal/2026-03-02).
func (p *Parser) ParseMultiplicity() *ast.Multiplicity {
	return p.parseMultiplicity()
}

// parseConditional parses `if cond ? then else else` or falls through.
func (p *Parser) parseConditional() ast.Node {
	if p.atKeyword("if") {
		if !p.descend() {
			return p.nestingErrorNode()
		}
		defer p.ascend()
		start := p.peek().Span.Offset
		p.advance() // if
		cond := p.parseBinary(precNullCoalesce)
		p.expect(lexer.Question, "expected '?' in conditional")
		thn := p.parseConditional()
		p.expect2Keyword("else")
		els := p.parseConditional()
		e := &ast.OperatorExpr{Operator: ast.OpConditional, Operands: []ast.Node{cond, thn, els}}
		e.NodeSpan = p.spanFrom(start)
		return e
	}
	return p.parseBinary(precNullCoalesce)
}

// Precedence levels (higher binds tighter). Conditional is handled separately.
const (
	precNullCoalesce   = iota + 1 // ??
	precImplies                   // implies
	precOr                        // | or
	precXor                       // xor
	precAnd                       // & and
	precEquality                  // == != === !==
	precClassify                  // hastype istype @ @@ as meta
	precRelational                // < > <= >=
	precRange                     // ..
	precAdditive                  // + -
	precMultiplicative            // * / %
	precExponent                  // ** ^  (right-assoc)
	precUnary                     // prefix + - ~ not
	precExtent                    // all
)

type binOp struct {
	op         ast.OperatorKind
	prec       int
	rightAssoc bool
	classify   bool // RHS is a type reference, stored in TypeRef
}

// binaryOpFor returns the binary operator for the current token, if any.
func (p *Parser) binaryOpFor() (binOp, bool) {
	return binaryOpForToken(p.peek())
}

// binaryOpForToken returns the binary operator t spells, if any.
func binaryOpForToken(t lexer.Token) (binOp, bool) {
	switch t.Kind {
	case lexer.QuestionQ:
		return binOp{ast.OpNullCoalesce, precNullCoalesce, false, false}, true
	case lexer.Pipe:
		return binOp{ast.OpOr, precOr, false, false}, true
	case lexer.Amp:
		return binOp{ast.OpAnd, precAnd, false, false}, true
	case lexer.EqEq:
		return binOp{ast.OpEq, precEquality, false, false}, true
	case lexer.NotEq:
		return binOp{ast.OpNeq, precEquality, false, false}, true
	case lexer.EqEqEq:
		return binOp{ast.OpEqEqEq, precEquality, false, false}, true
	case lexer.NotEqEq:
		return binOp{ast.OpNeqEqEq, precEquality, false, false}, true
	case lexer.At:
		return binOp{ast.OpAt, precClassify, false, true}, true
	case lexer.AtAt:
		return binOp{ast.OpMetaAt, precClassify, false, true}, true
	case lexer.Lt:
		return binOp{ast.OpLt, precRelational, false, false}, true
	case lexer.Gt:
		return binOp{ast.OpGt, precRelational, false, false}, true
	case lexer.Le:
		return binOp{ast.OpLe, precRelational, false, false}, true
	case lexer.Ge:
		return binOp{ast.OpGe, precRelational, false, false}, true
	case lexer.DotDot:
		return binOp{ast.OpRange, precRange, false, false}, true
	case lexer.Plus:
		return binOp{ast.OpAdd, precAdditive, false, false}, true
	case lexer.Minus:
		return binOp{ast.OpSub, precAdditive, false, false}, true
	case lexer.Star:
		return binOp{ast.OpMul, precMultiplicative, false, false}, true
	case lexer.Slash:
		return binOp{ast.OpDiv, precMultiplicative, false, false}, true
	case lexer.Percent:
		return binOp{ast.OpMod, precMultiplicative, false, false}, true
	case lexer.StarStar:
		return binOp{ast.OpPow, precExponent, true, false}, true
	case lexer.Caret:
		return binOp{ast.OpPow, precExponent, true, false}, true
	case lexer.Keyword:
		switch t.KeywordID {
		case "implies":
			return binOp{ast.OpImplies, precImplies, false, false}, true
		case "or":
			return binOp{ast.OpConditionalOr, precOr, false, false}, true
		case "xor":
			return binOp{ast.OpXor, precXor, false, false}, true
		case "and":
			return binOp{ast.OpConditionalAnd, precAnd, false, false}, true
		case "hastype":
			return binOp{ast.OpHasType, precClassify, false, true}, true
		case "istype":
			return binOp{ast.OpIsType, precClassify, false, true}, true
		case "as":
			return binOp{ast.OpAs, precClassify, false, true}, true
		case "meta":
			return binOp{ast.OpMeta, precClassify, false, true}, true
		}
	}
	return binOp{}, false
}

// parseBinary parses a binary expression at or above the given precedence.
func (p *Parser) parseBinary(minPrec int) ast.Node {
	start := p.peek().Span.Offset
	left := p.parseUnary()
	for {
		bop, ok := p.binaryOpFor()
		if !ok || bop.prec < minPrec {
			break
		}
		p.markRole(p.peek(), RoleBinaryOperator)
		p.advance() // operator
		e := &ast.OperatorExpr{Operator: bop.op}
		if bop.classify {
			e.Operands = []ast.Node{left}
			e.TypeRef = p.parseQualifiedName()
		} else {
			nextMin := bop.prec + 1
			if bop.rightAssoc {
				nextMin = bop.prec
			}
			right := p.nestingErrorNode()
			if p.descend() {
				right = p.parseBinary(nextMin)
				p.ascend()
			}
			e.Operands = []ast.Node{left, right}
		}
		e.NodeSpan = p.spanFrom(start)
		left = e
	}
	return left
}

// parseUnary parses prefix operators and the `all` extent, then a primary.
func (p *Parser) parseUnary() ast.Node {
	if !p.descend() {
		return p.nestingErrorNode()
	}
	defer p.ascend()
	start := p.peek().Span.Offset
	var op ast.OperatorKind
	switch {
	case p.at(lexer.Plus):
		op = ast.OpPos
	case p.at(lexer.Minus):
		op = ast.OpNeg
	case p.at(lexer.Tilde):
		op = ast.OpBitNot
	case p.atKeyword("not"):
		op = ast.OpNot
	case p.atKeyword("all"):
		p.advance()
		operand := p.parseUnary()
		e := &ast.OperatorExpr{Operator: ast.OpAll, Operands: []ast.Node{operand}}
		e.NodeSpan = p.spanFrom(start)
		return e
	default:
		return p.parsePrimary()
	}
	if op == ast.OpPos || op == ast.OpNeg {
		p.markRole(p.peek(), RolePrefixOperator)
	}
	p.advance() // prefix operator
	// Reserve the slot before the operand so nested `~~x` records in source order.
	slot := -1
	if op == ast.OpBitNot {
		slot = len(p.undefinedOps)
		p.undefinedOps = append(p.undefinedOps, nil)
	}
	operand := p.parseUnary()
	e := &ast.OperatorExpr{Operator: op, Operands: []ast.Node{operand}}
	e.NodeSpan = p.spanFrom(start)
	if slot >= 0 {
		p.undefinedOps[slot] = e
	}
	return e
}

// expect2Keyword records a diagnostic if the given keyword is not present,
// consuming it when it is.
func (p *Parser) expect2Keyword(kw string) bool {
	if p.acceptKeyword(kw) {
		return true
	}
	p.error(p.peek().Span, "expected '"+kw+"'")
	return false
}

// parsePrimary parses a base expression and then any chain of postfix
// operators (feature chain, index, invocation, collect, select).
func (p *Parser) parsePrimary() ast.Node {
	start := p.peek().Span.Offset
	expr := p.parseBase()
	return p.parsePostfixes(start, expr)
}

// metadataAccessRef is the element reference `ref.metadata` reads the metadata
// of; nothing but a name is one (KerMLExpressions MetadataAccessExpression).
func metadataAccessRef(expr ast.Node) *ast.QualifiedName {
	switch e := expr.(type) {
	case *ast.FeatureReference:
		return e.Name
	case *ast.QualifiedName:
		return e
	default:
		return nil
	}
}

// atExprStart reports whether the current token can start an expression.
func (p *Parser) atExprStart() bool {
	t := p.peek()
	return p.atName() ||
		p.atGlobalName() ||
		t.Kind == lexer.Decimal ||
		t.Kind == lexer.Real ||
		t.Kind == lexer.String ||
		t.Kind == lexer.Star || // infinity
		t.Kind == lexer.LParen ||
		t.Kind == lexer.LBrace ||
		(t.Kind == lexer.Keyword && exprStartKeywords[t.KeywordID])
}

// atPrefixOperator reports whether the current token is a prefix operator that
// parseUnary reads (`-x`, `not x`).
func (p *Parser) atPrefixOperator() bool {
	t := p.peek()
	return t.Kind == lexer.Plus || t.Kind == lexer.Minus || t.Kind == lexer.Tilde ||
		p.atKeyword("not")
}

// atUnaryExprStart reports whether the current token can start an expression,
// a prefix operator included. The bare `atExprStart` is the narrower set an
// argument written without parentheses admits.
func (p *Parser) atUnaryExprStart() bool {
	return p.atExprStart() || p.atPrefixOperator()
}

// atDeclarationAfterDot reports whether the keyword after a `.` begins the next
// declaration rather than naming a member: a name or `def` follows it, which
// nothing after a feature chain is. The chain is then one still being written.
func (p *Parser) atDeclarationAfterDot() bool {
	if !p.at(lexer.Keyword) {
		return false
	}
	switch next := p.peekN(1); next.Kind {
	case lexer.Identifier, lexer.UnrestrictedName:
		return true
	case lexer.Keyword:
		return next.KeywordID == "def"
	}
	return false
}

// parsePostfixes applies zero or more postfix operators to expr.
func (p *Parser) parsePostfixes(start int, expr ast.Node) ast.Node {
	for {
		switch {
		case p.at(lexer.Dot):
			// `.member` (chain) or `.{ body }` (collect).
			p.advance() // .
			if p.at(lexer.LBrace) {
				body := p.parseBodyExpr(p.peek().Span.Offset)
				c := &ast.CollectExpr{Operand: expr, Body: body}
				c.NodeSpan = p.spanFrom(start)
				expr = c
				continue
			}
			// `ref.metadata` is a MetadataAccessExpression over an element
			// reference, not a chain through a feature named `metadata`.
			if p.atKeyword("metadata") {
				if ref := metadataAccessRef(expr); ref != nil {
					p.advance() // metadata
					m := &ast.MetadataAccessExpr{Ref: ref}
					m.NodeSpan = p.spanFrom(start)
					expr = m
					continue
				}
			}
			// Use relaxed parsing to allow keywords as feature names (e.g., oSP.exit, state.entry)
			var member *ast.QualifiedName
			if p.atDeclarationAfterDot() {
				p.error(p.peek().Span, "expected a name after '.'")
			} else {
				member = p.parseQualifiedNameRelaxed()
			}
			fc := &ast.FeatureChainExpr{Operand: expr, Member: member}
			fc.NodeSpan = p.spanFrom(start)
			expr = fc
			// `f.s(1)`: the instantiated type of an invocation may be a feature
			// chain (KerMLExpressions InstantiatedTypeMember → OwnedFeatureChain).
			if p.at(lexer.LParen) {
				expr = p.parseInvocationTail(start, fc, nil)
			}

		case p.at(lexer.DotQuestion):
			// `.?{ body }` (select). The body is a body expression whatever it
			// declares, so `.?{in x; x > 0}` and a bare `.?{...}` parse alike and
			// the parameters of either are the parameters of one node kind.
			p.advance() // .?
			if !p.at(lexer.LBrace) {
				p.error(p.peek().Span, "expected '{' after '.?'")
				return expr
			}
			body := p.parseBodyExpr(p.peek().Span.Offset)
			s := &ast.SelectExpr{Operand: expr, Body: body}
			s.NodeSpan = p.spanFrom(start)
			expr = s

		case p.at(lexer.Hash):
			// `#( index )` sequence index. The index is a SequenceExpression,
			// so a multi-dimensional index `arr#(1,3)` is one operand.
			p.advance() // #
			p.expect(lexer.LParen, "expected '(' after '#'")
			idx := p.parseSequenceExpr(lexer.RParen)
			p.expect(lexer.RParen, msgExpectedCloseParen)
			ix := &ast.IndexExpr{Operand: expr, Index: idx}
			ix.NodeSpan = p.spanFrom(start)
			expr = ix

		case p.at(lexer.LBracket):
			// `[ index ]` operator index.
			p.markRole(p.peek(), RoleIndexOpen)
			p.advance() // [
			idx := p.parseSequenceExpr(lexer.RBracket)
			p.expect(lexer.RBracket, "expected ']'")
			ix := &ast.IndexExpr{Operand: expr, Index: idx, Bracket: true}
			ix.NodeSpan = p.spanFrom(start)
			expr = ix

		case p.at(lexer.Arrow):
			// `-> Type ( args )` invocation with receiver.
			p.advance() // ->
			typ := p.parseQualifiedName()
			inv := &ast.InvocationExpr{Operand: expr, Type: typ}
			if p.at(lexer.LParen) {
				inv.Args, inv.NamedArgs = p.parseArgList()
			} else if p.at(lexer.LBrace) {
				// Function reference given as a body: store as a single arg.
				inv.Args = []ast.Node{p.parseBodyExpr(p.peek().Span.Offset)}
				inv.BareArgument = true
			} else if p.atExprStart() {
				// Single arg without parens (e.g., `reduce '*'`)
				// Parse only base expression, not full precedence expression
				inv.Args = []ast.Node{p.parseBase()}
				inv.BareArgument = true
			}
			inv.NodeSpan = p.spanFrom(start)
			expr = inv

		default:
			return expr
		}
	}
}

// parseBase parses a leaf/base expression.
func (p *Parser) parseBase() ast.Node {
	start := p.peek().Span.Offset
	trivia := p.takeTrivia()

	// A parenthesized expression is its operand's own node, which already carries
	// the trivia written after the `(`: that before the `(` goes ahead of it.
	setBase := func(n ast.Node) ast.Node {
		if nb, ok := n.(interface{ SetLeadingTrivia([]ast.Trivia) }); ok {
			nb.SetLeadingTrivia(append(trivia, n.LeadingTrivia()...))
		}
		return n
	}

	switch {
	case p.atKeyword("null"):
		p.advance()
		n := &ast.NullExpr{}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.atKeyword("true"), p.atKeyword("false"):
		tok := p.advance()
		n := &ast.LiteralBool{Value: tok.KeywordID == "true"}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.atKeyword("new"):
		return setBase(p.parseConstructor(start))

	case p.at(lexer.Decimal):
		tok := p.advance()
		n := &ast.LiteralInteger{Value: p.src.Text(tok.Span)}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.at(lexer.Real):
		tok := p.advance()
		n := &ast.LiteralReal{Value: p.src.Text(tok.Span)}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.at(lexer.String):
		tok := p.advance()
		n := &ast.LiteralString{Value: p.src.Text(tok.Span)}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.at(lexer.Star):
		// Infinity literal in expression position.
		p.advance()
		n := &ast.LiteralInfinity{}
		n.NodeSpan = p.spanFrom(start)
		return setBase(n)

	case p.at(lexer.LParen):
		return setBase(p.parseParenOrSequence(start))

	case p.at(lexer.LBrace):
		return setBase(p.parseBodyExpr(start))

	case p.at(lexer.At), p.at(lexer.AtAt):
		// A classification expression whose operand is left implicit:
		// `@MetadataType` and `@@Metaclass` (KerML.xtext ClassificationExpression
		// and MetaclassificationExpression both make the tested operand
		// optional). The omitted operand is the element the expression is
		// evaluated for — `self` — which an element filter supplies as the
		// candidate element, so Operands stays empty rather than holding a
		// synthesized reference to a name that is not in scope.
		op := ast.OpAt
		if p.at(lexer.AtAt) {
			op = ast.OpMetaAt
		}
		p.advance() // consume '@' or '@@'
		e := &ast.OperatorExpr{Operator: op, TypeRef: p.parseQualifiedName()}
		e.NodeSpan = p.spanFrom(start)
		return setBase(e)

	case p.atName(), p.atGlobalName(), p.at(lexer.Keyword):
		// Parse qualified name (`$::`-rooted included) or keyword-as-name
		var qn *ast.QualifiedName
		if p.at(lexer.Keyword) {
			// Keywords can be used as feature references (e.g., `excluding(do)`)
			tok := p.advance()
			seg := ast.NameSegment{Text: tok.KeywordID, Span: tok.Span}
			qn = &ast.QualifiedName{Parts: []ast.NameSegment{seg}}
			qn.NodeSpan = tok.Span
		} else {
			qn = p.parseQualifiedName()
		}
		// A bare `Type(args)` invocation with no receiver is recognized here.
		if p.at(lexer.LParen) {
			return setBase(p.parseInvocationTail(start, nil, qn))
		}
		// A '{' after a name is the body of the declaration the name is a value in, never a body the
		// name is invoked with: that is written `f({ … })`, or after a receiver, `xs->forAll { … }`.
		fr := &ast.FeatureReference{Name: qn}
		fr.NodeSpan = p.spanFrom(start)
		return setBase(fr)

	default:
		p.error(p.peek().Span, "expected an expression")
		en := &ast.ErrorNode{Message: "expected an expression"}
		if !p.atEOF() && !p.at(lexer.RParen) && !p.at(lexer.RBrace) && !p.at(lexer.Semicolon) {
			p.advance() // ensure progress
		}
		en.NodeSpan = p.spanFrom(start)
		return setBase(en)
	}
}

// parseParenOrSequence parses `( )` (the null expression), `( expr )`, or
// `( expr, expr, ... )`.
func (p *Parser) parseParenOrSequence(start int) ast.Node {
	p.advance() // (

	// Check for cast expression: (as Type) or (as Type[mult])
	if p.atKeyword("as") {
		p.advance() // consume 'as'
		targetType := p.parseQualifiedName()
		var mult *ast.Multiplicity
		if p.at(lexer.LBracket) {
			mult = p.parseMultiplicity()
		}
		p.expect(lexer.RParen, "expected ')' after cast type")
		cast := &ast.CastExpr{
			TargetType:   targetType,
			Multiplicity: mult,
		}
		cast.NodeSpan = p.spanFrom(start)
		return cast
	}

	// Regular parenthesized expression or sequence
	var elems []ast.Node
	if !p.at(lexer.RParen) {
		elems = p.parseSequenceElements(lexer.RParen)
	}
	p.expect(lexer.RParen, msgExpectedCloseParen)
	switch len(elems) {
	case 0:
		null := &ast.NullExpr{}
		null.NodeSpan = p.spanFrom(start)
		return null
	case 1:
		return elems[0]
	}
	seq := &ast.SequenceExpr{Elements: elems}
	seq.NodeSpan = p.spanFrom(start)
	return seq
}

// parseSequenceExpr parses a KerMLExpressions SequenceExpression closed by
// close: one expression, or a comma-separated sequence of them (`1, 3`), as
// one node.
func (p *Parser) parseSequenceExpr(close lexer.Kind) ast.Node {
	start := p.peek().Span.Offset
	elems := p.parseSequenceElements(close)
	if len(elems) == 1 {
		return elems[0]
	}
	seq := &ast.SequenceExpr{Elements: elems}
	seq.NodeSpan = p.spanFrom(start)
	return seq
}

// parseSequenceElements parses the operands of a SequenceExpression up to
// close. KerMLExpressions.xtext admits a trailing comma (`OwnedExpression ','`
// is one of its alternatives), so `a,` and `a, b,` end at close with the comma
// adding no operand: `(a,)` is `a`, as `(a)` is.
func (p *Parser) parseSequenceElements(close lexer.Kind) []ast.Node {
	elems := []ast.Node{p.ParseExpression()}
	for p.at(lexer.Comma) {
		p.advance() // ,
		if p.at(close) {
			break
		}
		elems = append(elems, p.ParseExpression())
	}
	return elems
}

// parseConstructor parses `new QualifiedName ( args )`.
func (p *Parser) parseConstructor(start int) ast.Node {
	p.advance() // new
	qn := p.parseQualifiedName()
	c := &ast.ConstructorExpr{Type: qn}
	if p.at(lexer.LParen) {
		c.Args, c.NamedArgs = p.parseArgList()
	}
	c.NodeSpan = p.spanFrom(start)
	return c
}

// parseArgList parses `( )`, positional `( a, b )`, or named `( n=a, m=b )`.
// Returns positional args and named args (one slice empty).
func (p *Parser) parseArgList() ([]ast.Node, []ast.NamedArg) {
	p.expect(lexer.LParen, "expected '('")
	var pos []ast.Node
	var named []ast.NamedArg
	if p.at(lexer.RParen) {
		p.advance()
		return pos, named
	}
	// Named if the first token is a name immediately followed by '='.
	if p.namedArgAhead() {
		for {
			name := p.parseQualifiedName()
			p.expect(lexer.Eq, "expected '=' in named argument")
			val := p.ParseExpression()
			named = append(named, ast.NamedArg{Name: name, Value: val})
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
		}
	} else {
		for {
			pos = append(pos, p.ParseExpression())
			if !p.at(lexer.Comma) {
				break
			}
			p.advance()
		}
	}
	p.expect(lexer.RParen, msgExpectedCloseParen)
	return pos, named
}

// namedArgAhead reports whether the arg list is `name = ...` (named form).
func (p *Parser) namedArgAhead() bool {
	if !p.atName() {
		return false
	}
	// Skip a qualified name, then check for '='.
	i := 1
	for p.peekN(i).Kind == lexer.ColonColon {
		i++
		if k := p.peekN(i).Kind; k != lexer.Identifier && k != lexer.UnrestrictedName {
			return false
		}
		i++
	}
	return p.peekN(i).Kind == lexer.Eq
}

// parseInvocationTail parses `( args )` after a receiver/type has been read.
func (p *Parser) parseInvocationTail(start int, recv ast.Node, typ *ast.QualifiedName) ast.Node {
	args, named := p.parseArgList()
	inv := &ast.InvocationExpr{Operand: recv, Type: typ, Args: args, NamedArgs: named}
	inv.NodeSpan = p.spanFrom(start)
	return inv
}

// atBodyExprMember reports whether a declaration follows in a body expression,
// rather than its result expression: a visibility or a kind keyword introduces
// one (`private attribute lbcf = …;`), neither of which starts an expression.
func (p *Parser) atBodyExprMember() bool {
	if !p.at(lexer.Keyword) {
		return p.atKindlessBodyExprMember(true)
	}
	switch p.peek().KeywordID {
	case "public", "private", "protected", "ref", "out", "inout":
		// No expression starts with a visibility, `ref` or an output direction.
		return true
	case "in":
		return p.atKindedInBodyExprMember()
	}
	if !p.isKindKeyword(p.peek()) {
		return false
	}
	// A kind keyword is the kind only when the name of a declaration follows;
	// otherwise the result expression reads it as a name (`objective(a)`).
	switch p.peekN(1).Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Lt:
		return true
	}
	return false
}

// atKindedInBodyExprMember reports an input written with its kind (`in attribute a = y;`,
// `in ref part p;`): a usage of that kind, where `in a;` alone is the body's parameter.
func (p *Parser) atKindedInBodyExprMember() bool {
	if !p.atKeyword("in") {
		return false
	}
	next := 1
	if t := p.peekN(next); t.Kind == lexer.Keyword && t.KeywordID == "ref" {
		next++
	}
	kind := p.peekN(next)
	if !p.isKindKeyword(kind) {
		return false
	}
	if p.reservedWord(kind.KeywordID) {
		return true
	}
	// A word the file's language does not reserve is the kind only before the name it declares.
	switch p.peekN(next + 1).Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.Lt:
		return true
	}
	return false
}

// atKindlessBodyExprMember reports a feature declared with no kind keyword (`{ a { … } a }`,
// `{ a = 1; a }`): a plain name followed by what no result expression continues with.
func (p *Parser) atKindlessBodyExprMember(typedAlone bool) bool {
	if !p.at(lexer.Identifier) && !p.at(lexer.UnrestrictedName) {
		return false
	}
	next := 1
	if p.peekN(next).Kind == lexer.LBracket {
		// A multiplicity may come first (`a [1] { … }`); `x [mm]` with no declaration part is a result.
		for next++; p.peekN(next).Kind != lexer.RBracket; next++ {
			if k := p.peekN(next).Kind; k == lexer.EOF || k == lexer.LBrace || k == lexer.RBrace || k == lexer.Semicolon {
				return false
			}
		}
		next++
	}
	switch p.peekN(next).Kind {
	case lexer.LBrace, lexer.Semicolon, lexer.Eq, lexer.ColonEq, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt:
		return true
	case lexer.Keyword:
		switch p.peekN(next).KeywordID {
		case "subsets", "redefines", "references", "specializes", "default", "ordered", "nonunique":
			return true
		case "defined", "typed":
			// `a defined by T;` (KerML `typed by`) is the typing `a : T;` spelled out, and no shorthand parameter.
			by := p.peekN(next + 1)
			return by.Kind == lexer.Keyword && by.KeywordID == "by"
		}
	case lexer.Colon:
		// `a : T;` opening the body is the shorthand parameter (typedAlone false), elsewhere a feature.
		for next++; ; next++ {
			switch t := p.peekN(next); t.Kind {
			case lexer.LBrace, lexer.Eq, lexer.ColonEq, lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.Comma:
				return true
			case lexer.Keyword:
				switch t.KeywordID {
				case "subsets", "redefines", "references", "default", "ordered", "nonunique":
					return true
				}
			case lexer.Semicolon:
				return typedAlone
			case lexer.RBrace, lexer.EOF:
				return false
			}
		}
	}
	return false
}

// parseBodyExpr parses `{ [doc] (in param ;)* (member)* resultExpr }`.
func (p *Parser) parseBodyExpr(start int) ast.Node {
	p.advance() // {
	defer p.pushBodyContext(bodyOther)()
	b := &ast.BodyExpr{}

	// A body may open with documentation, a member of the body like its features.
	b.Members = append(b.Members, p.memberStart()...)
	if p.atKeyword("doc") {
		b.Members = append(b.Members, p.parseDocumentation(p.peek().Span.Offset))
	}

	// Check for shorthand param syntax: {name : Type; expr} without "in" keyword
	// Common in collection operators like ->exists{p : Point; condition}
	hasShorthandParam := false
	if p.atName() && p.peekN(1).Kind == lexer.Colon && !p.atKindlessBodyExprMember(false) {
		hasShorthandParam = true
	}

	if hasShorthandParam {
		// Parse single param without "in" keyword
		b.Members = append(b.Members, p.memberStart()...)
		var paramType *ast.QualifiedName
		var paramMult *ast.Multiplicity

		if seg, ok := p.parseNameSegment(); ok {
			if p.at(lexer.Colon) {
				p.advance() // :
				paramType = p.parseQualifiedName()
				// Parse optional multiplicity after type
				if p.at(lexer.LBracket) {
					paramMult = p.parseMultiplicity()
				}
			}
			b.Params = append(b.Params, ast.BodyParam{
				Name:         seg.Text,
				Type:         paramType,
				Multiplicity: paramMult,
				Span:         seg.Span,
			})
		}
		p.expectSemicolon("body parameter")
	}

	for p.atKeyword("in") || p.atBodyExprMember() {
		// A body expression is a calculation body, so it may declare features of
		// its own between its parameters and its result.
		b.Members = append(b.Members, p.memberStart()...)
		if !p.atKeyword("in") || p.atKindedInBodyExprMember() {
			before := p.peek().Span.Offset
			member := p.parseBodyMember()
			b.Members = append(b.Members, p.takeRecovered()...)
			b.Members = append(b.Members, member)
			// Force progress: a member that consumed nothing would spin the loop.
			if p.peek().Span.Offset == before && !p.at(lexer.RBrace) && !p.atEOF() {
				p.advance()
			}
			continue
		}
		p.advance() // in
		var paramType *ast.QualifiedName
		var paramMult *ast.Multiplicity
		var paramValue ast.Node
		var isRef, paramHasBody bool

		// Check for 'ref' modifier after 'in'
		if p.atKeyword("ref") {
			p.advance()
			isRef = true
		}

		seg, ok := p.parseNameSegment()
		if !ok {
			// `in` declares a parameter, and a parameter is named: a body whose
			// parameter has no name declares nothing its result could read, so
			// the notation is reported rather than parsed as a body of none.
			p.error(p.peek().Span, "expected a name after 'in' in a body parameter")
		}
		if ok {
			var paramMembers []ast.Node
			var paramRels []*ast.Relationship
			if p.at(lexer.Colon) {
				p.advance() // :
				// A conjugated type (`in p : ~P`) is a relationship; Type names a plain first one.
				if p.at(lexer.Tilde) {
					paramRels = p.parseTypingRelationships()
				} else {
					paramType = p.parseQualifiedName()
					// Parse optional multiplicity after type
					if p.at(lexer.LBracket) {
						paramMult = p.parseMultiplicity()
					}
					// The typing clause lists its further types (`in p : A, B`) as a head's does.
					if paramType != nil && p.accept2(lexer.Comma) {
						paramRels = p.parseTypingRelationships()
					}
				}
			}
			// A parameter may specialize a feature instead of naming a type
			// (`in p :> ISQ::mass`), which is how a filter names the feature its
			// elements redefine.
			var seen relClauseState
			paramRels = append(paramRels, p.parseRelationshipsInto(declFeature, &seen)...)
			// FeatureSpecialization* MultiplicityPart? FeatureSpecialization* (KerML.xtext:574).
			if paramMult == nil && p.at(lexer.LBracket) {
				paramMult = p.parseMultiplicity()
				paramRels = append(paramRels, p.parseRelationshipsInto(declFeature, &seen)...)
			}
			if _, ok := p.accept(lexer.Eq); ok {
				paramValue = p.ParseExpression()
			}
			// Parse optional body members: in ref a { doc ... }
			paramHasBody = p.at(lexer.LBrace)
			if paramHasBody {
				p.advance() // {
				leave := p.pushBodyContext(bodyOther)
				for !p.at(lexer.RBrace) && !p.atEOF() {
					paramMembers = append(paramMembers, p.memberStart()...)
					pm := p.parseBodyMember()
					paramMembers = append(p.markAttached(pm, paramMembers), p.takeRecovered()...)
					paramMembers = append(paramMembers, pm)
				}
				leave()
				paramMembers = append(paramMembers, p.closeComments()...)
				p.expect(lexer.RBrace, "expected '}'")
			}
			b.Params = append(b.Params, ast.BodyParam{
				Name:          seg.Text,
				Type:          paramType,
				Multiplicity:  paramMult,
				Value:         paramValue,
				IsReference:   isRef,
				Members:       paramMembers,
				HasBody:       paramHasBody,
				Relationships: paramRels,
				Span:          seg.Span,
			})
		}
		// A parameter's body ends it, an empty one too: a ';' after it is a stray token, as the pilot has it.
		switch {
		case !paramHasBody:
			p.expectSemicolon("body parameter")
		case p.at(lexer.Semicolon) && p.peekN(1).Kind != lexer.RBrace:
			p.error(p.peek().Span, "unexpected ';' after a body parameter's body; to invoke a name with a body, write it as an argument, `f({ … })`")
			p.advance()
		}
	}
	// One ';' before the body's '}' states nothing, as the pilot reads it (`{ attribute a { … }; }`).
	if p.at(lexer.Semicolon) && p.peekN(1).Kind == lexer.RBrace {
		p.advance()
	}
	if !p.at(lexer.RBrace) {
		b.Members = append(b.Members, p.memberStart()...)
		b.Result = p.ParseExpression()
		p.resultEnd()
	}
	b.Members = append(b.Members, p.closeComments()...)
	p.expect(lexer.RBrace, "expected '}'")
	b.NodeSpan = p.spanFrom(start)
	return b
}
