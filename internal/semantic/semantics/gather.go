package semantics

import (
	"sort"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// The names of the shared frames the workspace-wide indexes are built in (see
// Model.shared). A frame is named so Regather can drop it by name when a gather
// it was built from changed; the names cannot be a document's.
const (
	sharedAbout     = "\x00about"
	sharedUnits     = "\x00units"
	sharedDocs      = "\x00docs"
	sharedScalars   = "\x00scalars"
	sharedBaseUnits = "\x00baseUnits"
	sharedFeaturing = "\x00featuring"
)

// docGather is what a workspace-wide index is built from per writable document, collected
// syntactically: its `about` metadata usages, unit candidates and standalone `featuring`s.
type docGather struct {
	about     []*symbols.Symbol
	units     []*symbols.Symbol
	featuring []*symbols.Symbol
	library   bool
}

// gatherOf collects doc's gather from the tree the index holds for it; a
// document the index does not hold gathers nothing.
func (m *Model) gatherOf(doc string) *docGather {
	root := m.resolver.Index().DocumentRoot(doc)
	if root == nil {
		return nil
	}
	g := &docGather{library: m.resolver.Index().IsLibraryDocument(doc)}
	m.collectAbout(root, g, make(map[*symbols.Symbol]bool))
	collectUnitCandidates(root, g)
	collectFeaturing(root, g, make(map[*symbols.Symbol]bool))
	return g
}

// collectFeaturing walks a scope tree for its standalone `featuring f by T;`
// declarations, which state a featuring type away from the feature they give it to.
func collectFeaturing(scope *symbols.Scope, g *docGather, seen map[*symbols.Symbol]bool) {
	if scope == nil {
		return
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym == nil || seen[sym] {
			return true
		}
		seen[sym] = true
		if rel, ok := sym.RelationshipDecl(); ok && rel.Kind == ast.RelFeaturedBy {
			g.featuring = append(g.featuring, sym)
		}
		collectFeaturing(sym.Scope, g, seen)
		return true
	})
}

// collectAbout gathers a scope tree's `about` metadata usages (`metadata : T about x;`, `@T about x;`),
// those of anonymous members and of branch and loop bodies included.
func (m *Model) collectAbout(scope *symbols.Scope, g *docGather, seen map[*symbols.Symbol]bool) {
	if scope == nil {
		return
	}
	scope.ForEachMember(func(sym *symbols.Symbol) bool {
		if sym == nil || seen[sym] {
			return true
		}
		seen[sym] = true
		if sym.Kind == symbols.SymbolMetadataUsage && symbols.AnnotatesOthers(sym.Decl) {
			g.about = append(g.about, sym)
		} else if sym.Recorded() && sym.Facts.Modifiers.Has(symbols.ModAnnotatesOthers) {
			g.about = append(g.about, sym)
		}
		m.collectAbout(sym.Scope, g, seen)
		return true
	})
	// An `if` branch or a loop body is a namespace no symbol owns, reached as a child of the scope it is in.
	for _, child := range scope.Children() {
		if child.BodyLocal() {
			m.collectAbout(child, g, seen)
		}
	}
}

// collectUnitCandidates walks a scope tree's packages for the attribute usages
// they declare, which indexCoherentUnits judges as units.
func collectUnitCandidates(scope *symbols.Scope, g *docGather) {
	for _, sym := range scope.Members() {
		switch sym.Kind {
		case symbols.SymbolPackage, symbols.SymbolNamespace:
			if sym.Scope != nil {
				collectUnitCandidates(sym.Scope, g)
			}
		case symbols.SymbolAttributeUsage, symbols.SymbolReferenceUsage:
			g.units = append(g.units, sym)
		}
	}
}

