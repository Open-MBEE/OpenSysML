package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Feature conformance (KerML 8.3.3.3): a subsetting feature restricts the
// subsetted one and may not widen it; a redefinition replaces the redefined
// feature in the owning type, so its direction must agree too.

// ConformanceViolationKind names the conformance rule a relationship breaks.
type ConformanceViolationKind int

const (
	// ViolationDirection: a redefining feature's direction differs from the
	// direction the redefined feature has in the owning type.
	ViolationDirection ConformanceViolationKind = iota
	// ViolationUniqueness: a nonunique feature subsets or redefines a unique one.
	ViolationUniqueness
	// ViolationConstancy: a variable feature subsets or redefines a constant one.
	ViolationConstancy
	// ViolationParameterType: a calculation's parameter is typed apart from a type of the
	// parameter it redefines, by clause or by position: neither type specializes the other.
	ViolationParameterType
)

// ConformanceViolation is one broken conformance rule: the relationship that
// breaks it, and the reference to report it at.
type ConformanceViolation struct {
	Kind ConformanceViolationKind
	// Feature is the subsetting or redefining feature.
	Feature *symbols.Symbol
	// Target is the subsetted or redefined feature.
	Target *symbols.Symbol
	// Ref is the node the diagnostic is reported at: the target reference of an
	// explicit clause, or the declaration itself for an implicit redefinition.
	Ref ast.Node
	// FeatureTypes and TargetType are, for a ViolationParameterType, the types Feature is
	// written with and the type of Target none of them is related to.
	FeatureTypes []*symbols.Symbol
	TargetType   *symbols.Symbol
	// TargetDirection is, for a ViolationDirection, the direction Target has in Feature's owner.
	TargetDirection ast.FeatureDirection
	// Position is Feature's 1-based parameter position when it redefines Target by position
	// alone, and 0 for a written clause or a result parameter.
	Position int
}

// ConformanceViolations returns the feature-conformance rules the declaration of
// sym breaks against the features it subsets and redefines, explicitly or as a
// parameter of its owning behavior.
func (m *Model) ConformanceViolations(sym *symbols.Symbol) []ConformanceViolation {
	traits, ok := featureTraitsOf(sym)
	if !ok {
		return nil
	}
	var out []ConformanceViolation
	written := map[*symbols.Symbol]bool{}
	redefined := map[*symbols.Symbol]bool{}
	for _, rel := range RelationshipsOf(sym) {
		if rel == nil || rel.Target == nil {
			continue
		}
		if rel.Kind != ast.RelSubsets && rel.Kind != ast.RelRedefines {
			continue
		}
		target := m.conformanceTarget(sym, rel)
		if target == nil || target == sym {
			continue
		}
		written[target] = true
		ref := rel.Target
		if rel.Kind == ast.RelRedefines {
			redefined[target] = true
			out = append(out, m.directionViolations(sym, traits, target, ref)...)
			out = append(out, m.parameterTypeViolations(sym, target, ref)...)
		}
		out = append(out, m.restrictionViolations(sym, traits, target, ref)...)
	}
	// A subsetting the feature has implicitly — a composite action in an
	// action one of its `subactions` — is a Subsetting all the same, and the
	// uniqueness and constancy conformance constraints hold of it as of a
	// written one. Nothing is written to point at, so the declaration is.
	for _, target := range m.ImplicitSubsettings(sym) {
		if target == nil || target == sym || written[target] {
			continue
		}
		out = append(out, m.restrictionViolations(sym, traits, target, sym.Decl)...)
	}
	// A parameter redefines the parameter at its position implicitly (KerML 7.4.7.2),
	// and that Redefinition is held to the direction and restriction rules like a written one.
	// A written clause naming the counterpart was judged above: for direction only a
	// redefinition is, since a subsetting one is not held to it.
	for _, target := range m.implicitParameterCounterparts(sym) {
		if !redefined[target] {
			for _, v := range m.directionViolations(sym, traits, target, sym.Decl) {
				v.Position = m.parameterPosition(sym)
				out = append(out, v)
			}
		}
		if !written[target] {
			out = append(out, m.restrictionViolations(sym, traits, target, sym.Decl)...)
		}
	}
	// The positions whose direction agrees are the redefinitions held to the parameter's type.
	for _, target := range m.ImplicitParameterRedefinitions(sym) {
		if !redefined[target] {
			out = append(out, m.parameterTypeViolations(sym, target, sym.Decl)...)
		}
	}
	return out
}

