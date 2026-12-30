package format

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// The canonical spacing between two tokens on one line. It is one fixed style,
// decided by the tokens and by how the grammar read them, never by what the
// author typed:
//
//   - one space around `:`, `:>`, `:>>`, `::>`, `=`, `:=`, `=>` and the binary
//     operators, before `{` and inside a one-line `{ body }`;
//   - none before `;` and `,`, inside `( )` and `[ ]`, around `.`, `::`, `..`
//     and `->`, after a prefix operator (`-x`, `~T`, `@M`, `#m`) or inside a
//     `<shortName>`;
//   - a name carries its `(arguments)`, its `[multiplicity]` and its `#(index)`
//     with no space, while an expression carries its `[unit]` after one;
//   - a power is written tight, `m^2`, and so is a whole unit: `[m/s]`,
//     `[kg*m^2]`.
//
// A comment keeps the spacing it was written with, and so does a `+`, `-`, `<`,
// `>` or `[` in a file with syntax errors that the parser did not get to read.

// spacing is the decision for the gap before a token.
type spacing int

const (
	spaceOne       spacing = iota // exactly one space
	spaceNone                     // the tokens touch
	spaceAsWritten                // one space if the author wrote any
)

// tokenRoles parses src for the readings its lexer tokens leave open. broken
// reports that the file has syntax errors, so some tokens have no reading.
func tokenRoles(name string, src []byte) (roles map[int]parser.TokenRole, broken bool) {
	p := parser.New(source.New(name, src))
	p.RecordTokenRoles()
	p.ParseFile()
	recorded := p.TokenRoles()
	roles = make(map[int]parser.TokenRole, len(recorded))
	for _, r := range recorded {
		roles[r.Offset] = r.Role
	}
	return roles, len(p.Diagnostics) > 0
}

// spaceBefore decides the gap between the last emitted token and tok, which
// next follows on the token stream.
func (f *formatter) spaceBefore(tok, next lexer.Token) spacing {
	prev := f.prev
	if isComment(tok.Kind) || isComment(prev.Kind) {
		return spaceAsWritten
	}
	switch tok.Kind {
	case lexer.Semicolon, lexer.Comma, lexer.RParen, lexer.RBracket:
		return spaceNone
	case lexer.RBrace:
		if prev.Kind == lexer.LBrace {
			return spaceNone
		}
	}
	switch prev.Kind {
	case lexer.LParen, lexer.LBracket,
		lexer.Tilde, lexer.At, lexer.AtAt, lexer.Hash, lexer.Dollar,
		lexer.Dot, lexer.DotQuestion, lexer.ColonColon, lexer.DotDot, lexer.Arrow:
		return spaceNone
	}
	prevRole, role := f.roles[prev.Span.Offset], f.roles[tok.Span.Offset]
	if prevRole == parser.RolePrefixOperator || prevRole == parser.RoleShortNameOpen || role == parser.RoleShortNameClose {
		return spaceNone
	}

	// named: prev ends something a suffix attaches to.
	named := f.prevWildcard || prevRole == parser.RoleShortNameClose
	switch prev.Kind {
	case lexer.Identifier, lexer.UnrestrictedName, lexer.RParen, lexer.RBracket:
		named = true
	}
	switch tok.Kind {
	case lexer.Dot, lexer.DotQuestion, lexer.ColonColon, lexer.DotDot, lexer.Arrow:
		if named || prev.Kind == lexer.Keyword || isLiteral(prev.Kind) {
			return spaceNone
		}
		return spaceAsWritten
	case lexer.LParen:
		if named {
			return spaceNone
		}
	case lexer.LBracket:
		// `import Q::*[@M]` filters what the import brings in.
		if named && (role == parser.RoleMultiplicityOpen || f.prevWildcard) {
			return spaceNone
		}
	case lexer.Hash:
		// `xs#(1)` indexes; any other `#` opens a metadata prefix.
		if next.Kind == lexer.LParen {
			return spaceNone
		}
	}
	if isPower(tok.Kind) || isPower(prev.Kind) {
		return spaceNone
	}
	if f.inUnit() && (isUnitOperator(tok.Kind) || isUnitOperator(prev.Kind)) {
		return spaceNone
	}
	if f.broken && (f.unread(tok) || f.unread(prev)) {
		return spaceAsWritten
	}
	return spaceOne
}

// unread reports whether tok is one the grammar has two readings for and the
// parser recorded neither, which only happens where it was recovering.
func (f *formatter) unread(tok lexer.Token) bool {
	switch tok.Kind {
	case lexer.Plus, lexer.Minus, lexer.Lt, lexer.Gt, lexer.LBracket:
		_, read := f.roles[tok.Span.Offset]
		return !read
	}
	return false
}

// trackSpacing records what the tokens after tok need to know about it.
func (f *formatter) trackSpacing(tok lexer.Token, prev lexer.Token) {
	switch tok.Kind {
	case lexer.LBracket:
		f.units = append(f.units, f.roles[tok.Span.Offset] != parser.RoleMultiplicityOpen && !f.prevWildcard)
	case lexer.RBracket:
		if len(f.units) > 0 {
			f.units = f.units[:len(f.units)-1]
		}
	case lexer.Semicolon, lexer.LBrace, lexer.RBrace:
		// An unclosed `[` ends with its statement rather than running on.
		f.units = f.units[:0]
	}
	// `Q::*` and `Q::**` import a namespace's members; they are not operators.
	f.prevWildcard = (tok.Kind == lexer.Star || tok.Kind == lexer.StarStar) && prev.Kind == lexer.ColonColon
}

// inUnit reports whether the innermost open `[` is an expression's: `9.81 [m/s^2]`.
func (f *formatter) inUnit() bool {
	return len(f.units) > 0 && f.units[len(f.units)-1]
}

func isLiteral(k lexer.Kind) bool {
	return k == lexer.Decimal || k == lexer.Real || k == lexer.String
}

func isPower(k lexer.Kind) bool { return k == lexer.Caret || k == lexer.StarStar }

func isUnitOperator(k lexer.Kind) bool { return k == lexer.Star || k == lexer.Slash }

// glues reports whether a and b, written with nothing between them, still lex
// as the same two tokens: `1 ..2` may lose its space, `1. .2` may not.
func (f *formatter) glues(a, b lexer.Token) bool {
	text := f.text(a) + f.text(b)
	lx := lexer.New(source.New("", []byte(text)))
	first, second := lx.Next(), lx.Next()
	return first.Kind == a.Kind && first.Span.Len == a.Span.Len &&
		second.Kind == b.Kind && second.Span.Len == b.Span.Len &&
		lx.Next().Kind == lexer.EOF
}

// isWord reports whether a token of kind k reads as a word: a name, a keyword
// or a literal.
func isWord(k lexer.Kind) bool {
	return k == lexer.Identifier || k == lexer.UnrestrictedName || k == lexer.Keyword || isLiteral(k)
}