// gathers returns the per-document gathers, collecting them from every document
// the index holds on first use; Regather keeps them current from then on. The
// frozen documents' `about` usages come from the cache built when they froze.
func (m *Model) gathers() map[string]*docGather {
	if m.docGathers != nil {
		return m.docGathers
	}
	m.docGathers = map[string]*docGather{}
	m.resolver.Untracked(func() {
		idx := m.resolver.Index()
		for _, doc := range idx.Documents() {
			if usages, cached := idx.FrozenAboutUsages(doc); cached {
				m.docGathers[doc] = &docGather{about: usages, featuring: frozenFeaturing(idx, doc), library: true}
				continue
			}
			if g := m.gatherOf(doc); g != nil {
				m.docGathers[doc] = g
			}
		}
	})
	return m.docGathers
}

type frozenFeaturingKey string

// frozenFeaturing is the standalone `featuring`s of a frozen document, walked once for
// every model over the frozen index holding it.
func frozenFeaturing(idx *symbols.Index, doc string) []*symbols.Symbol {
	collect := func() any {
		g := &docGather{}
		collectFeaturing(idx.DocumentRoot(doc), g, make(map[*symbols.Symbol]bool))
		return g.featuring
	}
	holder := idx
	if !holder.Frozen() {
		holder = idx.Base()
	}
	if holder == nil {
		return collect().([]*symbols.Symbol)
	}
	return holder.Derived(frozenFeaturingKey(doc), collect).([]*symbols.Symbol)
}

// gatheredDocs lists the gathered documents in index order.
func (m *Model) gatheredDocs() []string {
	gathers := m.gathers()
	out := make([]string, 0, len(gathers))
	for doc := range gathers {
		out = append(out, doc)
	}
	sort.Strings(out)
	return out
}

// Regather implements resolve.Regatherer: it collects the gathers of the
// documents that changed anew and names the shared frames whose indexes they
// were built into, for the resolver to drop with their dependents.
func (m *Model) Regather(docs map[string]bool) []string {
	if m.docGathers == nil {
		return nil
	}
	changed := map[string]bool{}
	for doc := range docs {
		old, had := m.docGathers[doc]
		g := m.gatherOf(doc)
		if had != (g != nil) {
			changed[sharedDocs] = true
		}
		if len(old.aboutOf()) > 0 || len(g.aboutOf()) > 0 {
			changed[sharedAbout] = true
		}
		if len(old.unitsOf()) > 0 || len(g.unitsOf()) > 0 {
			changed[sharedUnits] = true
		}
		if len(old.featuringOf()) > 0 || len(g.featuringOf()) > 0 {
			changed[sharedFeaturing] = true
		}
		if g == nil {
			delete(m.docGathers, doc)
		} else {
			m.docGathers[doc] = g
		}
	}
	out := make([]string, 0, len(changed))
	for name := range changed {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// Contributors names the workspace documents a reader of the shared state
// called name depends on — those whose gather it is built from — and false
// when name is no shared state of the model's. The scalar and base-unit tables
// are the library's alone and depend on no workspace document.
func (m *Model) Contributors(name string) ([]string, bool) {
	var keep func(*docGather) bool
	switch name {
	case sharedDocs:
		keep = func(*docGather) bool { return true }
	case sharedAbout:
		keep = func(g *docGather) bool { return len(g.aboutOf()) > 0 }
	case sharedUnits:
		keep = func(g *docGather) bool { return len(g.unitsOf()) > 0 }
	case sharedFeaturing:
		keep = func(g *docGather) bool { return len(g.featuringOf()) > 0 }
	case sharedScalars, sharedBaseUnits:
		return nil, true
	default:
		return nil, false
	}
	var out []string
	for doc, g := range m.gathers() {
		if !g.library && keep(g) {
			out = append(out, doc)
		}
	}
	sort.Strings(out)
	return out, true
}

func (g *docGather) aboutOf() []*symbols.Symbol {
	if g == nil {
		return nil
	}
	return g.about
}

func (g *docGather) unitsOf() []*symbols.Symbol {
	if g == nil {
		return nil
	}
	return g.units
}

func (g *docGather) featuringOf() []*symbols.Symbol {
	if g == nil {
		return nil
	}
	return g.featuring
}
