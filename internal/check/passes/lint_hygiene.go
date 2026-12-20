package passes

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// CodeMissingDoc marks a named definition whose body holds no `doc`.
const CodeMissingDoc = "missing-doc"

// CodeNamingConvention marks a definition named with a lower-case initial or a
// usage named with an upper-case one, against the convention of the libraries.
const CodeNamingConvention = "naming-convention"

// CodeEmptyEnum marks an enumeration definition declaring no enumerated value.
const CodeEmptyEnum = "empty-enum"

// ModelHygienePass reports the opt-in lints read off a declaration alone: missing documentation, a name
// against the convention, an empty enumeration, an untyped usage, an unused parameter.
type ModelHygienePass struct{}

// Level reports the syntax level: the declarations as written are all it reads.
func (ModelHygienePass) Level() PassLevel { return LevelSyntax }

func (ModelHygienePass) ElementScoped() { /* marker: per-element gating */ }

// Run checks the declarations of one workspace document.
func (ModelHygienePass) Run(ctx *Context, name string, root *ast.RootNamespace) []diag.Diagnostic {
	if ctx == nil || !ctx.Options.ModelHygiene || ctx.Index == nil || root == nil || ctx.Index.IsLibraryDocument(name) {
		return nil
	}
	rootScope := ctx.Index.DocumentRoot(name)
	if rootScope == nil {
		return nil
	}
	c := &hygieneLint{ctx: ctx, doc: name}
	// A KerML feature is typed and parameterized by other rules than a SysML usage.
	sysml := ctx.Kind != source.KindKerML
	classifiers := kermlClassifiers(ctx, rootScope)
	// The conjugate a port definition implies holds that definition too, so
	// the walk reaches it in both scopes: a declaration is judged once.
	seen := map[ast.Node]bool{}
	for _, at := range kit.ScopedNodes(ctx, rootScope) {
		if seen[at.Node] {
			continue
		}
		seen[at.Node] = true
		switch n := at.Node.(type) {
		case *ast.Definition:
			if ctx.DownstreamAnchoredIn(n.Span()) {
				continue
			}
			d := typeDeclaration{node: n, ident: n.Ident, noun: definitionNoun(n), hasBody: n.HasBody, members: n.Members}
			c.checkName(d.ident, d.noun, true)
			c.checkDoc(d)
			c.checkEnum(n, d)
			if sysml {
				c.checkParameters(n)
			}
		case *ast.Usage:
			if ctx.DownstreamAnchoredIn(n.Span()) {
				continue
			}
			if !classifiers[n] {
				c.checkName(n.Ident, "usage", false)
				if sysml {
					c.checkTyping(at.Scope, n)
				}
				continue
			}
			d := typeDeclaration{node: n, ident: n.Ident, noun: n.Keyword, hasBody: n.HasBody, members: n.Members}
			c.checkName(d.ident, d.noun, true)
			c.checkDoc(d)
		case *ast.SubstateMember:
			// `state s;` in a state body, which the notation gives no type to write.
			if n.Name != "" && !ctx.DownstreamAnchoredIn(n.Span()) {
				c.reportUntyped("state", n.Name, n.NameSpan)
			}
		}
	}
	return c.diags
}

// typeDeclaration is what the lints read of a declaration of a type: a
// definition, or a KerML classifier, which the parser records as a usage.
type typeDeclaration struct {
	node    ast.Node
	ident   ast.Identification
	noun    string
	hasBody bool
	members []ast.Node
}

// kermlClassifiers is the usage nodes under root declaring a KerML classifier
// (`class C;`, `datatype D;`), which is named and documented as a definition is.
func kermlClassifiers(ctx *Context, root *symbols.Scope) map[*ast.Usage]bool {
	out := map[*ast.Usage]bool{}
	model := ctx.Model()
	for _, sym := range kit.Symbols(ctx, root) {
		if usage, ok := sym.Decl.(*ast.Usage); ok && model.DeclaresKerMLClassifier(sym) {
			out[usage] = true
		}
	}
	return out
}