// parameterTypeViolations reports a calculation's parameter typed apart from the parameter it
// redefines: neither type specializes the other, so no argument fits both and a call fails as it runs.
func (m *Model) parameterTypeViolations(sym, target *symbols.Symbol, ref ast.Node) []ConformanceViolation {
	if !isCalcParameter(sym) {
		return nil
	}
	written, _ := m.writtenFeatureTypes(sym)
	if len(written) == 0 {
		return nil
	}
	for _, want := range m.DeclaredFeatureTypes(target) {
		related := func(t *symbols.Symbol) bool { return m.typesRelated(t, want, nil) }
		if !slices.ContainsFunc(written, related) {
			return []ConformanceViolation{{
				Kind: ViolationParameterType, Feature: sym, Target: target, Ref: ref,
				FeatureTypes: written, TargetType: want,
			}}
		}
	}
	return nil
}

// typesRelated reports whether a and b are related: one specializes the other, or one is a
// union with an alternative related to the other, whose values it admits. comparing holds the
// pairs already compared, so each is walked once and a union among its own alternatives ends it.
func (m *Model) typesRelated(a, b *symbols.Symbol, comparing map[[2]*symbols.Symbol]bool) bool {
	if m.Conforms(a, b) || m.Conforms(b, a) {
		return true
	}
	if comparing[[2]*symbols.Symbol{a, b}] || comparing[[2]*symbols.Symbol{b, a}] {
		return false
	}
	if comparing == nil {
		comparing = make(map[[2]*symbols.Symbol]bool)
	}
	comparing[[2]*symbols.Symbol{a, b}] = true
	for _, pair := range [][2]*symbols.Symbol{{a, b}, {b, a}} {
		union, other := pair[0], pair[1]
		for _, alternative := range m.UnioningTypes(union) {
			if m.typesRelated(alternative, other, comparing) {
				return true
			}
		}
	}
	return false
}

// isCalcParameter reports whether sym is a directed feature a calculation definition or usage owns.
func isCalcParameter(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	owner := owningTypeOf(sym)
	if owner == nil || !calcLike(owner) {
		return false
	}
	_, _, ok := parameterDirectionOf(sym)
	return ok
}

// conformanceTarget resolves the feature a subsetting or redefinition names. A
// redefinition names what the owner inherits, which RedefinedFeatures already
// resolves; a subsetting is resolved like any other reference.
func (m *Model) conformanceTarget(sym *symbols.Symbol, rel *ast.Relationship) *symbols.Symbol {
	if rel.Kind == ast.RelRedefines {
		return m.redefinitionTarget(sym, rel.Target)
	}
	target := rel.Target
	if ref, ok := target.(*ast.FeatureReference); ok {
		target = ref.Name
	}
	found, ok := m.resolver.ResolveTarget(sym.OwnerScope, target)
	if !ok || found == nil {
		return nil
	}
	if resolved, aliasOK := m.resolver.ResolveAliasTarget(found); aliasOK {
		return resolved
	}
	return found
}

// directionViolations reports a redefinition whose direction does not conform (KerML 8.3.3.3.8):
// a redefined `in`/`out` must be restated as such, `inout` by some direction, none by none only.
func (m *Model) directionViolations(sym *symbols.Symbol, traits featureTraits,
	target *symbols.Symbol, ref ast.Node) []ConformanceViolation {
	targetDir := m.directionThrough(owningTypeOf(sym), target)
	if targetDir == ast.DirNone || targetDir == traits.Direction {
		return nil
	}
	if targetDir == ast.DirInOut && traits.Direction != ast.DirNone {
		return nil
	}
	return []ConformanceViolation{{
		Kind: ViolationDirection, Feature: sym, Target: target, Ref: ref,
		TargetDirection: targetDir,
	}}
}

