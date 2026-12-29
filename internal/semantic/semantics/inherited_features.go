package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// featureInheritance derives the features of one kind that types own or inherit, by the
// inheritedMemberships and removeRedefinedFeatures of KerML 1.1 §8.3.3.1.10. One that name lookup
// does not find (redefinitionMask) is not inherited either, whatever the text leaves the type.
type featureInheritance struct {
	m *Model
	// ofKind reports whether a feature is of the kind.
	ofKind func(*symbols.Symbol) bool
	// overridden answers, of the features a general has, those one a type owns redefines unstated.
	overridden func([]*symbols.Symbol) []*symbols.Symbol

	held    map[*symbols.Symbol]*featuresHeld
	reached map[*symbols.Symbol]map[*symbols.Symbol]bool
}

// featuresHeld is what one type has of the kind.
type featuresHeld struct {
	// members are those it owns, then those it inherits.
	members []*symbols.Symbol
	// redefined are those its generals pass on that §8.3.3.1.10 removes, not one only name lookup loses.
	redefined []*symbols.Symbol
	// implied are those of its generals that one it owns redefines unstated.
	implied []*symbols.Symbol
	// passed are its non-private members, features of another kind that redefine one included.
	passed []*symbols.Symbol
}

func (m *Model) featuresHeldBy(sym *symbols.Symbol, ofKind func(*symbols.Symbol) bool, overridden func([]*symbols.Symbol) []*symbols.Symbol) *featuresHeld {
	w := &featureInheritance{
		m: m, ofKind: ofKind, overridden: overridden,
		held:    map[*symbols.Symbol]*featuresHeld{},
		reached: map[*symbols.Symbol]map[*symbols.Symbol]bool{},
	}
	return w.of(sym)
}

func (w *featureInheritance) of(sym *symbols.Symbol) *featuresHeld {
	if held, ok := w.held[sym]; ok {
		return held
	}
	held := &featuresHeld{}
	w.held[sym] = held // a specialization cycle adds nothing
	var owned, redefining []*symbols.Symbol
	if sym.Scope != nil {
		for _, member := range declaredMembers(sym.Scope) {
			if w.ofKind(member) {
				owned = append(owned, member)
			}
			if len(w.m.AllRedefinedFeatures(member)) > 0 {
				redefining = append(redefining, member)
			}
		}
	}

	var inheritable []*symbols.Symbol
	listed := map[*symbols.Symbol]bool{}
	for _, general := range w.m.DirectMemberSources(sym) {
		from := w.of(general)
		for _, feature := range from.passed {
			if !listed[feature] {
				listed[feature] = true
				inheritable = append(inheritable, feature)
			}
		}
		if len(owned) > 0 {
			held.implied = append(held.implied, w.overridden(from.members)...)
		}
	}
	var stated []*symbols.Symbol
	for _, member := range redefining {
		stated = append(stated, w.m.DirectRedefinedFeatures(member)...)
	}
	redefined := map[*symbols.Symbol]bool{}
	if len(inheritable) > 1 {
		for _, feature := range inheritable {
			for target := range w.redefinedBy(feature) {
				redefined[target] = true
			}
		}
	}

	masked := w.m.redefinitionMask(sym, true)
	held.members = slices.Clone(owned)
	for _, feature := range inheritable {
		removed := redefined[feature] || slices.Contains(stated, feature) ||
			w.reaches(feature, func(target *symbols.Symbol) bool { return slices.Contains(stated, target) })
		lost := removed || w.m.maskedBy(masked, feature) ||
			w.overrides(redefining, stated, feature) ||
			w.ofKind(feature) && w.overrides(owned, held.implied, feature)
		if !lost {
			held.passed = append(held.passed, feature)
		}
		switch {
		case !w.ofKind(feature):
		case !lost:
			held.members = append(held.members, feature)
		case removed:
			held.redefined = append(held.redefined, feature)
		}
	}
	for _, feature := range owned {
		if Inheritable(feature) {
			held.passed = append(held.passed, feature)
		}
	}
	for _, feature := range redefining {
		if Inheritable(feature) && !w.ofKind(feature) && w.reaches(feature, w.ofKind) {
			held.passed = append(held.passed, feature)
		}
	}
	return held
}

// overrides reports whether the features own, redefining targets directly, keep their owner from inheriting
// feature: one of the targets, or one redefined by own or redefining a target, directly or indirectly.
func (w *featureInheritance) overrides(own, targets []*symbols.Symbol, feature *symbols.Symbol) bool {
	if len(targets) == 0 {
		return false
	}
	isTarget := func(target *symbols.Symbol) bool { return slices.Contains(targets, target) }
	return isTarget(feature) || w.reaches(feature, isTarget) ||
		slices.ContainsFunc(own, func(redefining *symbols.Symbol) bool { return w.redefinedBy(redefining)[feature] })
}

// redefinedBy returns the features feature redefines, directly or indirectly, stated or implied.
func (w *featureInheritance) redefinedBy(feature *symbols.Symbol) map[*symbols.Symbol]bool {
	if reached, ok := w.reached[feature]; ok {
		return reached
	}
	reached := map[*symbols.Symbol]bool{}
	pending := []*symbols.Symbol{feature}
	for i := 0; i < len(pending); i++ {
		targets := w.m.DirectRedefinedFeatures(pending[i])
		if w.ofKind(pending[i]) {
			if owner := w.m.ownerOf(pending[i]); owner != nil {
				targets = slices.Concat(targets, w.of(owner).implied)
			}
		}
		for _, target := range targets {
			if target != nil && target != feature && !reached[target] {
				reached[target] = true
				pending = append(pending, target)
			}
		}
	}
	w.reached[feature] = reached
	return reached
}

// reaches reports whether feature redefines, directly or indirectly, one that is a target.
func (w *featureInheritance) reaches(feature *symbols.Symbol, isTarget func(*symbols.Symbol) bool) bool {
	for target := range w.redefinedBy(feature) {
		if isTarget(target) {
			return true
		}
	}
	return false
}
