package symbolfacts

import (
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/naming"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/parser"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// LookupNamed resolves a symbol ID written in either spelling: the quoted,
// notation-legal form a model author writes ('My Pkg'::Car), or the unquoted
// spelling the index records (My Pkg::Car), which keeps working as it did.
// Model elements come before library homonyms: an ID naming both denotes the
// model's own element, which is what the client asked about.
func LookupNamed(idx *symbols.Index, id string) []*symbols.Symbol {
	segments := NameSegments(id)
	if syms := SpelledBy(idx.LookupQualified(id), segments); len(syms) > 0 {
		return modelFirst(idx, syms)
	}
	if plain := strings.Join(segments, "::"); plain != id {
		return modelFirst(idx, SpelledBy(idx.LookupQualified(plain), segments))
	}
	return nil
}

// SpelledBy keeps the matches of a qualified name whose own names fit its segments: the index
// records a name holding `::` and a path of that spelling alike, and only one of them was written.
func SpelledBy(matches []*symbols.Symbol, segments []string) []*symbols.Symbol {
	kept := matches[:0:0]
	for _, sym := range matches {
		// A start marker bears the name of the member it starts at, which names that member.
		if spells(sym, segments) && !symbols.IsFirstMarker(sym) {
			kept = append(kept, sym)
		}
	}
	return kept
}

// spells reports whether segments name sym: its own name wherever either holds `::`, and its
// owners' too when segments spell the path it is declared at rather than one an import gives it.
func spells(sym *symbols.Symbol, segments []string) bool {
	if sym.OwnerScope == nil {
		return true
	}
	if !symbols.Spells(sym, segments[len(segments)-1]) {
		return false
	}
	owners := symbols.NameChain(sym)
	owners = owners[:len(owners)-1]
	written := segments[:len(segments)-1]
	return strings.Join(owners, "::") != strings.Join(written, "::") || slices.Equal(owners, written)
}

// LookupNamedMember is LookupNamed for an ID the index registers no declaration
// under because its last segments name members the type of the segment before
// them contributes: a member a subtype inherits (Sub::inherited) or one reached
// through a feature's type (Outer::inner::b). Such a name is walked through the
// model's member lookup, so the member a redefinition replaces is answered by
// the redefinition, as a reference in the notation resolves.
func LookupNamedMember(idx *symbols.Index, model *semantics.Model, id string) []*symbols.Symbol {
	if syms := LookupNamed(idx, id); len(syms) > 0 {
		return syms
	}
	// The notation's own segments are walked, so a quoted one holding `::` stays one member.
	if sym, _ := MemberChainSegments(idx, model, NameSegments(id)); sym != nil {
		return []*symbols.Symbol{sym}
	}
	return nil
}

// MemberChain resolves a qualified name, in the unquoted spelling the index
// records, whose later segments are members of the type of the segment before
// them: the longest prefix one declaration answers to is the chain's root, and
// the rest is walked through model's member lookup, which follows typing and
// specialization. A prefix the model declares shadows a library declaration of
// the same name, as the notation resolves the name. The second result is the
// fully-qualified name the member is declared under; nil and "" when no prefix
// is a declaration the rest walks from.
func MemberChain(idx *symbols.Index, model *semantics.Model, name string) (*symbols.Symbol, string) {
	return MemberChainSegments(idx, model, NameSegments(name))
}

// MemberChainSegments is MemberChain over a name already cut into its unquoted
// segments, so one that holds `::` inside its quotes stays one member.
func MemberChainSegments(idx *symbols.Index, model *semantics.Model, segments []string) (*symbols.Symbol, string) {
	if idx == nil || model == nil {
		return nil, ""
	}
	// The longest prefix is tried first, so a nested feature is preferred over
	// the type it happens to share a name with.
	for i := len(segments) - 1; i > 0; i-- {
		sym, ambiguous := soleDeclaration(idx, segments[:i])
		if ambiguous {
			// A shorter prefix would walk into one of the duplicates at random.
			return nil, ""
		}
		if sym == nil {
			continue
		}
		walked := true
		for _, seg := range segments[i:] {
			member, ok := model.LookupMember(sym, seg)
			// A start marker bears the name of the member it starts at and is no member of that name.
			if !ok || member == nil || symbols.IsFirstMarker(member) {
				walked = false
				break
			}
			sym = member
		}
		if !walked {
			continue
		}
		fqn := idx.GetFQN(sym)
		if fqn == "" {
			fqn = strings.Join(segments, "::")
		}
		return sym, fqn
	}
	return nil, ""
}

// soleDeclaration is the one declaration the names of a qualified name denote, the
// model's shadowing the library's; ambiguous when the model declares the name twice.
func soleDeclaration(idx *symbols.Index, names []string) (sym *symbols.Symbol, ambiguous bool) {
	matches := modelFirst(idx, SpelledBy(idx.LookupQualified(strings.Join(names, "::")), names))
	declared := 0
	for declared < len(matches) && !idx.Library(matches[declared]) {
		declared++
	}
	switch {
	case declared == 1, declared == 0 && len(matches) == 1:
		return matches[0], false
	case declared > 1:
		return nil, true
	}
	return nil, false
}

// modelFirst reorders matches so the ones the model declares precede the ones
// standard-library content declares, each group keeping its index order.
func modelFirst(idx *symbols.Index, syms []*symbols.Symbol) []*symbols.Symbol {
	out := make([]*symbols.Symbol, 0, len(syms))
	var lib []*symbols.Symbol
	for _, sym := range syms {
		if idx.Library(sym) {
			lib = append(lib, sym)
			continue
		}
		out = append(out, sym)
	}
	return append(out, lib...)
}

// UnquotedName is the name a notation-legal qualified name states, with the
// quoting of its unrestricted segments removed, or false for an ID the notation
// does not read as one whole name.
func UnquotedName(id string) (string, bool) {
	segments, ok := notationSegments(id)
	if !ok {
		return "", false
	}
	return strings.Join(segments, "::"), true
}

// notationSegments is the segments of a notation-legal qualified name, unquoted.
func notationSegments(id string) ([]string, bool) {
	if id == "" {
		return nil, false
	}
	p := parser.New(source.New("<symbol-id>", []byte(id)))
	expr := p.ParseExpression()
	if len(p.Diagnostics) > 0 || p.Offset() != len(id) {
		return nil, false
	}
	ref, ok := expr.(*ast.FeatureReference)
	if !ok || ref.Name == nil || ref.Name.Global || len(ref.Name.Parts) == 0 {
		return nil, false
	}
	segments := make([]string, 0, len(ref.Name.Parts))
	for _, part := range ref.Name.Parts {
		if part.Text == "" {
			return nil, false
		}
		segments = append(segments, part.Text)
	}
	return segments, true
}

// NameSegments is the segments of a qualified name in either spelling: the
// notation's, or the one the index records, where a name is quoted only to stay
// one segment (naming.DeclaredNames: My Pkg::'a::b').
func NameSegments(id string) []string {
	if segments, ok := notationSegments(id); ok {
		return segments
	}
	segments := naming.Segments(id)
	for i, segment := range segments {
		segments[i] = naming.Unquote(segment)
	}
	return segments
}
