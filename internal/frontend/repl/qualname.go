package repl

import (
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/frontend/symbolfacts"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// parsedName is what parseName reads from a command's name text.
type parsedName struct {
	name string
	// qualified reports a name of several segments; one segment holding `::`
	// inside its quotes is not.
	qualified bool
	// segments are the name's segments, each as the index registers it.
	segments []string
	ok       bool
}

// plainName is a name spelled as the symbol index registers it: the notation
// parsed, so a quoted segment ('My Pkg') keeps its text and loses its quotes.
// It reports false for text that is no name, which the caller then uses as
// typed.
func plainName(text string) (string, bool) {
	p := parseName(text)
	return p.name, p.ok
}

// parseName reads a name as plainName does, and whether it was qualified.
func parseName(text string) parsedName {
	segments, ok := nameSegments(text)
	if !ok {
		return parsedName{}
	}
	return parsedName{name: strings.Join(segments, "::"), qualified: len(segments) > 1, segments: segments, ok: true}
}

// nameSegments reads a name's segments as the index registers them, a quoted
// segment to its text; false for text that is no name or has an empty segment.
func nameSegments(text string) ([]string, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, false
	}
	p := parser.New(source.New("name", []byte(text)))
	expr := p.ParseExpression()
	if len(p.Diagnostics) > 0 || p.Offset() != len(text) {
		return nil, false
	}
	ref, ok := expr.(*ast.FeatureReference)
	if !ok || ref.Name == nil || ref.Name.Global {
		return nil, false
	}
	segments := make([]string, 0, len(ref.Name.Parts))
	for _, part := range ref.Name.Parts {
		if part.Text == "" {
			return nil, false
		}
		segments = append(segments, part.Text)
	}
	return segments, len(segments) > 0
}

// notationName is a qualified name spelled as the notation writes it, so a name
// the prompt prints can be typed back into a command. It is the one rule every
// surface quotes with, `%render` included.
func notationName(fqn string) string {
	return source.QualifiedNameText(fqn)
}

// heldName is the name an object of sym is held under: fqn, the name the index registers
// sym under, as an identity (naming.DeclaredNames), so `P::'a::b'` and the path `P::a::b` are two.
func heldName(sym *symbols.Symbol, fqn string) string {
	return naming.DeclaredNames(fqn, symbols.NameChain(sym))
}

// heldSegments are the names a held name joins, each as the index registers it.
func heldSegments(held string) []string {
	segments := naming.Segments(held)
	for i, segment := range segments {
		segments[i] = naming.Unquote(segment)
	}
	return segments
}

// heldOwner is the held name of what owns the member a held name ends in; false for one segment.
func heldOwner(held string) (string, bool) {
	segments := naming.Segments(held)
	if len(segments) < 2 {
		return "", false
	}
	return strings.Join(segments[:len(segments)-1], "::"), true
}

// heldDeclaration is the declaration an object is held under by a held name.
func (s *Session) heldDeclaration(held string) *symbols.Symbol {
	idx := s.browseIndex()
	if idx == nil {
		return nil
	}
	segments := heldSegments(held)
	plain := strings.Join(segments, "::")
	if plain == held {
		// No segment is quoted, so none holds `::`: of declarations registered alike,
		// the path is meant.
		for _, sym := range symbolfacts.SpelledBy(idx.LookupQualified(plain), segments) {
			if idx.GetFQN(sym) == plain {
				return sym
			}
		}
		return idx.Declaring(plain)
	}
	for _, sym := range symbolfacts.SpelledBy(idx.LookupQualified(plain), segments) {
		if heldName(sym, idx.GetFQN(sym)) == held {
			return sym
		}
	}
	return nil
}

// declaredName spells the name an object is held under from its declaration, segment by
// segment, as the notation writes it.
func (s *Session) declaredName(held string) string {
	if sym := s.heldDeclaration(held); sym != nil {
		return declarationNotation(sym)
	}
	return source.QualifiedNameOf(heldSegments(held))
}

// declarationNotation spells a declaration's qualified name as the notation
// writes it, each owner and the name itself quoted on its own where needed.
func declarationNotation(sym *symbols.Symbol) string {
	segments := []string{source.NameText(sym.Name)}
	for scope := sym.OwnerScope; scope != nil && scope.Owner() != nil; scope = scope.Owner().OwnerScope {
		segments = append(segments, source.NameText(scope.Owner().Name))
	}
	slices.Reverse(segments)
	return strings.Join(segments, "::")
}
