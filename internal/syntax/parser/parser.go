package parser

import (
	"cmp"
	"fmt"
	"slices"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Parser is a hand-written recursive-descent parser over a lexer token
// stream. It buffers non-trivia tokens for lookahead and collects
// diagnostics; it always produces a tree (ErrorNodes for bad input).
type Parser struct {
	src *source.SourceFile
	lx  *Scanner
	// buf is a window of the non-trivia token stream: buf[i] is stream token
	// base+i, and pos is the cursor's stream index.
	buf  []lexer.Token
	base int
	pos  int
	// checkpoints counts the outstanding checkpoints; they pin the window.
	checkpoints int
	// referenceMember is the keyword of the reference member (`perform`, `exhibit`)
	// reading its specialization part, which no `terminate` closes.
	referenceMember string
	// indexedEnds admits `#( index )` after a connector end while the ends of a
	// connector, binding or flow parse: an OpenSysML extension selecting one
	// element of a collection-valued feature (see parseEndIndex).
	indexedEnds bool
	// acceptEndsDecl is set while an accept node's declaration parses: `accept`
	// ends it, so no name in it (a clause target, a chain step) is that keyword.
	acceptEndsDecl bool
	triv           []ast.Trivia // trivia pending attachment to the next node
	// roles, while recordRoles is set, holds the reading the grammar gave each
	// token whose kind does not settle it, in source order (see TokenRoles).
	roles       []RoledToken
	recordRoles bool
	// trivLog logs every trivia appended to triv while a checkpoint is open,
	// so restore can replay what the abandoned attempt consumed.
	trivLog []ast.Trivia
	// Diagnostics are syntax errors: input the parser could not read as
	// well-formed SysML.
	Diagnostics []Diagnostic
	// Warnings are findings on input that parsed into the tree the author
	// intended but is not well-formed SysML, such as a reserved keyword written
	// as a declaration name.
	Warnings []Diagnostic

	// lexerErrors found during lookahead survive backtracking but do not count
	// as grammar failures for the active speculative parses.
	lexerErrors []Diagnostic

	// undefinedOps are the `~` operator expressions the parse built, in source
	// order; ParseFile hands them to the root.
	undefinedOps []*ast.OperatorExpr
	// typedByCount counts the typings spelled `typed by`, for RootNamespace.TypedBy.
	typedByCount int

	// calcBodyDepth counts the calculation bodies being parsed, so a `return`
	// reached in a statement position inside one is read as the result
	// parameter it declares rather than as an unknown action keyword.
	calcBodyDepth int

	pendingComment    source.Span // span of the most recent /* */ regular comment
	hasPendingComment bool
	// bodyEnd is the end of the latest /* */ comment consumed as a comment body,
	// which a node's span covers though the comment is not a non-trivia token.
	bodyEnd int

	// comments are the regular comments lexed, each with the token following it,
	// so the ones written where no member may start can be reported.
	comments []pendingComment
	// commentNext indexes the first of comments not yet judged by a member
	// position: the ones before it were read as Comment members or left as trivia.
	commentNext int
	// recovered are the Comment members a recovery admitted ahead of the member
	// being parsed, for the body to take before that member.
	recovered []ast.Node
	// memberStarts are the offsets at which a member was parsed to begin; a
	// comment before one of them is a Comment element the grammar admits.
	memberStarts []int
	// commentBodies are the offsets of the comments consumed as a comment body
	// (`comment /* */`, `doc /* */`, `rep … /* */`).
	commentBodies []int
	// attachedStarts are the offsets where a member continuing the one before
	// it began — a one-name `then`/`else`/`if … then` edge or a transition
	// stating no `first` source — which opens no member position of its own.
	attachedStarts []int
	// resultEnds are the offsets just past a body's trailing result
	// expression — the `}` (or EOF) closing that body — where the grammar
	// leaves no place for a comment (SysML.xtext ResultExpressionMember).
	resultEnds []int

	// constraintCalcDepth counts the calculation bodies that are constraint
	// bodies, whose bare expressions are the conditions the constraint states.
	constraintCalcDepth int

	// inEnumBody is set while an enumeration body's direct members are parsed,
	// where a bare name is an enumerated value rather than a default reference usage.
	inEnumBody bool

	// effectDepth counts the transition effects being parsed, whose statement is
	// closed by the transition's next clause rather than by ';'.
	effectDepth int

	// effectStmtStart is the source offset of the statement written as the
	// innermost transition effect, which the transition's own ';' terminates
	// (SysML.xtext EffectBehaviorUsage carries no ';'). It is only meaningful
	// while effectDepth > 0, and distinguishes that statement from the ones
	// nested inside its body, which end with their own ';'.
	effectStmtStart int

	// depth counts the nested productions being parsed, which maxNestingDepth
	// bounds; halted is set once that bound has ended the parse.
	depth  int
	halted bool
	// nestingDiag indexes the nesting diagnostic in Diagnostics while halted.
	nestingDiag int

	// bodyCtx is the stack of enclosing body notations; only the innermost
	// matters (see bodyContext).
	bodyCtx []bodyContext
}

// bodyContext is the notation of the body being parsed, for members whose grammar
// depends on it: interface default ends (SysML v2 8.2.2.14) and the members only
// one body kind offers (see bodyAdmitsMember).
type bodyContext int

const (
	bodyOther bodyContext = iota
	bodyInterface
	bodyAction
	bodyState
	bodyCalc
	bodyCase
	// bodyRequirement is a RequirementBody: requirement, concern and viewpoint
	// bodies, and those of the usages written with them (satisfy, frame, objective).
	bodyRequirement
	// bodyViewDef is a ViewDefinitionBodyItem body, bodyView a ViewBodyItem one:
	// only the view usage admits `expose`.
	bodyViewDef
	bodyView
	// bodyPackage is a PackageBodyElement body: a package's or the file root's.
	bodyPackage
	// bodySuccession is the UsageBody an action target succession ends in
	// (SysML.xtext:1698): it takes the action members of the body around it —
	// accept nodes included — but no initial node or target succession of its own.
	bodySuccession
)

// carriesActions reports whether the body admits ActionBodyItem (action, calc,
// case), whose `first` opens an InitialNodeMember rather than a SuccessionAsUsage.
func (c bodyContext) carriesActions() bool {
	switch c {
	case bodyAction, bodyCalc, bodyCase:
		return true
	}
	return false
}

// admitsAcceptNode reports whether the body admits an AcceptNode: the
// action-admitting bodies (SysML.xtext ActionBodyItem), a state body and the
// usage body an action target succession carries, whose own members are read
// the way they always have been.
func (c bodyContext) admitsAcceptNode() bool {
	return c.carriesActions() || c == bodyState || c == bodySuccession
}

// pushBodyContext enters a body of the given notation and returns the function
// that leaves it.
func (p *Parser) pushBodyContext(c bodyContext) func() {
	depth := len(p.bodyCtx)
	p.bodyCtx = append(p.bodyCtx, c)
	return func() { p.bodyCtx = p.bodyCtx[:depth] }
}

// bodyContext returns the notation of the innermost body being parsed; the
// file root reads as a package body (SysML.xtext PackageBodyElement).
func (p *Parser) bodyContext() bodyContext {
	if len(p.bodyCtx) == 0 {
		return bodyPackage
	}
	return p.bodyCtx[len(p.bodyCtx)-1]
}

// pendingComment is a regular comment with the non-trivia token after it, so
// where it sits can be judged once the file is parsed.
type pendingComment struct {
	span source.Span
	next lexer.Token
}

// parseCheckpoint captures parser state for backtracking.
type parseCheckpoint struct {
	pos            int
	diagnosticLen  int
	warningLen     int
	undefinedOpLen int
	typedByCount   int
	memberStartLen int
	commentNext    int
	recoveredLen   int
	commentBodyLen int
	attachedLen    int
	resultEndLen   int
	roleLen        int
	// triv is a copy of the pending trivia at the checkpoint; trivLogLen is
	// how much of trivLog was already lexed then.
	triv        []ast.Trivia
	trivLogLen  int
	pendingSpan source.Span
	hadPending  bool
	bodyEnd     int
}

// tokenWindow is how many consumed tokens the buffer keeps before compacting.
const tokenWindow = 64

// New creates a Parser for the given source file.
func New(sf *source.SourceFile) *Parser {
	// Models measure ~5 source bytes per non-trivia token; the window caps it.
	return &Parser{src: sf, lx: NewScanner(sf), buf: make([]lexer.Token, 0, min(sf.Len()/5+1, 2*tokenWindow))}
}

// fill buffers the token n positions ahead, skipping trivia and lexer errors
// while recording notes, comments, and diagnostics. The final EOF is sticky.
func (p *Parser) fill(n int) {
	p.compact()
	for len(p.buf) <= p.pos-p.base+n && !p.halted {
		tok := p.lx.Next()
		var comments []source.Span
		for tok.IsTrivia() || tok.Kind == lexer.RegularComment || tok.Kind == lexer.Error {
			if tok.Kind == lexer.Error {
				p.reportLexerError(tok.Span)
				tok = p.lx.Next()
				continue
			}
			if tr, ok := triviaOf(tok); ok {
				p.triv = append(p.triv, tr)
				if p.checkpoints > 0 {
					p.trivLog = append(p.trivLog, tr)
				}
			}
			if tok.Unterminated {
				// Everything after the opener is inside it, so the declarations
				// that follow are not in the tree at all.
				p.error(tok.Span, "unterminated comment: missing */")
			}
			if tok.Kind == lexer.RegularComment {
				p.pendingComment = tok.Span
				p.hasPendingComment = true
				comments = append(comments, tok.Span)
			}
			if tok.Kind == lexer.EOF {
				break
			}
			tok = p.lx.Next()
		}
		p.buf = append(p.buf, tok)
		for _, sp := range comments {
			p.comments = append(p.comments, pendingComment{
				span: sp, next: p.buf[len(p.buf)-1],
			})
		}
		if tok.Kind == lexer.EOF {
			// keep EOF sticky: stop growing further with real tokens
			return
		}
	}
}

// reportLexerError names the first character of a coalesced error token.
func (p *Parser) reportLexerError(sp source.Span) {
	raw := p.src.Bytes()[sp.Offset:sp.End()]
	r, size := utf8.DecodeRune(raw)
	var msg string
	if r == utf8.RuneError && size == 1 {
		msg = fmt.Sprintf("invalid UTF-8 byte 0x%02X", raw[0])
	} else {
		msg = fmt.Sprintf("unexpected character %U", r)
	}
	d := Diagnostic{Span: sp, Message: msg}
	if p.checkpoints > 0 {
		p.lexerErrors = append(p.lexerErrors, d)
		return
	}
	p.Diagnostics = append(p.Diagnostics, d)
}

// reportUnterminated reports a string or unrestricted name the file never
// closes, once, at the quote that opens it; the token is cut at the end of its
// opening line, so the declarations after that line are still read.
func (p *Parser) reportUnterminated(tok lexer.Token) {
	if tok.Kind == lexer.UnrestrictedName {
		p.error(tok.Span, "unterminated name: missing closing '")
		return
	}
	p.error(tok.Span, `unterminated string literal: missing closing "`)
}

// reportBadEscapes reports each escape a quoted token's terminal does not admit
// (KerMLExpressions.xtext STRING_VALUE, UNRESTRICTED_NAME); it runs on consumption, not buffering.
func (p *Parser) reportBadEscapes(tok lexer.Token) {
	raw := p.src.Text(tok.Span)
	for _, sp := range lexer.InvalidEscapes(tok.Span, raw) {
		p.error(sp, fmt.Sprintf("invalid escape '%s' in %s: only %s are admitted", p.src.Text(sp), quotedTerminal(tok), source.AdmittedEscapes()))
	}
}

// reportNonstandardEscapes warns of each escape a quoted token spells that the
// lexer admits beyond KerML §8.2.2.3 Table 4; it runs on consumption, as reportBadEscapes does.
func (p *Parser) reportNonstandardEscapes(tok lexer.Token) {
	raw := p.src.Text(tok.Span)
	for _, sp := range lexer.NonstandardEscapes(tok.Span, raw) {
		p.warn(sp, fmt.Sprintf("the escape sequence `%s` in %s is an extension with no KerML production: "+
			"§8.2.2.3 Table 4 (Escape Sequences) lists only %s, so another tool may reject it",
			p.src.Text(sp), quotedTerminal(tok), source.StandardEscapes()), codeNonstandardNotation)
	}
}

// quotedTerminal names the terminal a quoted token is, as a message reads it.
func quotedTerminal(tok lexer.Token) string {
	if tok.Kind == lexer.UnrestrictedName {
		return "an unrestricted name"
	}
	return "a string"
}

// compact drops the consumed tokens no checkpoint can rewind to, keeping the
// previous token for lastEnd; dropping at least half at a time amortizes the copy.
func (p *Parser) compact() {
	drop := p.pos - p.base - 1
	if p.checkpoints > 0 || drop < tokenWindow || drop < len(p.buf)/2 {
		return
	}
	p.buf = p.buf[:copy(p.buf, p.buf[drop:])]
	p.base += drop
}

// triviaOf converts a note or comment token into the trivia recorded for it.
// Whitespace is most of a file's trivia and no consumer reads it, so it is not
// recorded.
func triviaOf(tok lexer.Token) (ast.Trivia, bool) {
	var k ast.TriviaKind
	switch tok.Kind {
	case lexer.SLNote:
		k = ast.TriviaLineNote
	case lexer.MLNote:
		k = ast.TriviaBlockNote
	case lexer.RegularComment:
		k = ast.TriviaComment
	default:
		return ast.Trivia{}, false
	}
	return ast.Trivia{Kind: k, Span: tok.Span}, true
}

// peek returns the current non-trivia token without consuming it.
func (p *Parser) peek() lexer.Token { return p.peekN(0) }

// peekN returns the token n positions ahead (0 = current). The buffered fast
// path is kept small enough to inline into the parser's hot accessors.
func (p *Parser) peekN(n int) lexer.Token {
	if i := p.pos - p.base + n; i < len(p.buf) {
		return p.buf[i]
	}
	return p.peekSlow(n)
}

// peekSlow pulls tokens from the lexer until the one n ahead is buffered.
func (p *Parser) peekSlow(n int) lexer.Token {
	p.fill(n)
	if i := p.pos - p.base + n; i < len(p.buf) {
		return p.buf[i]
	}
	return p.buf[len(p.buf)-1] // EOF (sticky)
}

// advance consumes and returns the current token.
func (p *Parser) advance() lexer.Token {
	if p.pos-p.base >= len(p.buf) {
		p.fill(0)
	}
	tok := p.buf[p.pos-p.base]
	if tok.Kind != lexer.EOF {
		p.pos++
		if tok.Unterminated {
			p.reportUnterminated(tok)
		}
		if tok.BadEscape {
			p.reportBadEscapes(tok)
		}
		if tok.NonstandardEscape {
			p.reportNonstandardEscapes(tok)
		}
	}
	return tok
}

// atEOF reports whether the current token is EOF.
func (p *Parser) atEOF() bool { return p.peek().Kind == lexer.EOF }

// Offset returns the source offset of the next unconsumed token, which is where
// a caller parsing a sequence of productions continues from. A node's span is
// not that position: a parenthesized expression's span is its contents.
func (p *Parser) Offset() int { return p.peek().Span.Offset }

// at reports whether the current token has the given kind.
func (p *Parser) at(k lexer.Kind) bool { return p.peek().Kind == k }

// atKeyword reports whether the current token is the given keyword literal.
func (p *Parser) atKeyword(kw string) bool {
	t := p.peek()
	return t.Kind == lexer.Keyword && t.KeywordID == kw
}

// acceptSufficientAll consumes the `all` of a declaration prefix
// (`isSufficient ?= 'all'`, KerML.xtext:325). SysML.xtext declares `all` only
// after `import`, so there the word names the declaration instead.
func (p *Parser) acceptSufficientAll() bool {
	if p.src.Kind() == source.KindSysML {
		return false
	}
	return p.acceptKeyword("all")
}

// peekIsKeyword reports whether the token n ahead of the cursor is the given
// keyword literal.
func (p *Parser) peekIsKeyword(n int, kw string) bool {
	t := p.peekN(n)
	return t.Kind == lexer.Keyword && t.KeywordID == kw
}

// accept consumes the current token if it matches kind, reporting success.
func (p *Parser) accept(k lexer.Kind) (lexer.Token, bool) {
	if p.at(k) {
		return p.advance(), true
	}
	return p.peek(), false
}

// acceptKeyword consumes the current token if it is the given keyword.
func (p *Parser) acceptKeyword(kw string) bool {
	if p.atKeyword(kw) {
		p.advance()
		return true
	}
	return false
}

// valueOperatorAt reports whether the token n ahead introduces a feature value.
func (p *Parser) valueOperatorAt(n int) bool {
	t := p.peekN(n)
	return t.Kind == lexer.Eq || t.Kind == lexer.ColonEq ||
		(t.Kind == lexer.Keyword && t.KeywordID == "default")
}

// valueOperator is a consumed feature value operator: its span from the first
// token through the last, and the `default` and `:=` forms it was written in.
type valueOperator struct {
	span      source.Span
	isDefault bool
	isInitial bool
}

// acceptValueOperator consumes a feature value operator (`=`, `:=`, or
// `default` followed by an optional `=` or `:=`).
func (p *Parser) acceptValueOperator() (valueOperator, bool) {
	if op, ok := p.accept(lexer.Eq); ok {
		return valueOperator{span: op.Span}, true
	}
	if op, ok := p.accept(lexer.ColonEq); ok {
		return valueOperator{span: op.Span, isInitial: true}, true
	}
	if p.atKeyword("default") {
		first := p.advance()
		last := first
		isInitial := false
		if op, ok := p.accept(lexer.Eq); ok {
			last = op
		} else if op, ok := p.accept(lexer.ColonEq); ok {
			last = op
			isInitial = true
		}
		span := source.Span{Offset: first.Span.Offset, Len: last.Span.End() - first.Span.Offset}
		return valueOperator{span: span, isDefault: true, isInitial: isInitial}, true
	}
	return valueOperator{}, false
}

func (p *Parser) parseUsageValue(u *ast.Usage) bool {
	op, ok := p.acceptValueOperator()
	if !ok {
		return false
	}
	u.ValueOperatorSpan = op.span
	u.ValueIsDefault = op.isDefault
	u.ValueIsInitial = op.isInitial
	u.Value = p.ParseExpression()
	return true
}

// expect consumes a token of the given kind or records a diagnostic at the
// current position and returns ok=false (without consuming).
func (p *Parser) expect(k lexer.Kind, msg string) (lexer.Token, bool) {
	if p.at(k) {
		return p.advance(), true
	}
	p.error(p.peek().Span, msg)
	return p.peek(), false
}

// expectSemicolon consumes the `;` ending a construct or reports it missing.
func (p *Parser) expectSemicolon(what string) bool {
	if p.accept2(lexer.Semicolon) {
		return true
	}
	p.missingTerminator("expected ';' after "+what, "missing ';' at end of "+what, p.insertSemicolonFix())
	return false
}

// expectBodyOrEnd consumes the `{` opening a construct's body, after its `;`
// form was not taken; neither carries a fix, since either would repair it.
func (p *Parser) expectBodyOrEnd(what string) bool {
	if p.accept2(lexer.LBrace) {
		return true
	}
	p.missingTerminator("expected '{' or ';' after "+what, "missing ';' at end of "+what)
	return false
}

// missingTerminator reports the terminator a construct lacks: on its last token when
// the next one starts a later line or ends the body, else on that unexpected token.
func (p *Parser) missingTerminator(unexpected, missing string, fixes ...diag.Fix) {
	next := p.peek()
	last, ok := p.lastToken()
	if !ok {
		p.errorWithFixes(next.Span, unexpected, fixes...)
		return
	}
	if last.Unterminated {
		// A literal the file never closes was reported where it opens, and the
		// construct's end is wherever the author meant it to close: nothing to add.
		return
	}
	lines := p.src.Lines()
	switch {
	case next.Kind == lexer.RBrace, next.Kind == lexer.EOF,
		lines.PosAt(next.Span.Offset).Line > lines.PosAt(last.Span.End()).Line:
		p.errorWithFixes(last.Span, missing, fixes...)
	default:
		p.errorWithFixes(next.Span, unexpected, fixes...)
	}
}

// insertSemicolonFix is the edit that writes the missing `;` where the last
// consumed token ends.
func (p *Parser) insertSemicolonFix() diag.Fix {
	return diag.Fix{
		Title:     "Insert ';'",
		Edits:     []diag.Edit{diag.Insert(p.lastEnd(), ";")},
		Preferred: true,
	}
}

// lastToken returns the last consumed non-trivia token while the window holds it.
func (p *Parser) lastToken() (lexer.Token, bool) {
	if i := p.pos - p.base; i > 0 && i <= len(p.buf) {
		return p.buf[i-1], true
	}
	return lexer.Token{}, false
}

// lastEnd returns the end offset of the last consumed non-trivia token, or the
// start of the current one when nothing has been consumed.
func (p *Parser) lastEnd() int {
	if last, ok := p.lastToken(); ok {
		return last.Span.End()
	}
	return p.peek().Span.Offset
}

// MaxNestingDepth bounds how deep members and expressions may nest, so that no
// input can exhaust the stack; real models nest a small fraction of it.
const MaxNestingDepth = 2048

// descend enters one more nested production, or ends the parse and reports
// false when that would pass MaxNestingDepth.
func (p *Parser) descend() bool {
	if p.depth >= MaxNestingDepth {
		p.halt()
		return false
	}
	p.depth++
	return true
}

// ascend leaves the production the matching descend entered.
func (p *Parser) ascend() { p.depth-- }

// halt reports the nesting bound once and ends the token stream at the cursor,
// so every production still open unwinds as at end of file.
func (p *Parser) halt() {
	if p.halted {
		return
	}
	tok := p.peek()
	p.Diagnostics = append(p.Diagnostics, Diagnostic{
		Span:    tok.Span,
		Message: fmt.Sprintf("nesting is deeper than the parser admits (%d levels); the rest of the file is not read", MaxNestingDepth),
		Code:    CodeNestingTooDeep,
	})
	p.nestingDiag = len(p.Diagnostics) - 1
	p.halted = true
	p.buf = append(p.buf[:p.pos-p.base], lexer.Token{Kind: lexer.EOF, Span: source.Span{Offset: tok.Span.Offset}})
}

// nestingErrorNode is the empty node a production past the nesting bound yields.
func (p *Parser) nestingErrorNode() ast.Node {
	return &ast.ErrorNode{
		NodeBase: ast.NodeBase{NodeSpan: source.Span{Offset: p.peek().Span.Offset}},
		Message:  "nesting too deep",
	}
}

// error records a diagnostic that makes the parse ill-formed. A halted parse
// reports nothing further: what follows is the missing closers of the cut.
func (p *Parser) error(sp source.Span, msg string) {
	if p.halted {
		return
	}
	p.Diagnostics = append(p.Diagnostics, Diagnostic{Span: sp, Message: msg})
}

// errorWithCode records an ill-formed-parse diagnostic under a code of its
// own, for a consumer to report it by instead of the general syntax code.
func (p *Parser) errorWithCode(sp source.Span, msg, code string) {
	if p.halted {
		return
	}
	p.Diagnostics = append(p.Diagnostics, Diagnostic{Span: sp, Message: msg, Code: code})
}

// errorWithFixes records an ill-formed-parse diagnostic that unambiguous edits
// resolve.
func (p *Parser) errorWithFixes(sp source.Span, msg string, fixes ...diag.Fix) {
	if p.halted {
		return
	}
	p.Diagnostics = append(p.Diagnostics, Diagnostic{Span: sp, Message: msg, Fixes: fixes})
}

// warn records a diagnostic for input that parses to the tree the author meant
// but is not well-formed SysML, under the code a consumer reports it by. It is
// kept apart from Diagnostics so that callers gating on a clean parse are not
// blocked by it.
func (p *Parser) warn(sp source.Span, msg, code string) {
	p.Warnings = append(p.Warnings, Diagnostic{Span: sp, Message: msg, Code: code})
}

// takeTrivia returns and clears the pending leading trivia.
func (p *Parser) takeTrivia() []ast.Trivia {
	t := p.triv
	p.triv = nil
	return t
}

// takePendingComment returns and clears the most recent regular-comment span.
func (p *Parser) takePendingComment() (source.Span, bool) {
	if !p.hasPendingComment {
		return source.Span{}, false
	}
	sp := p.pendingComment
	// The body is the first comment after the notation's last token: a second
	// one before the next token (`doc /* d */ /* c */`) is a Comment of its own.
	next := p.peek().Span.Offset
	for i := len(p.comments) - 1; i >= 0 && p.comments[i].next.Span.Offset >= next; i-- {
		if p.comments[i].next.Span.Offset == next {
			sp = p.comments[i].span
		}
	}
	p.hasPendingComment = false
	p.commentBodies = append(p.commentBodies, sp.Offset)
	p.bodyEnd = sp.End()
	p.dropPendingTrivia(sp)
	return sp, true
}

// dropPendingTrivia takes the comment consumed as an annotation body out of the
// pending trivia, so the declaration parsed next is not handed it as its own.
func (p *Parser) dropPendingTrivia(sp source.Span) {
	for i := len(p.triv) - 1; i >= 0; i-- {
		if p.triv[i].Span == sp {
			p.triv = slices.Delete(p.triv, i, i+1)
			if len(p.triv) == 0 {
				p.triv = nil
			}
			return
		}
	}
}

// spanFrom builds a span from a start offset to the end of the last consumed
// token or comment body, so a node's span never covers the trivia after it.
func (p *Parser) spanFrom(start int) source.Span {
	end := p.lastEnd()
	if p.bodyEnd > end && p.bodyEnd <= p.peek().Span.Offset {
		end = p.bodyEnd
	}
	if end < start {
		end = start
	}
	return source.Span{Offset: start, Len: end - start}
}

// memberStart opens a member position and returns the Comment members the regular comments
// before it are: a bare `/* */` there is a Comment with neither name nor `about` (KerML.xtext Comment).
func (p *Parser) memberStart() []ast.Node {
	p.memberStarts = append(p.memberStarts, p.peek().Span.Offset)
	return p.commentMembers()
}

// closeComments returns the Comment members before the `}` or EOF closing a body; after a
// trailing result expression the grammar admits none (SysML.xtext CalculationBodyPart).
func (p *Parser) closeComments() []ast.Node {
	if n := len(p.resultEnds); n > 0 && p.resultEnds[n-1] == p.peek().Span.Offset {
		return nil
	}
	return p.commentMembers()
}

// commentMembers wraps each regular comment before the current token that is no notation's
// body as an anonymous Comment member; the scan resumes where the last member position left it.
func (p *Parser) commentMembers() []ast.Node {
	return p.commentMembersBefore(p.peek().Span.Offset, -1)
}

// commentMembersBefore wraps the comments followed by the token at off (or, when from is not
// negative, written anywhere in [from, off)) and skips the rest up to there as trivia or bodies.
func (p *Parser) commentMembersBefore(off, from int) []ast.Node {
	var members []ast.Node
	for ; p.commentNext < len(p.comments); p.commentNext++ {
		c := p.comments[p.commentNext]
		if c.next.Span.Offset > off {
			break
		}
		if (c.next.Span.Offset < off && (from < 0 || c.span.Offset < from)) || p.isCommentBody(c.span.Offset) {
			continue
		}
		comment := &ast.Comment{BodySpan: c.span}
		comment.NodeSpan = c.span
		m := &ast.Membership{Member: comment}
		m.NodeSpan = c.span
		members = append(members, m)
	}
	return members
}

// recoverComments admits the comments between a misplaced prefix run starting at from and the
// keyword it is read as following, as Comment members the body takes ahead of it (takeRecovered).
func (p *Parser) recoverComments(from int, kw lexer.Token) {
	p.memberStarts = append(p.memberStarts, kw.Span.Offset)
	p.recovered = append(p.recovered, p.commentMembersBefore(kw.Span.Offset, from)...)
}

// takeRecovered returns the Comment members a recovery admitted ahead of the
// member just parsed, which the body places before it.
func (p *Parser) takeRecovered() []ast.Node {
	members := p.recovered
	p.recovered = nil
	return members
}

// isCommentBody reports whether the comment at off was consumed as the body of
// a `comment`, `doc` or `rep` notation. Bodies are recorded in source order and
// the one asked about is among the latest, so the scan runs from the end.
func (p *Parser) isCommentBody(off int) bool {
	for i := len(p.commentBodies) - 1; i >= 0 && p.commentBodies[i] >= off; i-- {
		if p.commentBodies[i] == off {
			return true
		}
	}
	return false
}

// resultEnd records the offset just past a body's trailing result expression
// — its closing `}` or the end of the file — where no comment is admitted.
func (p *Parser) resultEnd() {
	p.resultEnds = append(p.resultEnds, p.peek().Span.Offset)
}

// ParseFile parses the whole source as a RootNamespace (brace-less member list).
func (p *Parser) ParseFile() *ast.RootNamespace {
	start := p.peek().Span.Offset
	root := &ast.RootNamespace{}
	for !p.atEOF() {
		root.Members = append(root.Members, p.memberStart()...)
		before := p.pos
		beforeOff := p.peek().Span.Offset
		member := p.parseMember()
		root.Members = p.markAttached(member, root.Members)
		root.Members = append(root.Members, p.takeRecovered()...)
		root.Members = append(root.Members, member)
		// Guarantee progress: if nothing was consumed, skip a token.
		if p.pos == before && p.peek().Span.Offset == beforeOff && !p.atEOF() {
			p.advance()
		}
	}
	root.Members = append(root.Members, p.closeComments()...)
	root.NodeSpan = p.spanFrom(start)
	root.UndefinedOperators = p.undefinedOps
	root.TypedBy = p.typedByCount
	p.reportMisplacedComments()
	return root
}

// markAttached records where a member continuing the one before it began. Such a member opens no
// member position, so the Comments memberStart made of the comments before it go back to trivia.
func (p *Parser) markAttached(m ast.Node, members []ast.Node) []ast.Node {
	if m == nil || !isAttachedMember(memberNode(m)) {
		return members
	}
	p.attachedStarts = append(p.attachedStarts, m.Span().Offset)
	return p.untakeComments(members, m.Span().Offset)
}

// untakeComments drops the Comment members memberStart returned at the position at, once
// it turned out to continue the member before it; they are reported as trivia instead.
func (p *Parser) untakeComments(members []ast.Node, at int) []ast.Node {
	n := len(members)
	for n > 0 && p.isCommentBefore(members[n-1], at) {
		n--
	}
	return members[:n]
}

// isCommentBefore reports whether m is the Comment member memberStart made of a bare
// regular comment whose next significant token is the one at off.
func (p *Parser) isCommentBefore(m ast.Node, off int) bool {
	ms, ok := m.(*ast.Membership)
	if !ok {
		return false
	}
	c, ok := ms.Member.(*ast.Comment)
	if !ok || c.NodeSpan != c.BodySpan {
		return false
	}
	i, found := slices.BinarySearchFunc(p.comments, c.BodySpan.Offset, func(pc pendingComment, want int) int {
		return cmp.Compare(pc.span.Offset, want)
	})
	return found && p.comments[i].next.Span.Offset == off
}

// reportMisplacedComments warns on each regular comment written where the
// grammar admits none. A comment is admitted only: as the body of a comment
// notation (`comment /* */`, `doc /* */`); before a member start that is not
// an attached continuation (a `then`/`else`/`if … then` edge or a source-less
// transition opens no member position of its own); or at the close of a body
// or the file — unless a trailing result expression ends there, after which
// the grammar admits nothing (SysML.xtext CalculationBodyPart).
func (p *Parser) reportMisplacedComments() {
	starts := make(map[int]bool, len(p.memberStarts))
	for _, off := range p.memberStarts {
		starts[off] = true
	}
	attached := make(map[int]bool, len(p.attachedStarts))
	for _, off := range p.attachedStarts {
		attached[off] = true
	}
	resultEnds := make(map[int]bool, len(p.resultEnds))
	for _, off := range p.resultEnds {
		resultEnds[off] = true
	}
	bodies := make(map[int]bool, len(p.commentBodies))
	for _, off := range p.commentBodies {
		bodies[off] = true
	}
	for _, c := range p.comments {
		var admitted bool
		switch {
		case bodies[c.span.Offset]:
			admitted = true
		case c.next.Kind == lexer.RBrace || c.next.Kind == lexer.EOF:
			admitted = !resultEnds[c.next.Span.Offset]
		default:
			admitted = starts[c.next.Span.Offset] && !attached[c.next.Span.Offset]
		}
		if !admitted {
			p.warn(c.span, "a /* */ comment is admitted only where a member may appear (SysML.xtext DefinitionMember/AnnotatingMember); write it before or after this declaration, or as `comment /* … */`", codeNonstandardNotation)
		}
	}
}

// checkpoint captures current parser state for backtracking. The tokens it can
// rewind to stay buffered until release is called, whether or not it is restored.
func (p *Parser) checkpoint() parseCheckpoint {
	p.checkpoints++
	return parseCheckpoint{
		pos:            p.pos,
		diagnosticLen:  len(p.Diagnostics),
		warningLen:     len(p.Warnings),
		undefinedOpLen: len(p.undefinedOps),
		typedByCount:   p.typedByCount,
		memberStartLen: len(p.memberStarts),
		commentNext:    p.commentNext,
		recoveredLen:   len(p.recovered),
		commentBodyLen: len(p.commentBodies),
		attachedLen:    len(p.attachedStarts),
		resultEndLen:   len(p.resultEnds),
		roleLen:        len(p.roles),
		triv:           slices.Clone(p.triv),
		trivLogLen:     len(p.trivLog),
		pendingSpan:    p.pendingComment,
		hadPending:     p.hasPendingComment,
		bodyEnd:        p.bodyEnd,
	}
}

// restore rewinds parser to a previous checkpoint, un-consuming the tokens the
// abandoned attempt read and dropping the findings it reported. Pending trivia
// becomes what was pending at the checkpoint plus what the attempt lexed —
// the lexer yields each trivia once, so it must be replayed, not dropped.
func (p *Parser) restore(cp parseCheckpoint) {
	p.pos = cp.pos
	if p.halted && p.nestingDiag >= cp.diagnosticLen {
		// The abandoned attempt hit the nesting bound; the stream stays cut, so keep its report.
		p.Diagnostics[cp.diagnosticLen] = p.Diagnostics[p.nestingDiag]
		p.nestingDiag = cp.diagnosticLen
		cp.diagnosticLen++
	}
	p.Diagnostics = p.Diagnostics[:cp.diagnosticLen]
	p.Warnings = p.Warnings[:cp.warningLen]
	p.undefinedOps = p.undefinedOps[:cp.undefinedOpLen]
	p.typedByCount = cp.typedByCount
	p.memberStarts = p.memberStarts[:cp.memberStartLen]
	p.commentNext = cp.commentNext
	p.recovered = p.recovered[:cp.recoveredLen]
	p.commentBodies = p.commentBodies[:cp.commentBodyLen]
	p.attachedStarts = p.attachedStarts[:cp.attachedLen]
	p.resultEnds = p.resultEnds[:cp.resultEndLen]
	p.roles = p.roles[:cp.roleLen]
	p.pendingComment = cp.pendingSpan
	p.hasPendingComment = cp.hadPending
	p.bodyEnd = cp.bodyEnd
	p.triv = append(cp.triv, p.trivLog[cp.trivLogLen:]...)
}

// release ends a checkpoint's hold on the token buffer; a try-parse defers it
// right after taking the checkpoint.
func (p *Parser) release() {
	p.checkpoints--
	if p.checkpoints == 0 {
		p.trivLog = p.trivLog[:0]
		p.Diagnostics = append(p.Diagnostics, p.lexerErrors...)
		p.lexerErrors = nil
	}
}
