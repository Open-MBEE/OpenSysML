package semantics

import (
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
	path, _ := m.ReferencedFeatureChain(sym)
	if len(path) < 2 || !flowKind(path[len(path)-2]) {
		return MessageEvent{}, false
	}
	flow := path[len(path)-2]
	end, participant, ok := m.messageRole(flow, path[len(path)-1])
	return MessageEvent{Flow: flow, End: end, Participant: participant}, ok
}

// messageRole is the end of the library message that feature, a feature of flow, is or redefines the event or
// the participant of.
func (m *Model) messageRole(flow, feature *symbols.Symbol) (end int, participant, ok bool) {
	redefined := append([]*symbols.Symbol{feature}, m.AllRedefinedFeatures(feature)...)
	for _, base := range m.MessageKindBases(flow) {
		events, participants := m.messageParameters(base), m.endsOf(base)
		for i := range 2 {
			if i < len(events) && containsElement(redefined, events[i]) {
				return i, false, true
			}
			if i < len(participants) && containsElement(redefined, participants[i]) {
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
