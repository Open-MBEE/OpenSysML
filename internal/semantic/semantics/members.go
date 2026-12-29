package semantics

import (
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
)

// MembersOf returns the members visible on sym: those declared directly in its
// owned scope plus members inherited from what it specializes and what it
// reference-subsets. Two maskings apply: a member declared closer to sym hides
// an inherited member of the same name, and a feature redefined by one of sym's
// features is not inherited at all (see masking.go).
// Results are deterministic: local members first (declaration order), then
// contributed members in MemberSources order.
func (m *Model) MembersOf(sym *symbols.Symbol) []*symbols.Symbol {
	return m.membersOf(sym, memberViewEffective, nil)
}

// MembersOfIncludingRedefined is MembersOf without redefinition masking: the
// members a type would have if none of its features redefined anything. A
// redefinition shares its target's feature value, so the runtime shape needs
// both.
func (m *Model) MembersOfIncludingRedefined(sym *symbols.Symbol) []*symbols.Symbol {
	return m.membersOf(sym, memberViewUnmasked, nil)
}

// MembersOfDeclaring returns the members of sym as a declaration being written
// in it sees them: that declaration is not yet a member of its own owner and
// the redefinition it carries masks nothing, so its target stays resolvable
// (KerML 8.3.3.3.6). Sym's other declarations, and the masks they cause, are
// present. A nil declaring — the caller cannot tell which declaration is being
// written — stands for every redefinition sym declares.
func (m *Model) MembersOfDeclaring(sym, declaring *symbols.Symbol) []*symbols.Symbol {
	return m.membersOf(sym, memberViewDeclaring, declaring)
}

// RestatesDirection reports whether declaring (nil when it declares no name), redefining general as sym
// sees it, states its direction: an `in` or `out` the same, an `inout` some direction (KerML 8.3.3.3.8).
func (m *Model) RestatesDirection(sym, declaring, general *symbols.Symbol) bool {
	direction := ast.DirNone
	if declaring != nil {
		direction = declaredDirection(declaring)
	}
	of := m.directionThrough(sym, general)
	return of == ast.DirNone || of == direction || of == ast.DirInOut && direction != ast.DirNone
}

// RedefinableIn reports whether declaring, no end feature and being written in sym (nil when it declares
// no name), may redefine general: no end, of its direction, none another feature of sym then names in vain.
func (m *Model) RedefinableIn(sym, declaring, general *symbols.Symbol) bool {
	if sym == nil || general == nil || declaresEnd(general) {
		return false
	}
	if !m.RestatesDirection(sym, declaring, general) {
		return false
	}
	// A redefinition under another name hides general's from what subsets or references it by name.
	if declaring == nil || sym.Scope == nil || symbols.LastSegment(declaring.Name) == symbols.LastSegment(general.Name) {
		return true
	}
	redefinable := true
	sym.Scope.ForEachMember(func(member *symbols.Symbol) bool {
		if member == declaring {
			return true
		}
		for _, rel := range RelationshipsOf(member) {
			if rel.Kind != ast.RelRedefines && m.GeneralizationTargetOf(member, rel) == general {
				redefinable = false
			}
		}
		return redefinable
	})
	return redefinable
}

// MembersOfSubsettable returns what declaring, being written in sym, may subset: sym's members,
// declaring absent and what it redefines masked as by any other feature of sym.
func (m *Model) MembersOfSubsettable(sym, declaring *symbols.Symbol) []*symbols.Symbol {
	return m.membersOf(sym, memberViewSubsettable, declaring)
}

// memberView selects which of a type's members MembersOf reports.
type memberView int

const (
	// memberViewEffective is what the type actually has: declarations plus
	// unmasked inherited members.
	memberViewEffective memberView = iota
	// memberViewUnmasked applies no redefinition mask.
	memberViewUnmasked
	// memberViewDeclaring is the view a declaration being written in the type
	// has: itself absent, and the mask it causes suspended.
	memberViewDeclaring
	// memberViewSubsettable is the effective view with the declaration being written absent.
	memberViewSubsettable
)

// pending reports whether the view leaves the declaration being written out of its owner's members.
func (v memberView) pending() bool {
	return v == memberViewDeclaring || v == memberViewSubsettable
}

// memberKey keys a memoized members answer: the declaring view is asked per
// declaration and never memoized.
type memberKey struct {
	sym  *symbols.Symbol
	view memberView
}

