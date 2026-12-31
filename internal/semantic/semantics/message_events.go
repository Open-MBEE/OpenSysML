package semantics

import (
	"slices"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// MessageEvent is what an event occurrence usage references of a flow or message: its source (End 0) or
// target (End 1) event, or, with Participant set, the occurrence at that end, which the event happens during.
type MessageEvent struct {
	Flow        *symbols.Symbol
	End         int
	Participant bool
}

// MessageEventOf reads `event ping.sourceEvent` and `event ping.source` (SysML 7.9.5, 9.2.9.2.3 Message); ok is
// false for an event occurrence usage referencing anything else, and for any other symbol.
func (m *Model) MessageEventOf(sym *symbols.Symbol) (event MessageEvent, ok bool) {
	if m == nil || sym == nil {
		return MessageEvent{}, false
	}
	if usage, isUsage := sym.Decl.(*ast.Usage); !isUsage || !usage.IsEvent {
		return MessageEvent{}, false
	}
	path := m.MessageEventPath(sym)
	if len(path) < 2 || !flowKind(path[len(path)-2]) {
		return MessageEvent{}, false
	}
	flow := path[len(path)-2]
	end, participant, ok := m.messageRole(flow, path[len(path)-1])
	return MessageEvent{Flow: flow, End: end, Participant: participant}, ok
}

// MessageEventPath is the feature chain an event references, its own or else that of the nearest event it redefines,
// whose reference it keeps by subsetting it (KerML 7.3.4.5): `other` of `event occurrence other :>> sent`.
func (m *Model) MessageEventPath(sym *symbols.Symbol) []*symbols.Symbol {
	for _, event := range append([]*symbols.Symbol{sym}, m.AllRedefinedFeatures(sym)...) {
		if path, _ := m.ReferencedFeatureChain(event); len(path) > 0 {
			return path
		}
	}
	return nil
}

// messageRole is the end of the library message that feature, a feature of flow, is or redefines the event or
// the participant of: the one a clause names before the one at its position, which it redefines too.
func (m *Model) messageRole(flow, feature *symbols.Symbol) (end int, participant, ok bool) {
	bases := m.MessageKindBases(flow)
	for _, redefined := range append([]*symbols.Symbol{feature}, m.AllRedefinedFeatures(feature)...) {
		for _, base := range bases {
			if i := slices.Index(m.messageParameters(base), redefined); i == 0 || i == 1 {
				return i, false, true
			}
			if i := slices.Index(m.endsOf(base), redefined); i == 0 || i == 1 {
				return i, true, true
			}
		}
	}
	return 0, false, false
}

// StatedMessageEnd is the node flow names its source (end 0) or target (end 1) with, in its `from` or `to` or by
// the parameter of its body redefining that event (SysML 8.4.12.2), and the scope it resolves in; nil for neither.
func (m *Model) StatedMessageEnd(flow *symbols.Symbol, end int) (ast.Node, *symbols.Scope) {
	usage, ok := flow.Decl.(*ast.Usage)
	if !ok || usage.Kind != ast.UsageFlow {
		return nil, nil
	}
	if usage.FlowEnds != nil {
		if stated := []ast.Node{usage.FlowEnds.From, usage.FlowEnds.To}[end]; stated != nil {
			return stated, flow.OwnerScope
		}
	}
	for _, parameter := range messageOwnedParameters(flow) {
		if role, participant, ok := m.messageRole(flow, parameter); !ok || participant || role != end {
			continue
		}
		if target := referenceSubsettingTarget(parameter); target != nil {
			return target, flow.Scope
		}
		if decl, ok := parameter.Decl.(*ast.Usage); ok && !decl.ValueIsDefault && !decl.ValueIsInitial {
			switch decl.Value.(type) {
			case *ast.FeatureReference, *ast.FeatureChainExpr:
				return decl.Value, flow.Scope
			}
		}
	}
	return nil, nil
}