// restrictionViolations reports the uniqueness and constancy rules (KerML 8.3.3.3.9) on the
// derived isVariable/isConstant: a SysML usage varies by mayTimeVary, a varying end is constant.
func (m *Model) restrictionViolations(sym *symbols.Symbol, traits featureTraits,
	target *symbols.Symbol, ref ast.Node) []ConformanceViolation {
	if _, ok := featureTraitsOf(target); !ok {
		return nil
	}
	var out []ConformanceViolation
	if traits.IsNonunique && m.IsUnique(target) {
		out = append(out, ConformanceViolation{
			Kind: ViolationUniqueness, Feature: sym, Target: target, Ref: ref,
		})
	}
	if !m.KeepsConstancy(sym, target) {
		out = append(out, ConformanceViolation{
			Kind: ViolationConstancy, Feature: sym, Target: target, Ref: ref,
		})
	}
	return out
}

// directionThrough returns the direction feature has as seen through owner:
// reversed when owner reaches the feature's owning type by a conjugation
// (SysML v2 7.12.2).
func (m *Model) directionThrough(owner, feature *symbols.Symbol) ast.FeatureDirection {
	dir := declaredDirection(feature)
	source := owningTypeOf(feature)
	if owner == nil || source == nil {
		return dir
	}
	for _, sup := range m.conjugatedSupertypes(owner) {
		if sup.sym == source && sup.conjugated {
			return ConjugateDirection(dir)
		}
	}
	return dir
}

// EffectiveDirection returns a feature's direction in the context of its owner.
func (m *Model) EffectiveDirection(owner, feature *symbols.Symbol) ast.FeatureDirection {
	if m == nil || feature == nil {
		return ast.DirNone
	}
	return m.directionThrough(owner, feature)
}

// DeclaredDirection returns the direction stated on a feature declaration.
func (m *Model) DeclaredDirection(feature *symbols.Symbol) ast.FeatureDirection {
	if m == nil {
		return ast.DirNone
	}
	return declaredDirection(feature)
}

// declaredDirection reads a feature's stated direction off its declaration or its record.
func declaredDirection(feature *symbols.Symbol) ast.FeatureDirection {
	if feature.Recorded() {
		return feature.Facts.Direction
	}
	if IsMessageEnd(feature) {
		// A `from` or `to` event states no direction and is an `in` parameter (KerML 8.3.4.6.4).
		return ast.DirIn
	}
	if isWrittenLoopBody(feature) || isWrittenBranch(feature) {
		// The action a loop or `if` is written with states no direction and is its `in` parameter (SysML v2 §8.3.16).
		return ast.DirIn
	}
	traits, _ := featureTraitsOf(feature)
	return traits.Direction
}

// owningTypeOf returns the type declaring sym, or nil at the top level.
func owningTypeOf(sym *symbols.Symbol) *symbols.Symbol {
	if sym == nil || sym.OwnerScope == nil {
		return nil
	}
	return sym.OwnerScope.Owner()
}

// featureTraits are the declared properties conformance compares, read off a
// usage or an inline cross feature alike.
type featureTraits struct {
	Direction   ast.FeatureDirection
	IsNonunique bool
}

// featureTraitsOf returns the traits sym's declaration states, if it is a feature.
func featureTraitsOf(sym *symbols.Symbol) (featureTraits, bool) {
	if sym == nil {
		return featureTraits{}, false
	}
	switch d := sym.Decl.(type) {
	case *ast.Usage:
		return featureTraits{Direction: d.Direction, IsNonunique: d.IsNonunique}, true
	case *ast.CrossFeatureMember:
		return featureTraits{Direction: d.Direction, IsNonunique: d.IsNonunique}, true
	}
	return featureTraits{}, false
}

// KeepsConstancy reports whether sym may subset or redefine target by the constancy rule
// (KerML 8.3.3.3.9): a varying feature that is not constant names no constant one.
func (m *Model) KeepsConstancy(sym, target *symbols.Symbol) bool {
	return !m.FeatureIsVariable(sym) || m.FeatureIsConstant(sym) || !m.FeatureIsConstant(target)
}

// KeepsConstancyNaming is KeepsConstancy for a usage still being written, which names
// the types in but where target goes.
func (m *Model) KeepsConstancyNaming(sym, target *symbols.Symbol, but []*symbols.Symbol) bool {
	if len(but) == 0 {
		return m.KeepsConstancy(sym, target)
	}
	return !m.UsageMayTimeVaryNaming(sym, target, but) || m.FeatureIsConstant(sym) || !m.FeatureIsConstant(target)
}
