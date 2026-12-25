package migrate

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// This file translates a bounded subset of the opaque languages a v1 model
// carries — JavaScript-family scripts and English guards — into v2 expressions
// and assignments. Anything outside the subset is a typed refusal that names
// the offending token; a body is translated whole or not at all.

// refusalKind classifies why an opaque body has no v2 form.
type refusalKind int

const (
	refusedLanguage  refusalKind = iota // a language the subset does not cover
	refusedSyntax                       // text that is not the subset's syntax
	refusedConstruct                    // a construct the subset leaves out: a loop, `new`, indexing, ...
	refusedCall                         // a function call outside the table
	refusedName                         // a name nothing readable answers
	refusedType                         // operands or an assignment whose types disagree
	refusedContext                      // `this` where no context object is known
)

// refusal is why an opaque body is not translated: its kind, the token at
// fault and the reason, spelled for the migration report.
type refusal struct {
	kind  refusalKind
	token string
	why   string
	// unknown marks a refused name nothing bears at all: no feature, member, pin,
	// lane feature or clock variable, as against one known but not readable there.
	unknown bool
}

// note spells the refusal for a report entry or a comment.

// The note fragments the writer repeats.
const (
	assignKw   = "assign "
	notBoolean = ", not a Boolean"
	mathRound  = "Math.round"
	mathAbsFn  = "Math.abs"
	mathCeilFn = "Math.ceil"
	mathPowFn  = "Math.pow"
	mathSqrtFn = "Math.sqrt"
)

func (r *refusal) note() string {
	var text string
	switch r.kind {
	case refusedLanguage:
		text = "the language " + strconv.Quote(r.token) + " is not translated"
	case refusedSyntax:
		text = "the text " + strconv.Quote(r.token) + " is not expression syntax"
	case refusedConstruct:
		text = "the construct " + strconv.Quote(r.token) + " is outside the translated subset"
	case refusedCall:
		text = "the call " + strconv.Quote(r.token) + " is not in the translated function table"
	case refusedName:
		text = "the name " + strconv.Quote(r.token) + " resolves to nothing readable"
	case refusedType:
		text = "the types at " + strconv.Quote(r.token) + " disagree"
	case refusedContext:
		text = strconv.Quote(r.token) + " names no known object here"
	}
	if r.why != "" {
		text += ": " + r.why
	}
	return text
}

// final reports whether the refusal settles the body: a body in a language the
// translator reads is what that language says, so text it refuses is not then
// read as v2 syntax, which overlaps by coincidence. A body in a language the
// translator does not read, or in none, may still be v2 syntax.
func (r *refusal) final(lang string) bool {
	if strings.TrimSpace(lang) == "" {
		return false
	}
	return r.kind != refusedLanguage
}

// opaqueRef is what a scope answers for a name: the v2 expression reading it,
// the scalar it holds ("" when unknown or not a scalar), the non-scalar type
// it is known to hold followed by every type that generalizes it (nil when a
// scalar or unknown), plural for a collection.
type opaqueRef struct {
	expr     string
	scalar   string
	object   []string
	plural   bool
	optional bool   // the feature is declared admitting no value
	unset    bool   // the feature holds no value until assigned: a property with no default
	loose    int    // the precedence of expr's outermost operator; 0 when expr is atomic
	lit      string // the literal kind when expr is one literal
	dim      dimension
}

// value is the ref read as an expression.
func (r opaqueRef) value() translated {
	return translated{expr: r.expr, scalar: r.scalar, object: r.object, plural: r.plural, atomic: r.loose == 0, loose: r.loose, lit: r.lit, dim: r.dim}
}

// featureResolver answers what the names of an opaque body mean where it is read;
// a path starting with `this` asks for a feature of the context object.
type featureResolver interface {
	feature(path []string, write bool) (opaqueRef, *refusal)
}

// shadowChecker is a featureResolver telling whether a declaration of a name
// would shadow a feature it resolves without spelling the feature, as
// resolving the name would; one that is none is asked to resolve it.
type shadowChecker interface {
	shadows(name string) bool
}

// translated is a v2 expression the translator produced, with what it knows
// of its type (scalar and object as on opaqueRef); atomic is true when it needs
// no parentheses as an operand, loose is the v2 precedence of its outermost
// operator when it is not atomic, and lit names the literal kind when the
// expression is one literal.
type translated struct {
	expr   string
	scalar string
	object []string
	plural bool
	atomic bool
	loose  int
	lit    string
	// dim is what the number measures, the zero value for one in no unit.
	dim dimension
}

// wanted is the type an expression must yield: what the feature holding it
// holds (scalar and object as on opaqueRef), one value when single; the zero
// value wants any value. holder says what wants it, for a refusal ("the feature holds").
type wanted struct {
	scalar string
	object []string
	single bool
	holder string
	// quantity names the quantity value wanted; unit is the unit a number
	// literal of it is stated in, "" when the type's own unit was refused;
	// unitRef refers to that unit from where the expression is written.
	quantity, unit, unitRef string
	// reduced is unit reduced over base units, as the library reduces it.
	reduced reduction
}

// oneOf wants one value of scalar ("" for any scalar or object) for holder.
func oneOf(scalar, holder string) wanted {
	return wanted{scalar: scalar, single: true, holder: holder}
}

// target is the wanted type as the value a feature of that type reads.
func (w wanted) target() translated {
	return translated{scalar: w.scalar, object: w.object}
}

// held names what t is known to hold, for a refusal: its scalar, its
// non-scalar type, or "" when nothing is known.
func (t translated) held() string {
	if t.scalar != "" {
		return t.scalar
	}
	if len(t.object) > 0 {
		return t.object[0]
	}
	return ""
}

// The v2 operators the translator writes, loosest last: an operand of a looser
// operator is parenthesized.
const (
	looseUnary = iota + 1
	loosePower
	looseMultiplicative
	looseAdditive
	looseRelational
	looseEquality
	looseAnd
	looseXor
	looseOr
	looseImplies
	looseConditional
)

// operand writes t as the operand of an operator that binds least of all.
func (t translated) operand() string {
	if t.atomic {
		return t.expr
	}
	return "(" + t.expr + ")"
}

// operandOf writes t as the left or right operand of an operator of looseness
// loose. The binary operators associate left, but `**` to the right.
func (t translated) operandOf(loose int, right bool) string {
	switch {
	case t.atomic:
		return t.expr
	case t.loose == looseUnary && loose == loosePower && !right:
		// `(-x) ** y` binds so in v2 too, but the parentheses spell out what a script reader would doubt.
	case t.loose < loose:
		return t.expr
	case t.loose == loose && right == (loose == loosePower):
		return t.expr
	}
	return "(" + t.expr + ")"
}

// binary writes left op right at looseness loose.
func binary(left translated, op string, right translated, loose int, scalar string) translated {
	return translated{expr: left.operandOf(loose, false) + " " + op + " " + right.operandOf(loose, true), scalar: scalar, loose: loose}
}

// dialect is the family an opaque language belongs to.
type dialect int

const (
	dialectNone    dialect = iota // a language the translator does not read
	dialectScript                 // JavaScript, ECMAScript or no language
	dialectJava                   // Java, whose `/` of two whole numbers drops the remainder
	dialectEnglish                // English or natural-language text
)

// script reports whether the dialect is a script, read as statements and expressions.
func (d dialect) script() bool { return d == dialectScript || d == dialectJava }

// dialectOf classifies an opaque body's language.
func dialectOf(lang string) dialect {
	l := strings.ToLower(strings.TrimSpace(lang))
	switch {
	case l == "", scriptLabel(l):
		return dialectScript
	case javaLabel(l):
		return dialectJava
	case l == "english", l == "natural", strings.HasPrefix(l, "natural language"), l == "text", l == "plain":
		return dialectEnglish
	}
	return dialectNone
}

// scriptLabel reports whether every word of the lower-cased label is `javascript`, `ecmascript`,
// `js`, `rhino` or `nashorn`, plus at most one digit-led version (`javascript (nashorn) 1.8`).
func scriptLabel(l string) bool {
	named, versioned := false, false
	for _, w := range strings.FieldsFunc(l, func(r rune) bool { return r == ' ' || r == '\t' || r == '(' || r == ')' }) {
		switch {
		case w == "javascript" || w == "ecmascript" || w == "js" || w == "rhino" || w == "nashorn":
			named = true
		case isDigit(w[0]) && !versioned:
			versioned = true
		default:
			return false
		}
	}
	return named
}

// javaLabel reports whether the lower-cased label names Java itself: bare, or followed by
// one version token that starts with a digit (`java 8`, `java 1.8.0_202`, `java 17.0.2+8`,
// `java 11-ea`); `javacc` or `java expression language` is another language.
func javaLabel(l string) bool {
	v, ok := strings.CutPrefix(l, "java")
	if !ok {
		return false
	}
	v = strings.TrimLeft(v, " ")
	return v == "" || isDigit(v[0]) && !strings.ContainsAny(v, " \t")
}

// translateExpr translates body as one expression read in sc yielding what
// want asks for. The expression is complete or refused.
func translateExpr(body, lang string, sc featureResolver, want wanted) (translated, *refusal) {
	return translateExprKerml(body, lang, sc, want, false)
}

// translateTreeExpr is translateExpr for a lowered Expression tree's script
// text, the only body read admitting the KerML connectives xor and implies.
func translateTreeExpr(body string, sc featureResolver, want wanted) (translated, *refusal) {
	return translateExprKerml(body, "", sc, want, true)
}

func translateExprKerml(body, lang string, sc featureResolver, want wanted, kerml bool) (translated, *refusal) {
	d := dialectOf(lang)
	if d == dialectNone {
		return translated{}, &refusal{kind: refusedLanguage, token: lang}
	}
	if _, err := wholeExprKerml(body, d, anyScope{}, kerml); err != nil && err.kind != refusedType {
		return translated{}, err
	}
	t, err := wholeExprKerml(body, d, sc, kerml)
	if err != nil {
		return translated{}, err
	}
	if want.single && t.plural {
		return translated{}, &refusal{kind: refusedType, token: body,
			why: "the expression is a collection, not the one value wanted"}
	}
	if target := want.target(); target.held() != "" && t.held() != "" && !assignableTo(target, t) {
		return translated{}, &refusal{kind: refusedType, token: body,
			why: "the expression is a " + t.held() + ", not the " + target.held() + " wanted"}
	}
	if want.measured() && isNumeric(t.scalar) && !t.plural {
		noteUndecided(sc, body, want.dimension(), t.dim)
		return measuredInto(body, want.dimension(), t)
	}
	return t, nil
}

