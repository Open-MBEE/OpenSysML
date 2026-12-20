package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
	"github.com/Open-MBEE/OpenSysML/internal/syntax/ast"
)

// Roles is how a rendering draws a case's actors and subjects: one node for
// each role of each case, or one node for the roles several cases share.
type Roles string

const (
	// RolesSeparate draws every role of every case as a node of its own, the
	// default: a role is a feature of its case, and the notation draws it there.
	RolesSeparate Roles = "separate"
	// RolesShared draws the actors, and the subjects, that have the same name
	// and the same type in several cases as one node associated with each case.
	RolesShared Roles = "shared"
)

// RolesChoices lists the role drawings a caller may ask for.
func RolesChoices() []Roles {
	return []Roles{RolesSeparate, RolesShared}
}

// ParseRoles reads a role drawing by name.
func ParseRoles(name string) (Roles, bool) {
	if name == "" {
		return RolesSeparate, true
	}
	for _, choice := range RolesChoices() {
		if string(choice) == name {
			return choice, true
		}
	}
	return "", false
}

// RolesNames lists the role drawings for a usage message.
func RolesNames() string {
	names := make([]string, 0, len(RolesChoices()))
	for _, choice := range RolesChoices() {
		names = append(names, string(choice))
	}
	return strings.Join(names, ", ")
}

// ErrUnknownRoles is wrapped by every UnknownRolesError.
var ErrUnknownRoles = errors.New("unknown role drawing")

// UnknownRolesError reports a role drawing that is none of the choices.
type UnknownRolesError struct {
	Name string
}

func (e *UnknownRolesError) Error() string {
	return fmt.Sprintf("unknown role drawing %q; the role drawings are %s", e.Name, RolesNames())
}

func (e *UnknownRolesError) Unwrap() error { return ErrUnknownRoles }

func (r Roles) check() error {
	if _, ok := ParseRoles(string(r)); !ok {
		return &UnknownRolesError{Name: string(r)}
	}
	return nil
}

// roleTyping is the type of an actor or subject as RolesShared compares it: the declarations themselves, never
// a name, since a qualified name, a heading and a spelling each stand for more than one declaration.
type roleTyping struct {
	// types are the declarations the role's typings resolve to, each once, or for a role with no typing
	// those KerML 1.0 §8.3.3.3 derives as Feature::type from what it subsets or redefines.
	types []*symbols.Symbol
	// written are the role's typings no declaration answers, as written and sorted: one that does
	// not resolve, and a `~` of a type that has no conjugate.
	written []string
}

// roleKey tells one shared role from another: what the role is, its name as drawn and its type.
type roleKey struct {
	kind, name, typ string
}

// roleKeys numbers the declarations it meets, so a key holds a declaration's identity and no name of it.
type roleKeys map[*symbols.Symbol]int

// sharedRoleKind reports a node kind RolesShared draws once: an actor or a
// subject. An objective is its own case's, and stays that case's node.
func sharedRoleKind(kind string) bool {
	return kind == "actor" || kind == "subject"
}

// sharingRoles is r drawn as roles asks: under RolesShared the case roles agreeing on kind, name and type become the
// first of them, on the rendering itself so every form and the data agree; docs/project/view-rendering-forms.md has the rules.
func (r *Rendering) sharingRoles(roles Roles) *Rendering {
	if roles != RolesShared || r.Run {
		return r
	}
	m := &roleMerge{
		keys:      roleKeys{},
		ofCase:    r.caseRoles(),
		kept:      map[roleKey]*Node{},
		redirect:  map[string]string{},
		placed:    map[string]*Geometry{},
		roleKeyOf: map[string]roleKey{},
	}
	if !m.shares(r.Roots, map[roleKey]bool{}) {
		return r
	}
	out := r.Clone()
	out.Roots = m.nodes(out.Roots)
	out.Edges = m.edges(out.Edges)
	m.notes(out.Notes)
	return out
}

// roleMerge draws the case roles agreeing on a key as the first of them: kept is that first by key, redirect the
// ID each merged node is drawn as, placed and roleKeyOf where a merged node was and the key it merged under.
type roleMerge struct {
	keys      roleKeys
	ofCase    map[string]bool
	kept      map[roleKey]*Node
	redirect  map[string]string
	placed    map[string]*Geometry
	roleKeyOf map[string]roleKey
}

