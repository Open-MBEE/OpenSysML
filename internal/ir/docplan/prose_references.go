package docplan

import (
	"context"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// ProseReference is one name a prose body's link writes, placed in its document.
type ProseReference struct {
	resolve.Reference
	// Destination is where the document writes the link's destination, between
	// the angle brackets of a Markdown destination that has them.
	Destination source.Span
	// Text is the destination those bytes spell, and Parts where it spells each
	// segment of the name.
	Text  string
	Parts []source.Span
	// Body is the comment of the prose body the link is in.
	Body source.Span
	// Markdown is set for a Markdown link; Angle for one written between angle
	// brackets; Verbatim when the document writes Text as it is, with no escape.
	Markdown, Angle, Verbatim bool
}

// ProseReferences gathers the names the links of rep's prose body write, placed in the
// document text reads; a body that does not parse gives its text and the parse error.
func ProseReferences(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, rep *symbols.Symbol, text source.Lookup) (refs []ProseReference, body string, err error) {
	if rep == nil || text == nil || resolver == nil {
		return nil, "", nil
	}
	decl, ok := rep.Decl.(*ast.TextualRepresentation)
	if !ok || !ReadsBody(index, model, rep) {
		return nil, "", nil
	}
	language, ok := markup.For(source.StringValue(decl.Language))
	if !ok {
		return nil, "", nil
	}
	body, offsets := source.CommentBodyOffsets(text(rep.DocName, decl.BodySpan))
	blocks, err := language.Parse(ctx, body)
	if err != nil {
		return nil, body, err
	}
	_, markdown := language.(markup.Markdown)
	links := proseLinks{resolver: resolver, rep: rep, text: text, body: body, offsets: offsets, origin: decl.BodySpan.Offset, comment: decl.BodySpan, markdown: markdown}
	for _, block := range blocks {
		links.runs(block.Runs)
		for _, item := range block.Items {
			links.runs(item.Runs)
		}
	}
	return links.refs, "", nil
}

// proseLinks gathers the references of one body: origin is where its raw text
// starts in the document, and offsets places each byte of body in that text.
type proseLinks struct {
	resolver *resolve.Resolver
	rep      *symbols.Symbol
	text     source.Lookup
	body     string
	offsets  []int
	origin   int
	comment  source.Span
	markdown bool
	refs     []ProseReference
}

func (p *proseLinks) runs(runs []markup.Run) {
	for _, run := range runs {
		if (run.Kind != markup.RunRef && run.Kind != markup.RunValue) || run.Written.Stop <= run.Written.Start {
			continue
		}
		written := p.body[run.Written.Start:run.Written.Stop]
		base, ok := p.placed(run.Written.Start, len(written))
		if !ok {
			continue
		}
		link := ProseReference{Destination: source.Span{Offset: base, Len: len(written)}, Text: written, Body: p.comment, Markdown: p.markdown}
		at := []int(nil)
		target := strings.TrimSpace(run.Destination)
		if p.markdown {
			link.Text, at = markup.ReadDestination(written)
			link.Angle = run.Written.Start > 0 && p.body[run.Written.Start-1] == '<'
		}
		link.Verbatim = link.Text == written
		// The scheme a Markdown destination opens with is no part of the target.
		scheme := len(strings.TrimRight(link.Text, " \t")) - len(target)
		if scheme < 0 || link.Text[scheme:scheme+len(target)] != target {
			continue
		}
		p.destination(run.Kind, link, target, func(part source.Span) (decoded, placed source.Span) {
			decoded = source.Span{Offset: scheme + part.Offset, Len: part.Len}
			start, stop := decoded.Offset, decoded.Offset+decoded.Len
			if at != nil {
				start, stop = at[start], at[stop]
			}
			return decoded, source.Span{Offset: base + start, Len: stop - start}
		})
	}
}

// placed is the document offset of n body bytes from start, when they are
// written without a break: a destination the comment's line prefix splits is not.
func (p *proseLinks) placed(start, n int) (int, bool) {
	if start < 0 || start+n >= len(p.offsets) {
		return 0, false
	}
	for i := 1; i <= n; i++ {
		if p.offsets[start+i] != p.offsets[start]+i {
			return 0, false
		}
	}
	return p.origin + p.offsets[start], true
}

// destination gathers the names of one link's target as the plan reads it: an element's, else
// a section path's document. place gives where a span of the target is spelled and written.
func (p *proseLinks) destination(kind markup.RunKind, link ProseReference, target string, place func(source.Span) (decoded, placed source.Span)) {
	scope := p.rep.OwnerScope
	value, ok := parser.ParseOneExpression(p.rep.DocName, target)
	if ok && p.namesElement(scope, value) {
		seen := map[*ast.QualifiedName][]source.Span{}
		for _, ref := range resolve.ExpressionReferences(scope, value) {
			if ref.QN == nil {
				continue
			}
			if _, ok := seen[ref.QN]; !ok {
				seen[ref.QN] = p.place(link.Text, ref.QN, place)
			}
			p.add(link, ref, seen[ref.QN])
		}
		return
	}
	if kind == markup.RunValue {
		return
	}
	// A section link: only the document qualifying the path names an element.
	if name, isName := refQualifiedName(value); ok && isName {
		if len(name.Parts) > 1 {
			qualifier := &ast.QualifiedName{Global: name.Global, Parts: name.Parts[:len(name.Parts)-1]}
			p.add(link, resolve.Reference{Scope: scope, QN: qualifier}, p.place(link.Text, qualifier, place))
		}
		return
	}
	qualifier, _ := splitSectionPath(target)
	if qualifier == nil {
		return
	}
	at := 0
	if qualifier.Global {
		at += len("::")
	}
	for i := range qualifier.Parts {
		qualifier.Parts[i].Span = source.Span{Offset: at, Len: len(qualifier.Parts[i].Text)}
		at += len(qualifier.Parts[i].Text) + len("::")
	}
	p.add(link, resolve.Reference{Scope: scope, QN: qualifier}, p.place(link.Text, qualifier, place))
}

// place moves a name's segments to where the document writes them and returns where the
// destination spells them; nil when one is not spelled there, bare or as a quoted name.
func (p *proseLinks) place(text string, name *ast.QualifiedName, place func(source.Span) (decoded, placed source.Span)) []source.Span {
	parts := make([]source.Span, len(name.Parts))
	spelled := true
	for i := range name.Parts {
		decoded, placed := place(name.Parts[i].Span)
		parts[i] = decoded
		name.Parts[i].Span = placed
		if decoded.Offset < 0 || decoded.Offset+decoded.Len > len(text) {
			spelled = false
			continue
		}
		written := text[decoded.Offset : decoded.Offset+decoded.Len]
		if written != name.Parts[i].Text && !(len(written) > 1 && strings.HasPrefix(written, "'") && strings.HasSuffix(written, "'")) {
			spelled = false
		}
	}
	if !spelled {
		return nil
	}
	return parts
}

// namesElement reports whether a target expression names an element, as the
// plan resolves it before it reads the destination as a section path.
func (p *proseLinks) namesElement(scope *symbols.Scope, value ast.Node) bool {
	if reference, ok := value.(*ast.FeatureReference); ok {
		value = reference.Name
	}
	if access, ok := value.(*ast.MetadataAccessExpr); ok && access.Ref != nil {
		value = access.Ref
	}
	switch target := value.(type) {
	case *ast.FeatureChainExpr:
		resolved, ok := p.resolver.ResolveTarget(scope, target)
		return ok && resolved != nil
	case *ast.QualifiedName:
		resolved, ok := p.resolver.ResolveQualified(scope, target)
		return ok && resolved != nil
	}
	return false
}

// add keeps a reference whose segments the destination spells at parts.
func (p *proseLinks) add(link ProseReference, ref resolve.Reference, parts []source.Span) {
	if parts == nil {
		return
	}
	link.Reference = ref
	link.Parts = parts
	p.refs = append(p.refs, link)
}

// AsciiDocTarget is the target a model link of an AsciiDoc body reads and where the
// comment writes it; At is negative for a target the body does not write as it is read.
type AsciiDocTarget struct {
	Target string
	At     int
}

// AsciiDocTargets is the model links an AsciiDoc body reads, given the comment that writes it.
func AsciiDocTargets(ctx context.Context, comment string) ([]AsciiDocTarget, error) {
	body, offsets := source.CommentBodyOffsets(comment)
	blocks, err := markup.AsciiDoc{}.Parse(ctx, body)
	if err != nil {
		return nil, err
	}
	var targets []AsciiDocTarget
	gather := func(runs []markup.Run) {
		for _, run := range runs {
			if run.Kind != markup.RunRef && run.Kind != markup.RunValue {
				continue
			}
			at := -1
			if run.Written.Stop > run.Written.Start && run.Written.Start < len(offsets) {
				at = offsets[run.Written.Start]
			}
			targets = append(targets, AsciiDocTarget{Target: strings.TrimSpace(run.Destination), At: at})
		}
	}
	for _, block := range blocks {
		gather(block.Runs)
		for _, item := range block.Items {
			gather(item.Runs)
		}
	}
	return targets, nil
}

// LinksWrite reports whether a link of a body that does not parse may write name, bare or
// quoted, in the destination that follows a link opener, read up to what closes its form.
func LinksWrite(body, name string) bool {
	quoted := source.UnrestrictedNameText(name)
	for _, opener := range []string{markup.RefScheme, "<<", "xref:"} {
		for at := 0; ; {
			i := strings.Index(body[at:], opener)
			if i < 0 {
				break
			}
			before := strings.TrimRight(body[:at+i], " \t\r\n")
			at += i + len(opener)
			rest, macro := body[at:], false
			if opener == markup.RefScheme {
				rest, macro = cutMacro(rest)
			}
			if opener == markup.RefScheme && !macro && !startsDestination(before) {
				continue
			}
			// A Markdown destination may write `<`, `>`, `(` and `)` escaped.
			destinations := []string{writtenDestination(rest, closersOf(opener, before, macro))}
			if macro {
				destinations = macroTargets(destinations[0])
			} else if opener == markup.RefScheme {
				destinations[0] = strings.TrimPrefix(destinations[0], markup.ValuePrefix)
			}
			for _, destination := range destinations {
				read, _ := markup.ReadDestination(destination)
				if strings.Contains(destination, quoted) || strings.Contains(read, quoted) || writesBare(destination, name) {
					return true
				}
			}
		}
	}
	return false
}

// cutMacro is rest after the opening of an AsciiDoc `ref[` or `value[` macro, when it starts with one.
func cutMacro(rest string) (string, bool) {
	for _, form := range []string{"ref[", "value["} {
		if after, ok := strings.CutPrefix(rest, form); ok {
			return after, true
		}
	}
	return rest, false
}

const attributeNameBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-"

// macroTargets is the attributes of a macro's list that may be its target: the first
// one when it is written without a name, and every one named `target`.
func macroTargets(list string) []string {
	var targets []string
	quote, start := byte(0), 0
	for i := 0; i <= len(list); i++ {
		switch {
		case i < len(list) && quote != 0:
			if list[i] == quote {
				quote = 0
			}
			continue
		case i < len(list) && (list[i] == '\'' || list[i] == '"'):
			quote = list[i]
			continue
		case i < len(list) && list[i] != ',':
			continue
		}
		attribute, first := list[start:i], start == 0
		start = i + 1
		name, value, named := strings.Cut(attribute, "=")
		name = strings.TrimSpace(name)
		switch {
		case named && name == "target":
			targets = append(targets, value)
		case named && name != "" && strings.Trim(name, attributeNameBytes) == "":
		case first:
			targets = append(targets, attribute)
		}
	}
	return targets
}

// startsDestination reports whether a Markdown destination may start after before:
// an inline link's `(`, an angle bracket, or a link reference definition's `]:`.
func startsDestination(before string) bool {
	return strings.HasSuffix(before, "(") || strings.HasSuffix(before, "<") || strings.HasSuffix(before, "]:")
}

// closersOf is the bytes that end the destination after opener: a macro's or a cross
// reference's label, an angle destination's bracket, else a bare destination's first blank.
func closersOf(opener, before string, macro bool) string {
	switch {
	case opener == "<<":
		return ",>"
	case opener == "xref:":
		return " \t["
	case macro:
		return "]"
	case strings.HasSuffix(before, "<"):
		return ">"
	}
	return " \t)"
}

// writtenDestination is the start of rest up to a line break or the first of closers
// outside a quoted name and unescaped.
func writtenDestination(rest, closers string) string {
	quoted := false
	for i := 0; i < len(rest); i++ {
		switch c := rest[i]; {
		case c == '\\':
			i++
		case c == '\'':
			quoted = !quoted
		case c == '\n', !quoted && strings.IndexByte(closers, c) >= 0:
			return rest[:i]
		}
	}
	return rest
}

// writesBare reports whether destination holds name with no name character on either side.
func writesBare(destination, name string) bool {
	for at := 0; ; at++ {
		i := strings.Index(destination[at:], name)
		if i < 0 {
			return false
		}
		at += i
		stop := at + len(name)
		if (at == 0 || !nameByte(destination[at-1])) && (stop == len(destination) || !nameByte(destination[stop])) {
			return true
		}
	}
}

func nameByte(c byte) bool {
	return c == '_' || c == '\'' || c >= 0x80 || (c|0x20 >= 'a' && c|0x20 <= 'z') || (c >= '0' && c <= '9')
}
