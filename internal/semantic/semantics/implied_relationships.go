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

// MessageEventIndex is 0 for the `from` event of a message and 1 for its `to` event; ok is
// false for any other symbol.
func MessageEventIndex(sym *symbols.Symbol) (i int, ok bool) {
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

// messageEventRedefinitions returns what a parameter of a flow or message redefines by position, as its `from`
// or `to` event does: the parameter at its position in each direct general, which for a message stating no
// general is Flows::Message's sourceEvent or targetEvent, whatever a clause of sym names besides
// (SysML 8.4.12.2; KerML checkFeatureParameterRedefinition).
func (m *Model) messageEventRedefinitions(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.OwnerScope == nil {
		return nil
	}
	owner := sym.OwnerScope.Owner()
	if !flowKind(owner) {
		return nil
	}
	position := slices.Index(messageOwnedParameters(owner), sym)
	if position < 0 {
		return nil
	}
	_, event := MessageEventIndex(sym)
	var out []*symbols.Symbol
	for _, general := range m.messageGenerals(owner) {
		parameters := m.messageParameters(general)
		if position >= len(parameters) {
			continue
		}
		target := parameters[position]
		if !event && messageParameterDirection(target) != messageParameterDirection(sym) {
			continue
		}
		if target != sym && !slices.Contains(out, target) {
			out = append(out, target)
		}
	}
	return out
}

// isFlow reports whether sym is a flow or message or specializes one, as the library's `messages` does.
func (m *Model) isFlow(sym *symbols.Symbol) bool {
	for super := range m.eachSelfAndSupertype(sym) {
		if flowKind(super) {
			return true
		}
	}
	return false
}

// flowKind reports whether sym is declared a flow or message, definition or usage.
func flowKind(sym *symbols.Symbol) bool {
	if sym == nil {
		return false
	}
	if sym.Recorded() {
		switch sym.Facts.Node {
		case symbols.NodeDefinition:
			return sym.Facts.DefKind == ast.DefFlow
		case symbols.NodeUsage:
			return sym.Facts.UsageKind == ast.UsageFlow
		}
		return false
	}
	switch d := sym.Decl.(type) {
	case *ast.Definition:
		return d.Kind == ast.DefFlow
	case *ast.Usage:
		return d.Kind == ast.UsageFlow
	}
	return false
}

// MessageKindBases are the library definitions a flow or message usage is typed by through its kind, whatever
// it declares: the pilot resolves a redefinition target its generals no longer pass on there.
func (m *Model) MessageKindBases(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if kind, ok := sym.UsageKind(); !ok || kind != ast.UsageFlow {
		return nil
	}
	return m.KindBases(sym)
}

// messageGeneralChain is every flow or message the usage sym specializes, in the order written, each general
// followed down before the next: the order of the ordered Type::inheritedMembership (KerML 8.3.3.1.10).
func (m *Model) messageGeneralChain(sym *symbols.Symbol) []*symbols.Symbol {
	var generals []*symbols.Symbol
	var follow func(*symbols.Symbol)
	follow = func(from *symbols.Symbol) {
		for _, general := range m.messageGenerals(from) {
			if general == sym || slices.Contains(generals, general) {
				continue
			}
			generals = append(generals, general)
			follow(general)
		}
	}
	follow(sym)
	return generals
}

// eachInheritedMessageParameter visits the parameters the flow or message usage sym inherits, through its
// general first where one is given: what each general passes on, in the order written.
func (m *Model) eachInheritedMessageParameter(sym, first *symbols.Symbol, name string, visit func(*symbols.Symbol) bool) {
	generals := m.messageGenerals(sym)
	if first != nil {
		if !slices.Contains(m.messageGeneralChain(sym), first) {
			return
		}
		generals = []*symbols.Symbol{first}
	}
	known := map[*symbols.Symbol][]*symbols.Symbol{sym: nil}
	for _, general := range generals {
		for _, parameter := range m.inheritableMessageParameters(general, name, known) {
			if !visit(parameter) {
				return
			}
		}
	}
}

// inheritableMessageParameters are the parameters sym passes on, each once: its own, then those of its generals
// in the order written, each followed down first, less the ones its own redefine (KerML 8.3.3.1.10), kept in known.
// A member one of them declares under name that is no parameter stands among its own, as it bears the name there.
func (m *Model) inheritableMessageParameters(sym *symbols.Symbol, name string, known map[*symbols.Symbol][]*symbols.Symbol) []*symbols.Symbol {
	if parameters, ok := known[sym]; ok {
		return parameters
	}
	known[sym] = nil
	own := messageOwnedParameters(sym)
	parameters := slices.Clone(own)
	// A member that is no parameter still hides the one it redefines, as a parameter does.
	redefining := slices.Clone(own)
	if name != "" && sym.Scope != nil {
		for _, member := range sym.Scope.AllMembers() {
			if member.OwnerScope != sym.Scope || slices.Contains(own, member) {
				continue
			}
			redefining = append(redefining, member)
			if m.EffectiveNameOf(member) == name {
				parameters = append(parameters, member)
			}
		}
	}
	for _, general := range m.messageGenerals(sym) {
		for _, parameter := range m.inheritableMessageParameters(general, name, known) {
			if slices.Contains(parameters, parameter) ||
				slices.ContainsFunc(redefining, func(o *symbols.Symbol) bool { return slices.Contains(m.maskingRedefinedFeatures(o), parameter) }) {
				continue
			}
			parameters = append(parameters, parameter)
		}
	}
	known[sym] = parameters
	return parameters
}

// MessageGeneralEvent is the `from` or `to` event with no name, its own or one it redefines, that sym, a
// message usage, inherits through general, where name is that of the library message's event at its place:
// the pilot resolves a redefinition target to it before the library's. A nil general reads every general.
func (m *Model) MessageGeneralEvent(sym, general *symbols.Symbol, name string) *symbols.Symbol {
	bases := m.MessageKindBases(sym)
	if name == "" || len(bases) == 0 {
		return nil
	}
	var found *symbols.Symbol
	m.eachInheritedMessageParameter(sym, general, name, func(event *symbols.Symbol) bool {
		// A parameter or declared member of the name met first is the one the name reaches, the library
		// message's own aside: every message inherits that one, and it is read last.
		if event.Visibility != ast.VisibilityPrivate && m.EffectiveNameOf(event) == name {
			return m.MessageLibraryEvent(sym, event)
		}
		i, ok := MessageEventIndex(event)
		if !ok || len(m.RedefinedFeatures(event)) > 0 || m.namedBy(event) != nil {
			return true
		}
		if _, named := m.EffectiveNamed(event); named {
			return true
		}
		for _, base := range bases {
			if library := m.messageParameters(base); i < len(library) && library[i].Name == name {
				found = event
				return false
			}
		}
		return true
	})
	return found
}

// MessageLibraryEvent reports whether event is a parameter of the library message the kind of sym, a flow
// or message usage, types it by, rather than one a general of sym states.
func (m *Model) MessageLibraryEvent(sym, event *symbols.Symbol) bool {
	if event == nil || event.OwnerScope == nil {
		return false
	}
	base := event.OwnerScope.Owner()
	if !slices.Contains(m.MessageKindBases(sym), base) {
		return false
	}
	// Its events come first among its parameters; the payload is read where a general passes it on.
	library := m.messageParameters(base)
	return slices.Contains(library[:min(len(library), 2)], event)
}

// MessageParameterRedefines reports whether parameter, one of a flow or message, redefines general, by clause
// or by position, directly or through other parameters.
func (m *Model) MessageParameterRedefines(parameter, general *symbols.Symbol) bool {
	if parameter == nil || parameter == general || parameter.OwnerScope == nil || !flowKind(parameter.OwnerScope.Owner()) {
		return false
	}
	return m.redefinitionReach(parameter)[general]
}

// MessageGeneralParameter is the visible parameter named name, in full or in short, that a general of the flow
// or message usage sym states, in its body or as a `from` or `to` event, and no parameter of its generals
// redefines, though one restating the same feature keeps sym from inheriting it: the pilot still resolves a
// redefinition target there.
func (m *Model) MessageGeneralParameter(sym *symbols.Symbol, name string) *symbols.Symbol {
	if name == "" || len(m.MessageKindBases(sym)) == 0 {
		return nil
	}
	var found *symbols.Symbol
	m.eachInheritedMessageParameter(sym, nil, "", func(parameter *symbols.Symbol) bool {
		if parameter.Visibility == ast.VisibilityPrivate ||
			(m.EffectiveNameOf(parameter) != name && m.EffectiveShortNameOf(parameter) != name) {
			return true
		}
		found = parameter
		return false
	})
	return found
}

// messageGenerals are the direct generals of the flow or message sym whose parameters its own redefine and
// inherit: the ones it declares, and those its kind and position imply that no other makes redundant, so
// `message m : F` of a flow definition F has both F and Flows::messages.
func (m *Model) messageGenerals(sym *symbols.Symbol) []*symbols.Symbol {
	implied := m.ImpliedSpecializations(sym)
	candidates := slices.Concat(m.ImplicitGenerals(sym), m.ImplicitSubsettings(sym))
	var out []*symbols.Symbol
	for _, general := range slices.Concat(m.DirectSupertypes(sym), implied) {
		if !(flowKind(general) || behaviorLike(general)) || general == sym || slices.Contains(out, general) {
			continue
		}
		if slices.Contains(candidates, general) && !slices.Contains(implied, general) {
			continue
		}
		out = append(out, general)
	}
	return out
}

// statedMessageEvent is the redefinition target found as a parameter of a flow or message reads it: where the
// message the target is named through states a `from` or `to` event redefining found, that event, which
// declares no name and is named by what it redefines (KerML 8.3.2.1.2 effectiveName).
func (m *Model) statedMessageEvent(sym *symbols.Symbol, target ast.Node, found *symbols.Symbol) *symbols.Symbol {
	owner := sym.OwnerScope.Owner()
	qn, ok := target.(*ast.QualifiedName)
	if !ok || found == nil || !flowKind(owner) {
		return found
	}
	n := len(qn.Parts)
	if _, alias := m.resolver.PartAlias(qn, n-1); alias {
		return found
	}
	through := m.messageGenerals(owner)
	if n > 1 {
		qualifier, _ := m.resolver.PartSymbol(qn, n-2)
		if !flowKind(qualifier) {
			return found
		}
		through = []*symbols.Symbol{qualifier}
	}
	for _, general := range through {
		for _, parameter := range m.messageParameters(general) {
			if _, event := MessageEventIndex(parameter); event && m.namedBy(parameter) == found {
				return parameter
			}
		}
	}
	return found
}

// namedBy is the feature a message event takes its name from: the first it redefines, or the one that feature
// is named by where it is a message event too.
func (m *Model) namedBy(event *symbols.Symbol) *symbols.Symbol {
	for seen := map[*symbols.Symbol]bool{}; event != nil && !seen[event]; {
		seen[event] = true
		redefined := m.messageEventRedefinitions(event)
		if len(redefined) == 0 {
			return nil
		}
		if _, ok := MessageEventIndex(redefined[0]); !ok {
			return redefined[0]
		}
		event = redefined[0]
	}
	return nil
}

// messageOwnedParameters are the parameters the flow or message sym owns, in order: the `from` and `to`
// events of a message, then the directed features its body declares.
func messageOwnedParameters(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil || sym.Scope == nil {
		return nil
	}
	var events [2]*symbols.Symbol
	for _, member := range sym.Scope.AllMembers() {
		if i, ok := MessageEventIndex(member); ok && member.OwnerScope == sym.Scope {
			events[i] = member
		}
	}
	var out []*symbols.Symbol
	for _, event := range events {
		if event != nil {
			out = append(out, event)
		}
	}
	for _, p := range positionalParameters(ownedParameters(sym)) {
		if !slices.Contains(out, p.sym) {
			out = append(out, p.sym)
		}
	}
	return out
}

// restatedMessageParameters are the features the owned parameters of a flow or message redefine directly: by
// clause, and at their own position with their direction in each list of a general's parameters.
func (m *Model) restatedMessageParameters(owned []*symbols.Symbol, generals [][]*symbols.Symbol) []*symbols.Symbol {
	var restated []*symbols.Symbol
	for i, p := range owned {
		restated = append(restated, m.RedefinedFeatures(p)...)
		for _, general := range generals {
			if i < len(general) && messageParameterDirection(p) == messageParameterDirection(general[i]) {
				restated = append(restated, general[i])
			}
		}
	}
	return restated
}

// claimedMessageParameter reports whether the owned parameters take the place of a general's parameter, which
// is then not inherited: one of them redefines it, or it and one of them redefine the same feature directly.
func (m *Model) claimedMessageParameter(owned, restated []*symbols.Symbol, parameter *symbols.Symbol) bool {
	return slices.Contains(restated, parameter) ||
		slices.ContainsFunc(owned, func(p *symbols.Symbol) bool { return m.redefines(p, parameter) }) ||
		slices.ContainsFunc(restated, func(r *symbols.Symbol) bool { return m.redefines(parameter, r) })
}

// messageParameterDirection is the direction of a parameter of a flow or message: in for an event its
// `from` or `to` writes, the declared one otherwise.
func messageParameterDirection(sym *symbols.Symbol) ast.FeatureDirection {
	if _, ok := MessageEventIndex(sym); ok {
		return ast.DirIn
	}
	direction, _, _ := parameterDirectionOf(sym)
	return direction
}

// messageParameters are the parameters of the flow or message sym, counted as those of any behavior or step
// are (KerML 7.4.7.2): the ones it owns, in order, then those of each general that no owned one redefines; a
// general's parameter redefining one an earlier general lent takes its place. Memoized.
func (m *Model) messageParameters(sym *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if !m.isFlow(sym) {
		var out []*symbols.Symbol
		for _, p := range m.parametersOf(sym).positional {
			out = append(out, p.sym)
		}
		return out
	}
	defer m.own(sym).LeaveDoc()
	if cached, ok := m.messageParams[sym]; ok {
		// The seed answers a re-entrant query with nothing, cutting that query short.
		if depth := m.computingMessageParams[sym]; depth != 0 {
			m.resolver.CutShort(depth)
		}
		return cached
	}
	journal(m, m.messageParams, sym, sym.Decl)
	m.messageParams[sym] = nil
	m.computingMessageParams[sym] = m.resolver.Enter()
	defer delete(m.computingMessageParams, sym)

	owned := messageOwnedParameters(sym)
	out := slices.Clone(owned)
	var generals [][]*symbols.Symbol
	for _, general := range m.messageGenerals(sym) {
		generals = append(generals, m.messageParameters(general))
	}
	restated := m.restatedMessageParameters(owned, generals)
	for _, parameters := range generals {
		for _, parameter := range parameters {
			if parameter.Visibility == ast.VisibilityPrivate || m.claimedMessageParameter(owned, restated, parameter) || slices.Contains(out, parameter) || slices.ContainsFunc(out, func(p *symbols.Symbol) bool { return m.redefines(p, parameter) }) {
				continue
			}
			if i := slices.IndexFunc(out[len(owned):], func(p *symbols.Symbol) bool { return m.redefines(parameter, p) }); i >= 0 {
				out[len(owned)+i] = parameter
				out = slices.DeleteFunc(out, func(p *symbols.Symbol) bool {
					return p != parameter && m.redefines(parameter, p)
				})
				continue
			}
			out = append(out, parameter)
		}
	}
	// A list derived while a guard cut a query short may have missed a parameter, so it is recomputed on the
	// next query, not memoized.
	if !m.resolver.Leave() {
		delete(m.messageParams, sym)
		return out
	}
	m.messageParams[sym] = out
	return out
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
