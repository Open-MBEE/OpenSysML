package edit

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan/markup"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// renameSplices are the byte ranges a rename rewrites: the declaration's name
// token and every reference to it in this source and in every other document
// the edit may rewrite. A rename that would capture or shadow another name, or
// that a document the edit may not rewrite refers to, is refused.
func (m Model) renameSplices(i int, op Operation, sym *symbols.Symbol) ([]splice, error) {
	ident, ok := symbols.DeclIdent(sym.Decl)
	if !ok || ident.Name == "" || ident.NameSpan.Len == 0 {
		return nil, &Error{
			Failure:        FailureNotNamed,
			OperationIndex: i,
			Message: fmt.Sprintf("%s declares no name of its own to rename"+
				" (a shorthand redefinition names the feature it redefines)", op.Target),
		}
	}
	if err := checkName(i, op.NewName); err != nil {
		return nil, err
	}
	r, sem := m.resolver()
	occurrences, elsewhere, unread := m.renameOccurrences(r, sem, sym, ident)
	if unread != nil {
		unread.OperationIndex = i
		return nil, unread
	}
	if len(elsewhere) > 0 {
		return nil, referencedElsewhere(i, m.Source.Name(), op.Target, elsewhere)
	}
	checked := make([]RenameOccurrence, 0, len(occurrences))
	for _, occ := range occurrences {
		checked = append(checked, occ.RenameOccurrence)
	}
	if c := CheckRename(r, sem, sym, ident.Name, op.NewName, checked); c != nil {
		e := &Error{Failure: FailureInvalidName, OperationIndex: i, Message: c.Error()}
		if c.Site != "" {
			e.Referrers = []Referrer{{Name: c.Site, Document: occurrences[c.Occurrence].doc}}
			e.Referring = referring(m.Source.Name(), e.Referrers)
		}
		return nil, e
	}
	in := [][]string{placeOf(m.Index, sym.DocName, ident.NameSpan.Offset)}
	for _, occ := range occurrences {
		in = append(in, placeOf(m.Index, cmp.Or(occ.doc, m.Source.Name()), occ.Span().Offset))
	}
	m.places.renamed(sym, ident.Name, op.NewName, in)
	declaration := splice{span: ident.NameSpan, text: op.NewName, opIndex: i, target: op.Target}
	if sym.DocName != m.Source.Name() {
		declaration.doc = sym.DocName
	}
	ctx := m.Analysis.Context
	if ctx == nil {
		ctx = context.Background()
	}
	written, err := occurrenceSplices(ctx, m.currentText(), m.Source.Name(), i, op, occurrences)
	if err != nil {
		return nil, err
	}
	return append([]splice{declaration}, written...), nil
}

// occurrenceSplices are the byte ranges writing op's new name at occurrences (a Markdown link that
// escapes by its whole destination), read through text; a link that cannot follow refuses the rename.
func occurrenceSplices(ctx context.Context, text source.Lookup, own string, i int, op Operation, occurrences []occurrence) ([]splice, error) {
	rewritten := map[proseDestination]bool{}
	out := make([]splice, 0, len(occurrences))
	for _, occ := range occurrences {
		if rewritten[destinationOf(occ)] {
			continue
		}
		if occ.link != nil && strings.ContainsAny(op.NewName, "\n\r") {
			return nil, &Error{OperationIndex: i, Failure: FailureRenameReferenced, Message: fmt.Sprintf(
				"a prose body in %s links %s, and a link cannot write a name holding a line break", occ.doc, op.Target)}
		}
		sp := splice{span: occ.Span(), text: op.NewName, opIndex: i, target: op.Target}
		if occ.link != nil && !inPlace(occ.link, op.NewName) {
			rewritten[destinationOf(occ)] = true
			sp.span, sp.text = occ.link.Destination, rewrittenDestination(op.NewName, occ, occurrences)
		}
		if occ.doc != own {
			sp.doc = occ.doc
		}
		out = append(out, sp)
	}
	if err := asciiDocReadsBack(ctx, text, own, i, op, occurrences, out); err != nil {
		return nil, err
	}
	return out, nil
}

// RenameSite is one name a rename rewrites, in the document Doc it is written in; Link
// is set for a name a prose body's link writes.
type RenameSite struct {
	RenameOccurrence
	Doc  string
	Link *docplan.ProseReference
}

// RenameEdit replaces the bytes at Span of document Doc with Text.
type RenameEdit struct {
	Doc  string
	Span source.Span
	Text string
}