type hygieneLint struct {
	ctx   *Context
	doc   string
	diags []diag.Diagnostic
}

func (c *hygieneLint) report(code string, span source.Span, fixes []diag.Fix, format string, args ...any) {
	c.diags = append(c.diags, diag.Diagnostic{
		Severity: diag.SeverityWarning,
		Span:     span,
		Message:  fmt.Sprintf(format, args...),
		Code:     code,
		Source:   lintSource,
		Fixes:    fixes,
	})
}

// definitionNoun is how a message calls the definition d: its keywords as written.
func definitionNoun(d *ast.Definition) string {
	keyword := d.Keyword
	if keyword == "" {
		keyword = d.Kind.String()
	}
	if d.HasDefKeyword {
		return keyword + " def"
	}
	return keyword
}

// calledBy is the name a declaration is called by and where it is written:
// its name, or its short name when it declares that alone.
func calledBy(id ast.Identification) (string, source.Span) {
	if id.HasName() || !id.HasShortName() {
		return id.Name, id.NameSpan
	}
	return id.ShortName, id.ShortNameSpan
}

// checkName reports a declared name against the convention for its declaration.
func (c *hygieneLint) checkName(id ast.Identification, noun string, definition bool) {
	name, span := calledBy(id)
	conventional, ok := ConventionalName(name, definition, c.ctx.Kind)
	if !ok {
		return
	}
	initial, style := "a lower-case", "lowerCamelCase"
	if definition {
		initial, style = "an upper-case", "UpperCamelCase"
	}
	c.report(CodeNamingConvention, span, nil,
		"%s %s is named against the convention that a %s name starts with %s letter (%s); rename it to %s",
		noun, name, declarationWord(definition), initial, style, conventional)
}

func declarationWord(definition bool) string {
	if definition {
		return "definition"
	}
	return "usage"
}

// ConventionalName respells name with a definition's upper-case initial or a usage's lower-case one; false when it follows
// that, needs quotes in its language, is a usage's all in capitals or would be respelled as a keyword of either language.
func ConventionalName(name string, definition bool, kind source.Kind) (string, bool) {
	// A buffer with no model extension is read as SysML, as the parser reads it.
	if kind == source.KindUnknown {
		kind = source.KindSysML
	}
	if !source.IsIdentifier(name) || source.IsKeywordIn(name, kind) {
		return "", false
	}
	first := rune(name[0])
	if definition {
		if !unicode.IsLower(first) {
			return "", false
		}
		return string(unicode.ToUpper(first)) + name[1:], true
	}
	if !unicode.IsUpper(first) {
		return "", false
	}
	runes := []rune(name)
	run := 0
	for run < len(runes) && unicode.IsUpper(runes[run]) {
		run++
	}
	if !strings.ContainsFunc(name, unicode.IsLower) {
		return "", false
	}
	// An acronym keeps its last capital as the initial of the word after it.
	if run > 1 && run < len(runes) && unicode.IsLower(runes[run]) {
		run--
	}
	conventional := strings.ToLower(string(runes[:run])) + string(runes[run:])
	if source.IsKeyword(conventional) {
		return "", false
	}
	return conventional, true
}

// bodyOpening is where the `{` of a memberless body sits in its declaration's
// text: the last one lexed, a brace written in a note not being one. -1 when none.
func bodyOpening(text string) int {
	open := -1
	lx := lexer.New(source.New("<declaration>", []byte(text)))
	for tok := lx.Next(); tok.Kind != lexer.EOF; tok = lx.Next() {
		if tok.Kind == lexer.LBrace {
			open = tok.Span.Offset
		}
	}
	return open
}

// checkDoc reports a named definition whose body holds no documentation.
func (c *hygieneLint) checkDoc(d typeDeclaration) {
	name, span := calledBy(d.ident)
	if name == "" {
		return
	}
	for _, member := range d.members {
		if _, ok := kit.UnwrapMembership(member).(*ast.Documentation); ok {
			return
		}
	}
	subject := "this element"
	if source.IsIdentifier(name) {
		subject = name
	}
	c.report(CodeMissingDoc, span,
		c.bodyFix("Add a documentation stub", d, "doc /* TODO: describe "+subject+" */"),
		"%s %s has no documentation; add a `doc` comment to its body saying what it is", d.noun, name)
}