func (m *Model) membersOf(sym *symbols.Symbol, view memberView, declaring *symbols.Symbol) []*symbols.Symbol {
	if sym == nil {
		return nil
	}
	if m.resolver != nil {
		if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
			sym = target
		}
	}
	defer m.own(sym).LeaveDoc()
	key := memberKey{sym: sym, view: view}
	if !view.pending() {
		if cached, ok := m.members[key]; ok {
			return cached
		}
	}
	out := m.collectMembers(sym, view, declaring)
	// Memoized once the sources are complete and no redefinition is mid-resolution,
	// the same condition MemberSources and the constructor slots memoize under.
	if !view.pending() && m.MemberSourcesStable(sym) && m.computingRedefinedFeatures == 0 {
		journal(m, m.members, key, sym.Decl)
		m.members[key] = out
	}
	return out
}

func (m *Model) collectMembers(sym *symbols.Symbol, view memberView, declaring *symbols.Symbol) []*symbols.Symbol {
	var out []*symbols.Symbol
	m.eachMember(sym, view, declaring, func(s *symbols.Symbol) bool {
		out = append(out, s)
		return true
	})
	return out
}

// HasMember reports whether member is among MembersOf(sym), without
// enumerating the members past it.
func (m *Model) HasMember(sym, member *symbols.Symbol) bool {
	if sym == nil || member == nil {
		return false
	}
	if m.resolver != nil {
		if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
			sym = target
		}
	}
	if cached, ok := m.members[memberKey{sym: sym, view: memberViewEffective}]; ok {
		return slices.Contains(cached, member)
	}
	found := false
	m.eachMember(sym, memberViewEffective, nil, func(s *symbols.Symbol) bool {
		found = s == member
		return !found
	})
	return found
}

// eachMember yields the members of sym in MembersOf order until yield returns false.
func (m *Model) eachMember(sym *symbols.Symbol, view memberView, declaring *symbols.Symbol, yield func(*symbols.Symbol) bool) {
	seenName := make(map[string]bool)
	seenSym := make(map[*symbols.Symbol]bool)
	// One mask per enumeration: it depends only on sym and declaring.
	mask := m.viewMask(sym, view, declaring)

	stopped := false
	collect := func(scope *symbols.Scope, inherited bool) {
		if scope == nil || stopped {
			return
		}
		for _, key := range scope.MemberNames() {
			if seenName[key] {
				continue // masked by a closer declaration
			}
			for _, s := range scope.LookupLocalAll(key) {
				if !m.resolver.BindsName(s) {
					continue // a derived name its target does not supply
				}
				if !inherited && view.pending() && NotYetMember(s, declaring) {
					continue // a feature being declared is not yet a member
				}
				if inherited && m.maskedBy(mask, s) {
					continue // redefined by a feature of sym
				}
				if !seenSym[s] {
					seenSym[s] = true
					if !yield(s) {
						stopped = true
						return
					}
				}
			}
		}
		// A parameter named by the one its position redefines is a member under
		// that name, which no scope binds for it (KerML 8.2.4).
		var positional []string
		for _, s := range m.positionallyNamedParameters(scope.Owner()) {
			name := m.EffectiveNameOf(s)
			if seenName[name] || seenSym[s] {
				continue
			}
			if !inherited && view.pending() && NotYetMember(s, declaring) {
				continue
			}
			if inherited && m.maskedBy(mask, s) {
				continue
			}
			seenSym[s] = true
			positional = append(positional, name)
			if !yield(s) {
				stopped = true
				return
			}
		}
		// So is a feature the owner's notation implies, named by the library feature it redefines (KerML 8.3.3.3.4).
		for _, s := range m.impliedNamedMembers(scope.Owner()) {
			name := m.EffectiveNameOf(s)
			if seenName[name] {
				continue
			}
			if !inherited && view.pending() && NotYetMember(s, declaring) {
				continue
			}
			if !seenSym[s] {
				if inherited && m.maskedBy(mask, s) {
					continue
				}
				seenSym[s] = true
				if !yield(s) {
					stopped = true
					return
				}
			}
			positional = append(positional, name)
		}
		// Mark this scope's names only after processing it, so a short+primary
		// pair in the same scope does not mask its own second key. A name no
		// kept member binds masks nothing.
		for _, name := range positional {
			seenName[name] = true
		}
		for _, key := range scope.MemberNames() {
			for _, s := range scope.LookupLocalAll(key) {
				// A `first x;` marker is a Membership of x and hides no x.
				if seenSym[s] && !isStartMarker(s) {
					seenName[key] = true
					break
				}
			}
		}
	}

	// The `{ … }` owner is valued with is no source of its own: owner inherits the body's public
	// members through its value's result (KerML 8.3.3.3.4, 8.3.4.8.5), after what it declares itself.
	collectValueBody := func(owner *symbols.Symbol) {
		if stopped {
			return
		}
		var names []string
		for _, s := range m.resolver.ValueBodyMembers(owner) {
			name := m.EffectiveNameOf(s)
			if seenName[name] || seenSym[s] || m.maskedBy(mask, s) {
				continue
			}
			seenSym[s] = true
			names = append(names, name)
			if !yield(s) {
				stopped = true
				return
			}
		}
		for _, name := range names {
			seenName[name] = true
		}
	}

	collect(sym.Scope, false)
	if sym.Scope == nil {
		// A flow's end declares no body, and the feature it owns is its member all the same.
		for _, s := range m.impliedNamedMembers(sym) {
			seenSym[s], seenName[m.EffectiveNameOf(s)] = true, true
			if !yield(s) {
				return
			}
		}
	}
	collectValueBody(sym)
	for _, src := range m.MemberSources(sym) {
		if stopped {
			return
		}
		collect(src.Scope, true)
		collectValueBody(src)
	}
}