// RenameEdits are the replacements Apply writes for a rename's references, for a caller indexing
// the sites itself; text reads their documents. A prose link that cannot follow refuses the rename.
func RenameEdits(ctx context.Context, text source.Lookup, target, newName string, sites []RenameSite) ([]RenameEdit, error) {
	occurrences := make([]occurrence, 0, len(sites))
	for _, site := range sites {
		occurrences = append(occurrences, occurrence{RenameOccurrence: site.RenameOccurrence, doc: site.Doc, link: site.Link})
	}
	splices, err := occurrenceSplices(ctx, text, "", 0, Rename(target, newName), occurrences)
	if err != nil {
		return nil, err
	}
	out := make([]RenameEdit, 0, len(splices))
	for _, sp := range splices {
		out = append(out, RenameEdit{Doc: sp.doc, Span: sp.span, Text: sp.text})
	}
	return out, nil
}

// ProseUnread is the refusal of a rename of name that a prose body of doc may link and
// that does not parse: the link would not follow the rename.
func ProseUnread(doc, name string, err error) *Error {
	return &Error{Failure: FailureRenameReferenced, Message: fmt.Sprintf(
		"a prose body in %s links %s and cannot be read (%v): the link would not follow the rename",
		doc, name, err)}
}

// asciiDocReadsBack refuses a rename an AsciiDoc link would not follow: the converter must
// read the renamed target where the rewritten body writes that link, whatever its other links read.
func asciiDocReadsBack(ctx context.Context, text source.Lookup, own string, i int, op Operation, occurrences []occurrence, splices []splice) error {
	checked := map[proseDestination]bool{}
	links := map[proseDestination][]occurrence{}
	var order []proseDestination
	for _, occ := range occurrences {
		if occ.link == nil || occ.link.Markdown || checked[destinationOf(occ)] {
			continue
		}
		checked[destinationOf(occ)] = true
		body := proseDestination{doc: occ.doc, offset: occ.link.Body.Offset}
		if _, ok := links[body]; !ok {
			order = append(order, body)
		}
		links[body] = append(links[body], occ)
	}
	for _, body := range order {
		comment := text(body.doc, bodyOf(occurrences, body))
		before, err := docplan.AsciiDocTargets(ctx, comment)
		if err != nil {
			return asciiDocUnread(ctx, i, op, body.doc, err)
		}
		inBody := make([]splice, 0, len(splices))
		for _, sp := range splices {
			at := sp.span.Offset - body.offset
			if sp.document(own) == body.doc && at >= 0 && at+sp.span.Len <= len(comment) {
				inBody = append(inBody, sp)
			}
		}
		sort.Slice(inBody, func(a, b int) bool { return inBody[a].span.Offset > inBody[b].span.Offset })
		for _, sp := range inBody {
			at := sp.span.Offset - body.offset
			comment = comment[:at] + sp.text + comment[at+sp.span.Len:]
		}
		read, err := docplan.AsciiDocTargets(ctx, comment)
		if err != nil || len(read) != len(before) {
			return asciiDocUnread(ctx, i, op, body.doc, err)
		}
		for _, occ := range links[body] {
			// The link is the same one of the body's links before and after, by its place among them.
			was := occ.link.Destination.Offset - body.offset
			nth := slices.IndexFunc(before, func(t docplan.AsciiDocTarget) bool { return t.At == was })
			want := strings.TrimSpace(renamedText(op.NewName, occ, occurrences))
			start, stop := rewrittenSpan(occ.link.Destination, inBody)
			if nth < 0 || read[nth].Target != want || read[nth].At < start-body.offset || read[nth].At >= stop-body.offset {
				return asciiDocUnread(ctx, i, op, body.doc, nil)
			}
		}
	}
	return nil
}

// asciiDocUnread is the refusal of a rename whose rewritten AsciiDoc body does not read
// its links as the rename wrote them, or the context's error when the conversion was stopped.
func asciiDocUnread(ctx context.Context, i int, op Operation, doc string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	reason := ""
	if err != nil {
		reason = fmt.Sprintf(" (%v)", err)
	}
	return &Error{OperationIndex: i, Failure: FailureRenameReferenced, Message: fmt.Sprintf(
		"a prose body in %s links %s, and its AsciiDoc link would not read the renamed target%s", doc, op.Target, reason)}
}

// rewrittenSpan is where span lies once splices are applied: a splice before it moves
// it, one inside it or covering it resizes it.
func rewrittenSpan(span source.Span, splices []splice) (start, stop int) {
	start, stop = span.Offset, span.Offset+span.Len
	for _, sp := range splices {
		delta := len(sp.text) - sp.span.Len
		switch end := sp.span.Offset + sp.span.Len; {
		case end <= span.Offset && sp.span.Offset < span.Offset:
			start, stop = start+delta, stop+delta
		case sp.span.Offset >= span.Offset && end <= span.Offset+span.Len:
			stop += delta
		}
	}
	return start, stop
}

// bodyOf is the comment of the prose body that body names.
func bodyOf(occurrences []occurrence, body proseDestination) source.Span {
	for _, occ := range occurrences {
		if occ.link != nil && occ.doc == body.doc && occ.link.Body.Offset == body.offset {
			return occ.link.Body
		}
	}
	return source.Span{}
}