// checkEnum reports an enumeration definition declaring no enumerated value.
func (c *hygieneLint) checkEnum(def *ast.Definition, d typeDeclaration) {
	if def.Kind != ast.DefEnumeration {
		return
	}
	taken := map[string]bool{}
	for _, member := range d.members {
		switch m := kit.UnwrapMembership(member).(type) {
		case *ast.Usage:
			if m.Kind == ast.UsageEnumeration {
				return
			}
			taken[m.Ident.Name], taken[m.Ident.ShortName] = true, true
		case *ast.Definition:
			taken[m.Ident.Name], taken[m.Ident.ShortName] = true, true
		}
	}
	label, span := calledBy(d.ident)
	if label == "" {
		span, label = source.Span{Offset: d.node.Span().Offset}, "this enumeration definition"
	}
	placeholder := "value1"
	for n := 2; taken[placeholder]; n++ {
		placeholder = fmt.Sprintf("value%d", n)
	}
	c.report(CodeEmptyEnum, span,
		c.bodyFix("Add a placeholder enumerated value", d, "enum "+placeholder+";"),
		"%s declares no enumerated value, so nothing typed by it can hold one; declare its values", label)
}

// bodyFix is the fix writing statement as the first member of d's body, which
// it opens when d ends in `;`; none when the document's text is unreadable.
func (c *hygieneLint) bodyFix(title string, d typeDeclaration, statement string) []diag.Fix {
	if c.ctx.Source == nil {
		return nil
	}
	span := d.node.Span()
	text := c.ctx.Source(c.doc, span)
	var edit diag.Edit
	switch {
	case !d.hasBody && strings.HasSuffix(text, ";"):
		edit = diag.Replace(source.Span{Offset: span.End() - 1, Len: 1}, " { "+statement+" }")
	case d.hasBody && strings.HasSuffix(text, "}") && len(d.members) > 0:
		first := d.members[0].Span().Offset
		if before := first - span.Offset; before < 0 || before > len(text) || !strings.Contains(text[:before], "\n") {
			// A body opened on the declaration's line keeps the statement on it.
			edit = diag.Insert(first, statement+" ")
			break
		}
		edit = diag.InsertLine(first, statement)
	case d.hasBody && strings.HasSuffix(text, "}"):
		open := bodyOpening(text)
		if open >= 0 && strings.TrimSpace(text[open+1:len(text)-1]) == "" {
			edit = diag.Replace(source.Span{Offset: span.Offset + open + 1, Len: len(text) - open - 2}, " "+statement+" ")
			break
		}
		// The body holds comments only: the statement goes after them.
		if deeper, ok := closingLineIndent(text, open); ok {
			edit = diag.InsertLine(span.End()-1, deeper+statement)
			break
		}
		edit = diag.Insert(span.End()-1, statement+" ")
	default:
		return nil
	}
	return []diag.Fix{{Title: title, Edits: []diag.Edit{edit}}}
}

// closingLineIndent is how far a member's line is indented beyond the `}` ending
// text, when that brace has its line to itself: as the body's last written line is.
func closingLineIndent(text string, open int) (string, bool) {
	closing := strings.LastIndexByte(text, '\n') + 1
	indent := text[closing : len(text)-1]
	if closing == 0 || strings.Trim(indent, " \t") != "" {
		return "", false
	}
	for end := closing - 1; end > open; {
		start := strings.LastIndexByte(text[:end], '\n') + 1
		line := strings.TrimRight(text[start:end], "\r")
		if start > open && strings.Trim(line, " \t") != "" {
			written := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
			if deeper, ok := strings.CutPrefix(written, indent); ok {
				return deeper, true
			}
			break
		}
		end = start - 1
	}
	// No line of the body gives its indentation: one level.
	if strings.Contains(indent, "\t") {
		return "\t", true
	}
	return "    ", true
}