// translateStatements translates body as a sequence of script statements into
// the lines of a v2 action body: local declarations and assignments. notes tells
// the assignments made only when a value read admitting none holds one, and the
// console prints left out.
func translateStatements(body, lang string, sc featureResolver) (lines, notes []string, err *refusal) {
	d := dialectOf(lang)
	switch d {
	case dialectNone:
		return nil, nil, &refusal{kind: refusedLanguage, token: lang}
	case dialectEnglish:
		return nil, nil, &refusal{kind: refusedLanguage, token: lang, why: "prose has no statements to write"}
	}
	if _, _, err := statementsIn(body, d, anyScope{}); err != nil && err.kind != refusedType {
		return nil, nil, err
	}
	return statementsIn(body, d, sc)
}

// wholeExprKerml parses body as one expression of dialect d, its names answered
// by sc; kerml admits the KerML connectives xor and implies, which no source
// dialect spells.
func wholeExprKerml(body string, d dialect, sc featureResolver, kerml bool) (translated, *refusal) {
	p, err := newOpaqueParser(body, d, sc)
	if err != nil {
		return translated{}, err
	}
	p.kerml = kerml
	return p.wholeExpr()
}

// statementsIn parses body as statements of dialect d, its names answered by sc.
func statementsIn(body string, d dialect, sc featureResolver) (lines, notes []string, err *refusal) {
	p, err := newOpaqueParser(body, d, sc)
	if err != nil {
		return nil, nil, err
	}
	lines, err = p.statements()
	if err == nil && len(p.unset) > 0 {
		p.notes = append(p.notes, unsetNote(d, p.unset))
	}
	if err == nil {
		for _, r := range p.unsetIf {
			p.notes = append(p.notes, unsetIfNote(d, r.name, r.when))
		}
	}
	return lines, p.notes, err
}

// unsetIfNote tells that the body reads name, which holds no value until
// assigned, after assigning it only when one of the guards, the names admitting
// no value each assignment reads, holds a value.
func unsetIfNote(d dialect, name string, guards []string) string {
	var when, none string
	switch len(guards) {
	case 1:
		when, none = guards[0], guards[0]+" holds none"
	case 2:
		when, none = guards[0]+" or "+guards[1], "neither "+guards[0]+" nor "+guards[1]+" holds one"
	default:
		all := strings.Join(guards[:len(guards)-1], ", ") + " or " + guards[len(guards)-1]
		when, none = all, "none of "+all+" holds one"
	}
	note := name + " holds no initial value and is assigned only when " + when + " holds one, and the body reads it after, so a run in which " +
		none + " reaches the read unset and stops"
	if d == dialectScript {
		note += "; the script would read an unset name as null, which its arithmetic takes as 0"
	}
	return note
}

// unsetNote tells that the body reads names, which hold no value until assigned,
// before it assigns them: in v2 the read stops a run reaching it first, where a
// script's engine hands the script null and its arithmetic takes 0.
func unsetNote(d dialect, names []string) string {
	note := strings.Join(names, " and ") + " hold"
	if len(names) == 1 {
		note += "s"
	}
	note += " no initial value and the body reads " + pronoun(names) + " before assigning " + pronoun(names) +
		", so a run reaching the read first stops"
	if d == dialectScript {
		note += "; the script would read an unset name as null, which its arithmetic takes as 0"
	}
	return note
}

// pronoun is `it` for one name, `them` for several.
func pronoun(names []string) string {
	if len(names) == 1 {
		return "it"
	}
	return "them"
}

// anyScope answers every name with an unknown type, so a body's shape is judged
// first: a construct or syntax outside the subset is refused ahead of a name.
type anyScope struct{}

func (anyScope) feature(path []string, _ bool) (opaqueRef, *refusal) {
	return opaqueRef{expr: strings.Join(path, ".")}, nil
}

// shadows is false: answering every name, the scope has no feature of its own.
func (anyScope) shadows(string) bool { return false }

// tokKind is the kind of a token of an opaque body.
type tokKind int

const (
	tokEOF tokKind = iota
	tokNewline
	tokNumber
	tokString
	tokIdent
	tokPunct
)

// token is one token of an opaque body; text is its source spelling, or for a
// string its unescaped content.
type token struct {
	kind tokKind
	text string
}

// puncts lists the multi-character operators, longest first.
var puncts = []string{
	"===", "!==", "**=", "&&", "||", "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "%=", "++", "--", "**",
	"+", "-", "*", "/", "%", "<", ">", "=", "!", "?", ":", "(", ")", ".", ",", ";", "[", "]", "{", "}",
}

// lineTerminator reports whether r ends a line as JavaScript reads it.
func lineTerminator(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

// lexOpaque scans body into tokens; comments are dropped and line ends kept,
// as a script ends a statement at one. A block comment spanning lines is one.
func lexOpaque(body string) ([]token, *refusal) {
	var toks []token
	s := body
	for s != "" {
		rest, newlines, done, err := lexTrivia(s)
		if err != nil {
			return nil, err
		}
		for i := 0; i < newlines; i++ {
			toks = append(toks, token{tokNewline, "\n"})
		}
		s = rest
		if done {
			break
		}
		r, _ := utf8.DecodeRuneInString(s)
		tok, rest, err := lexAtom(s, r)
		if err != nil {
			return nil, err
		}
		toks = append(toks, tok)
		s = rest
	}
	return append(toks, token{tokEOF, ""}), nil
}

// lexTrivia skips whitespace, comments and line ends, counting the line ends
// crossed (one per terminator, one for a block comment spanning lines); done
// reports the body is spent.
func lexTrivia(s string) (rest string, newlines int, done bool, err *refusal) {
	for s != "" {
		r, size := utf8.DecodeRuneInString(s)
		switch {
		case lineTerminator(r):
			if strings.HasPrefix(s, "\r\n") {
				size = 2
			}
			newlines++
			s = s[size:]
		case unicode.IsSpace(r):
			s = s[size:]
		case strings.HasPrefix(s, "//"):
			s = skipLineComment(s)
		case strings.HasPrefix(s, "/*"):
			rest, nl, err := skipBlockComment(s)
			if err != nil {
				return "", 0, false, err
			}
			if nl {
				newlines++
			}
			s = rest
		default:
			return s, newlines, false, nil
		}
	}
	return s, newlines, true, nil
}

// lexAtom reads the token at s's head: a string or number literal, an
// identifier, or the longest punctuation.
func lexAtom(s string, r rune) (token, string, *refusal) {
	switch {
	case r == '"' || r == '\'':
		text, rest, err := lexString(s, r)
		if err != nil {
			return token{}, "", err
		}
		return token{tokString, text}, rest, nil
	case unicode.IsDigit(r) || (r == '.' && len(s) > 1 && isDigit(s[1])):
		text, rest := lexNumber(s)
		return token{tokNumber, text}, rest, nil
	case unicode.IsLetter(r) || r == '_' || r == '$':
		text, rest := lexIdent(s)
		return token{tokIdent, text}, rest, nil
	}
	if p, ok := lexPunct(s); ok {
		return token{tokPunct, p}, s[len(p):], nil
	}
	return token{}, s, &refusal{kind: refusedSyntax, token: string(r)}
}

// lexIdent reads the identifier at s's head.
func lexIdent(s string) (text, rest string) {
	i := 0
	for i < len(s) {
		c, n := utf8.DecodeRuneInString(s[i:])
		if !unicode.IsLetter(c) && !unicode.IsDigit(c) && c != '_' && c != '$' {
			break
		}
		i += n
	}
	return s[:i], s[i:]
}

// lexPunct returns the longest punctuation at s's head, or "" when none matches.
func lexPunct(s string) (string, bool) {
	for _, p := range puncts {
		if strings.HasPrefix(s, p) {
			return p, true
		}
	}
	return "", false
}

// skipLineComment drops a `//` comment through its line end.
func skipLineComment(s string) string {
	if i := strings.IndexFunc(s, lineTerminator); i >= 0 {
		return s[i:]
	}
	return ""
}

// skipBlockComment drops a `/* */` comment, reporting a line end inside it.
func skipBlockComment(s string) (rest string, newline bool, err *refusal) {
	i := strings.Index(s[2:], "*/")
	if i < 0 {
		return "", false, &refusal{kind: refusedSyntax, token: "/*", why: "the comment is not closed"}
	}
	return s[i+4:], strings.ContainsFunc(s[2:2+i], lineTerminator), nil
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// lexString reads a quoted string opened by quote, decoding JavaScript's escapes.
func lexString(s string, quote rune) (text, rest string, err *refusal) {
	unclosed := &refusal{kind: refusedSyntax, token: string(quote), why: "the string is not closed"}
	var b strings.Builder
	for i := 1; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case r == quote:
			return b.String(), s[i:], nil
		case r == '\\':
			e, n, err := unescape(s[i:])
			if err != nil {
				return "", "", err
			}
			i += n
			if e >= 0 {
				b.WriteRune(e)
			}
		case r == '\n' || r == '\r':
			return "", "", unclosed
		default:
			b.WriteRune(r)
		}
	}
	return "", "", unclosed
}

