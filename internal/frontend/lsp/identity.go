package lsp

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/lexer"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
	"github.com/Open-MBEE/OpenSysML/internal/workspace/model"
)

// identityActionKind is the kind of the opt-in identity annotation actions.
const identityActionKind = protocol.CodeActionKindRefactorRewrite

// placeholderProjectID is what a minted ProjectRef binds to until the user
// fills in the repository project.
const placeholderProjectID = "<projectId>"

// identityActions offers, for the declaration whose header the range touches,
// minting an ElementId it lacks and binding an unbound root to a project. An id
// the norm fixes is not lacking, so a library element is never minted for.
func (s *Server) identityActions(name string, doc *model.Document, want source.Span) ([]protocol.CodeAction, error) {
	sym := s.declarationAt(doc, want)
	if sym == nil {
		return nil, nil
	}
	info, ok := s.ws.IdentityOf(name, sym)
	if !ok {
		return nil, nil
	}
	root := identity.Root(info.Symbol)
	var out []protocol.CodeAction
	if info.Scope == nil && root == info.Symbol {
		out = append(out, protocol.CodeAction{
			Title: fmt.Sprintf("Bind '%s' to a project", sym.Name),
			Kind:  new(identityActionKind),
			Edit:  s.annotationEdit(name, doc, []annotation{projectRef(doc.Content, root)}),
		})
	}
	if info.Annotated || info.Fixed() {
		return out, nil
	}
	id, err := identity.RandomUUID()
	if err != nil {
		return nil, err
	}
	note, ok := elementID(doc.Content, info.Symbol, id)
	if !ok {
		return out, nil
	}
	title := fmt.Sprintf("Annotate '%s' with a minted element id", sym.Name)
	notes := []annotation{note}
	if info.Scope == nil {
		title += fmt.Sprintf(" and bind '%s' to a project", root.Name)
		notes = append([]annotation{projectRef(doc.Content, root)}, notes...)
	}
	out = append(out, protocol.CodeAction{
		Title: title,
		Kind:  new(identityActionKind),
		Edit:  s.annotationEdit(name, doc, notes),
	})
	return out, nil
}

// annotationEdit is the edit writing the annotations, each naming its type so
// that it resolves where the annotation is written.
func (s *Server) annotationEdit(name string, doc *model.Document, notes []annotation) *protocol.WorkspaceEdit {
	for i, note := range notes {
		if s.metaclassHidden(name, note) {
			notes[i].text = identity.Rooted(note.text)
		}
	}
	return workspaceEdit(nameToURI(name), positionsOf(doc), annotate(doc.Content, notes))
}

// metaclassHidden reports whether the plain name of the annotation's type, read
// where the annotation is written, misses the library's metadata definition.
func (s *Server) metaclassHidden(name string, note annotation) bool {
	want, ok := s.ws.ReadQualifiedInDoc(name, note.scope, note.metaclass.rooted)
	if !ok {
		return false
	}
	got, ok := s.ws.ReadQualifiedInDoc(name, note.scope, note.metaclass.plain)
	return !ok || got != want
}

// declarationAt returns the declaration whose header — the text before its
// body, or the whole declaration when it has none — the range lies in, trivia
// and comments at either end of a selection (a whole-line selection) skipped.
func (s *Server) declarationAt(doc *model.Document, want source.Span) *symbols.Symbol {
	at, until := want.Offset, want.End()
	if tokens := trimComments(lexer.TokensIn(doc.Content, want)); len(tokens) > 0 {
		at, until = tokens[0].Span.Offset, tokens[len(tokens)-1].Span.End()
	}
	sym := symbolAtOffset(doc.Scope, at)
	if sym == nil || sym.Decl == nil || s.ws.EnclosingMetadataBody(sym.OwnerScope) != nil {
		return nil
	}
	body, hasBody := identity.BodyOf(doc.Content, sym.DeclSpan)
	end := body.End()
	if hasBody {
		end = body.Offset + 1
	}
	if until > end {
		return nil
	}
	return sym
}

// trimComments drops the regular comments at either end of tokens.
func trimComments(tokens []lexer.Token) []lexer.Token {
	for len(tokens) > 0 && tokens[0].Kind == lexer.RegularComment {
		tokens = tokens[1:]
	}
	for len(tokens) > 0 && tokens[len(tokens)-1].Kind == lexer.RegularComment {
		tokens = tokens[:len(tokens)-1]
	}
	return tokens
}