// occurrence is a reference a rename rewrites and the document it is written in;
// link is set for a name a prose body's link writes.
type occurrence struct {
	RenameOccurrence
	doc  string
	link *docplan.ProseReference
}

// proseDestination names a prose link's destination by its document and where it
// starts; a notation reference has none.
type proseDestination struct {
	doc    string
	offset int
}

func destinationOf(occ occurrence) proseDestination {
	if occ.link == nil {
		return proseDestination{}
	}
	return proseDestination{doc: occ.doc, offset: occ.link.Destination.Offset}
}

// inPlace reports whether name replaces a segment of a prose link where it is written:
// not in a Markdown destination that escapes a character or would have to for name.
func inPlace(link *docplan.ProseReference, name string) bool {
	if !link.Markdown {
		return true
	}
	return link.Verbatim && markup.WriteDestination(name, link.Angle) == name
}

// rewrittenDestination is the whole Markdown destination occ is written in, with every
// occurrence in it renamed, as Markdown writes it.
func rewrittenDestination(name string, occ occurrence, occurrences []occurrence) string {
	return markup.WriteDestination(renamedText(name, occ, occurrences), occ.link.Angle)
}

// renamedText is the destination occ's link spells with every occurrence in it renamed.
func renamedText(name string, occ occurrence, occurrences []occurrence) string {
	var parts []source.Span
	for _, other := range occurrences {
		if destinationOf(other) == destinationOf(occ) {
			parts = append(parts, other.link.Parts[other.Part])
		}
	}
	sort.Slice(parts, func(a, b int) bool { return parts[a].Offset > parts[b].Offset })
	text := occ.link.Text
	for _, part := range parts {
		text = text[:part.Offset] + name + text[part.Offset+part.Len:]
	}
	return text
}

// renameOccurrences returns every reference spelling sym's declared name in the
// documents the edit may rewrite, the edited one first and each in source order,
// and names the declarations of the documents it may not rewrite that spell it.
// A reference written with the short name is left alone: the rename does not
// change the short name. The LSP applies the same rule through
// Workspace.NameReferencesTo.
func (m Model) renameOccurrences(r *resolve.Resolver, sem *semantics.Model, sym *symbols.Symbol, ident ast.Identification) ([]occurrence, []Referrer, *Error) {
	var out []occurrence
	var elsewhere []Referrer
	text := m.currentText()
	for _, doc := range m.workspaceDocuments() {
		found, referrers, unread := m.renameOccurrencesIn(r, sem, sym, ident, doc, text)
		if unread != nil {
			return nil, nil, unread
		}
		out = append(out, found...)
		elsewhere = append(elsewhere, referrers...)
	}
	sortReferrers(elsewhere)
	return out, elsewhere, nil
}

// renameOccurrencesIn is renameOccurrences over one document: its references in source order where
// the edit may rewrite it, and the declarations spelling the name where it may not.
func (m Model) renameOccurrencesIn(r *resolve.Resolver, sem *semantics.Model, sym *symbols.Symbol, ident ast.Identification, doc string, text source.Lookup) ([]occurrence, []Referrer, *Error) {
	root, rootScope, ok := m.documentRoot(doc)
	if !ok {
		return nil, nil, nil
	}
	_, rewritable := m.inDocument(doc)
	refs := resolve.References(root, rootScope)
	links := map[*ast.QualifiedName]*docplan.ProseReference{}
	prose, unread := m.proseReferences(r, sem, rootScope, text, sym)
	if unread != nil {
		return nil, nil, unread
	}
	for _, link := range prose {
		links[link.QN] = &link
		refs = append(refs, link.Reference)
	}
	spelling := renameSpelling{m: m, r: r, sem: sem, sym: sym, name: ident.Name, doc: doc, rewritable: rewritable,
		links: links, seen: map[int]bool{}, seenReferrers: map[ast.Node]bool{}}
	for _, ref := range refs {
		if ref.QN != nil {
			r.ResolveReference(ref)
			spelling.note(ref)
		}
	}
	found := spelling.found
	sort.Slice(found, func(a, b int) bool { return found[a].Span().Offset < found[b].Span().Offset })
	return found, spelling.elsewhere, nil
}

// renameSpelling gathers the references of one document spelling the declared name of sym.
type renameSpelling struct {
	m          Model
	r          *resolve.Resolver
	sem        *semantics.Model
	sym        *symbols.Symbol
	name, doc  string
	rewritable bool
	links      map[*ast.QualifiedName]*docplan.ProseReference

	seen          map[int]bool
	seenReferrers map[ast.Node]bool
	found         []occurrence
	elsewhere     []Referrer
}