// LookupMember returns the member sym has under name, as MembersOf reports them:
// its own declaration, else an inherited member it does not redefine, else the
// feature of sym redefining that member and so answering to its name.
func (m *Model) LookupMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	if sym == nil || name == "" {
		return nil, false
	}
	if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
		sym = target
	}
	// Local first.
	if s, ok := m.resolver.LocalBinding(sym.Scope, name); ok {
		return s, true
	}
	if s := m.ImpliedMemberNamed(sym, name); s != nil {
		return s, true
	}
	// If no scope (cached stdlib symbol), query index for direct children
	if sym.Scope == nil {
		for _, child := range m.resolver.Index().LookupDirectChildrenNamed(sym.Name, name) {
			if symbols.LastSegment(child.Name) == name {
				return child, true
			}
		}
	}
	var found *symbols.Symbol
	m.eachContributedMember(sym, name, func(s *symbols.Symbol) bool {
		if !m.InheritanceMasked(sym, s) {
			found = s
		} else {
			found = m.NamingRedefiner(sym, s)
		}
		return found == nil
	})
	return found, found != nil
}

// MemberNames returns every name LookupMember may answer for sym or for one of its
// member sources, in lookup order and each once: the names their scopes bind, the short
// names their members take from what they redefine or reference, and the names their
// parameters and implied features take from what they redefine. A name sym does
// not inherit is among them.
func (m *Model) MemberNames(sym *symbols.Symbol) []string {
	if sym == nil {
		return nil
	}
	if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
		sym = target
	}
	var out []string
	seen := map[string]bool{"": true}
	add := func(name string) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	for _, owner := range append([]*symbols.Symbol{sym}, m.lookupSources(sym)...) {
		if owner.Scope != nil {
			for _, name := range owner.Scope.MemberNames() {
				add(name)
			}
			// A member that declares no identifier answers to the short name of the
			// feature it takes them from, which no scope registers for it.
			owner.Scope.ForEachMember(func(member *symbols.Symbol) bool {
				if member.Naming != symbols.NamedByDeclaration && member.ShortName == "" {
					add(m.EffectiveShortNameOf(member))
				}
				return true
			})
		}
		for _, member := range m.positionallyNamedParameters(owner) {
			add(m.EffectiveNameOf(member))
		}
		for _, member := range m.impliedNamedMembers(owner) {
			add(m.EffectiveNameOf(member))
		}
		for _, member := range m.resolver.ValueBodyMembers(owner) {
			add(m.EffectiveNameOf(member))
		}
	}
	return out
}

// LookupNamedMember is LookupMember for a name read as a reference: a `first x;` start marker bears
// the name of the member it starts at and is no member of it, so that member as sym has it answers.
func (m *Model) LookupNamedMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	member, ok := m.LookupMember(sym, name)
	if !ok {
		return nil, false
	}
	return m.resolver.NamedMember(m.resolver.AliasedElement(sym), member, name)
}

// LookupContributedMember is LookupMember without sym's own declarations: only
// the members contributed by what sym specializes, is typed by or
// reference-subsets. Callers that must not see a local binding — resolving a
// reference subsetting's target past the borrowed name it binds itself — ask
// for the contributed member instead.
func (m *Model) LookupContributedMember(sym *symbols.Symbol, name string) (*symbols.Symbol, bool) {
	var found *symbols.Symbol
	m.eachContributedMember(sym, name, func(s *symbols.Symbol) bool {
		found = s
		return false
	})
	return found, found != nil
}