// role is the key node merges under, and whether it is a case's role that may.
func (m *roleMerge) role(node *Node) (roleKey, bool) {
	key, ok := m.keys.of(node)
	return key, ok && m.ofCase[node.ID]
}

// shares reports whether two case roles under nodes agree on a key, seen holding the keys met.
func (m *roleMerge) shares(nodes []*Node, seen map[roleKey]bool) bool {
	shared := false
	for _, node := range nodes {
		if key, ok := m.role(node); ok {
			shared = shared || seen[key]
			seen[key] = true
		}
		shared = m.shares(node.Children, seen) || shared
	}
	return shared
}

// nodes is nodes without each role a kept one stands for, that one taking what the merged one had.
func (m *roleMerge) nodes(nodes []*Node) []*Node {
	left := nodes[:0]
	for _, node := range nodes {
		key, ok := m.role(node)
		if !ok {
			node.Children = m.nodes(node.Children)
			left = append(left, node)
			continue
		}
		first := m.kept[key]
		if first == nil {
			m.kept[key] = node
			left = append(left, node)
			continue
		}
		m.redirect[node.ID] = first.ID
		m.placed[node.ID], m.roleKeyOf[node.ID] = node.Geometry, key
		first.absorb(node)
	}
	return slices.Clip(left)
}

// absorb makes first stand for node too: inherited only where both are and by the same origin, placed and
// styled as node where it was not itself, elided where either is.
func (first *Node) absorb(node *Node) {
	first.shared = true
	first.Inherited = first.Inherited && node.Inherited
	if first.InheritedBy != node.InheritedBy {
		first.InheritedBy = Origin{}
	}
	if first.Geometry == nil {
		first.Geometry = node.Geometry
	}
	if first.Style == nil {
		first.Style = node.Style
	}
	first.Elided = first.Elided || node.Elided
}

// end moves an end at a merged node to the node kept for it.
func (m *roleMerge) end(id *string) {
	if to, ok := m.redirect[*id]; ok {
		*id = to
	}
}

// elsewhere reports whether the merged node id was placed where the node kept for it is not: a route was stated
// for the place of the role it ended at, so it is the edge's still only where the node kept is there.
func (m *roleMerge) elsewhere(id string) bool {
	was := m.placed[id]
	if was == nil || was.Unplaced {
		return false
	}
	now := m.kept[m.roleKeyOf[id]].Geometry
	return now.Unplaced || now.X != was.X || now.Y != was.Y
}

// edges is edges ending at the nodes kept. An edge the roles each had, such as the typing of each by the one
// definition, is drawn once from the node that stands for them.
func (m *roleMerge) edges(edges []Edge) []Edge {
	type edgeKey struct {
		from, to, fromPort, toPort, label, fromLabel, toLabel, name string
		kind                                                        EdgeKind
	}
	drawn := map[edgeKey]bool{}
	left := edges[:0]
	for _, edge := range edges {
		_, fromMerged := m.redirect[edge.From]
		_, toMerged := m.redirect[edge.To]
		if m.elsewhere(edge.From) || m.elsewhere(edge.To) {
			edge.Route = nil
		}
		apart := edge.From != edge.To
		m.end(&edge.From)
		m.end(&edge.To)
		// An edge between two roles drawn as one, as the redefinition of a role by the role of a
		// specializing case, would join the node to itself; the one node already says what it said.
		if apart && edge.From == edge.To {
			continue
		}
		key := edgeKey{edge.From, edge.To, edge.FromPort, edge.ToPort, edge.Label, edge.FromLabel, edge.ToLabel, edge.Name, edge.Kind}
		if (fromMerged || toMerged) && drawn[key] {
			continue
		}
		drawn[key] = true
		left = append(left, edge)
	}
	return slices.Clip(left)
}

// notes moves each note at a merged node to the node kept for it.
func (m *roleMerge) notes(notes []Note) {
	for i := range notes {
		note := &notes[i]
		m.end(&note.Anchor)
		apart := note.EdgeFrom != note.EdgeTo
		m.end(&note.EdgeFrom)
		m.end(&note.EdgeTo)
		// A note on an edge between two roles drawn as one is a note on that node.
		if apart && note.EdgeFrom == note.EdgeTo {
			note.Anchor, note.EdgeFrom, note.EdgeTo = note.EdgeFrom, "", ""
		}
	}
}