// annotation is one metadata annotation to write: at the head of a body, or at
// the end of the file when body is empty. Its metaclass is resolved from scope.
type annotation struct {
	body      source.Span
	scope     *symbols.Scope
	metaclass *metaclassName
	text      string
}

// metaclassName is an annotation type's name as written plainly and from the
// global namespace. The nodes are shared: the resolver keeps its answers by node.
type metaclassName struct{ plain, rooted *ast.QualifiedName }

var (
	elementIDType  = newMetaclassName(identity.ElementIdFQN)
	projectRefType = newMetaclassName(identity.ProjectRefFQN)
)

func newMetaclassName(fqn string) *metaclassName {
	segments := strings.Split(fqn, "::")
	name := &metaclassName{plain: ast.QualifiedNameOf(segments...), rooted: ast.QualifiedNameOf(segments...)}
	name.rooted.Global = true
	return name
}

// elementID annotates target inline when it has a body, else by name where that
// name resolves to it; ok is false when nowhere does.
func elementID(content []byte, target *symbols.Symbol, id string) (note annotation, ok bool) {
	if body, hasBody := identity.BodyOf(content, target.DeclSpan); hasBody {
		return annotation{body, target.Scope, elementIDType, identity.ElementIdInline(id)}, true
	}
	within, path := aboutPlaceOf(target)
	about := identity.ElementIdAbout(source.QualifiedNameOf(namesOf(path)), id)
	if within == nil {
		return annotation{scope: identity.Root(target).OwnerScope, metaclass: elementIDType, text: about}, true
	}
	// Of two members of one name, a reference in their owner's body means the first.
	for _, sym := range path {
		if first, _ := sym.OwnerScope.LookupLocal(sym.Name); first != sym {
			return annotation{}, false
		}
	}
	body, hasBody := identity.BodyOf(content, within.DeclSpan)
	return annotation{body, within.Scope, elementIDType, about}, hasBody
}

// aboutPlaceOf is where a declaration is nameable: path, outermost first, leads
// to it from the body of within, or from the end of the file when within is nil.
func aboutPlaceOf(sym *symbols.Symbol) (within *symbols.Symbol, path []*symbols.Symbol) {
	path = []*symbols.Symbol{sym}
	for owner := sym.Owner(); owner != nil; sym, owner = owner, owner.Owner() {
		if !owner.Named() || !symbols.VisibleOutside(sym.Visibility) {
			within = owner
			break
		}
		path = append(path, owner)
	}
	slices.Reverse(path)
	return within, path
}

func namesOf(path []*symbols.Symbol) []string {
	names := make([]string, len(path))
	for i, sym := range path {
		names[i] = sym.Name
	}
	return names
}

// projectRef binds a root declaration, so its qualified name is its own.
func projectRef(content []byte, target *symbols.Symbol) annotation {
	if body, hasBody := identity.BodyOf(content, target.DeclSpan); hasBody {
		return annotation{body, target.Scope, projectRefType, identity.ProjectRefInline(placeholderProjectID)}
	}
	about := identity.ProjectRefAbout(source.NameText(target.Name), placeholderProjectID)
	return annotation{scope: target.OwnerScope, metaclass: projectRefType, text: about}
}

// annotate computes the edits writing the annotations, in order, without
// touching any other text of the file.
func annotate(content []byte, notes []annotation) []diag.Edit {
	var edits []diag.Edit
	var appended []string
	inBody := make(map[source.Span][]string)
	var order []source.Span
	for _, note := range notes {
		if note.body.Len == 0 {
			appended = append(appended, note.text)
			continue
		}
		if _, seen := inBody[note.body]; !seen {
			order = append(order, note.body)
		}
		inBody[note.body] = append(inBody[note.body], note.text)
	}
	for _, body := range order {
		edits = append(edits, identity.InsertInBody(content, body, inBody[body])...)
	}
	if len(appended) > 0 {
		text := strings.Join(appended, "\n") + "\n"
		if len(content) > 0 && content[len(content)-1] != '\n' {
			text = "\n" + text
		}
		edits = append(edits, diag.Insert(len(content), text))
	}
	return edits
}
