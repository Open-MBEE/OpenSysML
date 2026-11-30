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
	var out []*symbols.Symbol
	if sym.Recorded() {
		out = m.RecordedRelationshipTargets(sym, ast.RelFeaturedBy)
	} else {
		for _, rel := range RelationshipsOf(sym) {
			if rel == nil || rel.Kind != ast.RelFeaturedBy {
				continue
			}
			if target := m.RelationshipTarget(sym, rel); target != nil {
				out = append(out, target)
			}
		}
	}
	for _, target := range m.StandaloneFeaturingTypes(sym) {
		if !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

// StandaloneFeaturingTypes returns the featuring types that `featuring sym by T;`
// declarations anywhere in the workspace give sym, in document then declaration order.
func (m *Model) StandaloneFeaturingTypes(sym *symbols.Symbol) []*symbols.Symbol {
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

// standaloneFeaturing keys the featuring types of the standalone `featuring` declarations by
// the feature featured and by its declaration, which a re-indexed twin of the feature shares.
type standaloneFeaturing struct {
	bySym  map[*symbols.Symbol][]*symbols.Symbol
	byDecl map[ast.Node][]*symbols.Symbol
}

// indexStandaloneFeaturing resolves the ends of every gathered `featuring` declaration.
func (m *Model) indexStandaloneFeaturing() *standaloneFeaturing {
	index := &standaloneFeaturing{bySym: map[*symbols.Symbol][]*symbols.Symbol{}, byDecl: map[ast.Node][]*symbols.Symbol{}}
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
			if !slices.Contains(index.bySym[featured], featuring) {
				index.bySym[featured] = append(index.bySym[featured], featuring)
			}
			if featured.Decl != nil && !slices.Contains(index.byDecl[featured.Decl], featuring) {
				index.byDecl[featured.Decl] = append(index.byDecl[featured.Decl], featuring)
			}
		}
	}
	return index
}
