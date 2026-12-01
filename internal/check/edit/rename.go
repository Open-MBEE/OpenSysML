package edit

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/check/passes/kit"
	"github.com/Open-MBEE/OpenSysML/internal/ir/docplan"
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
	occurrences, elsewhere := m.renameOccurrences(r, sem, sym, ident)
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
	delimited, err := m.delimitedDestinations(i, op, occurrences)
	if err != nil {
		return nil, err
	}
	out := make([]splice, 0, len(occurrences)+1)
	declaration := splice{span: ident.NameSpan, text: op.NewName, opIndex: i, target: op.Target}
	if sym.DocName != m.Source.Name() {
		declaration.doc = sym.DocName
	}
	out = append(out, declaration)
	for _, occ := range occurrences {
		if occ.link != nil && delimited[destinationOf(occ)] {
			continue
		}
		sp := splice{span: occ.Span(), text: op.NewName, opIndex: i, target: op.Target}
		if occ.doc != m.Source.Name() {
			sp.doc = occ.doc
		}
		out = append(out, sp)
	}
	for _, occ := range occurrences {
		if occ.link == nil || !delimited[destinationOf(occ)] {
			continue
		}
		delimited[destinationOf(occ)] = false
		sp := m.delimitedSplice(i, op, occ, occurrences)
		if occ.doc != m.Source.Name() {
			sp.doc = occ.doc
		}
		out = append(out, sp)
	}
	return out, nil
}

// occurrence is a reference a rename rewrites and the document it is written in;
// link is set for a name a prose body's link writes.
type occurrence struct {
	RenameOccurrence
	doc  string
	link *docplan.ProseReference
}

// bareBreakers are the characters a Markdown destination holds only between angle brackets.
const bareBreakers = " \t()<>"

// proseDestination names a prose link's destination by its document and where it starts.
type proseDestination struct {
	doc    string
	offset int
}

func destinationOf(occ occurrence) proseDestination {
	return proseDestination{doc: occ.doc, offset: occ.link.Destination.Offset}
}

// delimitedDestinations names the Markdown destinations the new name cannot be written
// in as it is: each is rewritten whole, between angle brackets.
func (m Model) delimitedDestinations(i int, op Operation, occurrences []occurrence) (map[proseDestination]bool, error) {
	out := map[proseDestination]bool{}
	for _, occ := range occurrences {
		if occ.link == nil {
			continue
		}
		breakers := "<>"
		if occ.link.Bare {
			breakers = bareBreakers
		}
		if !strings.ContainsAny(op.NewName, breakers+"\r\n") {
			continue
		}
		if strings.ContainsAny(op.NewName, "\r\n") {
			return nil, &Error{Failure: FailureInvalidName, OperationIndex: i,
				Message: fmt.Sprintf("new name %q spans lines, which the link to %s in a prose body of %s cannot write", op.NewName, op.Target, occ.doc)}
		}
		out[destinationOf(occ)] = true
	}
	return out, nil
}

// delimitedSplice rewrites the whole destination occ is written in, between angle
// brackets, with every occurrence in it renamed.
func (m Model) delimitedSplice(i int, op Operation, occ occurrence, occurrences []occurrence) splice {
	span := occ.link.Destination
	written := m.currentText()(occ.doc, span)
	name := strings.NewReplacer("<", `\<`, ">", `\>`).Replace(op.NewName)
	var parts []source.Span
	for _, other := range occurrences {
		if other.link != nil && other.doc == occ.doc && other.link.Destination == span {
			parts = append(parts, other.Span())
		}
	}
	sort.Slice(parts, func(a, b int) bool { return parts[a].Offset > parts[b].Offset })
	for _, part := range parts {
		at := part.Offset - span.Offset
		written = written[:at] + name + written[at+part.Len:]
	}
	if occ.link.Bare {
		written = "<" + written + ">"
	}
	return splice{span: span, text: written, opIndex: i, target: op.Target}
}

// renameOccurrences returns every reference spelling sym's declared name in the
// documents the edit may rewrite, the edited one first and each in source order,
// and names the declarations of the documents it may not rewrite that spell it.
// A reference written with the short name is left alone: the rename does not
// change the short name. The LSP applies the same rule through
// Workspace.NameReferencesTo.
func (m Model) renameOccurrences(r *resolve.Resolver, sem *semantics.Model, sym *symbols.Symbol, ident ast.Identification) ([]occurrence, []Referrer) {
	var out []occurrence
	var elsewhere []Referrer
	text := m.currentText()
	for _, doc := range m.workspaceDocuments() {
		root, rootScope, ok := m.documentRoot(doc)
		if !ok {
			continue
		}
		_, rewritable := m.inDocument(doc)
		seen := map[int]bool{}
		seenReferrers := map[ast.Node]bool{}
		var found []occurrence
		refs := resolve.References(root, rootScope)
		links := map[*ast.QualifiedName]*docplan.ProseReference{}
		for _, link := range m.proseReferences(r, sem, rootScope, text) {
			links[link.QN] = &link
			refs = append(refs, link.Reference)
		}
		for _, ref := range refs {
			if ref.QN == nil {
				continue
			}
			r.ResolveReference(ref)
			for part, segment := range ref.QN.Parts {
				if isDeclaration(doc, segment.Span, sym) || segment.Text != ident.Name ||
					seen[segment.Span.Offset] {
					continue
				}
				// A segment written as an alias name reads the alias membership, so
				// renaming the alias rewrites it and renaming the target does not.
				seg, ok := r.PartName(ref.QN, part)
				if !ok || !symbols.SameElement(NameWritten(sem, seg), sym) {
					continue
				}
				seen[segment.Span.Offset] = true
				if rewritable {
					found = append(found, occurrence{RenameOccurrence: RenameOccurrence{Ref: ref, Part: part}, doc: doc, link: links[ref.QN]})
					continue
				}
				referrer, ok := m.referrer(doc, ref, segment.Span.Offset)
				if ok && !seenReferrers[referrer.node] {
					seenReferrers[referrer.node] = true
					elsewhere = append(elsewhere, referrer.referrer())
				}
			}
		}
		sort.Slice(found, func(a, b int) bool { return found[a].Span().Offset < found[b].Span().Offset })
		out = append(out, found...)
	}
	sortReferrers(elsewhere)
	return out, elsewhere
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

// proseReferences gathers the names the links of a document's prose bodies write,
// which a document plan resolves as it does the references of the notation.
func (m Model) proseReferences(r *resolve.Resolver, sem *semantics.Model, rootScope *symbols.Scope, text source.Lookup) []docplan.ProseReference {
	ctx := m.Analysis.Context
	if ctx == nil {
		ctx = context.Background()
	}
	var out []docplan.ProseReference
	for _, sym := range kit.Symbols(nil, rootScope) {
		if sym.Kind == symbols.SymbolTextualRepresentation {
			out = append(out, docplan.ProseReferences(ctx, m.Index, sem, r, sym, text)...)
		}
	}
	return out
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
