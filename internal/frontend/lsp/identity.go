package lsp

import (
	"fmt"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/syntax/diag"

	"go.lsp.dev/protocol"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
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
	uri := nameToURI(name)
	var out []protocol.CodeAction
	if info.Scope == nil && root == info.Symbol {
		out = append(out, protocol.CodeAction{
			Title: fmt.Sprintf("Bind '%s' to a project", sym.Name),
			Kind:  new(identityActionKind),
			Edit:  workspaceEdit(uri, positionsOf(doc), annotate(doc.Content, []annotation{projectRef(root)})),
		})
	}
	if info.Annotated || info.Fixed() {
		return out, nil
	}
	id, err := identity.RandomUUID()
	if err != nil {
		return nil, err
	}
	title := fmt.Sprintf("Annotate '%s' with a minted element id", sym.Name)
	notes := []annotation{elementID(info.Symbol, info.FQN, id)}
	if info.Scope == nil {
		title += fmt.Sprintf(" and bind '%s' to a project", root.Name)
		notes = append([]annotation{projectRef(root)}, notes...)
	}
	out = append(out, protocol.CodeAction{
		Title: title,
		Kind:  new(identityActionKind),
		Edit:  workspaceEdit(uri, positionsOf(doc), annotate(doc.Content, notes)),
	})
	return out, nil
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

// annotation is one metadata annotation to write: inline in the target's body
// when it has one, else standalone (about-form) at the end of the file.
type annotation struct {
	target *symbols.Symbol
	inline string
	about  string
}

func elementID(target *symbols.Symbol, fqn, id string) annotation {
	path := source.QualifiedNameText(fqn)
	return annotation{target: target, inline: identity.ElementIdInline(id), about: identity.ElementIdAbout(path, id)}
}

// projectRef binds a root declaration, so its qualified name is its own.
func projectRef(target *symbols.Symbol) annotation {
	path := source.NameText(target.Name)
	return annotation{
		target: target,
		inline: identity.ProjectRefInline(placeholderProjectID),
		about:  identity.ProjectRefAbout(path, placeholderProjectID),
	}
}

// annotate computes the edits writing the annotations, in order, without
// touching any other text of the file.
func annotate(content []byte, notes []annotation) []diag.Edit {
	var edits []diag.Edit
	var appended []string
	inline := make(map[*symbols.Symbol][]string)
	var order []*symbols.Symbol
	for _, note := range notes {
		if _, hasBody := identity.BodyOf(content, note.target.DeclSpan); !hasBody {
			appended = append(appended, note.about)
			continue
		}
		if _, seen := inline[note.target]; !seen {
			order = append(order, note.target)
		}
		inline[note.target] = append(inline[note.target], note.inline)
	}
	for _, target := range order {
		body, _ := identity.BodyOf(content, target.DeclSpan)
		edits = append(edits, identity.InsertInBody(content, body, inline[target])...)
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
