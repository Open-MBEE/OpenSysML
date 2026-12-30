package rdf

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ParseError reports the line at which a Turtle document could not be read.
type ParseError struct {
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("turtle: line %d: %s", e.Line, e.Msg) }

// ParseTurtle reads the subset of Turtle that WriteTurtle emits: @prefix and
// @base directives, IRI and prefixed-name terms, quoted literals with optional
// datatype or language tag, the `a` keyword, and the ';' and ',' groupings.
//
// Blank nodes ('[]', '_:x'), collections ('( ... )') and the numeric and
// boolean literal shorthands are rejected rather than approximated: this reader
// exists to convert a graph back into source, and a construct it cannot
// represent has to surface as an error instead of a silently smaller model.
func ParseTurtle(data []byte) (*Graph, error) {
	p := &parser{src: string(data), line: 1, prefixes: map[string]string{}}
	g := &Graph{seen: map[Triple]bool{}, Prefixes: map[string]string{}}
	for {
		p.skipIgnorable()
		if p.eof() {
			break
		}
		if p.peek() == '@' || p.hasKeyword("PREFIX") || p.hasKeyword("BASE") {
			if err := p.directive(); err != nil {
				return nil, err
			}
			continue
		}
		if err := p.statement(g); err != nil {
			return nil, err
		}
	}
	for label, ns := range p.prefixes {
		g.Prefixes[label] = ns
	}
	return g, nil
}

type parser struct {
	src      string
	pos      int
	line     int
	base     string
	prefixes map[string]string
}

