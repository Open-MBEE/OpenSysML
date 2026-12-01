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
	// Markdown is set for a Markdown link; Angle for one written between angle
	// brackets; Verbatim when the document writes Text as it is, with no escape.
	Markdown, Angle, Verbatim bool
}

// ProseReferences gathers the names the links of rep's prose body write, each with its scope
// and its segments placed in the document text reads; none for a body no plan reads. The
// error is the one a body that does not parse is refused with, and body is then its text.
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
	links := proseLinks{resolver: resolver, rep: rep, text: text, body: body, offsets: offsets, origin: decl.BodySpan.Offset, markdown: markdown}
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
		link := ProseReference{Destination: source.Span{Offset: base, Len: len(written)}, Text: written, Markdown: p.markdown}
		at := []int(nil)
		target := strings.TrimSpace(run.Destination)
		if p.markdown {
			link.Text, at = markup.ReadDestination(written)
			link.Angle = run.Written.Start > 0 && p.body[run.Written.Start-1] == '<'
		}
		link.Verbatim = link.Text == written
		// The scheme a Markdown destination opens with is no part of the target.
		scheme := len(link.Text) - len(target)
		if scheme < 0 || link.Text[scheme:] != target {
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

// destination gathers the names of one link's target, as the plan reads it: those of a target
// that names an element, else the document qualifying a section path. place gives where the
// destination spells, and the document writes, a span of the target.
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

// place moves the segments of a name read from a target to where the document writes
// them and returns where the destination spells them; nil when one is not spelled there,
// bare or as a quoted name.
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