// unescape decodes the JavaScript escape whose backslash precedes s: the
// character it stands for (-1 for a line continuation) and the bytes read.
// Legacy octal escapes and characters the notation cannot spell are refused.
func unescape(s string) (rune, int, *refusal) {
	if s == "" {
		return 0, 0, &refusal{kind: refusedSyntax, token: `\`, why: "the string is not closed"}
	}
	e, n := utf8.DecodeRuneInString(s)
	var r rune
	switch e {
	case 'n':
		r = '\n'
	case 't':
		r = '\t'
	case 'r':
		r = '\r'
	case 'b':
		r = '\b'
	case 'f':
		r = '\f'
	case 'v':
		r = '\v'
	case '0':
		if n < len(s) && isDigit(s[n]) {
			return 0, 0, &refusal{kind: refusedConstruct, token: `\` + s[:n+1], why: "a legacy octal escape"}
		}
	case '1', '2', '3', '4', '5', '6', '7', '8', '9':
		return 0, 0, &refusal{kind: refusedConstruct, token: `\` + s[:n], why: "a legacy octal escape"}
	case 'x':
		hex := hexRun(s[1:], 2)
		if len(hex) != 2 {
			return 0, 0, &refusal{kind: refusedSyntax, token: `\x` + hex, why: "a hexadecimal escape needs two hex digits"}
		}
		v, _ := strconv.ParseUint(hex, 16, 32)
		r, n = rune(v), 3 // #nosec G115 -- two hex digits
	case 'u':
		var err *refusal
		if r, n, err = unicodeEscape(s); err != nil {
			return 0, 0, err
		}
		// A high surrogate joined by a low one is a single character in UTF-16.
		if utf16.IsSurrogate(r) && r < 0xDC00 && strings.HasPrefix(s[n:], `\u`) {
			if lo, m, err := unicodeEscape(s[n+1:]); err == nil && utf16.IsSurrogate(lo) && lo >= 0xDC00 {
				r, n = utf16.DecodeRune(r, lo), n+1+m
			}
		}
	case '\n':
		return -1, n, nil
	case '\r':
		if strings.HasPrefix(s, "\r\n") {
			n = 2
		}
		return -1, n, nil
	default:
		r = e
	}
	if spelled, ok := spelledInNotation(r); !ok {
		return 0, 0, &refusal{kind: refusedConstruct, token: `\` + s[:n], why: "the notation spells no " + spelled}
	}
	return r, n, nil
}

// unicodeEscape reads the `\uHHHH` or `\u{H…}` escape whose backslash precedes s:
// the code unit or point it names and the bytes read.
func unicodeEscape(s string) (rune, int, *refusal) {
	hex, width := hexRun(s[1:], 4), 5
	if strings.HasPrefix(s, "u{") {
		hex = hexRun(s[2:], len(s))
		width = 3 + len(hex)
		if !strings.HasPrefix(s[2+len(hex):], "}") {
			return 0, 0, &refusal{kind: refusedSyntax, token: `\u{` + hex, why: "a Unicode escape's brace is not closed"}
		}
	} else if len(hex) != 4 {
		return 0, 0, &refusal{kind: refusedSyntax, token: `\u` + hex, why: "a Unicode escape needs four hex digits"}
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil || v > unicode.MaxRune {
		return 0, 0, &refusal{kind: refusedSyntax, token: `\` + s[:width], why: "a Unicode escape names no character"}
	}
	return rune(v), width, nil
}

func isHex(c byte) bool { return isDigit(c) || strings.IndexByte("abcdefABCDEF", c) >= 0 }

// hexRun is the run of at most limit hex digits opening s.
func hexRun(s string, limit int) string {
	i := 0
	for i < len(s) && i < limit && isHex(s[i]) {
		i++
	}
	return s[:i]
}

// spelledInNotation reports whether a string value may hold r: KerML escapes only
// \b \t \n \f and the writer leaves \r as it is, so other control characters have no spelling.
func spelledInNotation(r rune) (string, bool) {
	switch {
	case r == 0:
		return "NUL character", false
	case r == '\v':
		return "vertical tab", false
	case r == 0x7f || (r < 0x20 && !strings.ContainsRune("\b\t\n\f\r", r)):
		return "control character U+" + strings.ToUpper(strconv.FormatInt(int64(r), 16)), false
	case utf16Surrogate(r):
		return "lone surrogate", false
	}
	return "", true
}

func utf16Surrogate(r rune) bool { return r >= 0xD800 && r <= 0xDFFF }

// lexNumber reads a decimal number with an optional fraction and exponent, or
// a hexadecimal one, which the parser then refuses.
func lexNumber(s string) (text, rest string) {
	i := 0
	if strings.HasPrefix(s, "0x") || strings.HasPrefix(s, "0X") {
		i = 2
		for i < len(s) && (isDigit(s[i]) || strings.IndexByte("abcdefABCDEF", s[i]) >= 0) {
			i++
		}
		return s[:i], s[i:]
	}
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	if i < len(s) && s[i] == '.' {
		i++
		for i < len(s) && isDigit(s[i]) {
			i++
		}
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if j < len(s) && isDigit(s[j]) {
			for j < len(s) && isDigit(s[j]) {
				j++
			}
			i = j
		}
	}
	return s[:i], s[i:]
}

// opaqueParser reads a token stream as the subset's statements and expressions,
// writing v2 as it goes.
type opaqueParser struct {
	toks     []token
	i        int
	d        dialect
	kerml    bool // a lowered Expression tree may spell the KerML connectives xor and implies
	strict   bool // write the standard library's functions only, never OpenSysMLMathFunctions
	sc       featureResolver
	locals   map[string]local    // names a `var`, `let` or `const` declared
	assigns  bool                // whether `=` assigns (a statement) rather than compares
	absent   []string            // the names admitting no value the statement being read reads
	assigned map[string]bool     // the features the statements so far assign on every path
	guarded  map[string][]string // the features assigned only under guards, one per assignment: the names admitting no value it reads
	unset    []string            // the features holding no initial value read before the body assigns them
	unsetIf  []unsetRead         // the features holding no initial value read after only guarded assignments
	notes    []string            // notes on statements written otherwise than they read: guarded or left out
	printed  int                 // console prints left out
}

// unsetRead is a read of a feature holding no initial value after only guarded
// assignments of it, under the guards made so far: it is unset when all fail.
type unsetRead struct {
	name string
	when []string
}

func newOpaqueParser(body string, d dialect, sc featureResolver) (*opaqueParser, *refusal) {
	toks, err := lexOpaque(body)
	if err != nil {
		return nil, err
	}
	p := &opaqueParser{toks: toks, d: d, sc: sc, locals: map[string]local{}, assigned: map[string]bool{}, guarded: map[string][]string{}}
	if s, ok := sc.(strictTeller); ok {
		p.strict = s.strictMigration()
	}
	return p, nil
}

// strictTeller is a featureResolver telling whether the migration is strict.
type strictTeller interface {
	strictMigration() bool
}

// local is a name a declaration introduced: the scalar it holds and whether
// `const` made it unassignable.
type local struct {
	scalar   string
	constant bool
	optional bool // declared from a value admitting none, so admitting none too
	dim      dimension
}

// peek returns the next token, skipping newlines when skipNL is set.
func (p *opaqueParser) peek(skipNL bool) token {
	j := p.i
	for skipNL && p.toks[j].kind == tokNewline {
		j++
	}
	return p.toks[j]
}

// next consumes and returns the next token, skipping newlines when skipNL is set.
func (p *opaqueParser) next(skipNL bool) token {
	for skipNL && p.toks[p.i].kind == tokNewline {
		p.i++
	}
	t := p.toks[p.i]
	if t.kind != tokEOF {
		p.i++
	}
	return t
}

// isPunct reports whether t is the punctuation text.
func (t token) isPunct(text string) bool { return t.kind == tokPunct && t.text == text }

// word reports whether t is the identifier text, ignoring case.
func (t token) word(text string) bool {
	return t.kind == tokIdent && strings.EqualFold(t.text, text)
}

// scriptReserved lists the JavaScript words that open constructs the subset leaves out.
var scriptReserved = map[string]bool{
	"if": true, "else": true, "for": true, "while": true, "do": true, "function": true, "return": true,
	"switch": true, "case": true, "break": true, "continue": true, "throw": true, "try": true, "catch": true,
	"finally": true, "class": true, "new": true, "typeof": true, "delete": true, "instanceof": true, "in": true,
	"void": true, "with": true, "yield": true, "import": true, "export": true, "null": true, "undefined": true,
	"NaN": true, "Infinity": true,
}

// operatorWords are the reserved words that prefix an operand (`new Date()`,
// `typeof x`); a model names its features freely, so one that no operand
// follows is a name, as a parameter called `new` in `new = max(old, current)`.
var operatorWords = map[string]bool{"new": true, "typeof": true, "delete": true, "void": true}

// reservedAt reports whether tok, at the position of a name, opens a construct
// the subset leaves out rather than naming a feature.
func (p *opaqueParser) reservedAt(tok token, i int) bool {
	if !p.d.script() || !scriptReserved[tok.text] {
		return false
	}
	if !operatorWords[tok.text] {
		return true
	}
	for p.toks[i].kind == tokNewline {
		i++
	}
	return p.startsOperand(p.toks[i])
}

// startsOperand reports whether tok can open an operand: a literal, a name, a
// parenthesis, an object or array literal, or a unary operator.
func (p *opaqueParser) startsOperand(tok token) bool {
	switch tok.kind {
	case tokNumber, tokString, tokIdent:
		return true
	case tokPunct:
		return tok.text == "(" || tok.text == "[" || tok.text == "{" || p.unaryPrefix(tok)
	}
	return false
}

// wholeExpr reads the body as one expression, which must reach its end.
func (p *opaqueParser) wholeExpr() (translated, *refusal) {
	t, err := p.expr()
	if err != nil {
		return translated{}, err
	}
	if p.peek(true).isPunct(";") {
		p.next(true)
	}
	if tok := p.peek(true); tok.kind != tokEOF {
		return translated{}, &refusal{kind: refusedSyntax, token: tok.text, why: "text follows the expression"}
	}
	return t, nil
}

// statements reads the body as script statements, each written as v2 lines.
func (p *opaqueParser) statements() ([]string, *refusal) {
	p.assigns = true
	var lines []string
	for {
		tok := p.peek(true)
		if tok.isPunct(";") {
			p.next(true)
			continue
		}
		if tok.kind == tokEOF {
			break
		}
		p.absent = nil
		written, err := p.statement()
		if err != nil {
			return nil, err
		}
		lines = append(lines, written...)
		switch end := p.peek(false); {
		case end.kind == tokEOF, end.isPunct(";"), end.kind == tokNewline:
			p.next(false)
		default:
			return nil, &refusal{kind: refusedSyntax, token: end.text, why: "a statement ends at `;` or a newline"}
		}
	}
	if len(lines) == 0 && p.printed == 0 {
		return nil, &refusal{kind: refusedSyntax, token: "", why: "the body has no statements"}
	}
	return lines, nil
}

// statement reads one script statement: a simple declaration or an assignment.
func (p *opaqueParser) statement() ([]string, *refusal) {
	tok := p.peek(true)
	switch {
	case declares(tok):
		return p.declaration()
	case p.reservedAt(tok, p.i+1):
		return nil, &refusal{kind: refusedConstruct, token: tok.text}
	case tok.isPunct("{"):
		return nil, &refusal{kind: refusedConstruct, token: "{", why: "a block is not a statement of the subset"}
	case tok.isPunct("++") || tok.isPunct("--"):
		p.next(true)
		path, err := p.path()
		if err != nil {
			return nil, err
		}
		return p.step(path, tok.text)
	case tok.kind == tokIdent:
		path, err := p.path()
		if err != nil {
			return nil, err
		}
		op := p.peek(false)
		switch {
		case op.isPunct("="), op.isPunct("+="), op.isPunct("-="), op.isPunct("*="), op.isPunct("/="), op.isPunct("%="):
			p.next(false)
			return p.assignment(path, op.text)
		case op.isPunct("++"), op.isPunct("--"):
			p.next(false)
			return p.step(path, op.text)
		case op.isPunct("("):
			fn := strings.Join(path, ".")
			if consolePrints[fn] {
				p.next(false)
				return p.consolePrint(fn)
			}
			return nil, &refusal{kind: refusedCall, token: fn, why: "a call is not a statement of the subset"}
		}
		return nil, &refusal{kind: refusedConstruct, token: strings.Join(path, "."), why: "an expression that assigns nothing is not a statement of the subset"}
	}
	return nil, &refusal{kind: refusedSyntax, token: tok.text, why: "a statement starts with a name"}
}

// consolePrints are the calls a script writes text to the tool's console with,
// which change nothing of the model; a statement of one is left out.
var consolePrints = map[string]bool{
	"print": true, "println": true,
	"System.out.print": true, "System.out.println": true,
	"java.lang.System.out.print": true, "java.lang.System.out.println": true,
}

// pureCalls are the functions call writes, which compute a value and change nothing.
var pureCalls = map[string]bool{
	"Math.max": true, "Math.min": true, mathAbsFn: true, "Math.floor": true, "Math.round": true,
	mathCeilFn: true, mathSqrtFn: true, mathPowFn: true,
	"java.util.Collections.max": true, "java.util.Collections.min": true, "Collections.max": true, "Collections.min": true,
}

// pureCall reports whether a call of the callee path changes nothing of the model:
// a function of pureCalls, or in Java the equals of a string, which compares content;
// onLiteral says a string literal is the receiver. Any other equals could be anything.
func (p *opaqueParser) pureCall(path []string, onLiteral bool) bool {
	if pureCalls[strings.Join(path, ".")] {
		return true
	}
	if p.d != dialectJava || path[len(path)-1] != "equals" {
		return false
	}
	if onLiteral {
		return len(path) == 1
	}
	return len(path) > 1 && p.holdsString(path[:len(path)-1])
}

// holdsString reports whether the dotted name is known to hold a single string.
func (p *opaqueParser) holdsString(path []string) bool {
	if len(path) == 1 {
		if l, ok := p.locals[path[0]]; ok {
			return l.scalar == "String"
		}
	}
	ref, err := p.sc.feature(path, false)
	return err == nil && !ref.plural && ref.scalar == "String"
}

// calleeAt is the dotted name a `(` at index i is a call of, nil when no name
// precedes it, and whether a string literal precedes that name as its receiver.
func (p *opaqueParser) calleeAt(i int) (path []string, onLiteral bool) {
	before := func(j int) int {
		j--
		for j >= 0 && p.toks[j].kind == tokNewline {
			j--
		}
		return j
	}
	j := before(i)
	for j >= 0 && p.toks[j].kind == tokIdent {
		path = append(path, p.toks[j].text)
		dot := before(j)
		if dot < 0 || !p.toks[dot].isPunct(".") {
			slices.Reverse(path)
			return path, false
		}
		j = before(dot)
	}
	slices.Reverse(path)
	return path, len(path) > 0 && j >= 0 && p.toks[j].kind == tokString
}

// consolePrint reads past the arguments of a console print, which is written as no
// statement, and notes it. An argument that assigns, counts, deletes, constructs or
// calls anything but a function computing a value could change the model, so such a
// print is refused instead.
func (p *opaqueParser) consolePrint(fn string) ([]string, *refusal) {
	changing := func(what string) *refusal {
		return &refusal{kind: refusedCall, token: fn, why: "an argument of " + fn + " " + what + ", which could change the model, so the print is not left out"}
	}
	for depth := 1; depth > 0; {
		tok := p.next(true)
		switch {
		case tok.kind == tokEOF:
			return nil, &refusal{kind: refusedSyntax, token: fn + "(", why: "the arguments are not closed"}
		case tok.isPunct("("):
			depth++
			if path, onLiteral := p.calleeAt(p.i - 1); len(path) > 0 && !p.pureCall(path, onLiteral) {
				callee := strings.Join(path, ".")
				if p.d == dialectJava && path[len(path)-1] == "equals" {
					return nil, &refusal{kind: refusedType, token: callee, why: "an argument of " + fn + " calls it on what is not known to be a string, an equals that could do anything, so the print is not left out"}
				}
				return nil, changing("calls " + callee)
			}
		case tok.isPunct(")"):
			depth--
		case tok.isPunct("++"), tok.isPunct("--"):
			return nil, changing("counts with " + tok.text)
		case tok.kind == tokIdent && tok.text == "delete" && p.reservedAt(tok, p.i):
			return nil, changing("deletes with " + tok.text)
		case tok.kind == tokIdent && tok.text == "new" && (p.d == dialectJava || p.reservedAt(tok, p.i)):
			return nil, changing("constructs with " + tok.text)
		case tok.isPunct("="), tok.isPunct("+="), tok.isPunct("-="), tok.isPunct("*="), tok.isPunct("/="), tok.isPunct("%="), tok.isPunct("**="):
			return nil, changing("assigns with " + tok.text)
		}
	}
	p.printed++
	p.notes = append(p.notes, "the console print "+fn+"(…) is left out, as it writes to the tool's console and changes nothing of the model")
	return nil, nil
}

// declaration reads `var x = e` as a local attribute of the action assigned e.
func (p *opaqueParser) declaration() ([]string, *refusal) {
	kw := p.next(true)
	name := p.next(true)
	if name.kind != tokIdent {
		return nil, &refusal{kind: refusedSyntax, token: name.text, why: kw.text + " declares a name"}
	}
	if !p.next(true).isPunct("=") {
		return nil, &refusal{kind: refusedConstruct, token: kw.text + " " + name.text, why: "only a declaration of one name with an initial value is translated"}
	}
	token := kw.text + " " + name.text
	if err := p.declarable(token, name.text); err != nil {
		return nil, err
	}
	value, err := p.expr()
	if err != nil {
		return nil, err
	}
	if p.peek(false).isPunct(",") {
		return nil, &refusal{kind: refusedConstruct, token: token, why: "only a declaration of one name is translated"}
	}
	return p.declareLocal(token, name.text, value, kw.text == "const")
}

// implicitDeclaration reads `x = e`, x a name declared nowhere, as a script's
// engine does: the assignment creates x, here a local attribute of the action.
func (p *opaqueParser) implicitDeclaration(name string) ([]string, *refusal) {
	token := name + " ="
	if err := p.declarable(token, name); err != nil {
		return nil, err
	}
	value, err := p.expr()
	if err != nil {
		return nil, err
	}
	lines, err := p.declareLocal(token, name, value, false)
	if err != nil {
		return nil, err
	}
	p.notes = append(p.notes, name+" is declared nowhere, so it is declared a local attribute of the action: a script's assignment to an undeclared name creates it")
	return lines, nil
}

// declareLocal declares name a local attribute of the action, of the scalar
// type value holds, and assigns it value.
func (p *opaqueParser) declareLocal(token, name string, value translated, constant bool) ([]string, *refusal) {
	if value.scalar == "" || value.plural {
		why := "the type the declaration holds cannot be told from its value"
		if value.held() != "" {
			why = "the value is a " + value.held() + ", not a scalar a local attribute holds"
		}
		return nil, &refusal{kind: refusedType, token: token, why: why}
	}
	if value.dim.derived {
		return nil, &refusal{kind: refusedType, token: token, why: "the value is " + value.dim.held() + ", so the type the declaration holds cannot be told"}
	}
	typed := "ScalarValues::" + value.scalar
	if value.dim.quantity != "" {
		typed = value.dim.quantity
	}
	p.locals[name] = local{scalar: value.scalar, constant: constant, optional: len(p.absent) > 0, dim: value.dim}
	target := writeName(name)
	mult := ""
	if len(p.absent) > 0 {
		mult = "[0..1]"
	}
	return []string{
		"attribute " + target + " : " + typed + mult + ";",
		assignKw + target + " := " + value.expr + ";",
	}, nil
}

// declarable refuses a declaration, read at token, whose name the action body
// already has: a local declared before, a member every action inherits, or a
// feature the scope reads by that name, which a second declaration would make
// ambiguous.
func (p *opaqueParser) declarable(token, name string) *refusal {
	if _, ok := p.locals[name]; ok {
		return &refusal{kind: refusedConstruct, token: token, why: name + " is declared again"}
	}
	if inheritedActionNames()[name] {
		return &refusal{kind: refusedConstruct, token: token, why: name + " is a member every action has"}
	}
	shadows := false
	if sc, ok := p.sc.(shadowChecker); ok {
		shadows = sc.shadows(name)
	} else if _, err := p.sc.feature([]string{name}, false); err == nil {
		shadows = true
	}
	if shadows {
		return &refusal{kind: refusedConstruct, token: token, why: name + " is already a feature here, which a declaration would shadow"}
	}
	return nil
}

// declares reports whether tok begins a declaration of a local.
func declares(tok token) bool {
	return tok.kind == tokIdent && (tok.text == "var" || tok.text == "let" || tok.text == "const")
}

// step writes `x++` or `x--` as an assignment.
func (p *opaqueParser) step(path []string, op string) ([]string, *refusal) {
	target, err := p.target(path)
	if err != nil {
		return nil, err
	}
	if held := target.value().held(); held != "" && !isNumeric(target.scalar) {
		return nil, &refusal{kind: refusedType, token: strings.Join(path, ".") + op, why: "a " + held + " is not counted"}
	}
	one, err := measuredInto(strings.Join(path, ".")+op, target.dim, translated{expr: "1", scalar: "Integer", atomic: true, lit: "integer"})
	if err != nil {
		return nil, err
	}
	p.readUnset(target)
	p.assigned[target.expr] = true
	return []string{assignKw + target.expr + " := " + target.expr + " " + op[:1] + " " + one.expr + ";"}, nil
}

// assignment writes `x = e` or `x op= e` as an assignment. In a script, `x = e`
// to a name nothing bears declares x (p.implicitDeclaration); a name known but
// not readable there stays refused, as it does in Java, which declares every
// variable.
func (p *opaqueParser) assignment(path []string, op string) ([]string, *refusal) {
	target, err := p.target(path)
	if err != nil {
		if p.d == dialectScript && op == "=" && len(path) == 1 && err.kind == refusedName && err.unknown {
			return p.implicitDeclaration(path[0])
		}
		return nil, err
	}
	value, err := p.expr()
	if err != nil {
		return nil, err
	}
	name := strings.Join(path, ".")
	held := target.value()
	if op != "=" {
		p.readUnset(target)
		if err := numbersAt(name+" "+op, held, value); err != nil {
			return nil, err
		}
		if value, err = p.arithmeticOf(held, op[:1], value); err != nil {
			return nil, err
		}
	}
	if value.plural != target.plural {
		return nil, &refusal{kind: refusedType, token: name + " " + op, why: "one side is a collection and the other a single value"}
	}
	if held.held() != "" && value.held() != "" && !assignableTo(held, value) {
		return nil, &refusal{kind: refusedType, token: name + " " + op, why: "a " + value.held() + " is assigned to the " + held.held() + " " + name + " holds"}
	}
	value.expr = spellFor(target.scalar, value)
	noteUndecided(p.sc, name+" "+op, target.dim, value.dim)
	if value, err = measuredInto(name+" "+op, target.dim, value); err != nil {
		return nil, err
	}
	return p.guardedAssign(target, value.expr), nil
}

// guardedAssign writes the assignment of value to target; one reading a name
// admitting no value, into a feature admitting none, is made only when it holds one.
func (p *opaqueParser) guardedAssign(target opaqueRef, value string) []string {
	assign := assignKw + target.expr + " := " + value + ";"
	if len(p.absent) == 0 || target.optional {
		p.assigned[target.expr] = true
		return []string{assign}
	}
	if !p.assigned[target.expr] {
		p.guarded[target.expr] = append(p.guarded[target.expr], strings.Join(p.absent, " and "))
	}
	holds := make([]string, len(p.absent))
	for i, name := range p.absent {
		holds[i] = name + "->SequenceFunctions::notEmpty()"
	}
	p.notes = append(p.notes, target.expr+" must hold a value, so it is assigned only when "+strings.Join(p.absent, " and ")+", which may hold none, holds one")
	return []string{"if " + strings.Join(holds, " and ") + " { " + assign + " }"}
}

// target resolves the feature an assignment writes.
func (p *opaqueParser) target(path []string) (opaqueRef, *refusal) {
	if len(path) == 1 {
		if l, ok := p.locals[path[0]]; ok {
			if l.constant {
				return opaqueRef{}, &refusal{kind: refusedConstruct, token: path[0], why: "a const is not assigned again"}
			}
			return opaqueRef{expr: writeName(path[0]), scalar: l.scalar, optional: l.optional, dim: l.dim}, nil
		}
	}
	return p.sc.feature(path, true)
}

// englishWords are the words an English guard uses as operators, never as part of a name.
var englishWords = map[string]bool{"and": true, "or": true, "not": true}

// path reads a dotted name; in English a name may be several words (`Ready To Go`).
func (p *opaqueParser) path() ([]string, *refusal) {
	first := p.next(true)
	if first.kind != tokIdent {
		return nil, &refusal{kind: refusedSyntax, token: first.text, why: "a name is expected"}
	}
	path := []string{first.text}
	if p.d == dialectEnglish && !p.peek(false).isPunct(".") {
		name, err := p.spacedName(first.text)
		if err != nil {
			return nil, err
		}
		path[0] = name
	}
	for p.peek(false).isPunct(".") {
		p.next(false)
		step := p.next(true)
		if step.kind != tokIdent {
			return nil, &refusal{kind: refusedSyntax, token: step.text, why: "a member name follows `.`"}
		}
		path = append(path, step.text)
	}
	return path, nil
}

// spacedName extends an English name with the words that follow it up to the next
// operator word: English juxtaposes nothing, so the run is one name or no name.
func (p *opaqueParser) spacedName(first string) (string, *refusal) {
	words := []string{first}
	for j := p.i; ; j++ {
		tok := p.toks[j]
		if (tok.kind != tokIdent && tok.kind != tokNumber) || englishWords[strings.ToLower(tok.text)] {
			break
		}
		words = append(words, tok.text)
	}
	if len(words) == 1 {
		return first, nil
	}
	name := strings.Join(words, " ")
	if _, err := p.sc.feature([]string{name}, false); err != nil {
		return "", err
	}
	p.i += len(words) - 1
	return name, nil
}

// expr reads a conditional expression, the top of the operator ladder.
func (p *opaqueParser) expr() (translated, *refusal) {
	cond, err := p.logicalTop()
	if err != nil {
		return translated{}, err
	}
	if !p.peek(true).isPunct("?") {
		return cond, nil
	}
	p.next(true)
	if cond.held() != "" && cond.scalar != "Boolean" {
		return translated{}, &refusal{kind: refusedType, token: "?", why: "the condition is a " + cond.held() + notBoolean}
	}
	yes, err := p.expr()
	if err != nil {
		return translated{}, err
	}
	if !p.next(true).isPunct(":") {
		return translated{}, &refusal{kind: refusedSyntax, token: "?", why: "`:` is expected after the first branch"}
	}
	no, err := p.expr()
	if err != nil {
		return translated{}, err
	}
	scalar, ok := commonScalar(yes, no)
	if !ok {
		return translated{}, &refusal{kind: refusedType, token: "?", why: "the branches are a " + yes.held() + " and a " + no.held()}
	}
	noteUndecided(p.sc, "?", yes.dim, no.dim)
	yes, no, dim, err := measuredAlike("?", yes, no)
	if err != nil {
		return translated{}, err
	}
	return translated{expr: "if " + cond.operand() + " ? " + yes.operand() + " else " + no.operand(), scalar: scalar, object: commonObject(yes, no), plural: yes.plural, loose: looseConditional, dim: dim}, nil
}

// binaryOp is an operator of the ladder: how it is spelled in the source and in v2.
type binaryOp struct{ src, v2 string }

// logicalTop reads the ladder's loosest level: `implies` where the tree
// dialect admits it, else `or`.
func (p *opaqueParser) logicalTop() (translated, *refusal) {
	if p.kerml {
		return p.logical(p.or, binaryOp{"", "implies"}, "implies", looseImplies)
	}
	return p.or()
}

// or reads `a || b`, in English `a or b`.
func (p *opaqueParser) or() (translated, *refusal) {
	next := p.and
	if p.kerml {
		next = p.xor
	}
	return p.logical(next, binaryOp{"||", "or"}, "or", looseOr)
}

// xor reads `a xor b`, a connective only a lowered Expression tree spells.
func (p *opaqueParser) xor() (translated, *refusal) {
	return p.logical(p.and, binaryOp{"", "xor"}, "xor", looseXor)
}

// and reads `a && b`, in English `a and b`.
func (p *opaqueParser) and() (translated, *refusal) {
	return p.logical(p.equality, binaryOp{"&&", "and"}, "and", looseAnd)
}

// logical reads a chain of one Boolean connective over operands read by next.
func (p *opaqueParser) logical(next func() (translated, *refusal), op binaryOp, word string, loose int) (translated, *refusal) {
	left, err := next()
	if err != nil {
		return translated{}, err
	}
	for {
		tok := p.peek(true)
		wordOk := (p.d == dialectEnglish || p.kerml) && tok.word(word)
		if !tok.isPunct(op.src) && !wordOk {
			return left, nil
		}
		p.next(true)
		right, err := next()
		if err != nil {
			return translated{}, err
		}
		for _, side := range []translated{left, right} {
			if side.held() != "" && side.scalar != "Boolean" {
				return translated{}, &refusal{kind: refusedType, token: tok.text, why: "an operand is a " + side.held() + notBoolean}
			}
		}
		left = binary(left, op.v2, right, loose, "Boolean")
	}
}

// equality reads `a == b`, `a != b` and their strict forms; `=` compares
// where nothing assigns.
func (p *opaqueParser) equality() (translated, *refusal) {
	left, err := p.relational()
	if err != nil {
		return translated{}, err
	}
	for {
		tok := p.peek(true)
		var v2 string
		switch {
		case tok.isPunct("=="), tok.isPunct("==="), tok.isPunct("=") && !p.assigns:
			v2 = "=="
		case tok.isPunct("!="), tok.isPunct("!=="):
			v2 = "!="
		default:
			return left, nil
		}
		p.next(true)
		right, err := p.relational()
		if err != nil {
			return translated{}, err
		}
		if _, ok := commonScalar(left, right); !ok {
			return translated{}, &refusal{kind: refusedType, token: tok.text, why: "a " + left.held() + " is compared with a " + right.held()}
		}
		// Java's == on strings is identity, which no value comparison reproduces; equals compares content.
		if p.d == dialectJava && (left.scalar == "String" || right.scalar == "String") {
			return translated{}, &refusal{kind: refusedConstruct, token: tok.text,
				why: "Java compares strings by identity with `" + tok.text + "`, which a comparison of their values does not reproduce; `equals` compares their content"}
		}
		right.expr = spellFor(left.scalar, right)
		noteUndecided(p.sc, tok.text, left.dim, right.dim)
		if left, right, _, err = measuredAlike(tok.text, left, right); err != nil {
			return translated{}, err
		}
		left = binary(left, v2, right, looseEquality, "Boolean")
	}
}

// relational reads `a < b`, `<=`, `>`, `>=` over numbers.
func (p *opaqueParser) relational() (translated, *refusal) {
	left, err := p.additive()
	if err != nil {
		return translated{}, err
	}
	for {
		tok := p.peek(true)
		if !tok.isPunct("<") && !tok.isPunct("<=") && !tok.isPunct(">") && !tok.isPunct(">=") {
			return left, nil
		}
		p.next(true)
		right, err := p.additive()
		if err != nil {
			return translated{}, err
		}
		if err := numbersAt(tok.text, left, right); err != nil {
			return translated{}, err
		}
		noteUndecided(p.sc, tok.text, left.dim, right.dim)
		if left, right, _, err = measuredAlike(tok.text, left, right); err != nil {
			return translated{}, err
		}
		left = binary(left, tok.text, right, looseRelational, "Boolean")
	}
}

// additive reads `a + b` and `a - b` over numbers.
func (p *opaqueParser) additive() (translated, *refusal) {
	return p.arithmetic(p.multiplicative, "+", "-")
}

// multiplicative reads `a * b`, `a / b` and `a % b` over numbers.
func (p *opaqueParser) multiplicative() (translated, *refusal) {
	return p.arithmetic(p.power, "*", "/", "%")
}

// power reads `a ** b`, which binds tighter than the unary operators do in v2.
// JavaScript has no `-a ** b`: a unary operand of `**` must be parenthesized,
// so the unparenthesized form is refused rather than read as v2's `-(a ** b)`.
func (p *opaqueParser) power() (translated, *refusal) {
	prefix := p.peek(true)
	left, err := p.unary()
	if err != nil {
		return translated{}, err
	}
	if !p.peek(true).isPunct("**") {
		return left, nil
	}
	if p.d == dialectJava {
		return translated{}, &refusal{kind: refusedConstruct, token: "**", why: "Java has no exponentiation operator"}
	}
	if p.unaryPrefix(prefix) {
		token := left.expr
		if prefix.text == "+" {
			token = "+" + token
		}
		return translated{}, &refusal{kind: refusedConstruct, token: token + " **",
			why: "JavaScript parenthesizes a unary operand of `**`"}
	}
	p.next(true)
	right, err := p.power()
	if err != nil {
		return translated{}, err
	}
	if err := numbersAt("**", left, right); err != nil {
		return translated{}, err
	}
	raised := binary(left, "**", right, loosePower, "Real")
	raised.dim = powered(left.dim, right.dim, right.expr, right.lit == "integer")
	return raised, nil
}

// arithmetic reads a chain of the given operators over operands read by next.
func (p *opaqueParser) arithmetic(next func() (translated, *refusal), ops ...string) (translated, *refusal) {
	left, err := next()
	if err != nil {
		return translated{}, err
	}
	for {
		tok := p.peek(true)
		op := ""
		for _, o := range ops {
			if tok.isPunct(o) {
				op = o
			}
		}
		if op == "" {
			return left, nil
		}
		p.next(true)
		right, err := next()
		if err != nil {
			return translated{}, err
		}
		if op == "+" && (left.scalar == "String" || right.scalar == "String") {
			return translated{}, &refusal{kind: refusedConstruct, token: "+", why: "string concatenation has no v2 form in the subset"}
		}
		if err := numbersAt(op, left, right); err != nil {
			return translated{}, err
		}
		if left, err = p.arithmeticOf(left, op, right); err != nil {
			return translated{}, err
		}
	}
}

// arithmeticOf writes left op right. Java's `/` of two whole numbers drops the
// remainder, so it is written as that quotient, or refused when the operands'
// types cannot tell whether it does.
func (p *opaqueParser) arithmeticOf(left translated, op string, right translated) (translated, *refusal) {
	dim := scaled(op, left.dim, right.dim)
	if op == "+" || op == "-" {
		var err *refusal
		noteUndecided(p.sc, op, left.dim, right.dim)
		if left, right, dim, err = measuredAlike(op, left, right); err != nil {
			return translated{}, err
		}
	}
	result, err := p.unmeasuredArithmeticOf(left, op, right)
	result.dim = dim
	return result, err
}

// unmeasuredArithmeticOf is arithmeticOf before the dimension of the result is told.
func (p *opaqueParser) unmeasuredArithmeticOf(left translated, op string, right translated) (translated, *refusal) {
	if op == "/" && p.d == dialectJava {
		switch {
		case wholeScalar(left.scalar) && wholeScalar(right.scalar):
			return javaQuotient(left, right, p.strict), nil
		case !realScalar(left.scalar) && !realScalar(right.scalar):
			side := left
			if side.scalar != "" {
				side = right
			}
			return translated{}, &refusal{kind: refusedType, token: "/",
				why: "Java divides two whole numbers without remainder, and whether " + side.expr + " holds one cannot be told"}
		}
	}
	return binary(left, op, right, arithmeticLoose(op), arithmeticScalar(op, left.scalar, right.scalar)), nil
}

// javaQuotient writes Java's `/` over whole numbers x and y: the exact quotient
// truncated toward zero, which the extension library's quotient computes and
// reports as overflow for the one pair (the least Integer by -1) outside the range.
// A strict migration computes it from the standard remainder, x % y having
// the sign of x: (x - x % y) / y is exact, and its floor is itself.
func javaQuotient(x, y translated, strict bool) translated {
	if strict {
		return translated{expr: "RealFunctions::floor((" + x.operand() + " - " + x.operand() + " % " + y.operand() + ") / " + y.operand() + ")", scalar: "Integer", atomic: true}
	}
	return translated{expr: "OpenSysMLMathFunctions::quotient(" + x.expr + ", " + y.expr + ")", scalar: "Integer", atomic: true}
}

// unary reads `-x`, `+x`, `!x` and in English `not x`.
func (p *opaqueParser) unary() (translated, *refusal) {
	tok := p.peek(true)
	switch {
	case tok.isPunct("-"), tok.isPunct("+"):
		p.next(true)
		x, err := p.unary()
		if err != nil {
			return translated{}, err
		}
		if x.held() != "" && !isNumeric(x.scalar) {
			return translated{}, &refusal{kind: refusedType, token: tok.text, why: "the operand is a " + x.held() + ", not a number"}
		}
		if tok.text == "+" {
			return x, nil
		}
		if x.lit == "integer" || x.lit == "real" {
			return translated{expr: "-" + x.expr, scalar: x.scalar, atomic: true, lit: x.lit}, nil
		}
		return translated{expr: "-" + x.operandOf(looseUnary, true), scalar: x.scalar, loose: looseUnary, dim: x.dim}, nil
	case tok.isPunct("!"), p.d == dialectEnglish && tok.word("not"):
		p.next(true)
		x, err := p.unary()
		if err != nil {
			return translated{}, err
		}
		if x.held() != "" && x.scalar != "Boolean" {
			return translated{}, &refusal{kind: refusedType, token: tok.text, why: "the operand is a " + x.held() + notBoolean}
		}
		return translated{expr: "not " + x.operandOf(looseUnary, true), scalar: "Boolean", loose: looseUnary}, nil
	case tok.isPunct("++"), tok.isPunct("--"):
		return translated{}, &refusal{kind: refusedConstruct, token: tok.text, why: "counting inside an expression has no v2 form"}
	}
	return p.postfix()
}

// unaryPrefix reports whether tok opens a unary expression of the dialect.
func (p *opaqueParser) unaryPrefix(tok token) bool {
	return tok.isPunct("-") || tok.isPunct("+") || tok.isPunct("!") || (p.d == dialectEnglish && tok.word("not"))
}

// postfix reads a primary and what follows it: indexing and counting are refused.
func (p *opaqueParser) postfix() (translated, *refusal) {
	x, err := p.primary()
	if err != nil {
		return translated{}, err
	}
	switch tok := p.peek(false); {
	case tok.isPunct("["):
		return translated{}, &refusal{kind: refusedConstruct, token: "[", why: "indexing has no v2 form in the subset"}
	case tok.isPunct("++"), tok.isPunct("--"):
		return translated{}, &refusal{kind: refusedConstruct, token: tok.text, why: "counting inside an expression has no v2 form"}
	case tok.isPunct("("):
		return translated{}, &refusal{kind: refusedCall, token: x.expr, why: "only a named function is called"}
	}
	return x, nil
}

// primary reads a literal, a name (or a call of one) or a parenthesized expression.
func (p *opaqueParser) primary() (translated, *refusal) {
	tok := p.next(true)
	switch tok.kind {
	case tokNumber:
		return numberLiteral(tok.text, p.d)
	case tokString:
		lit := translated{expr: source.StandardStringText(tok.text), scalar: "String", atomic: true, lit: "string"}
		if p.d == dialectJava && p.peek(false).isPunct(".") {
			return p.literalMethod(lit)
		}
		return lit, nil
	case tokIdent:
		return p.primaryIdent(tok)
	case tokPunct:
		return p.primaryPunct(tok)
	case tokNewline:
		return translated{}, &refusal{kind: refusedSyntax, token: "\n", why: "an operand is expected"}
	}
	return translated{}, &refusal{kind: refusedSyntax, token: "", why: "the expression ends early"}
}

// primaryIdent reads an identifier: a Boolean literal, a call of a dotted
// name, or the name itself.
func (p *opaqueParser) primaryIdent(tok token) (translated, *refusal) {
	switch {
	case tok.word("true") || tok.word("false"):
		if p.d.script() && tok.text != strings.ToLower(tok.text) {
			return translated{}, &refusal{kind: refusedName, token: tok.text, why: "a script spells its Booleans in lower case"}
		}
		return translated{expr: strings.ToLower(tok.text), scalar: "Boolean", atomic: true, lit: "boolean"}, nil
	case p.reservedAt(tok, p.i):
		return translated{}, &refusal{kind: refusedConstruct, token: tok.text}
	}
	p.i--
	path, err := p.path()
	if err != nil {
		return translated{}, err
	}
	if p.peek(false).isPunct("(") {
		if p.d == dialectEnglish && !englishCall(path) {
			return translated{}, &refusal{kind: refusedConstruct, token: strings.Join(path, ".") + "(",
				why: "a call is not English; the subset reads names, literals, comparisons, not/and/or and the functions " + englishCallNames()}
		}
		p.next(false)
		return p.call(path)
	}
	return p.name(path)
}

// englishCalls are the mathematical functions an English body calls by bare name, in any
// case, each mapped to the script table's function or else the library function's qualified name.
var englishCalls = map[string]string{
	"abs": mathAbsFn, "sqrt": mathSqrtFn, "pow": mathPowFn, "min": "Math.min", "max": "Math.max",
	"floor": "Math.floor", "ceil": mathCeilFn, "ceiling": mathCeilFn, "round": "RealFunctions::round",
	"sin": "TrigFunctions::sin", "cos": "TrigFunctions::cos", "tan": "TrigFunctions::tan", "cot": "TrigFunctions::cot",
	"asin": "TrigFunctions::arcsin", "acos": "TrigFunctions::arccos", "atan": "TrigFunctions::arctan",
	"arcsin": "TrigFunctions::arcsin", "arccos": "TrigFunctions::arccos", "arctan": "TrigFunctions::arctan",
	"atan2": "OpenSysMLMathFunctions::atan2", "exp": "OpenSysMLMathFunctions::exp",
	"ln": "OpenSysMLMathFunctions::ln", "log": "OpenSysMLMathFunctions::log",
}

// libraryCalls are the library functions written as they stand: the arguments each takes,
// the scalar it yields, and whether it is the extension library's, which a strict migration does not write.
var libraryCalls = map[string]struct {
	arity     int
	scalar    string
	extension bool
}{
	"RealFunctions::round":          {1, "Integer", false},
	"TrigFunctions::sin":            {1, "Real", false},
	"TrigFunctions::cos":            {1, "Real", false},
	"TrigFunctions::tan":            {1, "Real", false},
	"TrigFunctions::cot":            {1, "Real", false},
	"TrigFunctions::arcsin":         {1, "Real", false},
	"TrigFunctions::arccos":         {1, "Real", false},
	"TrigFunctions::arctan":         {1, "Real", false},
	"OpenSysMLMathFunctions::atan2": {2, "Real", true},
	"OpenSysMLMathFunctions::exp":   {1, "Real", true},
	"OpenSysMLMathFunctions::ln":    {1, "Real", true},
	"OpenSysMLMathFunctions::log":   {2, "Real", true},
}

// englishCall reports whether the callee path is one bare word of englishCalls;
// a dotted path or a name of several words is not.
func englishCall(path []string) bool {
	_, ok := englishCalls[strings.ToLower(path[0])]
	return len(path) == 1 && ok
}

// englishCallNames lists the words of englishCalls, for a refusal.
func englishCallNames() string {
	names := slices.Sorted(maps.Keys(englishCalls))
	return strings.Join(names, ", ")
}

// primaryPunct reads a parenthesized expression; every other punctuation where
// an operand belongs is refused.
func (p *opaqueParser) primaryPunct(tok token) (translated, *refusal) {
	if tok.text == "(" {
		x, err := p.expr()
		if err != nil {
			return translated{}, err
		}
		if !p.next(true).isPunct(")") {
			return translated{}, &refusal{kind: refusedSyntax, token: "(", why: "the parenthesis is not closed"}
		}
		// The group keeps its looseness: operands are re-parenthesized where the v2 precedence needs it.
		return x, nil
	}
	if tok.text == "{" || tok.text == "[" {
		return translated{}, &refusal{kind: refusedConstruct, token: tok.text, why: "an object or array literal has no v2 form in the subset"}
	}
	if tok.text == "/" {
		return translated{}, &refusal{kind: refusedConstruct, token: "/", why: "a regular expression has no v2 form"}
	}
	return translated{}, &refusal{kind: refusedSyntax, token: tok.text, why: "an operand is expected"}
}

// name resolves a dotted name through the locals and the scope.
func (p *opaqueParser) name(path []string) (translated, *refusal) {
	if len(path) == 1 {
		if l, ok := p.locals[path[0]]; ok {
			p.readAbsent(writeName(path[0]), l.optional)
			return translated{expr: writeName(path[0]), scalar: l.scalar, atomic: true, dim: l.dim}, nil
		}
	}
	ref, err := p.sc.feature(path, false)
	if err != nil {
		return translated{}, err
	}
	p.readAbsent(ref.expr, ref.optional)
	p.readUnset(ref)
	return ref.value(), nil
}

// readUnset records that the body reads ref before assigning it on every path,
// when it holds no initial value: before any assignment, or after a guarded one.
func (p *opaqueParser) readUnset(ref opaqueRef) {
	if !ref.unset || p.assigned[ref.expr] {
		return
	}
	if guards, ok := p.guarded[ref.expr]; ok {
		if !slices.ContainsFunc(p.unsetIf, func(r unsetRead) bool { return r.name == ref.expr }) {
			p.unsetIf = append(p.unsetIf, unsetRead{name: ref.expr, when: slices.Clone(guards)})
		}
		return
	}
	if !slices.Contains(p.unset, ref.expr) {
		p.unset = append(p.unset, ref.expr)
	}
}

// readAbsent records that the statement reads name, when it admits no value.
func (p *opaqueParser) readAbsent(name string, optional bool) {
	if optional && !slices.Contains(p.absent, name) {
		p.absent = append(p.absent, name)
	}
}

// call reads the arguments of a call and writes the library function the table
// maps it to. written is the callee as the body spells it, which the refusals
// name; fn is the table's function, the same but for an English word.
func (p *opaqueParser) call(path []string) (translated, *refusal) {
	result, args, err := p.callOf(path)
	if err != nil || result.scalar == "Boolean" {
		return result, err
	}
	for _, arg := range args {
		if !arg.dim.plain() {
			// What a function makes of a quantity is not known to be in its unit.
			result.dim = derivedDimension
		} else if arg.dim.untyped && result.dim.plain() {
			result.dim = dimension{untyped: true}
		}
	}
	return result, nil
}

// callOf is call, returning the arguments it read beside what it wrote.
func (p *opaqueParser) callOf(path []string) (translated, []translated, *refusal) {
	written := strings.Join(path, ".")
	fn := written
	if p.d == dialectEnglish {
		fn = englishCalls[strings.ToLower(written)]
	}
	args, err := p.arguments(written)
	if err != nil {
		return translated{}, nil, err
	}
	arity := func(n int) *refusal {
		if len(args) != n {
			return &refusal{kind: refusedCall, token: written, why: written + " takes " + strconv.Itoa(n) + " argument(s), not " + strconv.Itoa(len(args))}
		}
		return nil
	}
	of := func(result translated, err *refusal) (translated, []translated, *refusal) { return result, args, err }
	if p.d == dialectJava && len(path) > 1 && path[len(path)-1] == "equals" {
		return of(p.javaEquals(path, fn, args, arity))
	}
	switch fn {
	case "Math.max", "Math.min":
		return of(p.mathExtremum(fn, written, args, arity))
	case mathAbsFn, mathSqrtFn, mathPowFn:
		return of(mathScalarCall(fn, written, args, arity))
	case "Math.floor", mathRound, mathCeilFn:
		return of(p.mathRoundish(fn, written, args, arity))
	case "java.util.Collections.max", "java.util.Collections.min", "Collections.max", "Collections.min":
		if err := arity(1); err != nil {
			return translated{}, nil, err
		}
		return of(collectionExtremum(fn, args[0]))
	}
	if _, ok := libraryCalls[fn]; ok {
		return of(p.libraryCall(fn, written, args, arity))
	}
	return translated{}, nil, &refusal{kind: refusedCall, token: written}
}

// libraryCall writes a call of a library function as it stands, its arguments numbers;
// a strict migration refuses the extension library's, the standard library having no form for them.
func (p *opaqueParser) libraryCall(fn, written string, args []translated, arity func(int) *refusal) (translated, *refusal) {
	lib := libraryCalls[fn]
	if lib.extension && p.strict {
		return translated{}, &refusal{kind: refusedCall, token: written,
			why: written + " has no form in the standard library, which a strict migration writes alone"}
	}
	if err := arity(lib.arity); err != nil {
		return translated{}, err
	}
	if err := realsAt(written, args...); err != nil {
		return translated{}, err
	}
	exprs := make([]string, len(args))
	for i, arg := range args {
		exprs[i] = arg.expr
	}
	return translated{expr: fn + "(" + strings.Join(exprs, ", ") + ")", scalar: lib.scalar, atomic: true}, nil
}

// mathScalarCall writes the one- or two-argument Math functions whose v2 form
// is a library call: abs, sqrt and the ** of pow.
func mathScalarCall(fn, written string, args []translated, arity func(int) *refusal) (translated, *refusal) {
	n := 1
	if fn == mathPowFn {
		n = 2
	}
	if err := arity(n); err != nil {
		return translated{}, err
	}
	if err := numbersAt(written, args[0], args[n-1]); err != nil {
		return translated{}, err
	}
	if fn == mathSqrtFn {
		if err := realsAt(written, args[0]); err != nil {
			return translated{}, err
		}
	}
	switch fn {
	case mathAbsFn:
		return mathAbs(args[0]), nil
	case mathSqrtFn:
		return translated{expr: "RealFunctions::sqrt(" + args[0].expr + ")", scalar: "Real", atomic: true}, nil
	default:
		return binary(args[0], "**", args[1], loosePower, "Real"), nil
	}
}

// mathAbs writes Math.abs through the library its argument's scalar picks; a Complex
// has the Real modulus ComplexFunctions::abs answers.
func mathAbs(arg translated) translated {
	lib := "NumericalFunctions"
	switch {
	case wholeScalar(arg.scalar):
		lib = "IntegerFunctions"
	case realConformant(arg.scalar):
		lib = "RealFunctions"
	case arg.scalar == "Complex":
		return translated{expr: "ComplexFunctions::abs(" + arg.expr + ")", scalar: "Real", atomic: true}
	}
	return translated{expr: lib + "::abs(" + arg.expr + ")", scalar: arg.scalar, atomic: true}
}

// javaEquals writes Java's `x.equals(y)` as the string equality of x and y.
func (p *opaqueParser) javaEquals(path []string, fn string, args []translated, arity func(int) *refusal) (translated, *refusal) {
	if err := arity(1); err != nil {
		return translated{}, err
	}
	recv, err := p.name(path[:len(path)-1])
	if err != nil {
		return translated{}, err
	}
	return stringEquals(recv, fn, args[0])
}

// mathExtremum writes Math.max/min. Java's take two arguments, as the library's
// English names do; JavaScript's take any number, folded pairwise, one argument
// being itself and none an infinity the subset has no form for.
func (p *opaqueParser) mathExtremum(fn, written string, args []translated, arity func(int) *refusal) (translated, *refusal) {
	if p.d != dialectScript {
		if err := arity(2); err != nil {
			return translated{}, err
		}
	} else if len(args) == 0 {
		return translated{}, &refusal{kind: refusedCall, token: written, why: written + " with no arguments yields an infinity, which has no v2 form in the subset"}
	}
	acc := args[0]
	if err := orderedAt(written, acc); err != nil {
		return translated{}, err
	}
	for _, arg := range args[1:] {
		if err := orderedAt(written, acc, arg); err != nil {
			return translated{}, err
		}
		scalar := extremumScalar(acc.scalar, arg.scalar)
		acc = translated{expr: extremum(fn[5:], scalar) + "(" + acc.expr + ", " + arg.expr + ")", scalar: scalar, atomic: true}
	}
	return acc, nil
}

// mathRoundish writes Math.floor, ceil and the script round. Java's floor and
// ceil answer a double, so a `/` after them is real division; its round answers a long.
func (p *opaqueParser) mathRoundish(fn, written string, args []translated, arity func(int) *refusal) (translated, *refusal) {
	if err := arity(1); err != nil {
		return translated{}, err
	}
	if err := realsAt(written, args[0]); err != nil {
		return translated{}, err
	}
	yields := "Integer"
	if p.d == dialectJava && fn != mathRound {
		yields = "Real"
	}
	switch fn {
	case mathCeilFn:
		// -floor(-x) would overflow at the least Integer; the extension library's ceiling does not.
		if p.strict {
			return translated{expr: "-RealFunctions::floor(-" + args[0].operand() + ")", scalar: yields, atomic: true}, nil
		}
		return translated{expr: "OpenSysMLMathFunctions::ceiling(" + args[0].expr + ")", scalar: yields, atomic: true}, nil
	case mathRound:
		// JavaScript and Java round a half toward +∞, where RealFunctions::round rounds it away from zero.
		half := translated{expr: "0.5", scalar: "Real", atomic: true, lit: "real"}
		return translated{expr: "RealFunctions::floor(" + binary(args[0], "+", half, looseAdditive, "Real").expr + ")", scalar: "Integer", atomic: true}, nil
	default:
		return translated{expr: "RealFunctions::floor(" + args[0].expr + ")", scalar: yields, atomic: true}, nil
	}
}

// collectionExtremum writes a Collections.max/min as a reduce over the extremum.
func collectionExtremum(fn string, s translated) (translated, *refusal) {
	if !s.plural {
		return translated{}, &refusal{kind: refusedType, token: fn, why: "the argument is a single value, not a collection"}
	}
	if s.held() != "" && !isNumeric(s.scalar) {
		return translated{}, &refusal{kind: refusedType, token: fn, why: "the collection holds " + s.held() + " values, not numbers"}
	}
	which := fn[strings.LastIndex(fn, ".")+1:]
	return translated{expr: s.operand() + "->ControlFunctions::reduce { in x; in y; " + extremum(which, s.scalar) + "(x, y) }", scalar: s.scalar, atomic: true}, nil
}

// arguments reads a call's arguments after its opening parenthesis, through the closing one.
func (p *opaqueParser) arguments(fn string) ([]translated, *refusal) {
	if p.peek(true).isPunct(")") {
		p.next(true)
		return nil, nil
	}
	var args []translated
	for {
		arg, err := p.expr()
		if err != nil {
			return nil, err
		}
		args = append(args, arg)
		sep := p.next(true)
		if sep.isPunct(")") {
			return args, nil
		}
		if !sep.isPunct(",") {
			return nil, &refusal{kind: refusedSyntax, token: fn + "(", why: "the arguments are not closed"}
		}
	}
}

// literalMethod reads a Java method call on a string literal, `"a".equals(b)`.
func (p *opaqueParser) literalMethod(lit translated) (translated, *refusal) {
	p.next(false)
	method := p.next(true)
	if method.kind != tokIdent {
		return translated{}, &refusal{kind: refusedSyntax, token: method.text, why: "a member name follows `.`"}
	}
	fn := lit.expr + "." + method.text
	if !p.next(false).isPunct("(") {
		return translated{}, &refusal{kind: refusedConstruct, token: fn, why: "a string has no members in the subset"}
	}
	args, err := p.arguments(fn)
	if err != nil {
		return translated{}, err
	}
	if method.text != "equals" {
		return translated{}, &refusal{kind: refusedCall, token: fn}
	}
	if len(args) != 1 {
		return translated{}, &refusal{kind: refusedCall, token: fn, why: fn + " takes 1 argument(s), not " + strconv.Itoa(len(args))}
	}
	return stringEquals(lit, fn, args[0])
}

// stringEquals writes Java's `a.equals(b)` on a string, the comparison of its
// content, as `a == b`; a receiver not known to be a string may be any equals, so
// it is refused, as is an argument known not to be a string.
func stringEquals(recv translated, fn string, arg translated) (translated, *refusal) {
	switch {
	case recv.plural:
		return translated{}, &refusal{kind: refusedType, token: fn, why: "equals is translated on a string, and this is called on a collection"}
	case recv.held() != "" && recv.scalar != "String":
		return translated{}, &refusal{kind: refusedType, token: fn, why: "equals is translated on a string, and this is called on a " + recv.held()}
	case recv.held() == "":
		return translated{}, &refusal{kind: refusedType, token: fn, why: "equals is translated on a string, and the receiver's type is not known"}
	case arg.plural:
		return translated{}, &refusal{kind: refusedType, token: fn, why: "equals is translated between strings, and this compares a collection"}
	case arg.held() != "" && arg.scalar != "String":
		return translated{}, &refusal{kind: refusedType, token: fn, why: "equals is translated between strings, and this compares a " + arg.held()}
	}
	return binary(recv, "==", arg, looseEquality, "Boolean"), nil
}

// extremumScalar is the scalar a max or min of ordered numbers of the two scalars
// yields: the Number the NumericalFunctions return unless both are Integers or both Reals.
func extremumScalar(a, b string) string {
	switch {
	case a == "" || b == "":
		return ""
	case wholeScalar(a) && wholeScalar(b):
		return "Integer"
	case realConformant(a) && realConformant(b):
		return "Real"
	}
	return "Number"
}

// extremum names the library max or min function for numbers of the given scalar.
func extremum(which, scalar string) string {
	switch {
	case wholeScalar(scalar):
		return "IntegerFunctions::" + which
	case realConformant(scalar):
		return "RealFunctions::" + which
	}
	return "NumericalFunctions::" + which
}

// maxSafeInteger is the largest whole number a script's floating-point Number
// holds exactly; a longer spelling is rounded as the script reads it.
const maxSafeInteger = 1<<53 - 1

// numberLiteral writes a number of dialect d as a v2 integer or real literal.
// A whole number is kept only where the source read it exactly and the
// runtime's Integer holds it.
func numberLiteral(text string, d dialect) (translated, *refusal) {
	if strings.HasPrefix(text, "0x") || strings.HasPrefix(text, "0X") {
		return translated{}, &refusal{kind: refusedConstruct, token: text, why: "a hexadecimal literal has no v2 form in the subset"}
	}
	if !strings.ContainsAny(text, ".eE") {
		if len(text) > 1 && text[0] == '0' {
			return translated{}, &refusal{kind: refusedConstruct, token: text, why: "a legacy octal literal"}
		}
		v, err := strconv.ParseInt(text, 10, 64)
		switch {
		case err != nil:
			return translated{}, &refusal{kind: refusedConstruct, token: text,
				why: "the whole number is beyond the " + strconv.FormatInt(math.MaxInt64, 10) + " an Integer holds"}
		case d != dialectJava && v > maxSafeInteger:
			return translated{}, &refusal{kind: refusedConstruct, token: text,
				why: "a script rounds a whole number beyond " + strconv.FormatInt(maxSafeInteger, 10) + " to the nearest floating-point value"}
		}
		return translated{expr: text, scalar: "Integer", atomic: true, lit: "integer"}, nil
	}
	v, err := strconv.ParseFloat(text, 64)
	if err != nil || math.IsInf(v, 0) || math.IsNaN(v) {
		return translated{}, &refusal{kind: refusedSyntax, token: text, why: "the number is not finite"}
	}
	return translated{expr: realLiteral(v), scalar: "Real", atomic: true, lit: "real"}, nil
}

// numbersAt refuses operands of op that are known not to be numbers.
func numbersAt(op string, sides ...translated) *refusal {
	for _, s := range sides {
		if s.plural {
			return &refusal{kind: refusedType, token: op, why: "an operand is a collection, not a number"}
		}
		if s.held() != "" && !isNumeric(s.scalar) {
			return &refusal{kind: refusedType, token: op, why: "an operand is a " + s.held() + ", not a number"}
		}
	}
	return nil
}

// isNumeric reports whether the scalar is a kind of number.
func isNumeric(s string) bool { return numericScalar[s] }

// realsAt refuses operands of op that are known not to be Reals, which the
// function's Real parameter cannot hold; a Number may be one, so it passes.
func realsAt(op string, sides ...translated) *refusal {
	if err := numbersAt(op, sides...); err != nil {
		return err
	}
	for _, s := range sides {
		if s.scalar == "Complex" {
			return &refusal{kind: refusedType, token: op, why: "an operand is a Complex, not a Real"}
		}
	}
	return nil
}

// orderedAt refuses operands of op that are known not to be ordered numbers:
// a Complex has no order for a max or min to pick by.
func orderedAt(op string, sides ...translated) *refusal {
	if err := numbersAt(op, sides...); err != nil {
		return err
	}
	for _, s := range sides {
		if s.scalar == "Complex" {
			return &refusal{kind: refusedType, token: op, why: "an operand is a Complex, which has no order"}
		}
	}
	return nil
}

// realConformant reports whether the scalar's values are Reals.
func realConformant(s string) bool {
	return wholeScalar(s) || s == "Real" || s == "Rational"
}

// wholeScalar reports whether the scalar holds integers.
func wholeScalar(s string) bool {
	return s == "Integer" || s == "Natural"
}

// realScalar reports whether the scalar holds non-integer numbers.
func realScalar(s string) bool {
	return s == "Real" || s == "Rational" || s == "Number" || s == "Complex"
}

// arithmeticLoose is the looseness of an arithmetic operator.
func arithmeticLoose(op string) int {
	if op == "+" || op == "-" {
		return looseAdditive
	}
	return looseMultiplicative
}

// arithmeticScalar is the scalar an arithmetic operator yields: integers stay
// integers except under `/`, which a script computes as a real.
func arithmeticScalar(op, a, b string) string {
	switch {
	case op == "/":
		return "Real"
	case wholeScalar(a) && wholeScalar(b):
		return "Integer"
	case realScalar(a) || realScalar(b):
		return "Real"
	}
	return ""
}

// commonScalar is the scalar two expressions share, or agree with as numbers;
// ok is false when their known types conflict: a non-scalar with any scalar,
// or two non-scalars with no type in common.
func commonScalar(a, b translated) (string, bool) {
	switch {
	case a.plural != b.plural:
		return "", false
	case len(a.object) > 0 || len(b.object) > 0:
		return "", a.scalar == "" && b.scalar == "" && (len(a.object) == 0 || len(b.object) == 0 || commonObject(a, b) != nil)
	case a.scalar == "":
		return b.scalar, true
	case b.scalar == "":
		return a.scalar, true
	case a.scalar == b.scalar:
		return a.scalar, true
	case isNumeric(a.scalar) && isNumeric(b.scalar):
		return arithmeticScalar("+", a.scalar, b.scalar), true
	}
	return "", false
}

// assignableScalar reports whether value may be held by a feature of scalar:
// the same type, or an integer where a real is held, or a whole real literal
// where an integer is.
func assignableScalar(scalar string, value translated) bool {
	switch {
	case value.scalar == "" || scalar == "" || value.scalar == scalar:
		return true
	case realScalar(scalar) && isNumeric(value.scalar):
		return true
	case wholeScalar(scalar) && (value.lit == "real" || value.lit == "integer"):
		_, ok := scalarLiteral(value.lit, value.expr, value.expr, scalar)
		return ok
	}
	return false
}

// assignableTo reports whether value may be held by the feature target reads:
// a scalar as assignableScalar tells, a non-scalar by a value of no scalar
// whose type, when known, is the target's or specializes it.
func assignableTo(target, value translated) bool {
	if len(target.object) > 0 || len(value.object) > 0 {
		return target.scalar == "" && value.scalar == "" && conforms(value, target)
	}
	return assignableScalar(target.scalar, value)
}

// conforms reports whether a value of a's non-scalar type is one of b's: the
// same type or one it specializes, or either type unknown.
func conforms(a, b translated) bool {
	if len(a.object) == 0 || len(b.object) == 0 {
		return true
	}
	for _, t := range a.object {
		if t == b.object[0] {
			return true
		}
	}
	return false
}

// commonObject is the most special non-scalar type both a and b are known to
// hold, with what generalizes it; the known one when only one is known.
func commonObject(a, b translated) []string {
	if len(a.object) == 0 {
		return b.object
	}
	for i, t := range a.object {
		if conforms(b, translated{object: []string{t}}) {
			return a.object[i:]
		}
	}
	return nil
}

// spellFor writes value as held by a feature of scalar: a whole real literal
// assigned to an integer loses its point.
func spellFor(scalar string, value translated) string {
	if wholeScalar(scalar) && value.lit == "real" {
		if spelled, ok := scalarLiteral("real", value.expr, value.expr, scalar); ok {
			return spelled
		}
	}
	return value.expr
}
