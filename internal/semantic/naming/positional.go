package naming

import (
	"maps"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/identity"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/resolve"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/semantics"
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/source"
)

// Document is one document of an index: its source, the tree the index was
// built from, and its root scope.
type Document struct {
	File  *source.SourceFile
	Root  *ast.RootNamespace
	Scope *symbols.Scope
}

// PositionalIdentities names the declared symbols of docs that no qualified
// identity names (identifies reports those), by their position: `Owner::@N`.
func PositionalIdentities(index *symbols.Index, docs []Document, identifies func(*symbols.Symbol) bool) (map[*symbols.Symbol]string, map[string]*symbols.Symbol) {
	if index == nil || identifies == nil {
		return map[*symbols.Symbol]string{}, map[string]*symbols.Symbol{}
	}
	res := resolve.New(index)
	model := semantics.NewModel(res)
	res.SetModel(model)
	return positionalIdentities(docs, res, model, true, identifies)
}

// PositionalIdentitiesResolved uses a resolver and model whose documents are
// already resolved, so deriving identities cannot change a later rendering.
func PositionalIdentitiesResolved(index *symbols.Index, docs []Document, res *resolve.Resolver, model *semantics.Model, identifies func(*symbols.Symbol) bool) (map[*symbols.Symbol]string, map[string]*symbols.Symbol) {
	if index == nil || res == nil || model == nil || identifies == nil {
		return map[*symbols.Symbol]string{}, map[string]*symbols.Symbol{}
	}
	return positionalIdentities(docs, res, model, false, identifies)
}

// LibraryPositional names the unnamed declarations of every library document of the frozen index,
// each document's text from read, over one resolution of them all.
func LibraryPositional(index *symbols.Index, read func(name string) ([]byte, error)) (map[*symbols.Symbol]string, error) {
	res := resolve.New(index)
	res.Unhinted = true
	model := semantics.NewModel(res)
	res.SetModel(model)
	identifies := func(sym *symbols.Symbol) bool { return index.QualifiedIdentity(sym) != "" }
	out := make(map[*symbols.Symbol]string)
	for _, name := range index.Documents() {
		if !index.IsLibraryDocument(name) {
			continue
		}
		doc, ok, err := LibraryDocument(index, name, read)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		res.ResolveDocument(name, doc.Root)
		named, _ := PositionalIdentitiesResolved(index, []Document{doc}, res, model, identifies)
		maps.Copy(out, named)
	}
	return out, nil
}

// LibraryDocument is the library document name as PositionalIdentities reads it; false for one
// restored from its interface record, which has no tree to take positions from.
func LibraryDocument(index *symbols.Index, name string, read func(name string) ([]byte, error)) (Document, bool, error) {
	scope := index.DocumentRoot(name)
	if scope == nil {
		return Document{}, false, nil
	}
	root, ok := scope.Node().(*ast.RootNamespace)
	if !ok || root == nil {
		return Document{}, false, nil
	}
	content, err := read(name)
	if err != nil {
		return Document{}, false, err
	}
	return Document{File: source.New(name, content), Root: root, Scope: scope}, true, nil
}

func positionalIdentities(docs []Document, res *resolve.Resolver, model *semantics.Model, resolveDocs bool, identifies func(*symbols.Symbol) bool) (map[*symbols.Symbol]string, map[string]*symbols.Symbol) {
	positional := make(map[*symbols.Symbol]string)
	byPositional := make(map[string]*symbols.Symbol)
	candidates := make(map[string]map[*symbols.Symbol]bool)
	// A model of several documents names each one's unnamed roots under it.
	build := Build
	if len(docs) > 1 {
		build = BuildInModel
	}
	for _, doc := range docs {
		positionalCandidatesOf(doc, build, res, model, resolveDocs, identifies, candidates)
	}
	for _, candidate := range acceptedPositional(candidates) {
		sym := candidate.sym
		owner := sym.Owner()
		// A start marker's name is that of the member it starts at, so its position alone names it.
		if sym.Named() && !sym.EffectiveName() && !symbols.IsFirstMarker(sym) {
			if owner == nil || positional[owner] == "" {
				continue
			}
		} else if owner != nil && !identifies(owner) && positional[owner] == "" {
			continue
		}
		positional[sym] = candidate.name
		byPositional[candidate.name] = sym
	}
	return positional, byPositional
}

type positionalCandidate struct {
	name string
	sym  *symbols.Symbol
}

// positionalCandidatesOf records, under each name the document derives, the
// symbols claiming it.
func positionalCandidatesOf(doc Document, build func(*source.SourceFile, *ast.RootNamespace, *semantics.Model, *identity.Table) (*Table, error), res *resolve.Resolver, model *semantics.Model, resolveDocs bool, identifies func(*symbols.Symbol) bool, candidates map[string]map[*symbols.Symbol]bool) {
	if doc.File == nil || doc.Root == nil || doc.Scope == nil {
		return
	}
	if resolveDocs {
		res.ResolveDocument(doc.File.Name(), doc.Root)
	}
	names, err := build(doc.File, doc.Root, model, identity.BuildDeclared(model, res, doc.Scope))
	if err != nil {
		return
	}
	index := res.Index()
	seen := make(map[*symbols.Scope]bool)
	var walk func(*symbols.Scope)
	walk = func(current *symbols.Scope) {
		if current == nil || seen[current] {
			return
		}
		seen[current] = true
		for _, sym := range current.AllMembers() {
			if !positionalSymbol(sym, doc.File.Name(), identifies) {
				continue
			}
			// A name derived from the feature the symbol implicitly redefines (`Check::obj`) is one
			// the index resolves to nothing; an `@N` address is apart from a declared `'@N'`.
			name, ok := names.FQN[sym.Decl]
			if !ok || !IsPositionalIdentity(name) && len(index.LookupQualified(name)) != 0 {
				continue
			}
			if candidates[name] == nil {
				candidates[name] = make(map[*symbols.Symbol]bool)
			}
			candidates[name][sym] = true
		}
		for _, child := range current.Children() {
			walk(child)
		}
	}
	walk(doc.Scope)
}

// positionalSymbol reports a declared symbol of the document that no
// qualified identity names.
func positionalSymbol(sym *symbols.Symbol, docName string, identifies func(*symbols.Symbol) bool) bool {
	if sym == nil || sym.DocName != docName || sym.Implied() || identifies(sym) || sym.Decl == nil {
		return false
	}
	return !sym.Named() || sym.EffectiveName() || sym.Owner() != nil
}

// acceptedPositional is every name exactly one symbol claims, shallowest
// first and then by name.
func acceptedPositional(candidates map[string]map[*symbols.Symbol]bool) []positionalCandidate {
	accepted := make([]positionalCandidate, 0, len(candidates))
	for name, claims := range candidates {
		if len(claims) != 1 {
			continue
		}
		for sym := range claims {
			accepted = append(accepted, positionalCandidate{name: name, sym: sym})
		}
	}
	slices.SortFunc(accepted, func(a, b positionalCandidate) int {
		aDepth, bDepth := len(Segments(a.name)), len(Segments(b.name))
		if aDepth < bDepth {
			return -1
		}
		if aDepth > bDepth {
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	return accepted
}
