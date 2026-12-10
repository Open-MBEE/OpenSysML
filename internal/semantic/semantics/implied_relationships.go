package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

const (
	transferPayloadFQN      = "Transfers::Transfer::payload"
	transferSourceOutputFQN = "Transfers::Transfer::source::sourceOutput"
	transferTargetInputFQN  = "Transfers::Transfer::target::targetInput"
)

// ImpliedRedefinitions returns the features of the implied Redefinitions sym owns once they are
// included (KerML §8.4.2, Tables 9 and 11; SysML Table 33); the redundancy rules do not apply to them.
func (m *Model) ImpliedRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	if m == nil || sym == nil {
		return nil
	}
	if sym.Inclusion != nil {
		return m.inclusionRedefinitions(sym)
	}
	var out []*symbols.Symbol
	add := func(features []*symbols.Symbol) {
		for _, feature := range features {
			if feature != nil && feature != sym && !slices.Contains(out, feature) {
				out = append(out, feature)
			}
		}
	}
	add(m.ImplicitParameterRedefinitions(sym))
	add(m.expressionParameterRedefinitions(sym))
	add(m.implicitEndRedefinitions(sym))
	add(m.ImplicitRoleRedefinitions(sym))
	add(m.flowFeatureRedefinitions(sym))
	add(m.messageEventRedefinitions(sym))
	add(m.controlParameterRedefinitions(sym))
	// A written redefinition of the same feature leaves nothing to imply.
	written := m.writtenRedefinedFeatures(sym)
	return slices.DeleteFunc(out, func(feature *symbols.Symbol) bool {
		return slices.ContainsFunc(written, func(other *symbols.Symbol) bool { return symbols.SameElement(other, feature) })
	})
}

// writtenRedefinedFeatures returns the features sym redefines by what its notation states: a
// clause, the feature a flow's end names, the name a metadata body restates or an argument is given under.
func (m *Model) writtenRedefinedFeatures(sym *symbols.Symbol) []*symbols.Symbol {
	out := slices.Clone(m.RedefinedFeatures(sym))
	if target := m.flowEndFeatureRedefinition(sym); target != nil {
		out = append(out, target)
	}
	out = append(out, m.implicitMetadataBodyRedefinitions(sym)...)
	return append(out, m.namedArgumentRedefinitions(sym)...)
}

// messageEventNames are the parameters of Flows::Message a message's `from` and `to` events redefine, by position.
var messageEventNames = [2]string{"sourceEvent", "targetEvent"}

// messageEventIndex is 0 for the `from` event of a message and 1 for its `to` event; ok is
// false for any other symbol.
func messageEventIndex(sym *symbols.Symbol) (i int, ok bool) {
	if !IsMessageEnd(sym) {
		return 0, false
	}
	usage := sym.OwnerScope.Node().(*ast.Usage)
	switch sym.Decl {
	case usage.FlowEnds.From:
		return 0, true
	case usage.FlowEnds.To:
		return 1, true
	}
	return 0, false
}

// messageEventRedefinitions returns what a message's `from` or `to` event redefines: the event at its position
// in each general the message declares, Flows::Message's sourceEvent or targetEvent where it declares none
// (SysML 8.4.12.2; KerML checkFeatureParameterRedefinition).
func (m *Model) messageEventRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	i, ok := messageEventIndex(sym)
	if !ok {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if owner == nil {
		return nil
	}
	declared, bases := m.messageGenerals(owner)
	var out []*symbols.Symbol
	for _, generals := range [][]*symbols.Symbol{declared, bases} {
		for _, general := range generals {
			if found := m.messageEventAt(general, i, map[*symbols.Symbol]bool{owner: true}); found != nil && found != sym && !slices.Contains(out, found) {
				out = append(out, found)
			}
		}
		if len(out) > 0 {
			break
		}
	}
	return out
}

// messageGenerals are the generals whose events those of sym redefine and inherit: the ones it declares, and
// the bases its kind implies, whose events count only where no declared general has one (`message : F` of a
// flow definition F, which is a MessageAction and has none).
func (m *Model) messageGenerals(sym *symbols.Symbol) (declared, bases []*symbols.Symbol) {
	bases = slices.Clone(m.ImplicitGenerals(sym))
	for _, implied := range m.ImplicitSubsettings(sym) {
		if implied != nil && !slices.Contains(bases, implied) {
			bases = append(bases, implied)
		}
	}
	for _, general := range m.DirectSupertypes(sym) {
		if general != nil && !slices.Contains(bases, general) {
			declared = append(declared, general)
		}
	}
	return declared, bases
}

// messageEventAt is the event at position i that typ has: the one it states, else the feature it declares
// redefining that parameter of Flows::Message, else the one its generals pass on.
func (m *Model) messageEventAt(typ *symbols.Symbol, i int, seen map[*symbols.Symbol]bool) *symbols.Symbol {
	if typ == nil || seen[typ] {
		return nil
	}
	seen[typ] = true
	parameter := m.libraryTypeByFQN("Flows::Message::" + messageEventNames[i])
	if parameter == nil {
		return nil
	}
	if typ.Scope != nil {
		members := typ.Scope.AllMembers()
		for _, member := range members {
			if at, ok := messageEventIndex(member); ok && at == i {
				return member
			}
		}
		for _, member := range members {
			if member == parameter || slices.Contains(m.AllRedefinedFeatures(member), parameter) {
				return member
			}
		}
	}
	declared, bases := m.messageGenerals(typ)
	for _, general := range slices.Concat(declared, bases) {
		if found := m.messageEventAt(general, i, seen); found != nil {
			return found
		}
	}
	if found, ok := m.LookupMember(typ, messageEventNames[i]); ok && (found == parameter || slices.Contains(m.AllRedefinedFeatures(found), parameter)) {
		return found
	}
	return nil
}

// flowFeatureRedefinitions returns the library features a flow's payload and the features its
// ends own redefine (KerML checkPayloadFeatureRedefinition, checkFeatureFlowFeatureRedefinition).
func (m *Model) flowFeatureRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	fqn := ""
	if i, ok := symbols.ImpliedFlowEndFeatureIndex(sym); ok {
		fqn = [...]string{transferSourceOutputFQN, transferTargetInputFQN}[i]
	} else if IsFlowPayload(sym) || m.IsFlowPayload(sym) {
		fqn = transferPayloadFQN
	}
	if fqn == "" {
		return nil
	}
	if feature := m.libraryTypeByFQN(fqn); feature != nil {
		return []*symbols.Symbol{feature}
	}
	return nil
}

// ImpliedTypeFeaturings returns the featuring types of the implied TypeFeaturings sym owns once
// they are included (KerML §8.4.2, Tables 9 and 11; SysML Table 33): no redundancy rule applies.
func (m *Model) ImpliedTypeFeaturings(sym *symbols.Symbol) []FeaturingType {
	if m == nil || sym == nil {
		return nil
	}
	return m.impliedTypeFeaturings(sym, map[*symbols.Symbol]bool{})
}
