// Package format re-indents SysML v2 / KerML source text.
//
// The formatter works on the token stream rather than on the AST. Printing an
// AST back to text would drop everything the AST does not model — comments,
// notes, and any construct the parser records as an ErrorNode — so a formatter
// built that way cannot safely be pointed at a user's file. Working on tokens
// keeps every lexeme and only rewrites the whitespace between them.
//
// The rules are deliberately conservative: line breaks the author wrote are
// preserved, so by default the formatter never joins or splits a line. It fixes
// indentation, trailing whitespace, runs of blank lines, and the padding just
// inside brackets and before separators. A line that continues the statement
// above it — the author broke a declaration or expression across lines — is
// indented one level deeper than that statement, so it still reads as a
// continuation rather than as a new statement. Line endings are emitted in the
// document's own dominant style, so a CRLF file stays CRLF throughout.
//
// Options.BreakStatements adds line breaks (one statement per line) for text
// generated without them; even then no line is ever joined.
package format

import (
	"bytes"
	"errors"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Options controls the emitted indentation.
type Options struct {
	// IndentWidth is the number of columns per nesting level (default 4).
	IndentWidth int
	// UseTabs indents with one tab per level instead of spaces.
	UseTabs bool
	// BreakStatements lays each statement of a body out on its own line; a body
	// without statements, an expression body and an end-of-line note stay put.
	BreakStatements bool
	// KeptLines, when set, reports whether the caller takes 0-based source line n
	// from the result; a comment whose first line it leaves as written re-indents
	// against that line rather than against its formatted form.
	KeptLines func(line int) bool
	// LineEnding is the line ending written, "\n", "\r\n" or "\r"; empty keeps
	// the one most of the document's lines end with.
	LineEnding string
	// NoFinalNewline ends the result at its last token instead of with one
	// line ending.
	NoFinalNewline bool
}

// DefaultOptions matches the indentation used by the models in examples/.
var DefaultOptions = Options{IndentWidth: 4}

// ConvertOptions are DefaultOptions with BreakStatements: what a conversion to
// notation and the editor's formatting write, since their input may be
// generated text with no line breaks.
var ConvertOptions = Options{IndentWidth: 4, BreakStatements: true}

// ErrNotIdempotent reports that formatting would have changed the token stream.
// It signals a bug in the formatter, never bad input: callers should present the
// source unchanged rather than a mangled file.
var ErrNotIdempotent = errors.New("format: rewrite would change the token stream")

// Source formats src, which must be the contents of name. It returns the
// formatted bytes, or ErrNotIdempotent (with src unchanged) if the result would
// not lex back to the same tokens.
func Source(name string, src []byte, opts Options) ([]byte, error) {
	return formatFile(name, src, opts, source.New(name, src))
}

// SourceOfKind formats src as Source does, read as a document of the given
// language rather than of the one its name's extension says.
func SourceOfKind(name string, src []byte, kind source.Kind, opts Options) ([]byte, error) {
	return formatFile(name, src, opts, source.NewWithKind(name, src, kind))
}

func formatFile(name string, src []byte, opts Options, file *source.SourceFile) ([]byte, error) {
	if opts.IndentWidth <= 0 {
		opts.IndentWidth = DefaultOptions.IndentWidth
	}
	toks := tokenize(name, src)
	f := &formatter{src: src, opts: opts, nl: source.DominantNewline(src)}
	if opts.LineEnding != "" {
		f.nl = opts.LineEnding
	}
	f.roles, f.broken = tokenRoles(file)
	if opts.KeptLines != nil {
		f.lines = source.NewLineIndex(src)
	}
	out := f.run(toks)
	if !sameTokens(src, toks, out, tokenize(name, out)) {
		return src, ErrNotIdempotent
	}
	return out, nil
}

func tokenize(name string, src []byte) []lexer.Token {
	lx := lexer.New(source.New(name, src))
	var toks []lexer.Token
	for {
		tok := lx.Next()
		if tok.Kind == lexer.EOF {
			return toks
		}
		toks = append(toks, tok)
	}
}

type formatter struct {
	src  []byte
	opts Options

	buf   bytes.Buffer
	depth int
	nl    string            // line ending to emit
	lines *source.LineIndex // src's lines, when opts.KeptLines asks for them

	atLineStart bool // nothing written on the current line yet
	pendingNL   int  // newlines seen since the last emitted token
	pendingWS   bool // same-line whitespace seen since the last emitted token
	prev        lexer.Token
	// What the canonical spacing reads besides the two tokens: the parser's
	// reading of the ambiguous ones, whether the file has syntax errors, whether
	// each open `[` is a unit's, and whether prev is an import's `*` or `**`.
	roles        map[int]parser.TokenRole
	broken       bool
	units        []bool
	prevWildcard bool
	started      bool
	lastCode     lexer.Kind // last non-comment token: what a line break interrupts
	lastKeyword  string     // its KeywordID, when it is a keyword
	openComment  bool       // the last token is a comment the lexer never saw closed

	// inClauseLine: the statement's last line that began with a clause keyword
	// is the clause still being continued.
	inClauseLine bool

	// annotating: the statement being read is a doc, comment or rep element.
	// bodyEnded: the last token, notes aside, is such an element's body.
	annotating, bodyEnded bool

	// Statement layout: the kind of every `{` in order, the ones still open,
	// and the line break the last code token asked for before the next.
	braces []braceKind
	open   []braceKind
	owed   breakKind
	// The statement being read: its first keyword and its code tokens so far,
	// and whether the last `;` closed a bare `entry;` (`entry; then Off;`).
	stmtKeyword string
	stmtLen     int
	afterEntry  bool
}

func (f *formatter) run(toks []lexer.Token) []byte {
	f.atLineStart = true
	if f.opts.BreakStatements {
		f.braces = classifyBraces(toks)
	}
	for i, tok := range toks {
		if tok.Kind == lexer.Whitespace {
			if n := strings.Count(source.LineBreaks(f.text(tok)), "\n"); n > 0 {
				f.pendingNL += n
			} else {
				f.pendingWS = true
			}
			continue
		}
		var next lexer.Token
		if j := nextSignificant(toks, i+1); j < len(toks) {
			next = toks[j]
		}
		f.emit(tok, next)
	}
	out := f.buf.Bytes()
	if f.started && !f.openComment {
		// Exactly one trailing newline, whether or not the last token was a line
		// comment that carried its own. An unterminated comment runs to the end of
		// the file and would swallow it, changing that token's own text.
		out = bytes.TrimRight(out, "\r\n")
		// A line comment is only over at its line ending, so one ending the
		// file keeps it.
		if !f.opts.NoFinalNewline || f.prev.Kind == lexer.SLNote {
			out = append(out, f.nl...)
		}
	}
	return out
}

// emit writes one non-whitespace token, together with the whitespace that
// should precede it; next is the non-whitespace token after it.
func (f *formatter) emit(tok, next lexer.Token) {
	if tok.Kind == lexer.RBrace {
		f.depth--
		if f.depth < 0 {
			f.depth = 0
		}
	}

	if f.opts.BreakStatements && f.pendingNL == 0 && f.started && !f.atLineStart && f.breakBefore(tok) {
		f.pendingNL = 1
	}

	switch {
	case f.pendingNL > 0:
		if f.started {
			// At most one blank line between tokens; the newline a line comment
			// token wrote as part of its own text is a break the white space adds to.
			have := f.trailingNewlines()
			for want := min(have+f.pendingNL, 2); have < want; have++ {
				f.buf.WriteString(f.nl)
			}
		}
		f.atLineStart = true
	case f.started && !f.atLineStart && f.wantSpace(tok, next):
		f.buf.WriteByte(' ')
	}
	f.pendingNL, f.pendingWS = 0, false

	if f.atLineStart {
		f.writeIndent(f.continuationLevel(tok))
	}
	text := f.text(tok)
	if !keepsLineEndings(tok.Kind) {
		text = source.LineBreaks(text)
		if isBlockComment(tok.Kind) {
			text = f.reindentComment(tok, text)
		}
		text = strings.ReplaceAll(text, "\n", f.nl)
	}
	f.buf.WriteString(text)

	if tok.Kind == lexer.LBrace {
		f.depth++
	}
	f.trackSpacing(tok, f.prev)
	f.prev, f.started, f.atLineStart = tok, true, false
	f.openComment = tok.Unterminated
	if f.opts.BreakStatements {
		f.owed = f.trackStatement(tok)
	}
	if !isComment(tok.Kind) {
		// A trailing comment interrupts nothing, so the token before it is
		// still what the next line continues.
		f.lastCode, f.lastKeyword = tok.Kind, tok.KeywordID
	}
	switch tok.Kind {
	case lexer.Semicolon, lexer.LBrace, lexer.RBrace:
		f.inClauseLine = false
	}
	f.trackAnnotation(tok)
	if i := strings.LastIndexAny(text, "\r\n"); i >= 0 {
		// A multi-line string literal is emitted verbatim, a note or block
		// comment re-indented; the tokens after it start from wherever it ended.
		f.atLineStart = strings.TrimSpace(text[i+1:]) == ""
	}
}

// reindentComment puts a comment's `*` lines one column in from its first line's
// indent and shifts the others with it: white space a body drops (KerML 8.2.3.3.2).
func (f *formatter) reindentComment(tok lexer.Token, text string) string {
	lines := strings.Split(text, "\n")
	if len(lines) == 1 {
		return text
	}
	before := f.src[:tok.Span.Offset]
	opener := string(before[bytes.LastIndexAny(before, "\r\n")+1:])
	line := opener
	if f.opts.KeptLines == nil || f.opts.KeptLines(f.lines.PosAt(tok.Span.Offset).Line-1) {
		out := f.buf.Bytes()
		line = string(out[bytes.LastIndexAny(out, "\r\n")+1:])
	}
	shift := f.column(line) - f.column(opener)
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	star := f.column(indent) + strings.IndexByte(text, '*')
	for i, l := range lines[1:] {
		body := strings.TrimLeft(l, source.CommentSpace)
		col := f.column(l[:len(l)-len(body)]) + shift
		switch {
		case body == "":
			lines[i+1] = ""
			continue
		case body[0] == '*':
			col = star
		}
		lines[i+1] = f.padTo(indent, col) + body
	}
	return strings.Join(lines, "\n")
}

// column is the width of s at the start of a line, a tab advancing to the next
// multiple of IndentWidth as the formatter's own tab indentation does.
func (f *formatter) column(s string) int {
	col := 0
	for i, segment := range strings.Split(s, "\t") {
		if i > 0 {
			col += f.opts.IndentWidth - col%f.opts.IndentWidth
		}
		col += source.DisplayWidth(segment)
	}
	return col
}

// padTo pads indent, the indentation of a comment's first line, with spaces to
// col; a line left of that indentation is indented with spaces alone.
func (f *formatter) padTo(indent string, col int) string {
	if w := f.column(indent); col >= w {
		return indent + strings.Repeat(" ", col-w)
	}
	return strings.Repeat(" ", max(col, 0))
}

// trailingNewlines counts the line endings already at the end of the buffer; a
// line comment token includes its terminating newline in its own text.
func (f *formatter) trailingNewlines() int {
	b := f.buf.Bytes()
	n := 0
	for bytes.HasSuffix(b, []byte(f.nl)) {
		b = b[:len(b)-len(f.nl)]
		n++
	}
	return n
}

// keepsLineEndings reports whether a token's line endings are part of its value:
// a string or unrestricted name means exactly the characters between its quotes.
func keepsLineEndings(kind lexer.Kind) bool {
	return kind == lexer.String || kind == lexer.UnrestrictedName
}

// wantSpace reports whether a space goes between the last emitted token and
// tok. The canonical spacing decides it; a space the author wrote stays where
// removing it would run the two tokens together into different ones.
func (f *formatter) wantSpace(tok, next lexer.Token) bool {
	// Two words written as one (`3x`) only lex apart in a file with a syntax
	// error, whose text is not the formatter's to pull apart.
	if !f.pendingWS && isWord(f.prev.Kind) && isWord(tok.Kind) {
		return false
	}
	switch f.spaceBefore(tok, next) {
	case spaceOne:
		return true
	case spaceAsWritten:
		return f.pendingWS
	}
	return f.pendingWS && !f.glues(f.prev, tok)
}

// continues reports whether the line tok begins carries on the line above it,
// which is the case when the break falls inside a phrase: either the token
// before it cannot end one, or tok itself cannot start one. A break the author
// made anywhere else — after a declaration's name, say — is left at the
// statement's own level, so only breaks the formatter can be sure about move.
func (f *formatter) continues(tok lexer.Token) bool {
	switch tok.Kind {
	case lexer.LBrace, lexer.RBrace, lexer.RParen, lexer.RBracket:
		// A delimiter on its own line belongs to the line that opened it rather
		// than one level in from it.
		return false
	}
	switch f.lastCode {
	case lexer.Semicolon, lexer.LBrace, lexer.RBrace:
		// The statement above ended, so this line starts a new one however it
		// begins: `:>> x = 1;` redefines at the body's own level.
		return false
	}
	if f.bodyEnded {
		return false
	}
	return incompleteBefore[f.lastCode] || continuesAfter[tok.Kind] ||
		clauseKeywords[f.lastKeyword] || clauseKeywords[tok.KeywordID]
}

// continuationLevel is how many levels deeper than its statement the line tok
// begins is indented: one for a continuation, two for one inside a clause whose
// keyword began a line above, so the clause's operands sit under its keyword.
func (f *formatter) continuationLevel(tok lexer.Token) int {
	if !f.continues(tok) {
		f.inClauseLine = false
		return 0
	}
	if clauseKeywords[tok.KeywordID] {
		f.inClauseLine = true
		return 1
	}
	if f.inClauseLine {
		return 2
	}
	return 1
}

// trackAnnotation records whether tok ends a doc, comment or rep element with
// its body; a `/* */` where a statement starts is a comment element of its own.
// A `/* */` anywhere else, as inside an expression, ends nothing.
func (f *formatter) trackAnnotation(tok lexer.Token) {
	switch tok.Kind {
	case lexer.SLNote, lexer.MLNote:
	case lexer.RegularComment:
		f.bodyEnded, f.annotating = f.annotating || f.atStatementStart(), false
	case lexer.Semicolon, lexer.LBrace, lexer.RBrace:
		f.bodyEnded, f.annotating = false, false
	default:
		f.bodyEnded = false
		f.annotating = f.annotating || annotationKeywords[tok.KeywordID]
	}
}

// atStatementStart reports whether the token about to be tracked opens a
// statement: the file has just begun, or the last statement or body ended.
func (f *formatter) atStatementStart() bool {
	switch f.lastCode {
	case lexer.Invalid, lexer.Semicolon, lexer.LBrace, lexer.RBrace:
		return true
	}
	return f.bodyEnded
}

// annotationKeywords open an element whose `/* */` body ends it.
var annotationKeywords = map[string]bool{"doc": true, "comment": true, "rep": true, "language": true}

// isBlockComment reports whether k can span lines and is not a literal: a
// `/* */` comment or a `//* */` note.
func isBlockComment(k lexer.Kind) bool {
	return k == lexer.RegularComment || k == lexer.MLNote
}

func isComment(k lexer.Kind) bool {
	switch k {
	case lexer.SLNote, lexer.MLNote, lexer.RegularComment:
		return true
	}
	return false
}

// infix are the tokens that join two operands or two clauses, so a line break
// on either side of one falls inside a phrase.
var infix = []lexer.Kind{
	lexer.Pipe, lexer.Amp, lexer.EqEq, lexer.NotEq, lexer.EqEqEq, lexer.NotEqEq,
	lexer.Lt, lexer.Gt, lexer.Le, lexer.Ge, lexer.DotDot,
	lexer.Plus, lexer.Minus, lexer.Star, lexer.Slash, lexer.Percent,
	lexer.StarStar, lexer.Caret, lexer.Dot, lexer.Arrow, lexer.DotQuestion,
	lexer.Comma, lexer.ColonColon, lexer.Eq, lexer.Colon, lexer.ColonEq,
	lexer.ColonGt, lexer.ColonGtGt, lexer.ColonColonGt, lexer.EqGt,
}

// incompleteBefore are the tokens that cannot end a phrase: an infix operator,
// an unclosed bracket, or a prefix awaiting its operand.
var incompleteBefore = kindSet(infix, []lexer.Kind{
	lexer.LParen, lexer.LBracket, lexer.Question, lexer.QuestionQ,
	lexer.Tilde, lexer.At, lexer.AtAt, lexer.Hash, lexer.Dollar,
})

// continuesAfter are the tokens that cannot start a statement, so a line
// beginning with one continues the line above.
var continuesAfter = kindSet(infix)

// clauseKeywords join two clauses or operands as an infix token does, many of
// them the spelled-out form of one (`subsets` for `:>`, `and` for `&`), so
// a line break on either side of one falls inside a phrase.
var clauseKeywords = map[string]bool{
	"from": true, "to": true, "of": true, "via": true, "about": true,
	"typed": true, "defined": true, "by": true,
	"subsets": true, "redefines": true, "references": true, "crosses": true,
	"specializes": true, "conjugates": true, "chains": true,
	"and": true, "or": true, "xor": true, "implies": true,
	"istype": true, "hastype": true, "as": true, "meta": true,
}

func kindSet(groups ...[]lexer.Kind) map[lexer.Kind]bool {
	set := map[lexer.Kind]bool{}
	for _, group := range groups {
		for _, kind := range group {
			set[kind] = true
		}
	}
	return set
}

func (f *formatter) writeIndent(levels int) {
	depth := f.depth + levels
	if f.opts.UseTabs {
		f.buf.WriteString(strings.Repeat("\t", depth))
		return
	}
	f.buf.WriteString(strings.Repeat(" ", depth*f.opts.IndentWidth))
}

func (f *formatter) text(tok lexer.Token) string {
	return string(f.src[tok.Span.Offset:tok.Span.End()])
}

// sameTokens reports whether before and after lex to the same sequence of
// non-whitespace tokens with the same text: the formatter's safety net.
func sameTokens(before []byte, beforeToks []lexer.Token, after []byte, afterToks []lexer.Token) bool {
	i, j := nextSignificant(beforeToks, 0), nextSignificant(afterToks, 0)
	for i < len(beforeToks) && j < len(afterToks) {
		a, b := beforeToks[i], afterToks[j]
		if a.Kind != b.Kind || !sameText(a.Kind, before[a.Span.Offset:a.Span.End()], after[b.Span.Offset:b.Span.End()]) {
			return false
		}
		i, j = nextSignificant(beforeToks, i+1), nextSignificant(afterToks, j+1)
	}
	return i == len(beforeToks) && j == len(afterToks)
}

// nextSignificant is the index of the first non-whitespace token at or after i.
func nextSignificant(toks []lexer.Token, i int) int {
	for i < len(toks) && toks[i].Kind == lexer.Whitespace {
		i++
	}
	return i
}

// sameText compares two tokens' text with line endings normalized, since emitting the document's
// dominant ending is an intended rewrite — except inside a literal, whose line endings are its value.
func sameText(kind lexer.Kind, a, b []byte) bool {
	if bytes.Equal(a, b) {
		return true
	}
	if keepsLineEndings(kind) {
		return false
	}
	x, y := source.LineBreaks(string(a)), source.LineBreaks(string(b))
	switch {
	case kind == lexer.SLNote:
		// A line comment's text includes its terminating newline, which
		// the formatter supplies when the file did not end with one.
		x, y = strings.TrimSuffix(x, "\n"), strings.TrimSuffix(y, "\n")
	case isBlockComment(kind):
		x, y = dropLineIndents(x), dropLineIndents(y)
	}
	return x == y
}

// dropLineIndents is a comment's text, its line endings spelled `\n`, with the
// white space opening each line but its first removed: what reindentComment rewrites.
func dropLineIndents(text string) string {
	lines := strings.Split(text, "\n")
	for i := 1; i < len(lines); i++ {
		lines[i] = strings.TrimLeft(lines[i], source.CommentSpace)
	}
	return strings.Join(lines, "\n")
}