// LookupContributedMembers is LookupContributedMember collecting the member
// each source contributes under name, in source order, without duplicates.
func (m *Model) LookupContributedMembers(sym *symbols.Symbol, name string) []*symbols.Symbol {
	var out []*symbols.Symbol
	m.eachContributedMember(sym, name, func(s *symbols.Symbol) bool {
		if !slices.Contains(out, s) {
			out = append(out, s)
		}
		return true
	})
	return out
}

// eachContributedMember yields, in name-lookup order, the member each of sym's
// member sources holds under name and a supertype passes on, until yield returns false.
func (m *Model) eachContributedMember(sym *symbols.Symbol, name string, yield func(*symbols.Symbol) bool) {
	if sym == nil || name == "" {
		return
	}
	if target, ok := m.resolver.ResolveAliasTarget(sym); ok {
		sym = target
	}
	// The `{ … }` a feature is valued with is no source of its own: the feature inherits the body's
	// public members through its value's result (KerML 8.3.3.3.4, 8.3.4.8.5), after what it declares.
	if s, ok := m.resolver.ValueBodyMember(sym, name); ok && !yield(s) {
		return
	}
	for _, sup := range m.lookupSources(sym) {
		if sup.Scope != nil {
			if !m.eachScopedContribution(sym, sup, name, yield) {
				return
			}
			if s, ok := m.resolver.ValueBodyMember(sup, name); ok && m.passedOnTo(sym, s) && !yield(s) {
				return
			}
			continue
		}
		// A cached source with no scope is read from the index.
		for _, child := range m.resolver.Index().LookupDirectChildrenNamed(sup.Name, name) {
			if symbols.LastSegment(child.Name) == name && m.passedOnTo(sym, child) && !yield(child) {
				return
			}
		}
	}
}

// eachScopedContribution yields the members sup's scope holds under name and passes
// on to sym, and answers false once yield does.
func (m *Model) eachScopedContribution(sym, sup *symbols.Symbol, name string, yield func(*symbols.Symbol) bool) bool {
	for _, s := range m.resolver.LocalBindings(sup.Scope, name) {
		// An expanded import an owned or inherited name of sup hides is no member of sup.
		if s.OwnerScope != sup.Scope && m.resolver.HidesImportedName(sup.Scope, name) {
			continue
		}
		if m.passedOnTo(sym, s) && !yield(s) {
			return false
		}
	}
	stop := false
	m.eachPositionallyNamedMember(sup, name, func(s *symbols.Symbol) bool {
		stop = m.passedOnTo(sym, s) && !yield(s)
		return !stop
	})
	if stop {
		return false
	}
	// So is the feature sup's notation implies under the name (KerML 8.3.3.3.4).
	if s := m.ImpliedMemberNamed(sup, name); s != nil && m.passedOnTo(sym, s) && !yield(s) {
		return false
	}
	return true
}

// eachPositionallyNamedMember yields the parameters sup declares without a name of
// their own that answer to name through the parameter their position redefines.
func (m *Model) eachPositionallyNamedMember(sup *symbols.Symbol, name string, yield func(*symbols.Symbol) bool) {
	for _, member := range m.positionallyNamedParameters(sup) {
		if m.EffectiveNameOf(member) == name && !yield(member) {
			return
		}
	}
}

// positionallyNamedParameters returns the parameters owner declares without a name
// of their own that take one from the parameter their position redefines (KerML
// 8.2.4): a scope binds no name for them, yet they are members under it.
func (m *Model) positionallyNamedParameters(owner *symbols.Symbol) []*symbols.Symbol {
	if owner == nil {
		return nil
	}
	var out []*symbols.Symbol
	for _, param := range ownedParameters(owner) {
		if m.positionallyNamed(param.sym) {
			out = append(out, param.sym)
		}
	}
	// A message's `from` and `to` events are parameters of it too.
	if flowKind(owner) {
		for _, event := range messageOwnedParameters(owner) {
			if _, ok := MessageEventIndex(event); ok && m.positionallyNamed(event) && !slices.Contains(out, event) {
				out = append(out, event)
			}
		}
	}
	return out
}