func (p *parser) errf(format string, args ...any) error {
	return &ParseError{Line: p.line, Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) eof() bool { return p.pos >= len(p.src) }

func (p *parser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.src[p.pos]
}

func (p *parser) next() byte {
	c := p.src[p.pos]
	p.pos++
	// A line ends at a line feed or at a carriage return no line feed follows.
	if c == '\n' || c == '\r' && p.peek() != '\n' {
		p.line++
	}
	return c
}

// skipIgnorable consumes whitespace and comments.
func (p *parser) skipIgnorable() {
	for !p.eof() {
		switch c := p.peek(); {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n':
			p.next()
		case c == '#':
			for !p.eof() && p.peek() != '\n' && p.peek() != '\r' {
				p.next()
			}
		default:
			return
		}
	}
}

// hasKeyword reports whether the input continues with a bare keyword. The
// keyword form is always followed by whitespace, so a longer word or a prefixed
// name that starts with the same letters (`base:Thing`) is not one.
func (p *parser) hasKeyword(word string) bool {
	end := p.pos + len(word)
	if len(p.src) < end || !strings.EqualFold(p.src[p.pos:end], word) {
		return false
	}
	if end == len(p.src) {
		return false
	}
	switch p.src[end] {
	case ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

// directive reads '@prefix'/'PREFIX' and '@base'/'BASE'.
func (p *parser) directive() error {
	terminated := false
	if p.peek() == '@' {
		p.next()
		terminated = true
	}
	word := p.readWhile(func(r rune) bool { return unicode.IsLetter(r) })
	switch strings.ToLower(word) {
	case "prefix":
		p.skipIgnorable()
		label := p.readWhile(func(r rune) bool { return r != ':' })
		if p.eof() || p.peek() != ':' {
			return p.errf("expected ':' after prefix label")
		}
		p.next()
		p.skipIgnorable()
		iri, err := p.readIRIRef()
		if err != nil {
			return err
		}
		label = strings.TrimSpace(label)
		if !validPrefixLabel(label) {
			return p.errf("malformed prefix label %q", label)
		}
		p.prefixes[label] = iri
	case "base":
		p.skipIgnorable()
		iri, err := p.readIRIRef()
		if err != nil {
			return err
		}
		p.base = iri
	default:
		return p.errf("unknown directive %q", word)
	}
	p.skipIgnorable()
	if terminated {
		if p.eof() || p.peek() != '.' {
			return p.errf("expected '.' to end directive")
		}
		p.next()
	} else if !p.eof() && p.peek() == '.' {
		p.next()
	}
	return nil
}

// statement reads one subject with its predicate-object list.
func (p *parser) statement(g *Graph) error {
	subject, err := p.readTerm()
	if err != nil {
		return err
	}
	if !subject.IsIRI() {
		return p.errf("subject must be an IRI")
	}
	for {
		p.skipIgnorable()
		predicate, err := p.readPredicate()
		if err != nil {
			return err
		}
		for {
			p.skipIgnorable()
			object, err := p.readTerm()
			if err != nil {
				return err
			}
			g.Add(subject, predicate, object)
			p.skipIgnorable()
			if !p.eof() && p.peek() == ',' {
				p.next()
				continue
			}
			break
		}
		p.skipIgnorable()
		if p.eof() {
			return p.errf("expected '.' to end statement")
		}
		switch p.peek() {
		case ';':
			p.next()
			p.skipIgnorable()
			// A trailing ';' before '.' is legal Turtle.
			if !p.eof() && p.peek() == '.' {
				p.next()
				return nil
			}
			continue
		case '.':
			p.next()
			return nil
		default:
			return p.errf("expected ';' or '.', found %q", string(p.peek()))
		}
	}
}

func (p *parser) readPredicate() (Term, error) {
	if p.hasKeyword("a") {
		// 'a' is only the rdf:type keyword when a term does not follow it.
		if p.pos+1 >= len(p.src) || isTermBreak(p.src[p.pos+1]) {
			p.next()
			return IRI(RDFType), nil
		}
	}
	term, err := p.readTerm()
	if err != nil {
		return Term{}, err
	}
	if !term.IsIRI() {
		return Term{}, p.errf("predicate must be an IRI")
	}
	return term, nil
}

func isTermBreak(c byte) bool {
	return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '#'
}

func (p *parser) readTerm() (Term, error) {
	p.skipIgnorable()
	if p.eof() {
		return Term{}, p.errf("unexpected end of document")
	}
	switch c := p.peek(); c {
	case '<':
		iri, err := p.readIRIRef()
		if err != nil {
			return Term{}, err
		}
		return IRI(iri), nil
	case '"', '\'':
		return p.readLiteral()
	case '[', ']':
		return Term{}, p.errf("blank nodes are not supported")
	case '(', ')':
		return Term{}, p.errf("RDF collections are not supported")
	case '_':
		return Term{}, p.errf("blank node labels are not supported")
	}
	return p.readPrefixedName()
}

func (p *parser) readIRIRef() (string, error) {
	if p.eof() || p.peek() != '<' {
		return "", p.errf("expected '<' to start an IRI")
	}
	p.next()
	var b strings.Builder
	for {
		if p.eof() {
			return "", p.errf("unterminated IRI")
		}
		c := p.next()
		if c == '>' {
			break
		}
		if c == '\n' {
			return "", p.errf("unterminated IRI")
		}
		if c == '\\' && !p.eof() && (p.peek() == 'u' || p.peek() == 'U') {
			r, err := p.readUnicodeEscape(p.next())
			if err != nil {
				return "", err
			}
			b.WriteRune(r)
			continue
		}
		b.WriteByte(c)
	}
	iri := b.String()
	if p.base != "" && !strings.Contains(iri, ":") {
		iri = resolveIRI(p.base, iri)
	}
	return iri, nil
}

// validPrefixLabel reports whether label is a Turtle PN_PREFIX (Turtle 1.1
// §6.5, production 167s) or the empty default label. Anything else, written
// back by WriteTurtle, would be read as something other than the label.
func validPrefixLabel(label string) bool {
	if !utf8.ValidString(label) {
		return false
	}
	for i, r := range label {
		switch {
		case pnCharsBase(r):
		case r == '.':
			if i == 0 || i == len(label)-1 {
				return false
			}
		case pnCharsRest(r):
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// pnCharsBase is the Turtle PN_CHARS_BASE production (163s).
func pnCharsBase(r rune) bool {
	return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' ||
		r >= 0x00C0 && r <= 0x00D6 || r >= 0x00D8 && r <= 0x00F6 ||
		r >= 0x00F8 && r <= 0x02FF || r >= 0x0370 && r <= 0x037D ||
		r >= 0x037F && r <= 0x1FFF || r >= 0x200C && r <= 0x200D ||
		r >= 0x2070 && r <= 0x218F || r >= 0x2C00 && r <= 0x2FEF ||
		r >= 0x3001 && r <= 0xD7FF || r >= 0xF900 && r <= 0xFDCF ||
		r >= 0xFDF0 && r <= 0xFFFD || r >= 0x10000 && r <= 0xEFFFF
}

// pnCharsRest is what PN_CHARS (166s) adds to PN_CHARS_BASE.
func pnCharsRest(r rune) bool {
	return r == '_' || r == '-' || r >= '0' && r <= '9' || r == 0x00B7 ||
		r >= 0x0300 && r <= 0x036F || r >= 0x203F && r <= 0x2040
}

func (p *parser) readPrefixedName() (Term, error) {
	start := p.pos
	label := p.readWhile(func(r rune) bool {
		return r != ':' && !unicode.IsSpace(r) && r != ';' && r != ',' && r != '.'
	})
	if p.eof() || p.peek() != ':' {
		p.pos = start
		return Term{}, p.errf("unrecognized term")
	}
	p.next()
	local, err := p.readLocalName()
	if err != nil {
		return Term{}, err
	}
	ns, ok := p.prefixes[label]
	if !ok {
		return Term{}, p.errf("undefined prefix %q", label)
	}
	return IRI(ns + local), nil
}

// readLocalName reads the local part of a prefixed name, resolving the PLX
// forms of Turtle 1.1 PN_LOCAL: a PN_LOCAL_ESC stands for its character and a
// PERCENT stands for its own three characters.
func (p *parser) readLocalName() (string, error) {
	var b strings.Builder
	for !p.eof() {
		c := p.peek()
		if c == '\\' {
			p.next()
			if p.eof() || !strings.ContainsRune(localNameEscapes, rune(p.peek())) {
				return "", p.errf("unknown escape in a local name")
			}
			b.WriteByte(p.next())
			continue
		}
		if c == '%' {
			if len(p.src)-p.pos < 3 || !isHex(p.src[p.pos+1]) || !isHex(p.src[p.pos+2]) {
				return "", p.errf("'%%' in a local name must be followed by two hex digits")
			}
			b.WriteString(p.src[p.pos : p.pos+3])
			p.pos += 3
			continue
		}
		size := p.localNameRune(b.Len() == 0)
		if size == 0 {
			break
		}
		b.WriteString(p.src[p.pos : p.pos+size])
		p.pos += size
	}
	return b.String(), nil
}

// localNameRune returns the size of the rune at the cursor when PN_LOCAL (168s) takes it
// unescaped there, a '.' only with more of the name behind it; 0 ends the name.
func (p *parser) localNameRune(first bool) int {
	r, size := utf8.DecodeRuneInString(p.src[p.pos:])
	if r == '.' && (first || !p.dotInLocalName()) || r != '.' && !localNameChar(r, size, first) {
		return 0
	}
	return size
}

// localNameChar reports whether PN_LOCAL (168s) takes the decoded rune unescaped,
// dots apart: its first character is none of what PN_CHARS adds but '_' and a digit.
func localNameChar(r rune, size int, first bool) bool {
	if r == utf8.RuneError && size <= 1 {
		return false
	}
	if pnCharsBase(r) || r == ':' || r == '_' || r >= '0' && r <= '9' {
		return true
	}
	return !first && pnCharsRest(r)
}

// localNameEscapes is the set of characters a PN_LOCAL_ESC (172s) may escape.
const localNameEscapes = "_~.-!$&'()*+,;=/?#@%"

func isHex(c byte) bool {
	_, ok := hexDigit(c)
	return ok
}

// dotInLocalName reports whether the '.' at the cursor is inside a prefixed local name
// (`elmt:Demo.Vehicle`): PN_LOCAL (168s) never ends on one, so more of the name must follow.
func (p *parser) dotInLocalName() bool {
	rest := strings.TrimLeft(p.src[p.pos:], ".")
	if rest == "" {
		return false
	}
	r, size := utf8.DecodeRuneInString(rest)
	return r == '%' || r == '\\' || localNameChar(r, size, false)
}

func (p *parser) readLiteral() (Term, error) {
	quote := p.peek()
	long := false
	if strings.HasPrefix(p.src[p.pos:], strings.Repeat(string(quote), 3)) {
		long = true
		p.next()
		p.next()
		p.next()
	} else {
		p.next()
	}
	var b strings.Builder
	for {
		if p.eof() {
			return Term{}, p.errf("unterminated string literal")
		}
		c := p.peek()
		if c == '\\' {
			if err := p.readEscape(&b); err != nil {
				return Term{}, err
			}
			continue
		}
		if c == quote {
			if !long {
				p.next()
				break
			}
			if strings.HasPrefix(p.src[p.pos:], strings.Repeat(string(quote), 3)) {
				p.next()
				p.next()
				p.next()
				break
			}
		}
		if c == '\n' && !long {
			return Term{}, p.errf("newline in short string literal")
		}
		b.WriteByte(p.next())
	}
	return p.literalTerm(b.String())
}

// readEscape reads the escape at the backslash and writes the character it stands for.
func (p *parser) readEscape(b *strings.Builder) error {
	p.next()
	if p.eof() {
		return p.errf("unterminated escape")
	}
	esc := p.peek()
	if !strings.ContainsRune(stringEscapes, rune(esc)) {
		return p.errf("unknown escape \\%c", esc)
	}
	p.next()
	switch esc {
	case 'n':
		b.WriteByte('\n')
	case 'r':
		b.WriteByte('\r')
	case 't':
		b.WriteByte('\t')
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case '\\', '"', '\'':
		b.WriteByte(esc)
	case 'u', 'U':
		value, err := p.readUnicodeEscape(esc)
		if err != nil {
			return err
		}
		b.WriteRune(value)
	}
	return nil
}

// literalTerm is the literal of the given text with the language tag or datatype that follows it, if any.
func (p *parser) literalTerm(text string) (Term, error) {
	if !p.eof() && p.peek() == '@' {
		p.next()
		lang := p.readWhile(func(r rune) bool {
			return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-'
		})
		if !ValidLangTag(lang) {
			return Term{}, p.errf("malformed language tag %q", lang)
		}
		return LangString(text, lang)
	}
	if strings.HasPrefix(p.src[p.pos:], "^^") {
		p.next()
		p.next()
		datatype, err := p.readTerm()
		if err != nil {
			return Term{}, err
		}
		if !datatype.IsIRI() {
			return Term{}, p.errf("datatype must be an IRI")
		}
		return TypedLiteral(text, datatype.Value), nil
	}
	return String(text), nil
}

// stringEscapes are the letters a backslash may precede in a string literal.
const stringEscapes = `nrtbf\"'uU`

// readUnicodeEscape reads the hex digits of a \u (four) or \U (eight) escape
// whose letter esc was just consumed.
func (p *parser) readUnicodeEscape(esc byte) (rune, error) {
	width := 4
	if esc == 'U' {
		width = 8
	}
	if len(p.src)-p.pos < width {
		return 0, p.errf("truncated unicode escape")
	}
	var value rune
	for i := 0; i < width; i++ {
		digit, ok := hexDigit(p.peek())
		if !ok {
			return 0, p.errf("invalid unicode escape")
		}
		p.next()
		value = value<<4 | rune(digit)
	}
	return value, nil
}

func hexDigit(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

func (p *parser) readWhile(keep func(rune) bool) string {
	start := p.pos
	for !p.eof() {
		r := rune(p.peek())
		if !keep(r) {
			break
		}
		p.next()
	}
	return p.src[start:p.pos]
}

// resolveIRI resolves a relative reference against base as RFC 3986 section 5.2
// does, on the text as written; a base with no hierarchy has it appended.
func resolveIRI(base, ref string) string {
	scheme := strings.IndexAny(base, ":/?#")
	if scheme <= 0 || base[scheme] != ':' || !strings.HasPrefix(base[scheme+1:], "/") {
		return base + ref
	}
	base, _, _ = strings.Cut(base, "#")
	stem, baseQuery, _ := strings.Cut(base, "?")
	root := scheme + 1
	if strings.HasPrefix(stem[root:], "//") {
		if slash := strings.Index(stem[root+2:], "/"); slash >= 0 {
			root += 2 + slash
		} else {
			root = len(stem)
		}
	}
	rest, fragment, hasFragment := strings.Cut(ref, "#")
	path, query, hasQuery := strings.Cut(rest, "?")
	out := stem[:root]
	switch {
	case path == "":
		out = stem
		if !hasQuery && baseQuery != "" {
			query, hasQuery = baseQuery, true
		}
	case strings.HasPrefix(path, "//"):
		authority, rooted, hasPath := strings.Cut(path[2:], "/")
		out = stem[:scheme+1] + "//" + authority
		if hasPath {
			out += removeDotSegments("/" + rooted)
		}
	case strings.HasPrefix(path, "/"):
		out += removeDotSegments(path)
	case root == len(stem):
		out += removeDotSegments("/" + path)
	default:
		out += removeDotSegments(stem[root:strings.LastIndex(stem, "/")+1] + path)
	}
	if hasQuery {
		out += "?" + query
	}
	if hasFragment {
		out += "#" + fragment
	}
	return out
}

// removeDotSegments drops the "." and ".." segments of a path (RFC 3986 section 5.2.4).
func removeDotSegments(path string) string {
	var kept []string
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		last := i == len(segments)-1
		switch segment {
		case ".":
			if last {
				kept = append(kept, "")
			}
		case "..":
			if len(kept) > 1 {
				kept = kept[:len(kept)-1]
			}
			if last {
				kept = append(kept, "")
			}
		default:
			kept = append(kept, segment)
		}
	}
	if len(kept) == 1 && kept[0] == "" && strings.HasPrefix(path, "/") {
		return "/"
	}
	return strings.Join(kept, "/")
}