// note records the segments of ref that spell the name: an occurrence to rewrite, or the
// declaration referring by it where the document may not be rewritten.
func (s *renameSpelling) note(ref resolve.Reference) {
	for part, segment := range ref.QN.Parts {
		if isDeclaration(s.doc, segment.Span, s.sym) || segment.Text != s.name || s.seen[segment.Span.Offset] {
			continue
		}
		// A segment written as an alias name reads the alias membership, so
		// renaming the alias rewrites it and renaming the target does not.
		seg, ok := s.r.PartName(ref.QN, part)
		if !ok || !symbols.SameElement(NameWritten(s.sem, seg), s.sym) {
			continue
		}
		s.seen[segment.Span.Offset] = true
		if s.rewritable {
			s.found = append(s.found, occurrence{RenameOccurrence: RenameOccurrence{Ref: ref, Part: part}, doc: s.doc, link: s.links[ref.QN]})
			continue
		}
		referrer, ok := s.m.referrer(s.doc, ref, segment.Span.Offset)
		if ok && !s.seenReferrers[referrer.node] {
			s.seenReferrers[referrer.node] = true
			s.elsewhere = append(s.elsewhere, referrer.referrer())
		}
	}
}

// currentText reads the notation of every document as the edit holds it: the
// documents it may rewrite from their sources, the others through Text.
func (m Model) currentText() source.Lookup {
	sources := map[string]*source.SourceFile{}
	for _, name := range m.workspaceDocuments() {
		if doc, ok := m.inDocument(name); ok {
			sources[name] = doc.Source
		}
	}
	return source.TextOf(sources, m.Text)
}

// proseReferences gathers the names the links of a document's prose bodies write. A body
// that does not parse and links sym's name refuses the rename: the link is not followed.
func (m Model) proseReferences(r *resolve.Resolver, sem *semantics.Model, rootScope *symbols.Scope, text source.Lookup, sym *symbols.Symbol) ([]docplan.ProseReference, *Error) {
	ctx := m.Analysis.Context
	if ctx == nil {
		ctx = context.Background()
	}
	var out []docplan.ProseReference
	for _, rep := range kit.Symbols(nil, rootScope) {
		if rep.Kind != symbols.SymbolTextualRepresentation {
			continue
		}
		refs, body, err := docplan.ProseReferences(ctx, m.Index, sem, r, rep, text)
		if err != nil && docplan.LinksWrite(body, sym.Name) {
			return nil, ProseUnread(rep.DocName, sym.Name, err)
		}
		out = append(out, refs...)
	}
	return out, nil
}

// NameWritten is the element whose declared name a segment naming sym spells: sym, or the
// feature one declaring no name takes its name from (KerML 1.1 §8.3.3.3), which a rename rewrites.
func NameWritten(sem *semantics.Model, sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || !sym.EffectiveName() {
		return sym
	}
	if from := sem.NameSourceOf(sym); from != nil {
		return from
	}
	return sym
}

// renameable is the declaration an operation renames: in this model's document,
// or in the one a rename is stated DeclaredIn (a view renames what it draws from any document).
func (m Model) renameable(i int, op Operation) (*symbols.Symbol, error) {
	var sym *symbols.Symbol
	var err error
	if op.Kind == OpRename && op.DeclarationDoc != "" {
		sym, err = m.element(i, op)
	} else {
		sym, err = m.target(i, op)
	}
	if err != nil && op.Kind == OpRename {
		sym, err = m.renameTarget(i, op, err)
	}
	return sym, err
}

// renameTarget is the declaration a rename names when no declaration answers
// to its target: a qualified path reaching an inherited member through the
// owner a rendering draws it under, as a Layout about that member states it,
// renames the declaration the member resolves to. The path's own failure
// stands when it leads nowhere.
func (m Model) renameTarget(i int, op Operation, err error) (*symbols.Symbol, error) {
	var refusal *Error
	if !errors.As(err, &refusal) || refusal.Failure != FailureUnknownTarget || op.Target == "" {
		return nil, err
	}
	names, ok := source.QualifiedNameSegments(op.Target)
	if !ok || len(names) < 2 {
		return nil, err
	}
	owner, ownerErr := m.declaredOnceIn(i, source.QualifiedNameOf(names[:len(names)-1]), "")
	if ownerErr != nil {
		return nil, err
	}
	_, sem := m.resolver()
	member, ok := sem.LookupMember(owner, names[len(names)-1])
	if !ok {
		return nil, err
	}
	if member.DocName != m.Source.Name() && member.DocName != op.DeclarationDoc {
		return nil, &Error{
			Failure:        FailureUnknownTarget,
			OperationIndex: i,
			Message:        fmt.Sprintf("%q is declared in %s, not in this model's source", op.Target, docLabel(member.DocName)),
		}
	}
	return member, nil
}