// impliedNamedMembers are the features owner owns under a name no scope binds for them, the one of the
// library feature each redefines (KerML 8.3.3.3.4 effectiveName): a flow's payload stated by its type
// (8.3.4.9.5) and the ends its `from` and `to` imply, the feature such an end owns, and a transition's
// transitionLinkSource and transitionLink (SysML 8.3.17.9).
func (m *Model) impliedNamedMembers(owner *symbols.Symbol) []*symbols.Symbol {
	if m == nil || owner == nil || owner.Implicit != nil || owner.Recorded() {
		return nil
	}
	var out []*symbols.Symbol
	add := func(member *symbols.Symbol) {
		if member == nil || member.Named() {
			return
		}
		if _, named := m.EffectiveNamed(member); named {
			out = append(out, member)
		}
	}
	if flowKind(owner) && owner.Scope != nil {
		owner.Scope.ForEachMember(func(member *symbols.Symbol) bool {
			if member.OwnerScope == owner.Scope && IsFlowPayload(member) {
				add(member)
			}
			return true
		})
		for _, end := range m.FlowEndMembers(owner) {
			add(end)
		}
	}
	add(m.FlowEndFeatureMember(owner))
	if parts := m.transitionPartsOf(owner); parts != nil {
		if len(parts.linkParameters) > 0 {
			add(parts.linkParameters[0])
		}
		add(parts.transitionLink)
	}
	return out
}

// ImpliedMemberNamed is the feature owner's notation implies that takes name from the library feature it
// redefines, which owner has in place of that feature (KerML 8.3.3.1.10); nil when it implies none under name.
func (m *Model) ImpliedMemberNamed(owner *symbols.Symbol, name string) *symbols.Symbol {
	for _, member := range m.impliedNamedMembers(owner) {
		if m.EffectiveNameOf(member) == name {
			return member
		}
	}
	return nil
}

// PositionallyNamed reports whether sym is a parameter declared without a name of
// its own that answers to the name of the parameter its position redefines.
func (m *Model) PositionallyNamed(sym *symbols.Symbol) bool {
	if m == nil || sym == nil || !m.positionallyNamed(sym) {
		return false
	}
	for _, param := range ownedParameters(sym.Owner()) {
		if param.sym == sym {
			return true
		}
	}
	return false
}

func (m *Model) positionallyNamed(sym *symbols.Symbol) bool {
	if sym.Naming != symbols.NamedByDeclaration || declaresIdentifier(sym) {
		return false
	}
	_, named := m.EffectiveNamed(sym)
	return named
}

// roleNamed reports a usage declared without a name that takes one from the feature its role
// redefines — an objective's `obj`, a subject's `subject`; a parameter is PositionallyNamed instead.
func (m *Model) roleNamed(sym *symbols.Symbol) bool {
	if !m.positionallyNamed(sym) || !sym.IsFeature() {
		return false
	}
	switch sym.Decl.(type) {
	case *ast.Usage, *ast.SubjectMember:
		return true
	}
	return false
}

// QualifiedNameOf is Element::qualifiedName (KerML 8.2.4): the owner's qualified
// name and sym's effective name, so a parameter named by the one its position
// redefines, or an objective by the `obj` its role redefines, is qualified as a
// declared name is, and so is a member under either (`T::obj::massRequirement`);
// "" where sym has no name, an owner naming nothing is skipped as FQNOf skips it.
func (m *Model) QualifiedNameOf(sym *symbols.Symbol) string {
	var buf [16]string
	names, _ := m.appendQualifiedNames(buf[:0], sym)
	return strings.Join(names, "::")
}

// QualifiedNamesOf is the names QualifiedNameOf joins, outermost first, and
// whether sym has one: kept apart they tell the empty name from none.
func (m *Model) QualifiedNamesOf(sym *symbols.Symbol) ([]string, bool) {
	names, ok := m.appendQualifiedNames(nil, sym)
	if !ok {
		return nil, false
	}
	return names, true
}

// appendQualifiedNames appends sym's QualifiedNamesOf to names, which it returns
// as given when sym has none.
func (m *Model) appendQualifiedNames(names []string, sym *symbols.Symbol) ([]string, bool) {
	if m == nil || sym == nil {
		return names, false
	}
	name := sym.Name
	if !sym.Named() {
		if !m.PositionallyNamed(sym) && !m.roleNamed(sym) {
			return names, false
		}
		name = m.EffectiveNameOf(sym)
	}
	owner := sym.Owner()
	if owner == nil {
		return append(names, name), true
	}
	qualified, ok := m.appendQualifiedNames(names, owner)
	if !ok {
		if !sym.Named() {
			return names, false
		}
		return append(names, symbols.NameChain(sym)...), true
	}
	return append(qualified, name), true
}