// caseRoles is the IDs of the actor and subject nodes of r that are a case's: drawn in a case's node, as a tree
// draws them, or joined to one by an edge. A requirement's roles and those of a case the view leaves out are not.
func (r *Rendering) caseRoles() map[string]bool {
	cases, roles := map[string]bool{}, map[string]bool{}
	ofCase := map[string]bool{}
	var walk func(nodes []*Node, inCase bool)
	walk = func(nodes []*Node, inCase bool) {
		for _, node := range nodes {
			isCase := caseNodeKind(node.Kind)
			cases[node.ID] = isCase
			if sharedRoleKind(node.Kind) {
				roles[node.ID] = true
				ofCase[node.ID] = inCase
			}
			walk(node.Children, isCase)
		}
	}
	walk(r.Roots, false)
	for _, edge := range r.Edges {
		if roles[edge.From] && cases[edge.To] {
			ofCase[edge.From] = true
		}
		if roles[edge.To] && cases[edge.From] {
			ofCase[edge.To] = true
		}
	}
	return ofCase
}

// of is the key node is shared by, and whether it is a role
// RolesShared may draw once: a named actor or subject with nothing drawn in it.
func (k roleKeys) of(node *Node) (roleKey, bool) {
	if !sharedRoleKind(node.Kind) || node.Name == "" || node.NameSynthesized || node.StandIn ||
		len(node.Children) > 0 || len(node.Ports) > 0 || len(node.Compartments) > 0 {
		return roleKey{}, false
	}
	key := roleKey{kind: node.Kind, name: node.Name}
	if node.role == nil {
		// A node built without a model has only what is drawn.
		key.typ = "drawn\x00" + node.Type + "\x00" + strings.Join(node.Typings, "\x00")
		return key, true
	}
	ids := make([]int, 0, len(node.role.types))
	for _, typ := range node.role.types {
		id, ok := k[typ]
		if !ok {
			id = len(k)
			k[typ] = id
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	key.typ = fmt.Sprint("types", ids, "\x00", strings.Join(node.role.written, "\x00"))
	return key, true
}

// typeRole records on an actor or subject node the type RolesShared compares.
func (r *Renderer) typeRole(node *Node, sym *symbols.Symbol) {
	if sharedRoleKind(node.Kind) {
		node.role = r.roleTyping(sym, map[*symbols.Symbol]bool{})
	}
}

// roleTyping is the type of sym as RolesShared compares it: what its typings state; for a feature that only
// redefines, what the features it redefines have; and else the types KerML 1.0 §8.3.3.3 derives.
func (r *Renderer) roleTyping(sym *symbols.Symbol, seen map[*symbols.Symbol]bool) *roleTyping {
	role := &roleTyping{}
	seen[sym] = true
	redefined := r.model.DirectRedefinedFeatures(sym)
	// Any general narrows it, written or implied by semantic metadata, but a redefined feature, its kind's and its value's.
	narrows := false
	kind := r.model.ImplicitGenerals(sym)
	for _, general := range r.model.DirectSupertypes(sym) {
		narrows = narrows || !slices.Contains(redefined, general) && !slices.Contains(kind, general) &&
			general != r.model.FeatureValueGeneral(sym)
	}
	switch {
	case r.statedTypes(role, sym):
	case narrows || len(redefined) == 0:
		role.types = r.model.FeatureTypeSet(sym)
	default:
		for _, feature := range redefined {
			if seen[feature] {
				continue
			}
			from := r.roleTyping(feature, seen)
			for _, typ := range from.types {
				if !slices.Contains(role.types, typ) {
					role.types = append(role.types, typ)
				}
			}
			role.written = append(role.written, from.written...)
		}
	}
	slices.Sort(role.written)
	role.written = slices.Compact(role.written)
	return role
}

// statedTypes adds to role what sym's own typings state, and reports whether it has any.
func (r *Renderer) statedTypes(role *roleTyping, sym *symbols.Symbol) (declares bool) {
	for _, rel := range viewRelationshipsOf(sym) {
		if rel == nil || rel.Kind != ast.RelTyping || rel.Target == nil {
			continue
		}
		declares = true
		target := r.model.TypingTarget(sym, rel)
		if target != nil && !slices.Contains(role.types, target) {
			role.types = append(role.types, target)
		}
		text := referenceText(rel.Target)
		if rel.Conjugated {
			text = "~" + text
		}
		if target == nil || rel.Conjugated && !target.IsConjugatedPortDefinition() {
			role.written = append(role.written, text)
		}
	}
	return declares
}
