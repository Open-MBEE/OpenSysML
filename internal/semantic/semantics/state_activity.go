package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// StateActivityPackage is the OpenSysML extension library declaring isActive,
// which no standard library file (States.sysml, StatePerformances.kerml) does.
const StateActivityPackage = "StateActivity"

// StateActivityFQN names the extension feature reading a state usage's activity.
const StateActivityFQN = StateActivityPackage + "::isActive"

// IsStateActivity reports whether sym is the StateActivity::isActive feature.
func IsStateActivity(sym *symbols.Symbol) bool {
	return sym != nil && symbols.HasFQN(sym, StateActivityFQN)
}

// FeaturingTypes are the types sym declares itself `featured by` (KerML
// 7.3.4.3), from the recorded facts of a cached library symbol or from its
// declaration.
func (m *Model) FeaturingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	out := m.ownedFeaturingTypes(sym)
	for _, target := range m.StandaloneFeaturingTypes(sym) {
		if !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

// ownedFeaturingTypes returns the types the `featured by` clauses of sym itself name.
func (m *Model) ownedFeaturingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	if sym.Recorded() {
		return m.RecordedRelationshipTargets(sym, ast.RelFeaturedBy)
	}
	var out []*symbols.Symbol
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelFeaturedBy {
			continue
		}
		if target := m.RelationshipTarget(sym, rel); target != nil {
			out = append(out, target)
		}
	}
	return out
}

// StandaloneFeaturingTypes returns the featuring types that `featuring sym by T;`
// declarations anywhere in the workspace give sym, in document then declaration order.
func (m *Model) StandaloneFeaturingTypes(sym *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	for _, featuring := range m.standaloneFeaturingsOf(sym) {
		if !slices.Contains(out, featuring.typ) {
			out = append(out, featuring.typ)
		}
	}
	return out
}

// StandaloneFeaturingType returns the featuring type a standalone `featuring` declaration states.
func (m *Model) StandaloneFeaturingType(featuring *symbols.Symbol) *symbols.Symbol {
	_, typ := m.relationshipMemberEnds(featuring)
	return typ
}

// WorkspaceFeaturedSymbols gives the targets of non-library standalone featurings.
func (m *Model) WorkspaceFeaturedSymbols() []*symbols.Symbol {
	var out []*symbols.Symbol
	gathers := m.gathers()
	for _, doc := range m.gatheredDocs() {
		if gathers[doc].library {
			continue
		}
		for _, rel := range gathers[doc].featuring {
			featured, featuring := m.relationshipMemberEnds(rel)
			if featured != nil && featuring != nil {
				out = append(out, featured)
			}
		}
	}
	return out
}

// StandaloneTypeFeaturings returns the `featuring sym by T;` declarations that feature sym,
// the TypeFeaturing relationships sym does not own, in document then declaration order.
func (m *Model) StandaloneTypeFeaturings(sym *symbols.Symbol) []*symbols.Symbol {
	featurings := m.standaloneFeaturingsOf(sym)
	out := make([]*symbols.Symbol, 0, len(featurings))
	for _, featuring := range featurings {
		out = append(out, featuring.rel)
	}
	return out
}

func (m *Model) standaloneFeaturingsOf(sym *symbols.Symbol) []typeFeaturing {
	if m == nil || sym == nil || m.resolver == nil || m.resolver.Index() == nil {
		return nil
	}
	if m.featuringBuilding != 0 {
		// A round sees only the previous round's answers; its readers cannot memoize them.
		m.resolver.CutShort(m.featuringBuilding)
		return m.standaloneFeaturing.of(sym)
	}
	var index *standaloneFeaturing
	m.shared(sharedFeaturing, func() bool { return m.standaloneFeaturing != nil }, func() {
		index = m.indexStandaloneFeaturing()
	}, func() { m.standaloneFeaturing = nil })
	if index == nil {
		index = m.standaloneFeaturing
	}
	return index.of(sym)
}

// typeFeaturing is one standalone `featuring` declaration and the featuring type it states.
type typeFeaturing struct {
	rel, typ *symbols.Symbol
}

// standaloneFeaturing keys the standalone `featuring` declarations by the feature featured
// and by its declaration, which a re-indexed twin of the feature shares.
type standaloneFeaturing struct {
	bySym  map[*symbols.Symbol][]typeFeaturing
	byDecl map[ast.Node][]typeFeaturing
}

func (f *standaloneFeaturing) of(sym *symbols.Symbol) []typeFeaturing {
	if sym.Decl != nil {
		return f.byDecl[sym.Decl]
	}
	return f.bySym[sym]
}

type typeFeaturingEnds struct {
	featured, featuring *symbols.Symbol
}

func newStandaloneFeaturing(rels []*symbols.Symbol, ends []typeFeaturingEnds) *standaloneFeaturing {
	index := &standaloneFeaturing{bySym: map[*symbols.Symbol][]typeFeaturing{}, byDecl: map[ast.Node][]typeFeaturing{}}
	for i, end := range ends {
		if end.featured == nil {
			continue
		}
		f := typeFeaturing{rel: rels[i], typ: end.featuring}
		index.bySym[end.featured] = append(index.bySym[end.featured], f)
		if end.featured.Decl != nil {
			index.byDecl[end.featured.Decl] = append(index.byDecl[end.featured.Decl], f)
		}
	}
	return index
}

// indexStandaloneFeaturing resolves each round against the previous round's index.
func (m *Model) indexStandaloneFeaturing() *standaloneFeaturing {
	var rels []*symbols.Symbol
	gathers := m.gathers()
	for _, doc := range m.gatheredDocs() {
		rels = append(rels, gathers[doc].featuring...)
	}
	ground := make([]typeFeaturingEnds, len(rels))
	previous := make([]typeFeaturingEnds, len(rels))
	next := make([]typeFeaturingEnds, len(rels))
	settled := make([]bool, len(rels))
	m.resolver.Enter()
	m.standaloneFeaturing = newStandaloneFeaturing(rels, previous)
	// Give each relationship a round to propagate, then one round to verify stability.
	for range len(rels) + 1 {
		m.featuringBuilding = m.resolver.Enter()
		for i, rel := range rels {
			if settled[i] {
				next[i] = ground[i]
				continue
			}
			m.resolver.Enter()
			featured, featuring := m.relationshipMemberEnds(rel)
			next[i] = typeFeaturingEnds{}
			if featured != nil && featured.IsFeature() && featuring != nil && (featuring.IsFeature() || featuring.Kind.IsDefinition()) {
				next[i] = typeFeaturingEnds{featured, featuring}
			}
			if m.resolver.Leave() {
				settled[i] = true
				ground[i] = next[i]
			}
		}
		m.resolver.Leave()
		if slices.Equal(next, previous) {
			return m.finishStandaloneFeaturing(m.standaloneFeaturing)
		}
		m.standaloneFeaturing = newStandaloneFeaturing(rels, next)
		previous, next = next, previous
	}
	// If competing lookups do not converge, keep only the independent relationships.
	return m.finishStandaloneFeaturing(newStandaloneFeaturing(rels, ground))
}

func (m *Model) finishStandaloneFeaturing(index *standaloneFeaturing) *standaloneFeaturing {
	m.featuringBuilding = 0
	m.standaloneFeaturing = nil
	if m.resolver.Leave() {
		m.standaloneFeaturing = index
	}
	return index
}
