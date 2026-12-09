package view

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Open-MBEE/OpenSysML/internal/semantic/symbols"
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

// roleKey tells one shared role from another: what the role is, its name as drawn and its type — the elements it
// resolves to, or as written where none resolves, and the types it has from what it specializes.
type roleKey struct {
	kind, name, typ string
}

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
	ofCase := r.caseRoles()
	seen := map[roleKey]bool{}
	shared := false
	var scan func(nodes []*Node)
	scan = func(nodes []*Node) {
		for _, node := range nodes {
			if key, ok := sharedRoleKey(node); ok && ofCase[node.ID] {
				shared = shared || seen[key]
				seen[key] = true
			}
			scan(node.Children)
		}
	}
	scan(r.Roots)
	if !shared {
		return r
	}
	out := r.Clone()
	kept := map[roleKey]*Node{}
	redirect := map[string]string{}
	placed := map[string]*Geometry{}
	roleKeyOf := map[string]roleKey{}
	var merge func(nodes []*Node) []*Node
	merge = func(nodes []*Node) []*Node {
		left := nodes[:0]
		for _, node := range nodes {
			key, ok := sharedRoleKey(node)
			if !ok || !ofCase[node.ID] {
				node.Children = merge(node.Children)
				left = append(left, node)
				continue
			}
			first := kept[key]
			if first == nil {
				kept[key] = node
				left = append(left, node)
				continue
			}
			redirect[node.ID] = first.ID
			placed[node.ID], roleKeyOf[node.ID] = node.Geometry, key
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
		return slices.Clip(left)
	}
	out.Roots = merge(out.Roots)
	end := func(id *string) {
		if to, ok := redirect[*id]; ok {
			*id = to
		}
	}
	// A route was stated for the place of the role it ended at, so it is the edge's still only where the node kept is there.
	elsewhere := func(id string) bool {
		was := placed[id]
		if was == nil || was.Unplaced {
			return false
		}
		now := kept[roleKeyOf[id]].Geometry
		return now.Unplaced || now.X != was.X || now.Y != was.Y
	}
	// An edge the roles each had, such as the typing of each by the one
	// definition, is drawn once from the node that stands for them.
	type edgeKey struct {
		from, to, fromPort, toPort, label, fromLabel, toLabel, name string
		kind                                                        EdgeKind
	}
	drawn := map[edgeKey]bool{}
	edges := out.Edges[:0]
	for _, edge := range out.Edges {
		_, fromMerged := redirect[edge.From]
		_, toMerged := redirect[edge.To]
		if elsewhere(edge.From) || elsewhere(edge.To) {
			edge.Route = nil
		}
		apart := edge.From != edge.To
		end(&edge.From)
		end(&edge.To)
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
		edges = append(edges, edge)
	}
	out.Edges = slices.Clip(edges)
	for i := range out.Notes {
		end(&out.Notes[i].Anchor)
		note := &out.Notes[i]
		apart := note.EdgeFrom != note.EdgeTo
		end(&note.EdgeFrom)
		end(&note.EdgeTo)
		// A note on an edge between two roles drawn as one is a note on that node.
		if apart && note.EdgeFrom == note.EdgeTo {
			note.Anchor, note.EdgeFrom, note.EdgeTo = note.EdgeFrom, "", ""
		}
	}
	return out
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

// sharedRoleKey is the key node is shared by, and whether it is a role
// RolesShared may draw once: a named actor or subject with nothing drawn in it.
func sharedRoleKey(node *Node) (roleKey, bool) {
	if !sharedRoleKind(node.Kind) || node.Name == "" || node.NameSynthesized || node.StandIn ||
		len(node.Children) > 0 || len(node.Ports) > 0 || len(node.Compartments) > 0 {
		return roleKey{}, false
	}
	// The model's own types tell a role, since a heading inherits its typing and draws a conjugate
	// as its port definition; a written type nothing resolves, or a node built without a model, keeps what is drawn.
	typ := "written\x00" + node.Type
	switch {
	case len(node.roleTypes) > 0 && (node.Type == "" || len(node.Typings) > 0):
		typ = "types\x00" + strings.Join(node.roleTypes, "\x00")
	case len(node.Typings) > 0:
		typ = "types\x00" + strings.Join(slices.Compact(slices.Sorted(slices.Values(node.Typings))), "\x00")
	}
	return roleKey{kind: node.Kind, name: node.Name, typ: typ}, true
}

// typeRole records on an actor or subject node the types sym declares, or for one declaring none those KerML 1.0
// §8.3.3.3 derives as Feature::type, so roles are told apart by their types whatever their headings draw.
func (r *Renderer) typeRole(node *Node, sym *symbols.Symbol) {
	if !sharedRoleKind(node.Kind) {
		return
	}
	types := r.model.DeclaredTypes(sym)
	if len(types) == 0 {
		types = r.model.FeatureTypeSet(sym)
	}
	for _, typ := range types {
		// Where it is declared tells a type from a namesake in an unnamed package, which has its qualified name.
		node.roleTypes = append(node.roleTypes, fmt.Sprintf("%s\x01%s\x01%d", r.notationName(typ), typ.DocName, typ.DeclSpan.Offset))
	}
	// A definition named twice is one type.
	slices.Sort(node.roleTypes)
	node.roleTypes = slices.Compact(node.roleTypes)
}
