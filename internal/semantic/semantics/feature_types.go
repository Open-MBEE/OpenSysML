package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// ReflectiveFeatureTypes reports Feature::type (KerML 8.3.3.3.4 deriveFeatureType) as
// the reflective layer answers it: false when an input relationship is unresolved.
func (m *Model) ReflectiveFeatureTypes(sym *symbols.Symbol) ([]*symbols.Symbol, bool) {
	if types, isAnnotation := m.prefixMetadataTypes(sym); isAnnotation {
		if len(types) == 0 {
			return nil, false
		}
		return types, true
	}
	if !m.FeatureTypeInputsComplete(sym) {
		return nil, false
	}
	if last, chained, ok := m.chainedTypeSource(sym); !ok {
		return nil, false
	} else if chained {
		return m.ReflectiveFeatureTypes(last)
	}
	if len(m.FeatureTypeSet(sym)) == 0 {
		if _, hasBase := m.FeatureBaseFQN(sym); hasBase {
			return nil, false
		}
		return nil, true
	}
	return m.mostSpecificTypes(m.unionGeneralsTypes(sym, nil, make(map[*symbols.Symbol]bool))), true
}

// unionGeneralsTypes appends to types those of sym's typings and of every feature it subsets,
// redefines or references, written or implied, each read the same way (KerML 8.3.3.3.4 deriveFeatureType).
func (m *Model) unionGeneralsTypes(sym *symbols.Symbol, types []*symbols.Symbol, seen map[*symbols.Symbol]bool) []*symbols.Symbol {
	if sym == nil || seen[sym] {
		return types
	}
	seen[sym] = true
	add := func(found ...*symbols.Symbol) {
		for _, typ := range found {
			if typ != nil && !containsElement(types, typ) {
				types = append(types, typ)
			}
		}
	}
	add(m.FeatureTypeSet(sym)...)
	// A variant reference subsets no kind base of its own (TestReflectiveVariantReferenceTakesNoKindBaseType).
	if !isVariantReferenceSymbol(sym) {
		for _, general := range m.ImplicitGenerals(sym) {
			switch {
			case general == nil:
			case general.IsFeature():
				add(m.baseFeatureTypes(general)...)
			default:
				add(general)
			}
		}
	}
	// The feature value's general stays out, as in FeatureTypeSet (KerML 8.4.4.11).
	outside := m.generalsOutsideTyping(sym)
	for _, general := range m.DirectSupertypes(sym) {
		if general.IsFeature() && !containsElement(outside, general) {
			types = m.unionGeneralsTypes(general, types, seen)
		}
	}
	// A chain is read by its last feature, which is also how a minted flow end states its reference.
	if chain, _ := m.ReferencedFeatureChain(sym); len(chain) > 0 {
		types = m.unionGeneralsTypes(chain[len(chain)-1], types, seen)
	}
	return types
}

// IncludedFeatureTypeSet is FeatureTypeSet, counting for a library feature the specializations its
// kind implies once the implied relationships are included: the model elements state theirs as
// relationships, a library feature a model only names does not (KerML 8.3.3.3.4 deriveFeatureType).
func (m *Model) IncludedFeatureTypeSet(sym *symbols.Symbol) []*symbols.Symbol {
	if m.includesImplied && m.isLibraryElement(sym) {
		return m.FeatureTypeSetWithImplied(sym)
	}
	return m.FeatureTypeSet(sym)
}

// FeatureTypeInputsComplete reports whether every feature Feature::type reads
// through — sym and what it subsets, references and redefines — resolves whole.
func (m *Model) FeatureTypeInputsComplete(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	seen := make(map[*symbols.Symbol]bool)
	queue := []*symbols.Symbol{sym}
	for len(queue) > 0 {
		candidate := queue[0]
		queue = queue[1:]
		if candidate == nil || seen[candidate] {
			continue
		}
		seen[candidate] = true
		if m.SupertypesProvisional(candidate) ||
			m.HasModelSpecializationCycle(candidate) ||
			!m.GeneralizationsResolve(candidate) {
			return false
		}
		for _, relationship := range RelationshipsOf(candidate) {
			if relationship == nil || relationship.Kind == ast.RelTyping ||
				!Generalizes(candidate, relationship.Kind) {
				continue
			}
			target := m.RelationshipTarget(candidate, relationship)
			if target == nil {
				return false
			}
			if target.IsFeature() {
				queue = append(queue, target)
			}
		}
	}
	return true
}

// GeneralizationsResolve reports whether every generalization and reference
// subsetting sym writes names a resolved target.
func (m *Model) GeneralizationsResolve(sym *symbols.Symbol) bool {
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil {
			return false
		}
		if !GeneralizationKind(rel.Kind) && !rel.Kind.ReferenceSubsets() {
			continue
		}
		if rel.Target == nil || m.RelationshipTarget(sym, rel) == nil {
			return false
		}
	}
	return true
}

// chainedTypeSource is the last chaining feature, whose types a feature stating a chain and no type
// has (KerML 8.3.3.3.4 Feature::type); ok is false for a chain unresolved or leading back to sym.
func (m *Model) chainedTypeSource(sym *symbols.Symbol) (last *symbols.Symbol, chained, ok bool) {
	seen := map[*symbols.Symbol]bool{}
	if sym != nil && sym.Expr != nil && sym.Expr.Role == symbols.ExpressionChainFeature {
		// The chain an expression owns is written as its links alone, one chaining each.
		chain := m.ChainingFeatures(sym)
		if len(chain) == 0 || len(chain) != len(m.chainFeatureMemberships(sym)) {
			return nil, false, false
		}
		last = chain[len(chain)-1]
		sym = last
	}
	for current := sym; ; current = last {
		written, chain := m.declaredChain(current)
		if written == 0 || len(m.TypedFeatureTypes(current)) > 0 {
			return last, last != nil, true
		}
		if len(chain) != written || seen[current] {
			return nil, false, false
		}
		seen[current] = true
		last = chain[len(chain)-1]
	}
}
