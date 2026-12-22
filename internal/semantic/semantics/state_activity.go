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
	// A declaration's own ends may read featuring types while the index is built:
	// that answer is partial, so nothing derived from it is memoized.
	if m.featuringBuilding != 0 {
		m.resolver.CutShort(m.featuringBuilding)
		return nil
	}
	m.shared(sharedFeaturing, func() bool { return m.standaloneFeaturing != nil }, func() {
		m.standaloneFeaturing = m.indexStandaloneFeaturing()
	}, func() { m.standaloneFeaturing = nil })
	if sym.Decl != nil {
		return m.standaloneFeaturing.byDecl[sym.Decl]
	}
	return m.standaloneFeaturing.bySym[sym]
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

// indexStandaloneFeaturing resolves the ends of every gathered `featuring` declaration.
func (m *Model) indexStandaloneFeaturing() *standaloneFeaturing {
	index := &standaloneFeaturing{bySym: map[*symbols.Symbol][]typeFeaturing{}, byDecl: map[ast.Node][]typeFeaturing{}}
	m.featuringBuilding = m.resolver.Enter()
	defer func() {
		m.featuringBuilding = 0
		m.resolver.Leave()
	}()
	gathers := m.gathers()
	for _, doc := range m.gatheredDocs() {
		for _, rel := range gathers[doc].featuring {
			featured, featuring := m.relationshipMemberEnds(rel)
			if featured == nil || featuring == nil {
				continue
			}
			index.bySym[featured] = append(index.bySym[featured], typeFeaturing{rel: rel, typ: featuring})
			if featured.Decl != nil {
				index.byDecl[featured.Decl] = append(index.byDecl[featured.Decl], typeFeaturing{rel: rel, typ: featuring})
			}
		}
	}
	return index
}
