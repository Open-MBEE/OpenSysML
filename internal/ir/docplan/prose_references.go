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

// ProseReferences gathers the names the links of rep's prose body write, each with its scope
// and its segments placed in the document text reads; nil for a body no plan reads or parses.
func ProseReferences(ctx context.Context, index *symbols.Index, model *semantics.Model, resolver *resolve.Resolver, rep *symbols.Symbol, text source.Lookup) []resolve.Reference {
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
	links := proseLinks{resolver: resolver, rep: rep, text: text, body: body, offsets: offsets, origin: decl.BodySpan.Offset}
	for _, block := range blocks {
		links.runs(language, block.Runs)
		for _, item := range block.Items {
			links.runs(language, item.Runs)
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
	refs     []resolve.Reference
}

func (p *proseLinks) runs(language markup.Parser, runs []markup.Run) {
	for _, run := range runs {
		if run.Kind != markup.RunRef && run.Kind != markup.RunValue {
			continue
		}
		start, ok := destinationStart(language, p.body[run.Span.Start:run.Span.Stop], run)
		if !ok {
			continue
		}
		start += run.Span.Start
		base, ok := p.placed(start, len(run.Destination))
		if !ok {
			continue
		}
		p.destination(run.Destination, base)
	}
}

// destinationStart is where a link's destination is written in the link's own text.
func destinationStart(language markup.Parser, link string, run markup.Run) (int, bool) {
	if _, markdown := language.(markup.Markdown); markdown {
		written := markup.RefScheme + run.Destination
		if run.Kind == markup.RunValue {
			written = markup.RefScheme + markup.ValuePrefix + run.Destination
		}
		at := strings.LastIndex(link, written)
		return at + len(written) - len(run.Destination), at >= 0
	}
	// An AsciiDoc run spans its target, or a macro writing the target ahead of the label.
	open := strings.IndexAny(link, "[<") + 1
	open += len(link[open:]) - len(strings.TrimLeft(link[open:], "<"))
	at := strings.Index(link[open:], run.Destination)
	return open + at, at >= 0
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

// destination gathers the names of one destination written at base: those of its
// target expression, or the document qualifying a section path that is no expression.
func (p *proseLinks) destination(destination string, base int) {
	scope := p.rep.OwnerScope
	value, ok := parser.ParseOneExpression(p.rep.DocName, destination)
	if !ok {
		qualifier, _ := splitSectionPath(destination)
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
		p.add(resolve.Reference{Scope: scope, QN: qualifier})
		return
	}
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
		// A name resolving to no element may name a section of the document its qualifier names.
		if _, resolved := p.resolver.ResolveReference(ref); !resolved && ref.Chain == nil && len(ref.QN.Parts) > 1 {
			ref.QN = &ast.QualifiedName{Global: ref.QN.Global, Parts: ref.QN.Parts[:len(ref.QN.Parts)-1]}
		}
		p.add(ref)
	}
}

// add keeps a reference whose every segment the document spells where it is placed.
func (p *proseLinks) add(ref resolve.Reference) {
	for _, part := range ref.QN.Parts {
		if p.text(p.rep.DocName, part.Span) != part.Text {
			return
		}
	}
	p.refs = append(p.refs, ref)
}
