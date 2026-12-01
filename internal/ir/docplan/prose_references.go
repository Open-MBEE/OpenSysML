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
	// Destination is the link's whole destination as the document writes it.
	Destination source.Span
	// Bare is set for a Markdown destination written without angle brackets,
	// which holds no space or parenthesis.
	Bare bool
}

// ProseReferences gathers the names the links of rep's prose body write, each with its scope
// and its segments placed in the document text reads; nil for a body no plan reads or parses.
func ProseReferences(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, rep *symbols.Symbol, text source.Lookup) []ProseReference {
	if rep == nil || text == nil || resolver == nil {
		return nil
	}
	decl, ok := rep.Decl.(*ast.TextualRepresentation)
	if !ok || !ReadsBody(index, model, rep) {
		return nil
	}
	language, ok := markup.For(source.StringValue(decl.Language))
	if !ok {
		return nil
	}
	body, offsets := source.CommentBodyOffsets(text(rep.DocName, decl.BodySpan))
	blocks, err := language.Parse(ctx, body)
	if err != nil {
		return nil
	}
	_, markdown := language.(markup.Markdown)
	links := proseLinks{resolver: resolver, rep: rep, text: text, body: body, offsets: offsets, origin: decl.BodySpan.Offset, markdown: markdown}
	for _, block := range blocks {
		links.runs(block.Runs)
		for _, item := range block.Items {
			links.runs(item.Runs)
		}
	}
	return links.refs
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
		if run.Kind != markup.RunRef && run.Kind != markup.RunValue {
			continue
		}
		start, ok := p.destinationStart(run)
		if !ok {
			continue
		}
		if base, ok := p.placed(start, len(run.Destination)); ok {
			p.destination(run, start, base)
		}
	}
}

// destinationStart is where body writes a link's destination, within the link.
func (p *proseLinks) destinationStart(run markup.Run) (int, bool) {
	link := p.body[run.Span.Start:run.Span.Stop]
	if !p.markdown {
		// An AsciiDoc run spans its target.
		at := strings.Index(link, run.Destination)
		return run.Span.Start + at, at >= 0
	}
	written := markup.RefScheme + run.Destination
	if run.Kind == markup.RunValue {
		written = markup.RefScheme + markup.ValuePrefix + run.Destination
	}
	at := strings.LastIndex(link, written)
	return run.Span.Start + at + len(written) - len(run.Destination), at >= 0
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

// destination gathers the names of one destination written at base, as the plan reads it:
// those of a target that names an element, else the document qualifying a section path.
func (p *proseLinks) destination(run markup.Run, start, base int) {
	scheme := 0
	if p.markdown {
		scheme = len(markup.RefScheme)
		if run.Kind == markup.RunValue {
			scheme += len(markup.ValuePrefix)
		}
	}
	link := ProseReference{
		Destination: source.Span{Offset: base - scheme, Len: scheme + len(run.Destination)},
		Bare:        p.markdown && (start-scheme == 0 || p.body[start-scheme-1] != '<'),
	}
	scope := p.rep.OwnerScope
	value, ok := parser.ParseOneExpression(p.rep.DocName, run.Destination)
	if ok && p.namesElement(scope, value) {
		moved := map[*ast.QualifiedName]bool{}
		for _, ref := range resolve.ExpressionReferences(scope, value) {
			if ref.QN == nil {
				continue
			}
			if !moved[ref.QN] {
				moved[ref.QN] = true
				for i := range ref.QN.Parts {
					ref.QN.Parts[i].Span.Offset += base
				}
			}
			p.add(link, ref)
		}
		return
	}
	if run.Kind == markup.RunValue {
		return
	}
	// A section link: only the document qualifying the path names an element.
	if name, isName := refQualifiedName(value); ok && isName {
		if len(name.Parts) > 1 {
			for i := range name.Parts {
				name.Parts[i].Span.Offset += base
			}
			p.add(link, resolve.Reference{Scope: scope, QN: &ast.QualifiedName{Global: name.Global, Parts: name.Parts[:len(name.Parts)-1]}})
		}
		return
	}
	qualifier, _ := splitSectionPath(run.Destination)
	if qualifier == nil {
		return
	}
	at := base
	if qualifier.Global {
		at += len("::")
	}
	for i := range qualifier.Parts {
		qualifier.Parts[i].Span = source.Span{Offset: at, Len: len(qualifier.Parts[i].Text)}
		at += len(qualifier.Parts[i].Text) + len("::")
	}
	p.add(link, resolve.Reference{Scope: scope, QN: qualifier})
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

// add keeps a reference whose every segment the document spells where it is
// placed, bare or as a quoted name.
func (p *proseLinks) add(link ProseReference, ref resolve.Reference) {
	for _, part := range ref.QN.Parts {
		written := p.text(p.rep.DocName, part.Span)
		if written != part.Text && !(len(written) > 1 && strings.HasPrefix(written, "'") && strings.HasSuffix(written, "'")) {
			return
		}
	}
	link.Reference = ref
	p.refs = append(p.refs, link)
}
