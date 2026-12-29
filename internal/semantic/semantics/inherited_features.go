package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// featureInheritance derives the features of one kind that types own or inherit, by the
// inheritedMemberships and removeRedefinedFeatures of KerML 1.1 §8.3.3.1.10.
type featureInheritance struct {
	m *Model
	// owned answers the features of the kind a type declares.
	owned func(*symbols.Symbol) []*symbols.Symbol
	// commonBase states that all of the kind redefine one library feature. An owned one then keeps the
	// type from inheriting any; it otherwise redefines, unstated, the first one of each general.
	commonBase bool

	held    map[*symbols.Symbol]*featuresHeld
	ofKind  map[*symbols.Symbol]bool
	implied map[*symbols.Symbol][]*symbols.Symbol
	reached map[*symbols.Symbol][]*symbols.Symbol
}

// featuresHeld is what one type has of the kind.
type featuresHeld struct {
	// members are those it owns, then those it inherits.
	members []*symbols.Symbol
	// redefined are those its generals pass on that it does not inherit.
	redefined []*symbols.Symbol
	// passed are its non-private members, features of another kind that redefine one included.
	passed []*symbols.Symbol
}

func (m *Model) featuresHeldBy(sym *symbols.Symbol, owned func(*symbols.Symbol) []*symbols.Symbol, commonBase bool) *featuresHeld {
	w := &featureInheritance{
		m: m, owned: owned, commonBase: commonBase,
		held:    map[*symbols.Symbol]*featuresHeld{},
		ofKind:  map[*symbols.Symbol]bool{},
		implied: map[*symbols.Symbol][]*symbols.Symbol{},
		reached: map[*symbols.Symbol][]*symbols.Symbol{},
	}
	return w.of(sym)
}

func (w *featureInheritance) of(sym *symbols.Symbol) *featuresHeld {
	if held, ok := w.held[sym]; ok {
		return held
	}
	held := &featuresHeld{}
	w.held[sym] = held // a specialization cycle adds nothing
	owned := w.owned(sym)
	for _, feature := range owned {
		w.ofKind[feature] = true
	}

	var inheritable []*symbols.Symbol
	listed, direct := map[*symbols.Symbol]bool{}, map[*symbols.Symbol]bool{}
	for _, general := range w.m.DirectMemberSources(sym) {
		from := w.of(general)
		for _, feature := range from.passed {
			if !listed[feature] {
				listed[feature] = true
				inheritable = append(inheritable, feature)
			}
		}
		if len(owned) == 0 || len(from.members) == 0 {
			continue
		}
		targets := from.members
		if !w.commonBase {
			targets = targets[:1]
			for _, feature := range owned {
				w.implied[feature] = append(w.implied[feature], targets...)
			}
		}
		for _, target := range targets {
			direct[target] = true
		}
	}

	var redefining []*symbols.Symbol
	if len(inheritable) > 0 && sym.Scope != nil {
		for _, member := range declaredMembers(sym.Scope) {
			if !DeclaresRedefinition(member) {
				continue
			}
			for _, target := range w.m.DirectRedefinedFeatures(member) {
				direct[target] = true
			}
			if !w.ofKind[member] && w.reaches(member, w.ofKind) {
				redefining = append(redefining, member)
			}
		}
	}
	redefined := map[*symbols.Symbol]bool{}
	for _, feature := range inheritable {
		for _, target := range w.redefinedBy(feature) {
			redefined[target] = true
		}
	}

	held.members = slices.Clone(owned)
	for _, feature := range inheritable {
		lost := redefined[feature] || direct[feature] || w.reaches(feature, direct)
		if !lost {
			held.passed = append(held.passed, feature)
		}
		switch {
		case !w.ofKind[feature]:
		case lost:
			held.redefined = append(held.redefined, feature)
		default:
			held.members = append(held.members, feature)
		}
	}
	for _, feature := range slices.Concat(owned, redefining) {
		if Inheritable(feature) {
			held.passed = append(held.passed, feature)
		}
	}
	return held
}

// redefinedBy returns the features feature redefines, directly or indirectly, stated or implied.
func (w *featureInheritance) redefinedBy(feature *symbols.Symbol) []*symbols.Symbol {
	if reached, ok := w.reached[feature]; ok {
		return reached
	}
	w.reached[feature] = nil // a redefinition cycle adds nothing
	stated := w.m.AllRedefinedFeatures(feature)
	reached := slices.Clone(stated)
	for _, redefining := range append([]*symbols.Symbol{feature}, stated...) {
		for _, target := range w.implied[redefining] {
			if target != feature {
				reached = append(append(reached, target), w.redefinedBy(target)...)
			}
		}
	}
	w.reached[feature] = reached
	return reached
}

// reaches reports whether feature redefines, directly or indirectly, one of targets.
func (w *featureInheritance) reaches(feature *symbols.Symbol, targets map[*symbols.Symbol]bool) bool {
	return len(targets) > 0 && slices.ContainsFunc(w.redefinedBy(feature), func(target *symbols.Symbol) bool {
		return targets[target]
	})
}
